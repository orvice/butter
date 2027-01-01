package mcpoauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	"go.orx.me/apps/butter/internal/repo/mcpoauth/memory"
	"go.orx.me/apps/butter/internal/runtime/sessionguard"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	connected = agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_CONNECTED
	reauth    = agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED
)

// rotatingServer replaces the refresh token with every use and refuses one that
// was used before.
type rotatingServer struct {
	*httptest.Server
	// after runs once the token has been replaced, before the answer is sent.
	after func()

	mu     sync.Mutex
	before func(http.ResponseWriter) (done bool)
	serial int
	calls  int
}

// answer sets what runs before a request is looked at. It may answer it itself.
func (s *rotatingServer) answer(before func(http.ResponseWriter) (done bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before = before
}

func newRotatingServer(t *testing.T) *rotatingServer {
	s := &rotatingServer{serial: 1}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.calls++
		before := s.before
		s.mu.Unlock()
		if before != nil && before(w) {
			return
		}
		s.mu.Lock()
		if r.FormValue("refresh_token") != fmt.Sprint("refresh-", s.serial) {
			s.mu.Unlock()
			refuse(w, http.StatusBadRequest, "invalid_grant")
			return
		}
		s.serial++
		n := s.serial
		s.mu.Unlock()
		if s.after != nil {
			s.after()
		}
		writeJSON(w, map[string]any{"access_token": fmt.Sprint("access-", n), "refresh_token": fmt.Sprint("refresh-", n), "expires_in": 3600})
	}))
	t.Cleanup(s.Close)
	return s
}

func refuse(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if code != "" {
		fmt.Fprintf(w, `{"error": %q}`, code)
	}
}

type resolverFixture struct {
	t      *testing.T
	store  *memory.Store
	server *rotatingServer
	cipher *Cipher
}

func newResolverFixture(t *testing.T) *resolverFixture {
	cipher, err := NewCipher(testKey)
	if err != nil {
		t.Fatal(err)
	}
	return &resolverFixture{t: t, store: memory.New(), server: newRotatingServer(t), cipher: cipher}
}

// server is what the connections of these tests are for.
var server = &agentsv1.MCPServer{Id: "srv", WorkspaceId: "ws", Url: "https://mcp.example.com/mcp"}

// connect stores what a user who authorizes the server leaves behind.
func (f *resolverFixture) connect(access, refresh string, left time.Duration) {
	f.t.Helper()
	encrypted, err := encryptTokenPayload(f.cipher, TokenPayload{AccessToken: access, RefreshToken: refresh, Expiry: time.Now().Add(left)})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.store.Save(f.t.Context(), &repo.Connection{
		WorkspaceID: "ws", ServerID: "srv", ServerAddress: "https://mcp.example.com", State: connected, ClientID: "client", TokenURL: f.server.URL, EncryptedToken: encrypted,
	}); err != nil {
		f.t.Fatal(err)
	}
}

// pod returns the token source of one process.
func (f *resolverFixture) pod(guard sessionguard.Guard) *persistentTokenSource {
	r := NewResolver(f.store, func() Config { return Config{EncryptionKey: testKey} })
	if guard != nil {
		r.SetRefreshGuard(guard)
	}
	return r.tokenSource(context.Background(), server)
}

func (f *resolverFixture) stored(state agentsv1.MCPOAuthConnectionState, access, refresh string) {
	f.t.Helper()
	conn, err := f.store.Get(f.t.Context(), "ws", "srv")
	if err != nil {
		f.t.Fatal(err)
	}
	token, err := decryptTokenPayload(f.cipher, conn.EncryptedToken)
	if err != nil {
		f.t.Fatal(err)
	}
	if conn.State != state || conn.ReauthorizationRequired != (state == reauth) || token.AccessToken != access || token.RefreshToken != refresh {
		f.t.Errorf("stored %v with %q and %q, want %v with %q and %q", conn.State, token.AccessToken, token.RefreshToken, state, access, refresh)
	}
}

// ask lets every source ask three times at once and returns the answers.
func ask(t *testing.T, sources ...*persistentTokenSource) (tokens map[string]int, errs []error) {
	t.Helper()
	tokens = map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, source := range sources {
		for range 3 {
			wg.Go(func() {
				token, err := source.Bearer(t.Context())
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					errs = append(errs, err)
				} else {
					tokens[token]++
				}
			})
		}
	}
	wg.Wait()
	return tokens, errs
}

func TestOneOfManyPodsRefreshes(t *testing.T) {
	guards := map[string]func(*testing.T) func() sessionguard.Guard{
		"memory": func(*testing.T) func() sessionguard.Guard {
			guard := sessionguard.NewMemory()
			return func() sessionguard.Guard { return guard }
		},
		"redis": func(t *testing.T) func() sessionguard.Guard {
			addr := os.Getenv("REDIS_ADDR")
			if addr == "" {
				t.Skip("REDIS_ADDR is required for the Redis refresh lease")
			}
			prefix := "butter:test:mcp:" + uuid.NewString() + ":"
			return func() sessionguard.Guard {
				rdb := redis.NewClient(&redis.Options{Addr: addr})
				t.Cleanup(func() { _ = rdb.Close() })
				return sessionguard.NewRedis(rdb, uuid.NewString(), prefix, 5*time.Second)
			}
		},
	}
	for name, newGuards := range guards {
		t.Run(name, func(t *testing.T) {
			guard := newGuards(t)
			f := newResolverFixture(t)
			f.server.after = func() { time.Sleep(50 * time.Millisecond) }
			f.connect("access-1", "refresh-1", -time.Minute)
			tokens, errs := ask(t, f.pod(guard()), f.pod(guard()), f.pod(guard()))
			if len(errs) > 0 || tokens["access-2"] != 9 {
				t.Errorf("tokens %v, errors %v, want access-2 nine times", tokens, errs)
			}
			if f.server.calls != 1 {
				t.Errorf("%d refreshes, want 1", f.server.calls)
			}
			f.stored(connected, "access-2", "refresh-2")
		})
	}
}

// Without a common lease, as when Redis loses it, some callers may fail, but the
// connection survives.
func TestRefreshesAtTheSameTimeKeepTheConnection(t *testing.T) {
	for range 10 {
		f := newResolverFixture(t)
		f.server.after = func() { time.Sleep(10 * time.Millisecond) }
		f.connect("access-1", "refresh-1", -time.Minute)
		ask(t, f.pod(nil), f.pod(nil), f.pod(nil))
		f.stored(connected, "access-2", "refresh-2")
	}
}

func TestAValidTokenIsUsedWhileAnotherCallerRefreshes(t *testing.T) {
	f := newResolverFixture(t)
	f.connect("access-1", "refresh-1", 30*time.Second)
	guard := sessionguard.NewMemory()
	_, release, _, _ := guard.Acquire(t.Context(), "ws:srv")
	if token, err := f.pod(guard).Bearer(t.Context()); err != nil || token != "access-1" {
		t.Errorf("Bearer = %q, %v, want access-1 at once", token, err)
	}
	release()
	// Now it is this caller's turn, although the token would last a little longer.
	if token, err := f.pod(guard).Bearer(t.Context()); err != nil || token != "access-2" {
		t.Errorf("Bearer = %q, %v, want access-2", token, err)
	}
}

// lateGuard grants the lease after something else happened.
type lateGuard struct{ first func() }

func (g lateGuard) Acquire(ctx context.Context, _ string) (context.Context, func(), bool, error) {
	g.first()
	return ctx, func() {}, true, nil
}

func TestATokenRefreshedBeforeTheLeaseIsUsed(t *testing.T) {
	f := newResolverFixture(t)
	f.connect("access-1", "refresh-1", -time.Minute)
	other := f.pod(nil)
	late := f.pod(lateGuard{func() { _, _ = other.Bearer(context.Background()) }})
	if token, err := late.Bearer(t.Context()); err != nil || token != "access-2" {
		t.Errorf("Bearer = %q, %v, want access-2", token, err)
	}
	if f.server.calls != 1 {
		t.Errorf("%d refreshes, want 1", f.server.calls)
	}
}

type brokenGuard struct{}

func (brokenGuard) Acquire(ctx context.Context, _ string) (context.Context, func(), bool, error) {
	return ctx, func() {}, false, errors.New("redis is down")
}

func TestWithoutALeaseOnlyAValidTokenIsUsed(t *testing.T) {
	f := newResolverFixture(t)
	f.connect("access-1", "refresh-1", 30*time.Second)
	if token, err := f.pod(brokenGuard{}).Bearer(t.Context()); err != nil || token != "access-1" {
		t.Errorf("Bearer = %q, %v, want access-1", token, err)
	}
	f.connect("access-1", "refresh-1", -time.Second)
	if _, err := f.pod(brokenGuard{}).Bearer(t.Context()); err == nil {
		t.Error("an expired token was handed out")
	}
	f.stored(connected, "access-1", "refresh-1")
}

func TestOnlyARefusalNeedsTheUser(t *testing.T) {
	answer := func(status int, code string) func(http.ResponseWriter) bool {
		return func(w http.ResponseWriter) bool {
			refuse(w, status, code)
			return true
		}
	}
	for name, tc := range map[string]struct {
		answer func(http.ResponseWriter) bool
		want   agentsv1.MCPOAuthConnectionState
	}{
		"invalid grant":             {answer(400, "invalid_grant"), reauth},
		"invalid client":            {answer(401, "invalid_client"), reauth},
		"refused without a code":    {answer(400, ""), reauth},
		"refused with success":      {answer(200, "bad_refresh_token"), reauth},
		"server error":              {answer(500, ""), connected},
		"server error with a code":  {answer(400, "server_error"), connected},
		"unavailable":               {answer(503, "temporarily_unavailable"), connected},
		"too many requests":         {answer(429, "slow_down"), connected},
		"blocked by something else": {answer(403, ""), connected},
		"no answer":                 {func(http.ResponseWriter) bool { panic(http.ErrAbortHandler) }, connected},
	} {
		t.Run(name, func(t *testing.T) {
			f := newResolverFixture(t)
			f.server.answer(tc.answer)
			f.connect("access-1", "refresh-1", -time.Minute)
			if token, err := f.pod(nil).Bearer(t.Context()); err == nil {
				t.Errorf("Bearer = %q, want an error", token)
			}
			f.stored(tc.want, "access-1", "refresh-1")
			if tc.want == reauth {
				return
			}
			// The trouble passes.
			f.server.answer(nil)
			if token, err := f.pod(nil).Bearer(t.Context()); err != nil || token != "access-2" {
				t.Errorf("Bearer afterwards = %q, %v, want access-2", token, err)
			}
			// And while the token is still valid, nobody notices it.
			f.connect("access-2", "refresh-2", 30*time.Second)
			f.server.answer(tc.answer)
			if token, err := f.pod(nil).Bearer(t.Context()); err != nil || token != "access-2" {
				t.Errorf("Bearer with a valid token = %q, %v, want access-2", token, err)
			}
		})
	}
}

func TestWhatTheUserDoesDuringARefreshCounts(t *testing.T) {
	t.Run("disconnects", func(t *testing.T) {
		f := newResolverFixture(t)
		f.connect("access-1", "refresh-1", -time.Minute)
		f.server.after = func() { _ = f.store.Delete(context.Background(), "ws", "srv") }
		if token, err := f.pod(nil).Bearer(t.Context()); err == nil {
			t.Errorf("Bearer = %q after the user disconnected", token)
		}
		if _, err := f.store.Get(t.Context(), "ws", "srv"); !errors.Is(err, repo.ErrNotFound) {
			t.Errorf("the connection is back: %v", err)
		}
	})
	for name, refused := range map[string]bool{"authorizes again": false, "authorizes again after a refusal": true} {
		t.Run(name, func(t *testing.T) {
			f := newResolverFixture(t)
			f.connect("access-1", "refresh-1", -time.Minute)
			again := func() { f.connect("new-access", "new-refresh", time.Hour) }
			if refused {
				f.server.answer(func(w http.ResponseWriter) bool {
					again()
					refuse(w, http.StatusBadRequest, "invalid_grant")
					return true
				})
			} else {
				f.server.after = again
			}
			if token, err := f.pod(nil).Bearer(t.Context()); err != nil || token != "new-access" {
				t.Errorf("Bearer = %q, %v, want new-access", token, err)
			}
			f.stored(connected, "new-access", "new-refresh")
		})
	}
}

// The server has replaced the refresh token already when the caller gives up.
func TestARefreshOutlivesItsCaller(t *testing.T) {
	f := newResolverFixture(t)
	f.connect("access-1", "refresh-1", -time.Minute)
	ctx, cancel := context.WithCancel(t.Context())
	f.server.after = cancel
	_, _ = f.pod(nil).Bearer(ctx)
	f.stored(connected, "access-2", "refresh-2")
}

func TestATokenThatCannotBeRefreshed(t *testing.T) {
	f := newResolverFixture(t)
	f.connect("access-1", "", 30*time.Second)
	if token, err := f.pod(nil).Bearer(t.Context()); err != nil || token != "access-1" {
		t.Errorf("Bearer = %q, %v, want access-1 until it expires", token, err)
	}
	f.stored(connected, "access-1", "")
	f.connect("access-1", "", -time.Second)
	if _, err := f.pod(nil).Bearer(t.Context()); err == nil {
		t.Error("an expired token was handed out")
	}
	f.stored(reauth, "access-1", "")
}
