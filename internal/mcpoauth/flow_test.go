package mcpoauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"go.orx.me/apps/butter/internal/publicurl"
	"go.orx.me/apps/butter/internal/repo/mcpoauth/memory"
	"go.orx.me/apps/butter/internal/repo/redisonce"
	"go.orx.me/apps/butter/internal/repo/redisonce/oncetest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type flowFixture struct {
	t         *testing.T
	store     *memory.Store
	server    *httptest.Server
	exchanges []url.Values
	secrets   []string
}

func newFlowFixture(t *testing.T) *flowFixture {
	f := &flowFixture{t: t, store: memory.New()}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.exchanges = append(f.exchanges, r.Form)
		_, secret, _ := r.BasicAuth()
		f.secrets = append(f.secrets, secret)
		writeJSON(w, map[string]any{"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600})
	}))
	t.Cleanup(f.server.Close)
	return f
}

// pod returns the service of one process.
func (f *flowFixture) pod(flows FlowStore) *Service {
	s := NewService(f.store, flows, func() Config { return Config{EncryptionKey: testKey} })
	s.SetBaseURLs(publicurl.Fixed("http://127.0.0.1:8080"), publicurl.Fixed(""))
	return s
}

// start begins an authorization and returns its ID and state.
func (f *flowFixture) start(s *Service) (flowID, state string) {
	f.t.Helper()
	srv := oauthServer("srv", f.server.URL+"/authorize", f.server.URL+"/token")
	srv.Auth.Oauth2.ClientSecret = "client-secret"
	started, err := s.Start(f.t.Context(), "ws", "user", srv, "/mcp-servers")
	if err != nil {
		f.t.Fatal(err)
	}
	authURL, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		f.t.Fatal(err)
	}
	return started.FlowID, authURL.Query().Get("state")
}

func (f *flowFixture) connected() bool {
	_, err := f.store.Get(f.t.Context(), "ws", "srv")
	return err == nil
}

// recorder shows what a FlowStore is given.
type recorder struct {
	FlowStore
	sealed string
}

func (r *recorder) Put(ctx context.Context, state, sealed string, expiresAt time.Time) error {
	r.sealed = sealed
	return r.FlowStore.Put(ctx, state, sealed, expiresAt)
}

func TestTheCallbackMayReachAnotherPod(t *testing.T) {
	for name, stores := range map[string]func(*testing.T) (FlowStore, FlowStore){
		"memory": func(*testing.T) (FlowStore, FlowStore) {
			shared := NewMemoryFlowStore()
			return shared, shared
		},
		"redis": func(t *testing.T) (FlowStore, FlowStore) {
			prefix := "butter:test:mcp-flow:" + uuid.NewString() + ":"
			return redisonce.New[string](oncetest.Redis(t), prefix), redisonce.New[string](oncetest.Redis(t), prefix)
		},
	} {
		t.Run(name, func(t *testing.T) {
			flowsA, flowsB := stores(t)
			f := newFlowFixture(t)
			given := &recorder{FlowStore: flowsA}
			_, state := f.start(f.pod(given))

			result, err := f.pod(flowsB).CompleteByState(t.Context(), state, "code-1")
			if err != nil {
				t.Fatalf("CompleteByState on the other Pod: %v", err)
			}
			if c := result.Connection; c.WorkspaceID != "ws" || c.ServerID != "srv" || c.UserID != "user" || c.State != connected || result.ReturnURL != "/mcp-servers" {
				t.Errorf("result = %+v of %+v", result, c)
			}
			if len(f.exchanges) != 1 || f.secrets[0] != "client-secret" || f.exchanges[0].Get("code_verifier") == "" {
				t.Fatalf("exchanges %v with secrets %q", f.exchanges, f.secrets)
			}
			for _, secret := range []string{"client-secret", f.exchanges[0].Get("code_verifier"), state} {
				if strings.Contains(given.sealed, secret) {
					t.Errorf("%q is stored in the clear", secret)
				}
			}
			if _, err := f.pod(flowsA).CompleteByState(t.Context(), state, "code-1"); !errors.Is(err, errInvalidState) {
				t.Errorf("the second callback: %v, want it refused", err)
			}
		})
	}
}

func TestAFlowEndsWithItsFirstAttempt(t *testing.T) {
	for name, tc := range map[string]struct{ workspace, flow string }{
		"another workspace": {"ws-2", ""},
		"another flow":      {"ws", "other"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFlowFixture(t)
			s := f.pod(NewMemoryFlowStore())
			flowID, state := f.start(s)
			if tc.flow != "" {
				flowID = tc.flow
			}
			if _, err := s.Complete(t.Context(), tc.workspace, flowID, "code", state); !errors.Is(err, errInvalidState) {
				t.Errorf("Complete: %v, want it refused", err)
			}
			if _, err := s.CompleteByState(t.Context(), state, "code"); !errors.Is(err, errInvalidState) {
				t.Errorf("the state works after a failed attempt: %v", err)
			}
			if len(f.exchanges) > 0 || f.connected() {
				t.Error("the code was exchanged")
			}
		})
	}
}

func TestAFlowExpires(t *testing.T) {
	f := newFlowFixture(t)
	s := f.pod(NewMemoryFlowStore())
	_, state := f.start(s)
	s.now = func() time.Time { return time.Now().Add(defaultFlowTTL) }
	if _, err := s.CompleteByState(t.Context(), state, "code"); !errors.Is(err, errInvalidState) || f.connected() {
		t.Errorf("CompleteByState after ten minutes: %v", err)
	}
}

// Its token would be for no address, and take the place of one that works.
func TestAFlowFromBeforeAddresses(t *testing.T) {
	f := newFlowFixture(t)
	s := f.pod(NewMemoryFlowStore())
	cipher, err := NewCipher(testKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.putFlow(t.Context(), cipher, &Flow{State: "state", WorkspaceID: "ws", ServerID: "srv", TokenURL: f.server.URL, ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteByState(t.Context(), "state", "code"); err == nil || len(f.exchanges) > 0 || f.connected() {
		t.Errorf("CompleteByState: %v after %d exchanges", err, len(f.exchanges))
	}
}

type brokenFlowStore struct{}

func (brokenFlowStore) Put(context.Context, string, string, time.Time) error {
	return errors.New("redis is down")
}

func (brokenFlowStore) Take(context.Context, string) (string, bool, error) {
	return "", false, errors.New("redis is down")
}

func TestAnOutageIsNotAnInvalidState(t *testing.T) {
	f := newFlowFixture(t)
	s := f.pod(brokenFlowStore{})
	if _, err := s.Start(t.Context(), "ws", "user", oauthServer("srv", f.server.URL, f.server.URL), ""); err == nil {
		t.Error("Start succeeded although the flow is not stored")
	}
	if _, err := s.CompleteByState(t.Context(), "state", "code"); err == nil || errors.Is(err, errInvalidState) {
		t.Errorf("CompleteByState: %v, want the outage", err)
	}
}

// A misconfigured server is not contacted, so no client is registered in vain.
func TestStartNeedsTheEncryptionKey(t *testing.T) {
	f := newFlowFixture(t)
	s := NewService(f.store, NewMemoryFlowStore(), func() Config { return Config{} })
	s.SetBaseURLs(publicurl.Fixed("http://127.0.0.1:8080"), publicurl.Fixed(""))
	srv := &agentsv1.MCPServer{Id: "srv", Url: f.server.URL, Auth: &agentsv1.MCPServerAuth{Type: agentsv1.MCPServerAuthType_MCP_SERVER_AUTH_TYPE_OAUTH2}}
	if _, err := s.Start(t.Context(), "ws", "user", srv, ""); err == nil || len(f.exchanges) > 0 {
		t.Errorf("Start: %v after %d requests", err, len(f.exchanges))
	}
}

// The addresses are asked for when a flow starts: an admin may have set them
// after the process did.
func TestStartUsesTheAddressesOfTheMoment(t *testing.T) {
	f := newFlowFixture(t)
	s := f.pod(NewMemoryFlowStore())
	srv := oauthServer("srv", f.server.URL+"/authorize", f.server.URL+"/token")
	start := func(callback, dashboard publicurl.Lookup) (string, string, error) {
		s.SetBaseURLs(callback, dashboard)
		started, err := s.Start(t.Context(), "ws", "user", srv, "https://evil.example/")
		if err != nil {
			return "", "", err
		}
		authorize, err := url.Parse(started.AuthorizationURL)
		if err != nil {
			t.Fatal(err)
		}
		done, err := s.CompleteByState(t.Context(), authorize.Query().Get("state"), "code")
		if err != nil {
			t.Fatal(err)
		}
		return authorize.Query().Get("redirect_uri"), done.ReturnURL, nil
	}
	for _, host := range []string{"a", "b"} {
		redirect, back, err := start(publicurl.Fixed("https://"+host+".example"), publicurl.Fixed("https://dash-"+host+".example"))
		if err != nil || redirect != "https://"+host+".example"+CallbackPath || back != "https://dash-"+host+".example/mcp-servers" {
			t.Errorf("%s: redirect_uri %q, back to %q, %v", host, redirect, back, err)
		}
	}
	down := func(context.Context) (string, error) { return "", errors.New("the database is down") }
	for name, lookups := range map[string][2]publicurl.Lookup{
		"no address": {publicurl.Fixed(""), publicurl.Fixed("")}, "no callback lookup": {nil, nil},
		"callback down": {down, publicurl.Fixed("")}, "dashboard down": {publicurl.Fixed("https://a.example"), down},
	} {
		if _, _, err := start(lookups[0], lookups[1]); err == nil {
			t.Errorf("%s: a flow started", name)
		}
	}
}
