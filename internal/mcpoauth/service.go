package mcpoauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.orx.me/apps/butter/internal/netguard"
	"go.orx.me/apps/butter/internal/publicurl"
	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"golang.org/x/oauth2"
)

const (
	CallbackPath   = "/api/mcp/oauth/callback"
	defaultFlowTTL = 10 * time.Minute
)

type Config struct {
	// EncryptionKey seals what is stored. Without it, Keyring does.
	EncryptionKey     string
	Keyring           *secretbox.Keyring
	AllowInsecureHTTP bool
}

type ConfigProvider func() Config

type Service struct {
	repo   repo.Repository
	flows  FlowStore
	config ConfigProvider
	// callback is where authorization servers send the browser, and dashboard
	// where it may go from there.
	callback, dashboard publicurl.Lookup

	client  *http.Client
	flowTTL time.Duration
	now     func() time.Time
}

type StartResult struct {
	AuthorizationURL string
	FlowID           string
}

type CallbackResult struct {
	Connection *repo.Connection
	ReturnURL  string
}

func NewService(connectionRepo repo.Repository, flows FlowStore, config ConfigProvider) *Service {
	return &Service{
		repo:    connectionRepo,
		flows:   flows,
		config:  config,
		client:  netguard.Client(defaultDiscoveryTimeout),
		flowTTL: defaultFlowTTL,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// SetBaseURLs wires where authorization servers send the browser, and where the
// dashboard is. Without the first, no flow can start.
func (s *Service) SetBaseURLs(callback, dashboard publicurl.Lookup) {
	s.callback, s.dashboard = callback, dashboard
}

func (s *Service) Start(ctx context.Context, workspaceID, userID string, srv *agentsv1.MCPServer, returnURL string) (*StartResult, error) {
	if s == nil || s.repo == nil || s.flows == nil {
		return nil, fmt.Errorf("mcp oauth service is not configured")
	}
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace id is required")
	}
	if srv == nil {
		return nil, fmt.Errorf("mcp server is required")
	}
	if AuthType(srv) != agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2 {
		return nil, fmt.Errorf("mcp server is not configured for oauth2")
	}
	cfg := s.currentConfig()
	callback, err := lookUp(ctx, s.callback)
	if err != nil {
		return nil, err
	}
	redirectURI, err := callbackURL(callback, cfg.AllowInsecureHTTP)
	if err != nil {
		return nil, err
	}
	dashboard, err := lookUp(ctx, s.dashboard)
	if err != nil {
		return nil, err
	}
	// Without a key the callback could not store a token either.
	if err := cfg.keys().check(ctx); err != nil {
		return nil, err
	}
	endpoints, err := Discover(ctx, s.client, srv, cfg.AllowInsecureHTTP)
	if err != nil {
		return nil, err
	}

	clientID := strings.TrimSpace(srv.GetAuth().GetOauth2().GetClientId())
	clientSecret := strings.TrimSpace(srv.GetAuth().GetOauth2().GetClientSecret())
	if clientID == "" {
		reg, err := s.dynamicRegister(ctx, endpoints.RegistrationURL, redirectURI, cfg.AllowInsecureHTTP)
		if err != nil {
			return nil, err
		}
		clientID = reg.ClientID
		clientSecret = reg.ClientSecret
	}
	if clientID == "" {
		return nil, fmt.Errorf("oauth2 client_id is required")
	}

	flowID := uuid.NewString()
	state, err := randomURLToken(32)
	if err != nil {
		return nil, err
	}
	verifier, err := randomURLToken(48)
	if err != nil {
		return nil, err
	}
	createdAt := s.now()
	flow := &Flow{
		ID:            flowID,
		State:         state,
		CodeVerifier:  verifier,
		WorkspaceID:   workspaceID,
		UserID:        userID,
		ServerID:      srv.GetId(),
		ServerAddress: netguard.AddressOf(srv.GetUrl()).String(),
		ReturnURL:     sanitizeReturnURL(returnURL, dashboard),
		RedirectURI:   redirectURI,
		ClientID:      clientID,
		ClientSecret:  clientSecret,
		AuthURL:       endpoints.AuthorizationURL,
		TokenURL:      endpoints.TokenURL,
		Resource:      endpoints.Resource,
		Scopes:        uniqueStrings(endpoints.Scopes),
		CreatedAt:     createdAt,
		ExpiresAt:     createdAt.Add(s.flowTTL),
	}
	if err := s.putFlow(ctx, flow); err != nil {
		return nil, err
	}

	oauthCfg := oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURI,
		Scopes:       flow.Scopes,
		Endpoint: oauth2.Endpoint{
			AuthURL:  endpoints.AuthorizationURL,
			TokenURL: endpoints.TokenURL,
		},
	}
	authURL := oauthCfg.AuthCodeURL(state,
		oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("code_challenge", pkceChallenge(verifier)),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		oauth2.SetAuthURLParam("resource", endpoints.Resource),
	)
	return &StartResult{AuthorizationURL: authURL, FlowID: flowID}, nil
}

var errInvalidState = errors.New("invalid or expired oauth state")

// putFlow stores the flow encrypted: it holds the client secret and the PKCE
// verifier.
func (s *Service) putFlow(ctx context.Context, flow *Flow) error {
	data, err := json.Marshal(flow)
	if err != nil {
		return fmt.Errorf("encode oauth flow: %w", err)
	}
	sealed, err := s.currentConfig().keys().seal(ctx, data)
	if err != nil {
		return fmt.Errorf("encrypt oauth flow: %w", err)
	}
	if err := s.flows.Put(ctx, flow.State, sealed, flow.ExpiresAt); err != nil {
		return fmt.Errorf("store oauth flow: %w", err)
	}
	return nil
}

// takeFlow returns the flow that state belongs to. A state is good for one
// attempt, whatever becomes of it.
func (s *Service) takeFlow(ctx context.Context, state string) (*Flow, error) {
	sealed, ok, err := s.flows.Take(ctx, state)
	if err != nil {
		return nil, fmt.Errorf("read oauth flow: %w", err)
	}
	if !ok {
		return nil, errInvalidState
	}
	data, err := s.currentConfig().keys().open(ctx, sealed)
	if err != nil {
		return nil, fmt.Errorf("decrypt oauth flow: %w", err)
	}
	flow := &Flow{}
	if err := json.Unmarshal(data, flow); err != nil {
		return nil, fmt.Errorf("decode oauth flow: %w", err)
	}
	if flow.State != state || !s.now().Before(flow.ExpiresAt) {
		return nil, errInvalidState
	}
	if flow.ServerAddress == "" { // began before an upgrade
		return nil, errors.New("the authorization does not say for which address it is; begin it again")
	}
	return flow, nil
}

func (s *Service) Complete(ctx context.Context, workspaceID, flowID, code, state string) (*repo.Connection, error) {
	if s == nil || s.repo == nil || s.flows == nil {
		return nil, fmt.Errorf("mcp oauth service is not configured")
	}
	if workspaceID == "" {
		return nil, fmt.Errorf("workspace id is required")
	}
	if strings.TrimSpace(code) == "" {
		return nil, fmt.Errorf("authorization code is required")
	}
	flow, err := s.takeFlow(ctx, state)
	if err != nil {
		return nil, err
	}
	if flow.ID != flowID || flow.WorkspaceID != workspaceID {
		return nil, errInvalidState
	}
	conn, err := s.exchangeAndSave(ctx, flow, code)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func (s *Service) CompleteByState(ctx context.Context, state, code string) (*CallbackResult, error) {
	if s == nil || s.repo == nil || s.flows == nil {
		return nil, fmt.Errorf("mcp oauth service is not configured")
	}
	if strings.TrimSpace(code) == "" {
		return nil, fmt.Errorf("authorization code is required")
	}
	flow, err := s.takeFlow(ctx, state)
	if err != nil {
		return nil, err
	}
	conn, err := s.exchangeAndSave(ctx, flow, code)
	if err != nil {
		return nil, err
	}
	return &CallbackResult{Connection: conn, ReturnURL: flow.ReturnURL}, nil
}

// Status returns the connection of srv as it is for srv: one for another address,
// or whose key is gone, has to be authorized again.
func (s *Service) Status(ctx context.Context, workspaceID string, srv *agentsv1.MCPServer) (*repo.Connection, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("mcp oauth service is not configured")
	}
	conn, err := s.repo.Get(ctx, workspaceID, srv.GetId())
	if err != nil {
		return nil, err
	}
	conn.LastCheckedAt = s.now()
	if conn.State != agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_CONNECTED {
		return conn, nil
	}
	var unusable error
	switch {
	case !isFor(conn, netguard.AddressOf(srv.GetUrl())):
		unusable = errMoved
	case s.currentConfig().keys().gone(conn.EncryptedToken):
		unusable = errKeyGone
	default:
		return conn, nil
	}
	conn.State = agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED
	conn.ReauthorizationRequired = true
	conn.LastError = unusable.Error()
	return conn, nil
}

var errMoved = fmt.Errorf("%w for the address the server has now", ErrAuthorizationRequired)

// isFor reports whether the connection's token may be sent to address. The
// server can have moved since the user authorized it, or while they did.
func isFor(conn *repo.Connection, address netguard.Address) bool {
	return netguard.AddressOf(conn.ServerAddress).Covers(address)
}

// tokenClient returns the client for the token endpoint at tokenURL, which is
// sent the client secret, the code and the refresh token.
func tokenClient(tokenURL string) *http.Client {
	return &http.Client{
		Transport: netguard.Only(netguard.AddressOf(tokenURL), netguard.Transport),
		Timeout:   defaultDiscoveryTimeout,
	}
}

func (s *Service) Disconnect(ctx context.Context, workspaceID, serverID string) error {
	if s == nil || s.repo == nil {
		return fmt.Errorf("mcp oauth service is not configured")
	}
	return s.repo.Delete(ctx, workspaceID, serverID)
}

func (s *Service) exchangeAndSave(ctx context.Context, flow *Flow, code string) (*repo.Connection, error) {
	// A code can only be exchanged once, so a token must not fail to be stored.
	keys := s.currentConfig().keys()
	if err := keys.check(ctx); err != nil {
		return nil, err
	}
	oauthCfg := oauth2.Config{
		ClientID:     flow.ClientID,
		ClientSecret: flow.ClientSecret,
		RedirectURL:  flow.RedirectURI,
		Scopes:       flow.Scopes,
		Endpoint: oauth2.Endpoint{
			AuthURL:  flow.AuthURL,
			TokenURL: flow.TokenURL,
		},
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, tokenClient(flow.TokenURL))
	tok, err := oauthCfg.Exchange(ctx, code,
		oauth2.SetAuthURLParam("code_verifier", flow.CodeVerifier),
		oauth2.SetAuthURLParam("resource", flow.Resource),
	)
	if err != nil {
		return nil, fmt.Errorf("exchange oauth code: %w", err)
	}
	if tok.AccessToken == "" {
		return nil, fmt.Errorf("oauth token response did not include an access token")
	}
	payload := tokenPayloadFromOAuth(tok, flow.Scopes)
	encryptedToken, err := keys.sealToken(ctx, payload)
	if err != nil {
		return nil, fmt.Errorf("encrypt token payload: %w", err)
	}
	encryptedClientSecret := ""
	if flow.ClientSecret != "" {
		encryptedClientSecret, err = keys.seal(ctx, []byte(flow.ClientSecret))
		if err != nil {
			return nil, fmt.Errorf("encrypt client secret: %w", err)
		}
	}
	now := s.now()
	conn := &repo.Connection{
		WorkspaceID:           flow.WorkspaceID,
		ServerID:              flow.ServerID,
		ServerAddress:         flow.ServerAddress,
		UserID:                flow.UserID,
		State:                 agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_CONNECTED,
		ClientID:              flow.ClientID,
		EncryptedClientSecret: encryptedClientSecret,
		AuthorizationURL:      flow.AuthURL,
		TokenURL:              flow.TokenURL,
		Scopes:                flow.Scopes,
		EncryptedToken:        encryptedToken,
		ConnectedAt:           now,
		ExpiresAt:             tok.Expiry,
		LastCheckedAt:         now,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	if err := s.repo.Save(ctx, conn); err != nil {
		return nil, err
	}
	return conn.Clone(), nil
}

func (s *Service) dynamicRegister(ctx context.Context, registrationURL, redirectURI string, allowInsecureHTTP bool) (*clientRegistration, error) {
	if registrationURL == "" {
		return nil, fmt.Errorf("oauth2 client_id is required because dynamic client registration is not advertised")
	}
	if err := validateEndpointURL(registrationURL, allowInsecureHTTP); err != nil {
		return nil, err
	}
	body := map[string]any{
		"client_name":                "Butter MCP",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, registrationURL, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("dynamic client registration returned HTTP %d", resp.StatusCode)
	}
	var reg clientRegistration
	if err := json.NewDecoder(resp.Body).Decode(&reg); err != nil {
		return nil, fmt.Errorf("decode dynamic client registration: %w", err)
	}
	if reg.ClientID == "" {
		return nil, fmt.Errorf("dynamic client registration did not return client_id")
	}
	return &reg, nil
}

type clientRegistration struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

func (s *Service) currentConfig() Config {
	if s.config == nil {
		return Config{}
	}
	return s.config()
}

func lookUp(ctx context.Context, baseURL publicurl.Lookup) (string, error) {
	if baseURL == nil {
		return "", nil
	}
	return baseURL(ctx)
}

func callbackURL(base string, allowInsecureHTTP bool) (string, error) {
	if base == "" {
		return "", fmt.Errorf("the public address of this server is not known: an administrator has to set the public base URL, or mcp_oauth.callback_base_url")
	}
	raw := base + CallbackPath
	if err := validateEndpointURL(raw, allowInsecureHTTP); err != nil {
		return "", fmt.Errorf("the public address of this server (callback_base_url): %w", err)
	}
	return raw, nil
}

func sanitizeReturnURL(returnURL, dashboard string) string {
	returnURL = strings.TrimSpace(returnURL)
	if returnURL != "" {
		if u, err := url.Parse(returnURL); err == nil {
			if isSafeRelativeReturnURL(u) {
				return returnURL
			}
			if isDashboardReturnURL(u, dashboard) {
				return returnURL
			}
		}
	}
	return dashboard + "/mcp-servers"
}

func isSafeRelativeReturnURL(u *url.URL) bool {
	return u.Scheme == "" && u.Host == "" && strings.HasPrefix(u.Path, "/")
}

func isDashboardReturnURL(u *url.URL, dashboard string) bool {
	if u.Scheme == "" || u.Host == "" {
		return false
	}
	if dashboard == "" {
		return false
	}
	dashboardURL, err := url.Parse(dashboard)
	if err != nil || dashboardURL.Scheme == "" || dashboardURL.Host == "" {
		return false
	}
	return strings.EqualFold(u.Scheme, dashboardURL.Scheme) && strings.EqualFold(u.Host, dashboardURL.Host)
}

func randomURLToken(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
