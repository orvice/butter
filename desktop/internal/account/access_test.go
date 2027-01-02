package account

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/credentials"
)

var ws12 = []authapi.Workspace{{ID: "ws-1"}, {ID: "ws-2"}}

// signedInAt is a manager signed in at the server h serves, in ws-1.
func signedInAt(t *testing.T, h http.HandlerFunc, api *fakeAPI) (*Manager, *credentials.Memory) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	if api.login == nil {
		api.login = func(context.Context) (authapi.Session, error) {
			return authapi.Session{Token: "tok", User: authapi.User{ID: "u1"}, Workspaces: ws12}, nil
		}
	}
	store := credentials.NewMemory()
	m := New(store, func(string) API { return api })
	m.PreferWorkspace("ws-1")
	if _, err := m.UseServer(srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SignIn(t.Context(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}
	return m, store
}

func access(t *testing.T, m *Manager) *Access {
	t.Helper()
	a, err := m.Access()
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func get(t *testing.T, a *Access, url string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a.Do(req)
}

func TestAccessSendsTokenAndWorkspace(t *testing.T) {
	m, _ := signedInAt(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("Authorization")+" "+r.Header.Get("X-Workspace-ID"))
	}, &fakeAPI{})
	a := access(t, m)
	if access(t, m) != a {
		t.Error("the same context has two accesses")
	}
	res, err := get(t, a, a.APIBase()+"/x")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if got, _ := io.ReadAll(res.Body); string(got) != "Bearer tok ws-1" {
		t.Errorf("sent %q", got)
	}
	if a.UserID() != "u1" || a.WorkspaceID() != "ws-1" {
		t.Errorf("access of %q in %q", a.UserID(), a.WorkspaceID())
	}
}

func TestAccessNeedsAnAccountAndAWorkspace(t *testing.T) {
	m, _ := signedInAt(t, nil, &fakeAPI{})
	if _, err := m.SelectWorkspace(""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Access(); !errors.Is(err, ErrNoWorkspace) {
		t.Errorf("without a workspace: %v", err)
	}
	if _, err := m.SignOut(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Access(); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("signed out: %v", err)
	}
}

func TestAccessSendsTheTokenNowhereElse(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	m, _ := signedInAt(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/api/x", http.StatusTemporaryRedirect)
	}, &fakeAPI{})
	a := access(t, m)
	if _, err := get(t, a, other.URL+"/api/x"); err == nil {
		t.Error("another server was accepted")
	}
	if _, err := get(t, a, a.APIBase()+"x"); err == nil {
		t.Error("an address outside the API was accepted")
	}
	if _, err := get(t, a, a.APIBase()+"/x"); !authapi.Is(authapi.Classify("x", err), authapi.KindRedirected) {
		t.Errorf("redirected: %v", err)
	}
	if n := elsewhere.Load(); n != 0 {
		t.Errorf("another server got %d requests", n)
	}
}

// Whatever changes the context ends the requests of the one before, also
// those whose answer is being read.
func TestAccessEndsWithItsContext(t *testing.T) {
	for name, leave := range map[string]func(*Manager) error{
		"workspace": func(m *Manager) error { _, err := m.SelectWorkspace("ws-2"); return err },
		"sign-out":  func(m *Manager) error { _, err := m.SignOut(context.Background()); return err },
		"server":    func(m *Manager) error { _, err := m.UseServer("https://other.example"); return err },
		"account":   func(m *Manager) error { _, err := m.SignIn(context.Background(), "other", "secret"); return err },
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := signedInAt(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}, &fakeAPI{})
			a := access(t, m)
			res, err := get(t, a, a.APIBase()+"/stream")
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			read := make(chan error, 1)
			go func() {
				_, err := res.Body.Read(make([]byte, 1))
				read <- err
			}()
			if err := leave(m); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-read:
				if !errors.Is(err, ErrStale) {
					t.Errorf("the read ended with %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the stream is still open")
			}
			if a.Current() {
				t.Error("still current")
			}
			if _, err := get(t, a, a.APIBase()+"/x"); !errors.Is(err, ErrStale) {
				t.Errorf("a later request: %v", err)
			}
		})
	}
	t.Run("the same workspace again", func(t *testing.T) {
		m, _ := signedInAt(t, nil, &fakeAPI{})
		a := access(t, m)
		if _, err := m.SelectWorkspace("ws-1"); err != nil || !a.Current() {
			t.Errorf("ended: %v", err)
		}
	})
}

func TestARefusedTokenIsForgotten(t *testing.T) {
	m, store := signedInAt(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
	}, &fakeAPI{})
	expired := make(chan struct{}, 9)
	m.OnExpired(func() { expired <- struct{}{} })
	a := access(t, m)
	srv, _ := m.Server()
	res, err := get(t, a, a.APIBase()+"/x")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("status %d", res.StatusCode)
	}
	if m.SignedIn() || a.Current() || len(expired) != 1 {
		t.Errorf("signed in %v, current %v, told %d times", m.SignedIn(), a.Current(), len(expired))
	}
	if _, err := store.Get(tokenKey(srv)); !errors.Is(err, credentials.ErrNotFound) {
		t.Errorf("the token is still stored: %v", err)
	}
	if m.PreferredWorkspace() != "ws-1" {
		t.Error("the workspace is forgotten")
	}
}

// A 401 for the session before must not end the one of now.
func TestALateRefusalIsIgnored(t *testing.T) {
	inHandler, answer := make(chan struct{}), make(chan struct{})
	api := &fakeAPI{}
	m, _ := signedInAt(t, func(w http.ResponseWriter, _ *http.Request) {
		close(inHandler)
		<-answer
		w.WriteHeader(http.StatusUnauthorized)
	}, api)
	m.OnExpired(func() { t.Error("told that the session expired") })
	a := access(t, m)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if res, err := get(t, a, a.APIBase()+"/x"); err == nil {
			res.Body.Close()
		}
	}()
	<-inHandler
	if _, err := m.SignIn(t.Context(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}
	close(answer)
	<-done
	m.expire(a.gen, a.server) // as if the answer had won the race
	if !m.SignedIn() {
		t.Error("the later session is gone")
	}
}

func TestCheckExpiry(t *testing.T) {
	refused := &authapi.Error{Kind: authapi.KindSessionExpired, Op: "me", Err: errors.New("401")}
	offline := &authapi.Error{Kind: authapi.KindNetwork, Op: "me", Err: errors.New("offline")}
	for name, tt := range map[string]struct {
		in     time.Duration
		err    error
		asked  bool
		signed bool
	}{
		"not yet":             {in: time.Hour, err: refused, signed: true},
		"over":                {in: -time.Second, err: refused, asked: true},
		"over by this clock":  {in: -time.Second, asked: true, signed: true},
		"over but no network": {in: -time.Second, err: offline, asked: true, signed: true},
	} {
		t.Run(name, func(t *testing.T) {
			asked := false
			api := &fakeAPI{
				login: func(context.Context) (authapi.Session, error) {
					return authapi.Session{Token: "tok", ExpiresAt: time.Now().Add(tt.in), User: authapi.User{ID: "u1"}, Workspaces: ws12}, nil
				},
				me: func(context.Context, string) (authapi.User, error) {
					asked = true
					return authapi.User{}, tt.err
				},
			}
			m, _ := signedInAt(t, nil, api)
			access(t, m).CheckExpiry(t.Context())
			if asked != tt.asked || m.SignedIn() != tt.signed {
				t.Errorf("asked %v, signed in %v", asked, m.SignedIn())
			}
		})
	}
}
