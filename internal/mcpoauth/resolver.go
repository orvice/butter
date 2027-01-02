package mcpoauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"butterfly.orx.me/core/log"
	"golang.org/x/oauth2"

	"go.orx.me/apps/butter/internal/mcphttp"
	"go.orx.me/apps/butter/internal/netguard"
	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	"go.orx.me/apps/butter/internal/runtime/sessionguard"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	// refreshSkew refreshes an access token this long before it expires.
	refreshSkew = 60 * time.Second
	// refreshTimeout bounds one refresh, the reads and writes around it included.
	refreshTimeout = 15 * time.Second
	// refreshWait bounds how long a caller waits for another one's refresh, and
	// refreshPoll is how often it looks.
	refreshWait = 20 * time.Second
	refreshPoll = 100 * time.Millisecond
)

// justIssued is how long after a token was stored a server's refusal of it is not
// a reason to replace it: a server that refuses every token would otherwise cost a
// refresh with every request.
const justIssued = 30 * time.Second

// ErrAuthorizationRequired is wrapped by the error of a request for which somebody
// has to authorize the connection, or authorize it again.
var ErrAuthorizationRequired = errors.New("mcp oauth connection requires authorization")

type Resolver struct {
	repo   repo.Repository
	config ConfigProvider
	guard  sessionguard.Guard
}

// NewResolver returns a Resolver for a single process. With several, set a guard
// they share.
func NewResolver(connectionRepo repo.Repository, config ConfigProvider) *Resolver {
	return &Resolver{
		repo:   connectionRepo,
		config: config,
		guard:  sessionguard.NewMemory(),
	}
}

// SetRefreshGuard sets the lease under which one caller at a time refreshes the
// token of a connection.
func (r *Resolver) SetRefreshGuard(guard sessionguard.Guard) { r.guard = guard }

// HTTPClientForMCP returns a client that authenticates to srv, and to nobody else.
func (r *Resolver) HTTPClientForMCP(ctx context.Context, srv *agentsv1.MCPServer) (*http.Client, error) {
	authType := AuthType(srv)
	switch authType {
	case agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_NONE, agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_STATIC_HEADERS:
		return mcphttp.Client(srv, mcphttp.WithHeaders(srv.GetHeaders(), netguard.Transport)), nil
	case agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2:
		if r == nil || r.repo == nil {
			return nil, fmt.Errorf("mcp oauth resolver is not configured")
		}
		if srv.GetWorkspaceId() == "" || srv.GetId() == "" {
			return nil, fmt.Errorf("oauth2 mcp server requires workspace_id and id")
		}
		// The token comes last, so that no header takes its place.
		return mcphttp.Client(srv, mcphttp.WithHeaders(srv.GetHeaders(), &oauthTransport{
			base:   netguard.Transport,
			source: r.tokenSource(ctx, srv),
		})), nil
	default:
		return nil, fmt.Errorf("unsupported mcp auth type %v", authType)
	}
}

func (r *Resolver) tokenSource(ctx context.Context, srv *agentsv1.MCPServer) *persistentTokenSource {
	return &persistentTokenSource{
		repo:        r.repo,
		config:      r.config,
		guard:       r.guard,
		workspaceID: srv.GetWorkspaceId(),
		serverID:    srv.GetId(),
		address:     netguard.AddressOf(srv.GetUrl()),
		now:         func() time.Time { return time.Now().UTC() },
		baseCtx:     ctx,
	}
}

type persistentTokenSource struct {
	repo        repo.Repository
	config      ConfigProvider
	guard       sessionguard.Guard
	workspaceID string
	serverID    string
	address     netguard.Address // where the token is going to be sent
	now         func() time.Time
	baseCtx     context.Context
}

// credentials are a connection as stored, with its token decrypted.
type credentials struct {
	conn  *repo.Connection
	keys  keys
	token TokenPayload
}

// valid reports whether the access token still works.
func (s *persistentTokenSource) valid(c credentials) bool {
	return c.token.AccessToken != "" && (c.token.Expiry.IsZero() || s.now().Before(c.token.Expiry))
}

func (s *persistentTokenSource) needsRefresh(c credentials) bool {
	return !s.valid(c) || !c.token.Expiry.IsZero() && !s.now().Add(refreshSkew).Before(c.token.Expiry)
}

// Bearer returns an access token, refreshing it shortly before it expires.
//
// Many servers replace the refresh token with every use, and one that is used
// twice is refused, or ends the authorization altogether. So one caller
// refreshes at a time, across Pods, and its write counts only while the token it
// read is still the stored one.
func (s *persistentTokenSource) Bearer(ctx context.Context) (string, error) {
	return s.bearer(ctx, "")
}

// Renew returns a token in place of one that the server refused before it expired,
// as it does once the token was revoked. Of several callers with the same token
// one refreshes it.
func (s *persistentTokenSource) Renew(ctx context.Context, refused string) (string, error) {
	return s.bearer(ctx, refused)
}

func (s *persistentTokenSource) bearer(ctx context.Context, refused string) (string, error) {
	if ctx == nil {
		ctx = s.baseCtx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	deadline := time.Now().Add(refreshWait)
	for {
		stored, err := s.read(ctx)
		if err != nil {
			return "", err
		}
		isRefused := refused != "" && stored.token.AccessToken == refused
		if !isRefused && !s.needsRefresh(stored) {
			return stored.token.AccessToken, nil
		}
		if isRefused && s.now().Sub(stored.conn.UpdatedAt) < justIssued {
			return "", errors.New("the server refuses a token that was just issued")
		}
		_, release, acquired, err := s.guard.Acquire(ctx, s.workspaceID+":"+s.serverID)
		switch {
		case acquired:
			defer release()
			return s.refresh(ctx, refused)
		case s.valid(stored) && !isRefused:
			// Another caller is refreshing. There is no need to wait for it.
			return stored.token.AccessToken, nil
		case err != nil:
			return "", fmt.Errorf("mcp oauth refresh lease: %w", err)
		case time.Now().After(deadline):
			return "", errors.New("mcp oauth token refresh takes too long")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(refreshPoll):
		}
	}
}

func (s *persistentTokenSource) read(ctx context.Context) (credentials, error) {
	conn, err := s.repo.Get(ctx, s.workspaceID, s.serverID)
	if err != nil && !errors.Is(err, repo.ErrNotFound) {
		return credentials{}, err
	}
	if err != nil || conn.State != agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_CONNECTED {
		return credentials{}, ErrAuthorizationRequired
	}
	if !isFor(conn, s.address) {
		return credentials{}, errMoved
	}
	cfg := Config{}
	if s.config != nil {
		cfg = s.config()
	}
	keys := cfg.keys()
	token, err := keys.openToken(ctx, conn.EncryptedToken)
	if errors.Is(err, secretbox.ErrUnreadable) {
		_ = s.markReauth(ctx, conn, "stored token could not be decrypted")
		return credentials{}, fmt.Errorf("%w: the stored token is not usable", ErrAuthorizationRequired)
	}
	if err != nil {
		return credentials{}, err
	}
	return credentials{conn: conn, keys: keys, token: token}, nil
}

// refresh runs under the lease.
func (s *persistentTokenSource) refresh(ctx context.Context, rejected string) (string, error) {
	// The server may replace the refresh token as soon as it sees the request.
	// If the caller gives up meanwhile, the answer must be stored all the same.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
	defer cancel()

	// Somebody may have refreshed the token before this caller got the lease.
	stored, err := s.read(ctx)
	if err != nil {
		return "", err
	}
	usable := s.valid(stored) && stored.token.AccessToken != rejected
	if usable && !s.needsRefresh(stored) {
		return stored.token.AccessToken, nil
	}
	conn := stored.conn
	if stored.token.RefreshToken == "" {
		if usable {
			return stored.token.AccessToken, nil
		}
		return s.refuse(ctx, conn, "refresh token is missing")
	}
	clientSecret := ""
	if conn.EncryptedClientSecret != "" {
		raw, err := stored.keys.open(ctx, conn.EncryptedClientSecret)
		if errors.Is(err, secretbox.ErrUnreadable) {
			return s.refuse(ctx, conn, "stored client secret could not be decrypted")
		}
		if err != nil {
			return "", fmt.Errorf("open the client secret: %w", err)
		}
		clientSecret = string(raw)
	}
	// The refresh token may work only once, so the answer must not fail to be stored.
	if err := stored.keys.check(ctx); err != nil {
		return "", err
	}
	oauthCfg := oauth2.Config{
		ClientID:     conn.ClientID,
		ClientSecret: clientSecret,
		Scopes:       conn.Scopes,
		Endpoint: oauth2.Endpoint{
			AuthURL:  conn.AuthorizationURL,
			TokenURL: conn.TokenURL,
		},
	}
	// Given the access token as well, oauth2 would hand it back until ten seconds
	// before it expires.
	refreshed, err := oauthCfg.TokenSource(
		context.WithValue(ctx, oauth2.HTTPClient, tokenClient(conn.TokenURL)),
		&oauth2.Token{RefreshToken: stored.token.RefreshToken},
	).Token()
	if err != nil {
		refused, reason := refusal(err)
		log.FromContext(ctx).Warn("mcp oauth token refresh failed",
			"workspace_id", s.workspaceID, "mcp_server_id", s.serverID, "refused", refused, "reason", reason)
		switch {
		case refused:
			return s.refuse(ctx, conn, "refresh token failed")
		case usable:
			return stored.token.AccessToken, nil
		default:
			return "", errors.New("mcp oauth token refresh failed")
		}
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = stored.token.RefreshToken
	}
	encryptedToken, err := stored.keys.sealToken(ctx, tokenPayloadFromOAuth(refreshed, conn.Scopes))
	if err != nil {
		return "", fmt.Errorf("encrypt refreshed mcp oauth token: %w", err)
	}
	now := s.now()
	next := conn.Clone()
	next.EncryptedToken = encryptedToken
	if clientSecret != "" {
		// With the same key as the token, which can be another one than before.
		if next.EncryptedClientSecret, err = stored.keys.seal(ctx, []byte(clientSecret)); err != nil {
			return "", fmt.Errorf("encrypt client secret: %w", err)
		}
	}
	next.ExpiresAt = refreshed.Expiry
	next.LastError = ""
	next.LastCheckedAt = now
	next.UpdatedAt = now
	next.ReauthorizationRequired = false
	if err := s.repo.Replace(ctx, next, conn.EncryptedToken); errors.Is(err, repo.ErrChanged) {
		return s.changed(ctx)
	} else if err != nil {
		return "", err
	}
	return refreshed.AccessToken, nil
}

// refusal tells a server that refuses the refresh token, which only the user can
// fix, from one that is unreachable or has a problem of its own. reason is for
// the log and holds no response text.
func refusal(err error) (refused bool, reason string) {
	var response *oauth2.RetrieveError
	if !errors.As(err, &response) || response.Response == nil {
		return false, err.Error()
	}
	status := response.Response.StatusCode
	reason = fmt.Sprintf("HTTP %d %s", status, response.ErrorCode)
	switch response.ErrorCode {
	case "temporarily_unavailable", "server_error":
		return false, reason
	case "":
		return status == http.StatusBadRequest || status == http.StatusUnauthorized, reason
	default:
		return status < http.StatusInternalServerError && status != http.StatusTooManyRequests, reason
	}
}

// refuse records that the user has to authorize the connection again.
func (s *persistentTokenSource) refuse(ctx context.Context, conn *repo.Connection, detail string) (string, error) {
	if err := s.markReauth(ctx, conn, detail); errors.Is(err, repo.ErrChanged) {
		return s.changed(ctx)
	}
	return "", fmt.Errorf("%w again", ErrAuthorizationRequired)
}

// changed answers for a connection that somebody refreshed, authorized again or
// disconnected during a refresh. What they stored counts.
func (s *persistentTokenSource) changed(ctx context.Context) (string, error) {
	stored, err := s.read(ctx)
	if err != nil {
		return "", err
	}
	if !s.valid(stored) {
		return "", errors.New("mcp oauth token refresh failed")
	}
	return stored.token.AccessToken, nil
}

// markReauth marks conn, unless its token has been replaced since it was read.
func (s *persistentTokenSource) markReauth(ctx context.Context, conn *repo.Connection, detail string) error {
	now := s.now()
	next := conn.Clone()
	next.State = agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED
	next.ReauthorizationRequired = true
	next.LastError = detail
	next.LastCheckedAt = now
	next.UpdatedAt = now
	return s.repo.Replace(ctx, next, conn.EncryptedToken)
}

type oauthTransport struct {
	base   http.RoundTripper
	source *persistentTokenSource
}

func (t *oauthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := t.source.Bearer(req.Context())
	if err != nil {
		return nil, err
	}
	resp, err := t.send(req, token)
	if err != nil || resp.StatusCode != http.StatusUnauthorized || req.Body != nil && req.GetBody == nil {
		return resp, err
	}
	renewed, err := t.source.Renew(req.Context(), token)
	if err != nil {
		log.FromContext(req.Context()).Warn("mcp oauth token was refused and could not be replaced",
			"workspace_id", t.source.workspaceID, "mcp_server_id", t.source.serverID, "err", err)
		return resp, nil
	}
	again := req.Clone(req.Context())
	if req.GetBody != nil {
		if again.Body, err = req.GetBody(); err != nil {
			return resp, nil
		}
	}
	_ = resp.Body.Close()
	return t.send(again, renewed)
}

func (t *oauthTransport) send(req *http.Request, token string) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+token)
	base := t.base
	if base == nil {
		base = netguard.Transport
	}
	return base.RoundTrip(clone)
}
