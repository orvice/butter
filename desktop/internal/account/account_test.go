package account

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/endpoint"
)

type fakeAPI struct {
	login      func(context.Context) (authapi.Session, error)
	me         func(context.Context, string) (authapi.User, error)
	workspaces func(context.Context, string) ([]authapi.Workspace, error)
	logout     func(context.Context, string) error

	mu          sync.Mutex
	revoked     []string
	startedFlag atomic.Bool
}

func (f *fakeAPI) Login(ctx context.Context, _, _ string) (authapi.Session, error) {
	f.startedFlag.Store(true)
	if f.login == nil {
		return authapi.Session{}, nil
	}
	return f.login(ctx)
}

func (f *fakeAPI) started() bool { return f.startedFlag.Load() }

func (f *fakeAPI) Me(ctx context.Context, token string) (authapi.User, error) {
	if f.me == nil {
		return authapi.User{}, nil
	}
	return f.me(ctx, token)
}

func (f *fakeAPI) Workspaces(ctx context.Context, token string) ([]authapi.Workspace, error) {
	if f.workspaces == nil {
		return nil, nil
	}
	return f.workspaces(ctx, token)
}

func (f *fakeAPI) Logout(ctx context.Context, token string) error {
	f.mu.Lock()
	f.revoked = append(f.revoked, token)
	f.mu.Unlock()
	if f.logout != nil {
		return f.logout(ctx, token)
	}
	return nil
}

func (f *fakeAPI) revokedTokens() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.revoked...)
}

var testWorkspaces = []authapi.Workspace{
	{ID: "w1", Name: "Default", Slug: "default"},
	{ID: "w2", Name: "Team", Slug: "team"},
}

func signedInManager(t *testing.T) (*Manager, *credentials.Memory, *fakeAPI) {
	t.Helper()
	store := credentials.NewMemory()
	api := &fakeAPI{
		login: func(context.Context) (authapi.Session, error) {
			return authapi.Session{
				Token:      "tok-1",
				User:       authapi.User{ID: "u1", Username: "lion"},
				Workspaces: testWorkspaces,
				ExpiresAt:  time.Now().Add(time.Hour),
			}, nil
		},
		me: func(context.Context, string) (authapi.User, error) {
			return authapi.User{ID: "u1", Username: "lion"}, nil
		},
		workspaces: func(context.Context, string) ([]authapi.Workspace, error) {
			return testWorkspaces, nil
		},
	}
	m := New(store, func(string) API { return api })
	if _, err := m.UseServer("butter.example.com"); err != nil {
		t.Fatalf("UseServer: %v", err)
	}
	return m, store, api
}

func TestSignInStoresTokenAndState(t *testing.T) {
	m, store, _ := signedInManager(t)
	st, err := m.SignIn(context.Background(), " lion ", "secret")
	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if !st.SignedIn() || st.User.Username != "lion" || len(st.Workspaces) != 2 {
		t.Fatalf("state = %+v", st)
	}
	if st.WorkspaceID != "" {
		t.Fatalf("a two-workspace account must choose one, got %q", st.WorkspaceID)
	}
	tok, ok := m.Token()
	if !ok || tok != "tok-1" {
		t.Fatalf("token = %q, %v", tok, ok)
	}
	if keys := store.Keys(); len(keys) != 1 || !strings.HasPrefix(keys[0], "butter-session-") {
		t.Fatalf("stored keys = %v", keys)
	}
}

func TestSignInPicksTheOnlyWorkspace(t *testing.T) {
	store := credentials.NewMemory()
	api := &fakeAPI{
		login: func(context.Context) (authapi.Session, error) {
			return authapi.Session{
				Token:      "tok-1",
				User:       authapi.User{ID: "u1", Username: "lion"},
				Workspaces: testWorkspaces[:1],
			}, nil
		},
	}
	m := New(store, func(string) API { return api })
	if _, err := m.UseServer("butter.example.com"); err != nil {
		t.Fatal(err)
	}
	st, err := m.SignIn(context.Background(), "lion", "secret")
	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if st.WorkspaceID != "w1" {
		t.Fatalf("workspace = %q, want w1", st.WorkspaceID)
	}
}

func TestSignInFailureKeepsSignedOut(t *testing.T) {
	store := credentials.NewMemory()
	api := &fakeAPI{
		login: func(context.Context) (authapi.Session, error) {
			return authapi.Session{}, &authapi.Error{Kind: authapi.KindInvalidCredentials, Op: "login", Err: errors.New("401")}
		},
	}
	m := New(store, func(string) API { return api })
	if _, err := m.UseServer("butter.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SignIn(context.Background(), "lion", "wrong"); authapi.KindOf(err) != authapi.KindInvalidCredentials {
		t.Fatalf("err = %v", err)
	}
	if m.SignedIn() {
		t.Fatal("signed in after a rejected password")
	}
	if keys := store.Keys(); len(keys) != 0 {
		t.Fatalf("stored keys = %v", keys)
	}
}

func TestUseServerClearsPreviousToken(t *testing.T) {
	m, store, _ := signedInManager(t)
	if _, err := m.SignIn(context.Background(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}
	st, err := m.UseServer("other.example.com")
	if err != nil {
		t.Fatalf("UseServer: %v", err)
	}
	if st.SignedIn() {
		t.Fatalf("still signed in after switching server: %+v", st)
	}
	if keys := store.Keys(); len(keys) != 0 {
		t.Fatalf("a token survived the server switch: %v", keys)
	}
	if m.SignedIn() {
		t.Fatal("token still in memory after switching server")
	}
	if st.Server != "https://other.example.com" {
		t.Fatalf("server = %q", st.Server)
	}
}

func TestUseServerRejectsInvalidAddress(t *testing.T) {
	m := New(credentials.NewMemory(), nil)
	if _, err := m.UseServer("ftp://x"); err == nil {
		t.Fatal("accepted a non-http scheme")
	}
	if _, ok := m.Server(); ok {
		t.Fatal("a rejected address became the current server")
	}
}

func TestLateSignInFromAnotherContextIsDropped(t *testing.T) {
	store := credentials.NewMemory()
	gate := make(chan struct{})
	api := &fakeAPI{
		login: func(context.Context) (authapi.Session, error) {
			<-gate
			return authapi.Session{Token: "tok-late", User: authapi.User{ID: "u1", Username: "lion"}}, nil
		},
	}
	m := New(store, func(string) API { return api })
	if _, err := m.UseServer("first.example.com"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := m.SignIn(context.Background(), "lion", "secret")
		done <- err
	}()
	// Let the login start before the context moves.
	for !api.started() {
		time.Sleep(time.Millisecond)
	}
	if _, err := m.UseServer("second.example.com"); err != nil {
		t.Fatal(err)
	}
	close(gate)
	if err := <-done; !errors.Is(err, ErrStale) {
		t.Fatalf("err = %v, want ErrStale", err)
	}
	if m.SignedIn() {
		t.Fatal("a session from the previous server was applied")
	}
	if keys := store.Keys(); len(keys) != 0 {
		t.Fatalf("stale token stored: %v", keys)
	}
	m.revokes.Wait()
	if got := api.revokedTokens(); len(got) != 1 || got[0] != "tok-late" {
		t.Fatalf("revoked = %v, want the unused token revoked", got)
	}
}

func TestRestoreWithoutSession(t *testing.T) {
	m := New(credentials.NewMemory(), nil)
	if _, err := m.UseServer("butter.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Restore(context.Background()); !errors.Is(err, ErrNoSession) {
		t.Fatalf("err = %v, want ErrNoSession", err)
	}
}

func TestRestoreExpiredSessionForgetsTheToken(t *testing.T) {
	store := credentials.NewMemory()
	api := &fakeAPI{
		me: func(context.Context, string) (authapi.User, error) {
			return authapi.User{}, &authapi.Error{Kind: authapi.KindSessionExpired, Op: "me", Err: errors.New("401")}
		},
	}
	m := New(store, func(string) API { return api })
	if _, err := m.UseServer("butter.example.com"); err != nil {
		t.Fatal(err)
	}
	st := m.Snapshot()
	if err := store.Set("butter-session-"+serverKey(t, st.Server), []byte(`{"token":"stale"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Restore(context.Background()); authapi.KindOf(err) != authapi.KindSessionExpired {
		t.Fatalf("err = %v, want session expired", err)
	}
	if keys := store.Keys(); len(keys) != 0 {
		t.Fatalf("an expired token survived: %v", keys)
	}
	if m.SignedIn() {
		t.Fatal("signed in with an expired token")
	}
}

func TestRestoreUsesStoredToken(t *testing.T) {
	m, store, api := signedInManager(t)
	st0 := m.Snapshot()
	if err := store.Set("butter-session-"+serverKey(t, st0.Server), []byte(`{"token":"tok-restored"}`)); err != nil {
		t.Fatal(err)
	}
	var seen string
	api.me = func(_ context.Context, token string) (authapi.User, error) {
		seen = token
		return authapi.User{ID: "u1", Username: "lion"}, nil
	}
	st, err := m.Restore(context.Background())
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if seen != "tok-restored" {
		t.Fatalf("token = %q", seen)
	}
	if !st.SignedIn() || len(st.Workspaces) != 2 {
		t.Fatalf("state = %+v", st)
	}
}

func TestSelectWorkspace(t *testing.T) {
	m, _, _ := signedInManager(t)
	if _, err := m.SignIn(context.Background(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}
	st, err := m.SelectWorkspace("w2")
	if err != nil {
		t.Fatalf("SelectWorkspace: %v", err)
	}
	if st.WorkspaceID != "w2" {
		t.Fatalf("workspace = %q", st.WorkspaceID)
	}
	if _, err := m.SelectWorkspace("nope"); !errors.Is(err, ErrUnknownWorkspace) {
		t.Fatalf("err = %v, want ErrUnknownWorkspace", err)
	}
	if got := m.Snapshot().WorkspaceID; got != "w2" {
		t.Fatalf("rejected selection changed the workspace to %q", got)
	}
}

func TestSignOutRevokesAndForgets(t *testing.T) {
	m, store, api := signedInManager(t)
	if _, err := m.SignIn(context.Background(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}
	if revoked, err := m.SignOut(context.Background()); err != nil || !revoked {
		t.Fatalf("SignOut = %v, %v", revoked, err)
	}
	if m.SignedIn() {
		t.Fatal("still signed in after SignOut")
	}
	if keys := store.Keys(); len(keys) != 0 {
		t.Fatalf("token left in the store: %v", keys)
	}
	if got := api.revokedTokens(); len(got) != 1 || got[0] != "tok-1" {
		t.Fatalf("revoked = %v", got)
	}
	if st := m.Snapshot(); st.Server == "" || st.SignedIn() {
		t.Fatalf("state = %+v, want the server kept and no account", st)
	}
}

func TestSignOutSurvivesAnUnreachableServer(t *testing.T) {
	m, store, api := signedInManager(t)
	if _, err := m.SignIn(context.Background(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}
	api.logout = func(context.Context, string) error {
		return &authapi.Error{Kind: authapi.KindNetwork, Op: "logout", Err: errors.New("offline")}
	}
	if revoked, err := m.SignOut(context.Background()); err != nil || revoked {
		t.Fatalf("SignOut = %v, %v, want signed out here but not revoked", revoked, err)
	}
	if keys := store.Keys(); len(keys) != 0 {
		t.Fatalf("token left in the store: %v", keys)
	}
}

func serverKey(t *testing.T, raw string) string {
	t.Helper()
	srv, err := endpoint.Parse(raw)
	if err != nil {
		t.Fatalf("Parse(%q): %v", raw, err)
	}
	return srv.Key()
}

func TestSignInAsksForTheWorkspacesLoginLeftOut(t *testing.T) {
	store := credentials.NewMemory()
	api := &fakeAPI{
		login: func(context.Context) (authapi.Session, error) {
			return authapi.Session{Token: "tok-1", User: authapi.User{ID: "u1", Username: "root", Role: "admin"}}, nil
		},
		workspaces: func(context.Context, string) ([]authapi.Workspace, error) {
			return testWorkspaces, nil
		},
	}
	m := New(store, func(string) API { return api })
	if _, err := m.UseServer("butter.example.com"); err != nil {
		t.Fatal(err)
	}
	st, err := m.SignIn(context.Background(), "root", "secret")
	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if len(st.Workspaces) != 2 {
		t.Fatalf("workspaces = %+v, want the server's list", st.Workspaces)
	}
}

func TestSignInWhoseWorkspacesCannotBeReadIsCompletedByRestore(t *testing.T) {
	m, store, api := signedInManager(t)
	m.PreferWorkspace("w2")
	login, list := api.login, api.workspaces
	api.login = func(ctx context.Context) (authapi.Session, error) {
		s, err := login(ctx)
		s.Workspaces = nil
		return s, err
	}
	api.workspaces = func(context.Context, string) ([]authapi.Workspace, error) {
		return nil, &authapi.Error{Kind: authapi.KindServer, Op: "list workspaces", Err: errors.New("500")}
	}
	_, err := m.SignIn(context.Background(), "lion", "secret")
	if !errors.Is(err, ErrNoWorkspaceList) || !authapi.Is(err, authapi.KindServer) {
		t.Fatalf("err = %v, want ErrNoWorkspaceList with its cause", err)
	}
	if len(store.Keys()) != 1 {
		t.Fatal("the session is not stored")
	}
	api.workspaces = list
	st, err := m.Restore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.WorkspaceID != "w2" {
		t.Fatalf("workspace = %q, want the one used before", st.WorkspaceID)
	}
}

// A token must only ever reach the server it came from, however the calls
// interleave.
func TestTokensStayWithTheirServer(t *testing.T) {
	for range 300 {
		store := credentials.NewMemory()
		var mu sync.Mutex
		var wrong []string
		m := New(store, func(base string) API {
			check := func(token string) {
				if token != "tok@"+base {
					mu.Lock()
					defer mu.Unlock()
					wrong = append(wrong, token+" sent to "+base)
				}
			}
			return &fakeAPI{
				login: func(context.Context) (authapi.Session, error) {
					return authapi.Session{Token: "tok@" + base, User: authapi.User{ID: "u"}, Workspaces: testWorkspaces}, nil
				},
				me: func(_ context.Context, token string) (authapi.User, error) {
					check(token)
					return authapi.User{ID: "u"}, nil
				},
				logout: func(_ context.Context, token string) error {
					check(token)
					return nil
				},
			}
		})
		if _, err := m.UseServer("a.example.com"); err != nil {
			t.Fatal(err)
		}
		if _, err := m.SignIn(context.Background(), "u", "p"); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() { _, _ = m.SignOut(context.Background()) })
		wg.Go(func() { _, _ = m.Restore(context.Background()) })
		wg.Go(func() {
			_, _ = m.UseServer("b.example.com")
			_, _ = m.SignIn(context.Background(), "u", "p")
		})
		wg.Wait()
		m.revokes.Wait()
		if len(wrong) != 0 {
			t.Fatal(wrong)
		}
		if !m.SignedIn() && len(store.Keys()) != 0 {
			t.Fatalf("signed out, but still stored: %v", store.Keys())
		}
	}
}

// failingStore is a credential store whose deletes fail.
type failingStore struct{ *credentials.Memory }

func (failingStore) Delete(string) error { return errors.New("keychain is locked") }

func TestSignOutThatCannotDeleteTheTokenStaysSignedIn(t *testing.T) {
	_, _, api := signedInManager(t)
	m := New(failingStore{credentials.NewMemory()}, func(string) API { return api })
	if _, err := m.UseServer("butter.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SignIn(context.Background(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SignOut(context.Background()); err == nil {
		t.Fatal("SignOut reported success with the token still stored")
	}
	if !m.SignedIn() || !m.Snapshot().SignedIn() {
		t.Fatal("signed out although the token is still stored")
	}
	if got := api.revokedTokens(); len(got) != 0 {
		t.Fatalf("revoked = %v, want the session left usable", got)
	}
	if _, err := m.UseServer("other.example.com"); err == nil {
		t.Fatal("switched server and left the token behind")
	}
	if got := m.Snapshot().Server; got != "https://butter.example.com" {
		t.Fatalf("server = %q after a refused switch", got)
	}
}

func TestUseServerEndsTheSessionOnThePreviousServer(t *testing.T) {
	store := credentials.NewMemory()
	apis := map[string]*fakeAPI{}
	var mu sync.Mutex
	m := New(store, func(base string) API {
		mu.Lock()
		defer mu.Unlock()
		if apis[base] == nil {
			apis[base] = &fakeAPI{me: func(context.Context, string) (authapi.User, error) {
				return authapi.User{}, &authapi.Error{Kind: authapi.KindNetwork, Op: "me", Err: errors.New("offline")}
			}}
		}
		return apis[base]
	})
	if _, err := m.UseServer("first.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("butter-session-"+serverKey(t, "first.example.com"), []byte(`{"token":"tok-1"}`)); err != nil {
		t.Fatal(err)
	}
	// Offline at the start: the token is stored, but not in memory.
	if _, err := m.Restore(context.Background()); !authapi.Is(err, authapi.KindNetwork) {
		t.Fatalf("err = %v", err)
	}
	if _, err := m.UseServer("second.example.com"); err != nil {
		t.Fatal(err)
	}
	m.revokes.Wait()
	if got := apis["https://first.example.com/api"].revokedTokens(); len(got) != 1 || got[0] != "tok-1" {
		t.Fatalf("revoked on the first server = %v", got)
	}
	if second := apis["https://second.example.com/api"]; second != nil && len(second.revokedTokens()) != 0 {
		t.Fatal("the old token went to the new server")
	}
	if keys := store.Keys(); len(keys) != 0 {
		t.Fatalf("stored keys = %v", keys)
	}
}

func TestRestoreCanBeRetriedAfterAFailure(t *testing.T) {
	m, _, api := signedInManager(t)
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	login := api.login
	api.login = func(ctx context.Context) (authapi.Session, error) {
		s, err := login(ctx)
		s.ExpiresAt = expires
		return s, err
	}
	if _, err := m.SignIn(context.Background(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}

	// The next start of the app, with the server out of reach at first.
	next := New(m.store, func(string) API { return api })
	next.PreferWorkspace("w2")
	if _, err := next.UseServer("butter.example.com"); err != nil {
		t.Fatal(err)
	}
	list := api.workspaces
	api.workspaces = func(context.Context, string) ([]authapi.Workspace, error) {
		return nil, &authapi.Error{Kind: authapi.KindTimeout, Op: "list workspaces", Err: context.DeadlineExceeded}
	}
	if _, err := next.Restore(context.Background()); !authapi.Is(err, authapi.KindTimeout) {
		t.Fatalf("err = %v", err)
	}
	api.workspaces = list
	st, err := next.Restore(context.Background())
	if err != nil {
		t.Fatalf("second Restore: %v", err)
	}
	if st.WorkspaceID != "w2" {
		t.Fatalf("workspace = %q, want the one used before", st.WorkspaceID)
	}
	if !st.ExpiresAt.Equal(expires) {
		t.Fatalf("expires = %v, want %v", st.ExpiresAt, expires)
	}
}

func TestPreferredWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name      string
		preferred string
		list      []authapi.Workspace
		want      string
	}{
		{"still reachable", "w2", testWorkspaces, "w2"},
		{"no longer reachable", "gone", testWorkspaces, ""},
		{"no longer reachable, one left", "gone", testWorkspaces[:1], "w1"},
		{"none", "", testWorkspaces[:1], "w1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, store, api := signedInManager(t)
			m.PreferWorkspace(tc.preferred)
			api.workspaces = func(context.Context, string) ([]authapi.Workspace, error) { return tc.list, nil }
			if err := store.Set("butter-session-"+serverKey(t, "butter.example.com"), []byte(`{"token":"t"}`)); err != nil {
				t.Fatal(err)
			}
			st, err := m.Restore(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if st.WorkspaceID != tc.want {
				t.Fatalf("workspace = %q, want %q", st.WorkspaceID, tc.want)
			}
		})
	}
}

func TestRestoreForgetsATokenRefusedByTheWorkspaceList(t *testing.T) {
	m, store, api := signedInManager(t)
	if err := store.Set("butter-session-"+serverKey(t, "butter.example.com"), []byte(`{"token":"t"}`)); err != nil {
		t.Fatal(err)
	}
	api.workspaces = func(context.Context, string) ([]authapi.Workspace, error) {
		return nil, &authapi.Error{Kind: authapi.KindSessionExpired, Op: "list workspaces", Err: errors.New("401")}
	}
	if _, err := m.Restore(context.Background()); !authapi.Is(err, authapi.KindSessionExpired) {
		t.Fatalf("err = %v", err)
	}
	if keys := store.Keys(); len(keys) != 0 {
		t.Fatalf("stored keys = %v", keys)
	}
}

func TestSignInReplacesAndEndsAStoredSession(t *testing.T) {
	m, store, api := signedInManager(t)
	if err := store.Set("butter-session-"+serverKey(t, "butter.example.com"), []byte(`{"token":"old"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SignIn(context.Background(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}
	m.revokes.Wait()
	if got := api.revokedTokens(); len(got) != 1 || got[0] != "old" {
		t.Fatalf("revoked = %v, want the replaced session", got)
	}
}

func TestRestoreDoesNotUndoALaterSignIn(t *testing.T) {
	m, store, api := signedInManager(t)
	if err := store.Set("butter-session-"+serverKey(t, "butter.example.com"), []byte(`{"token":"old"}`)); err != nil {
		t.Fatal(err)
	}
	started, gate := make(chan struct{}), make(chan struct{})
	api.me = func(context.Context, string) (authapi.User, error) {
		close(started)
		<-gate
		return authapi.User{}, &authapi.Error{Kind: authapi.KindSessionExpired, Op: "me", Err: errors.New("401")}
	}
	done := make(chan error, 1)
	go func() {
		_, err := m.Restore(context.Background())
		done <- err
	}()
	<-started
	if _, err := m.SignIn(context.Background(), "lion", "secret"); err != nil {
		t.Fatal(err)
	}
	close(gate)
	if err := <-done; !errors.Is(err, ErrStale) {
		t.Fatalf("err = %v, want ErrStale", err)
	}
	if tok, _ := m.Token(); tok != "tok-1" || len(store.Keys()) != 1 {
		t.Fatalf("token = %q, keys = %v: the late refusal removed the new session", tok, store.Keys())
	}
}
