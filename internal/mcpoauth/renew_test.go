package mcpoauth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/runtime/sessionguard"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// pickyServer is an MCP server that refuses tokens, however long they would last.
type pickyServer struct {
	*httptest.Server
	mu       sync.Mutex
	accepts  string
	accepted int
}

func newPickyServer(t *testing.T, accepts string) *pickyServer {
	s := &pickyServer{accepts: accepts}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+s.accepts || string(body) != "hello" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		s.accepted++
	}))
	t.Cleanup(s.Close)
	return s
}

// connectTo stores a connection for the address of url that was last written age ago.
func (f *resolverFixture) connectTo(url, access, refresh string, left, age time.Duration) *agentsv1.MCPServer {
	f.t.Helper()
	f.connect(access, refresh, left)
	conn, err := f.store.Get(f.t.Context(), "ws", "srv")
	if err != nil {
		f.t.Fatal(err)
	}
	conn.ServerAddress, conn.UpdatedAt = url, time.Now().Add(-age)
	if err := f.store.Save(f.t.Context(), conn); err != nil {
		f.t.Fatal(err)
	}
	return &agentsv1.MCPServer{Id: "srv", WorkspaceId: "ws", Url: url, Auth: &agentsv1.MCPServerAuth{Type: agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2}}
}

func (f *resolverFixture) post(guard sessionguard.Guard, srv *agentsv1.MCPServer) (int, error) {
	r := NewResolver(f.store, func() Config { return Config{EncryptionKey: testKey} })
	r.SetRefreshGuard(guard)
	client, err := r.HTTPClientForMCP(context.Background(), srv)
	if err != nil {
		return 0, err
	}
	resp, err := client.Post(srv.GetUrl(), "text/plain", strings.NewReader("hello"))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

func TestARefusedTokenIsReplacedOnce(t *testing.T) {
	f := newResolverFixture(t)
	mcp := newPickyServer(t, "access-2")
	srv := f.connectTo(mcp.URL, "access-1", "refresh-1", time.Hour, time.Hour)
	guard := sessionguard.NewMemory()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if status, err := f.post(guard, srv); err != nil || status != http.StatusOK {
				t.Errorf("status %d, %v", status, err)
			}
		})
	}
	wg.Wait()
	if f.server.calls != 1 || mcp.accepted != 8 {
		t.Errorf("%d refreshes and %d requests accepted, want 1 and 8", f.server.calls, mcp.accepted)
	}
	f.stored(connected, "access-2", "refresh-2")
}

func TestAServerThatRefusesEveryTokenCostsOneRefresh(t *testing.T) {
	f := newResolverFixture(t)
	srv := f.connectTo(newPickyServer(t, "none").URL, "access-1", "refresh-1", time.Hour, time.Hour)
	guard := sessionguard.NewMemory()
	for range 3 {
		if status, err := f.post(guard, srv); err != nil || status != http.StatusUnauthorized {
			t.Errorf("status %d, %v, want the server's 401", status, err)
		}
	}
	if f.server.calls != 1 {
		t.Errorf("%d refreshes, want 1", f.server.calls)
	}
	// The token is new, so the connection is not to blame.
	f.stored(connected, "access-2", "refresh-2")
}

func TestARefusedTokenThatCannotBeReplaced(t *testing.T) {
	t.Run("no refresh token", func(t *testing.T) {
		f := newResolverFixture(t)
		srv := f.connectTo(newPickyServer(t, "access-2").URL, "access-1", "", time.Hour, time.Hour)
		if status, err := f.post(sessionguard.NewMemory(), srv); err != nil || status != http.StatusUnauthorized {
			t.Errorf("status %d, %v, want the server's 401", status, err)
		}
		f.stored(reauth, "access-1", "")
	})
	t.Run("token server out of order", func(t *testing.T) {
		f := newResolverFixture(t)
		f.server.answer(func(w http.ResponseWriter) bool { refuse(w, http.StatusServiceUnavailable, ""); return true })
		srv := f.connectTo(newPickyServer(t, "access-2").URL, "access-1", "refresh-1", time.Hour, time.Hour)
		if status, err := f.post(sessionguard.NewMemory(), srv); err != nil || status != http.StatusUnauthorized {
			t.Errorf("status %d, %v, want the server's 401", status, err)
		}
		f.stored(connected, "access-1", "refresh-1")
	})
}
