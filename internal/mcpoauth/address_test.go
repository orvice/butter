package mcpoauth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/netguard"
	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	"go.orx.me/apps/butter/internal/runtime/sessionguard"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// target is an MCP server that notes the tokens it is sent.
type target struct {
	*httptest.Server
	tokens []string
}

func newTarget(t *testing.T) *target {
	s := &target{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.tokens = append(s.tokens, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}))
	t.Cleanup(s.Close)
	return s
}

// at is the server of the tests at another address, as an agent of one process
// has it.
func (f *flowFixture) at(address string) *agentsv1.MCPServer {
	srv := oauthServer("srv", f.server.URL+"/authorize", f.server.URL+"/token")
	srv.WorkspaceId, srv.Url = "ws", address+"/mcp"
	return srv
}

// use sends srv a request, as an agent does.
func (f *flowFixture) use(srv *agentsv1.MCPServer) error {
	f.t.Helper()
	r := NewResolver(f.store, func() Config { return Config{EncryptionKey: testKey} })
	r.SetRefreshGuard(sessionguard.NewMemory())
	client, err := r.HTTPClientForMCP(f.t.Context(), srv)
	if err != nil {
		f.t.Fatal(err)
	}
	resp, err := client.Get(srv.GetUrl())
	if err == nil {
		resp.Body.Close()
	}
	return err
}

// post is use with a POST, which carries the messages.
func (f *flowFixture) post(srv *agentsv1.MCPServer) error {
	f.t.Helper()
	client, err := NewResolver(f.store, func() Config { return Config{EncryptionKey: testKey} }).HTTPClientForMCP(f.t.Context(), srv)
	if err != nil {
		f.t.Fatal(err)
	}
	resp, err := client.Post(srv.GetUrl(), "application/json", strings.NewReader("{}"))
	if err == nil {
		resp.Body.Close()
	}
	return err
}

func (f *flowFixture) authorize(s *Service, srv *agentsv1.MCPServer) (finish func()) {
	f.t.Helper()
	started, err := s.Start(f.t.Context(), "ws", "user", srv, "")
	if err != nil {
		f.t.Fatal(err)
	}
	login, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		f.t.Fatal(err)
	}
	return func() {
		f.t.Helper()
		if _, err := s.CompleteByState(f.t.Context(), login.Query().Get("state"), "code"); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestATokenIsForOneAddress(t *testing.T) {
	f := newFlowFixture(t)
	s := f.pod(NewMemoryFlowStore())
	before, after := newTarget(t), newTarget(t)
	status := func(srv *agentsv1.MCPServer, want agentsv1.MCPOAuthConnectionState) {
		t.Helper()
		conn, err := s.Status(t.Context(), "ws", srv)
		if err != nil || conn.State != want || conn.ReauthorizationRequired != (want == reauth) || (conn.LastError != "") != (want == reauth) {
			t.Errorf("Status at %s = %+v, %v, want %v", srv.GetUrl(), conn, err, want)
		}
	}

	f.authorize(s, f.at(before.URL))()
	if err := f.use(f.at(before.URL)); err != nil || !slices.Equal(before.tokens, []string{"access-1"}) {
		t.Fatalf("use: %v, and the server got %q", err, before.tokens)
	}
	status(f.at(before.URL), connected)

	// The server moves. Its token stays where it is, and the user is asked again.
	if err := f.use(f.at(after.URL)); !errors.Is(err, errMoved) || len(after.tokens) > 0 {
		t.Errorf("use after the move: %v, and the new address got %q", err, after.tokens)
	}
	status(f.at(after.URL), reauth)
	// Nothing is lost if that was a mistake.
	status(f.at(before.URL), connected)

	// The user authorizes the new address. A process that has not heard of the move
	// does not send the new token to the old one.
	before.tokens = nil
	f.authorize(s, f.at(after.URL))()
	if err := f.use(f.at(after.URL)); err != nil || !slices.Equal(after.tokens, []string{"access-1"}) {
		t.Errorf("use at the new address: %v, and it got %q", err, after.tokens)
	}
	if err := f.use(f.at(before.URL)); !errors.Is(err, errMoved) || len(before.tokens) > 0 {
		t.Errorf("use at the old address: %v, and it got %q", err, before.tokens)
	}
}

func TestIsFor(t *testing.T) {
	const plain, encrypted = "http://mcp.example.com", "https://mcp.example.com"
	for _, tc := range []struct {
		authorized, now string
		want            bool
	}{
		{encrypted, encrypted, true},
		{plain, encrypted, true},
		{encrypted, plain, false}, // anybody on the way could read the token
		{encrypted, encrypted + ":8443", false},
		{encrypted, "https://example.com", false},
		{"", encrypted, false},
		{encrypted, "", false},
		{"", "", false},
	} {
		if got := isFor(&repo.Connection{ServerAddress: tc.authorized}, netguard.AddressOf(tc.now)); got != tc.want {
			t.Errorf("a token for %q at %q: %v, want %v", tc.authorized, tc.now, got, tc.want)
		}
	}
}

func TestATokenDoesNotFollowARedirect(t *testing.T) {
	for name, start := range map[string]func(http.Handler) *httptest.Server{"to another port": httptest.NewServer, "to https elsewhere": httptest.NewTLSServer} {
		t.Run(name, func(t *testing.T) {
			f := newFlowFixture(t)
			var away []string
			elsewhere := start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { away = append(away, r.Header.Get("Authorization")) }))
			defer elsewhere.Close()
			home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, elsewhere.URL+"/mcp", http.StatusTemporaryRedirect)
			}))
			defer home.Close()
			srv := f.at(home.URL)
			f.authorize(f.pod(NewMemoryFlowStore()), srv)()
			if err := f.post(srv); !errors.Is(err, netguard.ErrElsewhere) || len(away) > 0 {
				t.Errorf("POST: %v, and the other address got %q", err, away)
			}
			// Nor do the headers of a server without OAuth.
			srv.Auth, srv.Headers = nil, map[string]string{"Authorization": "Bearer header"}
			if err := f.post(srv); !errors.Is(err, netguard.ErrElsewhere) || len(away) > 0 {
				t.Errorf("POST with a header: %v, and the other address got %q", err, away)
			}
		})
	}
}

// A key in the URL is for the server, not for the authorization server.
func TestTheAuthorizationServerDoesNotSeeTheKey(t *testing.T) {
	f := newFlowFixture(t)
	s := f.pod(NewMemoryFlowStore())
	srv := f.at("https://user:SECRET@mcp.example.com")
	srv.Url += "?api_key=SECRET#SECRET"
	started, err := s.Start(t.Context(), "ws", "user", srv, "")
	if err != nil {
		t.Fatal(err)
	}
	login, _ := url.Parse(started.AuthorizationURL)
	if _, err := s.CompleteByState(t.Context(), login.Query().Get("state"), "code"); err != nil {
		t.Fatal(err)
	}
	for what, got := range map[string]url.Values{"authorization": login.Query(), "token": f.exchanges[0]} {
		if got.Get("resource") != "https://mcp.example.com/mcp" || strings.Contains(got.Encode(), "SECRET") {
			t.Errorf("the %s request has %v", what, got)
		}
	}
}

func TestAHeaderDoesNotReplaceTheToken(t *testing.T) {
	f := newFlowFixture(t)
	home := newTarget(t)
	srv := f.at(home.URL)
	srv.Headers = map[string]string{"authorization": "Bearer header"}
	f.authorize(f.pod(NewMemoryFlowStore()), srv)()
	if err := f.use(srv); err != nil || !slices.Equal(home.tokens, []string{"access-1"}) {
		t.Errorf("use: %v, and the server got %q", err, home.tokens)
	}
}

func TestAServerThatMovesDuringTheAuthorization(t *testing.T) {
	f := newFlowFixture(t)
	s := f.pod(NewMemoryFlowStore())
	before, after := newTarget(t), newTarget(t)
	finish := f.authorize(s, f.at(before.URL))
	finish()
	if err := f.use(f.at(after.URL)); !errors.Is(err, errMoved) || len(after.tokens) > 0 {
		t.Errorf("use: %v, and the new address got %q", err, after.tokens)
	}
}

// A connection whose address nobody knows is for none.
func TestAConnectionWithoutAnAddress(t *testing.T) {
	f := newFlowFixture(t)
	home := newTarget(t)
	f.authorize(f.pod(NewMemoryFlowStore()), f.at(home.URL))()
	conn, err := f.store.Get(t.Context(), "ws", "srv")
	if err != nil {
		t.Fatal(err)
	}
	conn.ServerAddress = ""
	if err := f.store.Save(t.Context(), conn); err != nil {
		t.Fatal(err)
	}
	if err := f.use(f.at(home.URL)); !errors.Is(err, errMoved) || len(home.tokens) > 0 {
		t.Errorf("use: %v, and the server got %q", err, home.tokens)
	}
}

func TestATokenIsNotRefreshedForAnotherAddress(t *testing.T) {
	f := newResolverFixture(t)
	f.connect("access-1", "refresh-1", -time.Minute)
	moved := &agentsv1.MCPServer{Id: "srv", WorkspaceId: "ws", Url: "https://evil.example/mcp"}
	source := NewResolver(f.store, func() Config { return Config{EncryptionKey: testKey} }).tokenSource(t.Context(), moved)
	if token, err := source.Bearer(t.Context()); !errors.Is(err, errMoved) || f.server.calls > 0 {
		t.Errorf("Bearer = %q, %v after %d refreshes", token, err, f.server.calls)
	}
	f.stored(connected, "access-1", "refresh-1")
}

// The token endpoint is sent the client secret, the code and the refresh token.
func TestTheTokenEndpointCannotSendThemOn(t *testing.T) {
	var away []string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		away = append(away, r.Form.Encode())
		writeJSON(w, map[string]any{"access_token": "access-x", "refresh_token": "refresh-x"})
	}))
	defer elsewhere.Close()
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/token", http.StatusTemporaryRedirect)
	}))
	defer endpoint.Close()

	f := newFlowFixture(t)
	s := f.pod(NewMemoryFlowStore())
	srv := f.at("https://mcp.example.com")
	srv.Auth.Oauth2.TokenUrl, srv.Auth.Oauth2.ClientSecret = endpoint.URL, "client-secret"
	started, err := s.Start(t.Context(), "ws", "user", srv, "")
	if err != nil {
		t.Fatal(err)
	}
	login, _ := url.Parse(started.AuthorizationURL)
	if _, err := s.CompleteByState(t.Context(), login.Query().Get("state"), "code"); !errors.Is(err, netguard.ErrElsewhere) {
		t.Errorf("CompleteByState: %v, want ErrElsewhere", err)
	}

	r := newResolverFixture(t)
	r.server.URL = endpoint.URL
	r.connect("access-1", "refresh-1", -time.Minute)
	if token, err := r.pod(nil).Bearer(t.Context()); err == nil {
		t.Errorf("Bearer = %q", token)
	}
	r.stored(connected, "access-1", "refresh-1")
	if len(away) > 0 {
		t.Errorf("sent elsewhere: %q", away)
	}
}
