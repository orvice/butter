// Package account owns the client's signed-in context: which server it
// talks to, which token it holds, which workspace it uses.
//
// Every switch of server or account goes through this type so that a late
// response from the previous context can never be applied to the new one:
// each asynchronous call captures a generation, and results whose
// generation moved are dropped.
package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/endpoint"
)

var (
	// ErrNoServer reports a call before a server address was chosen.
	ErrNoServer = errors.New("account: no server selected")
	// ErrNoSession reports a server with no stored session.
	ErrNoSession = errors.New("account: no stored session")
	// ErrNotSignedIn reports a call that needs a signed-in account.
	ErrNotSignedIn = errors.New("account: not signed in")
	// ErrUnknownWorkspace reports a workspace the account cannot reach.
	ErrUnknownWorkspace = errors.New("account: workspace is not available to this account")
	// ErrStale reports a result from a context the user has left; the
	// caller should ignore it rather than show it.
	ErrStale = errors.New("account: the server or account changed meanwhile")
	// ErrNoWorkspaceList reports a sign-in that worked, but whose
	// workspaces could not be read: the session is stored, and Restore
	// completes it.
	ErrNoWorkspaceList = errors.New("account: signed in, but the workspaces could not be read")
)

// The Manager sets the time limits of its requests itself: before some of
// them it reads the Keychain, which can wait for the user, and that must not
// use up the time of the request.
const (
	signInTimeout  = 45 * time.Second
	signOutTimeout = 15 * time.Second
)

// API is the subset of authapi.Client the manager needs; tests replace it.
type API interface {
	Login(ctx context.Context, username, password string) (authapi.Session, error)
	Me(ctx context.Context, token string) (authapi.User, error)
	Workspaces(ctx context.Context, token string) ([]authapi.Workspace, error)
	Logout(ctx context.Context, token string) error
}

// State is what the interface shows. It never carries the token.
type State struct {
	Server      string
	User        authapi.User
	Workspaces  []authapi.Workspace
	WorkspaceID string
	ExpiresAt   time.Time
}

// SignedIn reports whether state describes an account.
func (s State) SignedIn() bool { return s.User.ID != "" || s.User.Username != "" }

// Manager is the client's signed-in context.
type Manager struct {
	store credentials.Store
	dial  func(apiBase string) API
	// http sends the requests of every Access.
	http *http.Client

	// storeMu is held over every change of the stored token together with
	// the change of context it belongs to, so that neither can come between
	// the two. The Keychain can block on a prompt, so mu, which the main
	// thread takes, is never held over it. Lock storeMu before mu.
	storeMu sync.Mutex

	mu         sync.Mutex
	server     endpoint.Server
	hasServer  bool
	token      string
	state      State
	preferred  string
	generation uint64
	// access is what Access handed out for the current context.
	access    *Access
	onExpired func()

	// revokes counts the sessions being ended in the background.
	revokes sync.WaitGroup
}

// New returns a manager that keeps tokens in store and builds an API per
// server with dial.
func New(store credentials.Store, dial func(apiBase string) API) *Manager {
	if dial == nil {
		dial = func(apiBase string) API { return authapi.New(apiBase, nil) }
	}
	return &Manager{store: store, dial: dial, http: authapi.NewStreamClient()}
}

// PreferWorkspace names the workspace to select at the next sign-in or
// restore, if the account can still reach it. It holds for the current
// server, or for the first one chosen.
func (m *Manager) PreferWorkspace(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.preferred = id
}

// PreferredWorkspace returns what PreferWorkspace or the last selection set.
func (m *Manager) PreferredWorkspace() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.preferred
}

// UseServer switches to raw. The previous server's token is deleted first,
// and its session ended in the background. Switching to the current server
// keeps everything.
func (m *Manager) UseServer(raw string) (State, error) {
	srv, err := endpoint.Parse(raw)
	if err != nil {
		return State{}, err
	}
	m.storeMu.Lock()
	defer m.storeMu.Unlock()

	m.mu.Lock()
	prev, had, token := m.server, m.hasServer, m.token
	m.mu.Unlock()
	if had && prev.String() == srv.String() {
		return m.Snapshot(), nil
	}
	if had {
		key := tokenKey(prev)
		if stored, err := m.read(key); err == nil {
			token = stored.Token
		}
		if err := m.remove(key); err != nil {
			// Refuse the switch: carrying on would leave a token for the
			// old server behind while the window claims to be elsewhere.
			return State{}, fmt.Errorf("account: clear the previous server's session: %w", err)
		}
	}
	m.mu.Lock()
	m.server, m.hasServer = srv, true
	m.token = ""
	m.state = State{Server: srv.String()}
	m.endAccess()
	if had {
		m.preferred = ""
	}
	m.generation++
	m.mu.Unlock()
	if had {
		m.revoke(m.dial(prev.APIBase()), token)
	}
	return m.Snapshot(), nil
}

// SignIn logs in on the current server. A password is used for this call
// only and never stored. With ErrNoWorkspaceList the returned state is that
// of a stored session without its workspaces.
func (m *Manager) SignIn(ctx context.Context, username, password string) (State, error) {
	srv, gen, api, ok := m.context()
	if !ok {
		return State{}, ErrNoServer
	}
	ctx, cancel := context.WithTimeout(ctx, signInTimeout)
	defer cancel()
	sess, err := api.Login(ctx, strings.TrimSpace(username), password)
	if err != nil {
		return State{}, err
	}
	var listErr error
	if len(sess.Workspaces) == 0 {
		// Login leaves the list empty when the server could not read it.
		sess.Workspaces, listErr = api.Workspaces(ctx, sess.Token)
	}

	m.storeMu.Lock()
	defer m.storeMu.Unlock()
	if !m.current(gen) {
		m.revoke(api, sess.Token)
		return State{}, ErrStale
	}
	key := tokenKey(srv)
	// A restore that failed leaves a stored session that is not in memory.
	replaced, _ := m.read(key)
	if err := m.write(key, session{Token: sess.Token, ExpiresAt: sess.ExpiresAt}); err != nil {
		m.revoke(api, sess.Token)
		return State{}, fmt.Errorf("account: store the session token: %w", err)
	}

	m.mu.Lock()
	m.token = sess.Token
	m.state = State{
		Server:      srv.String(),
		User:        sess.User,
		Workspaces:  sess.Workspaces,
		WorkspaceID: m.pick(sess.Workspaces),
		ExpiresAt:   sess.ExpiresAt,
	}
	// A restore that is still running must not undo this sign-in.
	m.generation++
	m.endAccess()
	out := m.state
	m.mu.Unlock()

	if replaced.Token != sess.Token {
		m.revoke(api, replaced.Token)
	}
	if listErr != nil {
		return out, fmt.Errorf("%w: %w", ErrNoWorkspaceList, listErr)
	}
	return out, nil
}

// Restore signs in again from the stored token of the current server. It
// reports ErrNoSession when there is none. Only a server that refuses the
// token makes it forget the token; after any other failure it can be
// called again.
func (m *Manager) Restore(ctx context.Context) (State, error) {
	srv, gen, api, ok := m.context()
	if !ok {
		return State{}, ErrNoServer
	}
	m.storeMu.Lock()
	stored, err := m.read(tokenKey(srv))
	m.storeMu.Unlock()
	switch {
	case errors.Is(err, credentials.ErrNotFound):
		return State{}, ErrNoSession
	case err != nil:
		return State{}, fmt.Errorf("account: read the session token: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, signInTimeout)
	defer cancel()
	user, err := api.Me(ctx, stored.Token)
	if err != nil {
		return State{}, m.refused(gen, srv, err)
	}
	workspaces, err := api.Workspaces(ctx, stored.Token)
	if err != nil {
		return State{}, m.refused(gen, srv, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generation != gen {
		return State{}, ErrStale
	}
	m.endAccess()
	m.token = stored.Token
	m.state = State{
		Server:      srv.String(),
		User:        user,
		Workspaces:  workspaces,
		WorkspaceID: m.pick(workspaces),
		ExpiresAt:   stored.ExpiresAt,
	}
	return m.state, nil
}

// refused forgets the session of srv if err says that the server no longer
// accepts it, and returns err.
func (m *Manager) refused(gen uint64, srv endpoint.Server, err error) error {
	if !authapi.Is(err, authapi.KindSessionExpired) {
		return err
	}
	m.storeMu.Lock()
	defer m.storeMu.Unlock()
	if !m.current(gen) {
		return ErrStale
	}
	// A token that stays behind is refused again at the next start.
	_ = m.remove(tokenKey(srv))
	m.forget()
	return err
}

// SignOut forgets the session on this machine and then ends it on the
// server. An error means that the token could not be deleted here: the
// account is still signed in and its session untouched. revoked reports
// whether the server ended the session; if not, it lasts until it expires.
func (m *Manager) SignOut(ctx context.Context) (revoked bool, err error) {
	api, token, err := m.signOutHere()
	if err != nil {
		return false, err
	}
	if token == "" {
		return true, nil
	}
	ctx, cancel := context.WithTimeout(ctx, signOutTimeout)
	defer cancel()
	return api.Logout(ctx, token) == nil, nil
}

// signOutHere returns the token it forgot and the API of its server.
func (m *Manager) signOutHere() (API, string, error) {
	m.storeMu.Lock()
	defer m.storeMu.Unlock()
	// Under storeMu, so that server and token belong together.
	srv, _, api, ok := m.context()
	if !ok {
		return nil, "", ErrNoServer
	}
	key := tokenKey(srv)
	token, held := m.Token()
	if !held {
		if stored, err := m.read(key); err == nil {
			token = stored.Token
		}
	}
	if err := m.remove(key); err != nil {
		return nil, "", fmt.Errorf("account: forget the session token: %w", err)
	}
	m.forget()
	return api, token, nil
}

// SelectWorkspace sets the workspace later calls address.
func (m *Manager) SelectWorkspace(id string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.state.SignedIn() {
		return State{}, ErrNotSignedIn
	}
	if id != "" {
		found := false
		for _, w := range m.state.Workspaces {
			if w.ID == id {
				found = true
				break
			}
		}
		if !found {
			return State{}, ErrUnknownWorkspace
		}
	}
	if id != m.state.WorkspaceID {
		m.endAccess()
	}
	m.state.WorkspaceID = id
	m.preferred = id
	return m.state, nil
}

// Snapshot returns the current state.
func (m *Manager) Snapshot() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Server returns the chosen server.
func (m *Manager) Server() (endpoint.Server, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.server, m.hasServer
}

// SignedIn reports whether a session is held.
func (m *Manager) SignedIn() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.token != ""
}

// Token returns the session token for the API layers that need a header.
func (m *Manager) Token() (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.token, m.token != ""
}

func (m *Manager) context() (endpoint.Server, uint64, API, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasServer {
		return endpoint.Server{}, 0, nil, false
	}
	return m.server, m.generation, m.dial(m.server.APIBase()), true
}

func (m *Manager) current(gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.generation == gen
}

func (m *Manager) forget() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.token = ""
	m.state = State{Server: m.state.Server}
	m.generation++
	m.endAccess()
}

// pick chooses among list: the preferred workspace, or the only one. The
// caller holds mu.
func (m *Manager) pick(list []authapi.Workspace) string {
	for _, w := range list {
		if w.ID == m.preferred {
			return w.ID
		}
	}
	if len(list) == 1 {
		return list[0].ID
	}
	return ""
}

// revoke ends a session nobody uses any more. It does not wait: the server
// may be one that cannot be reached.
func (m *Manager) revoke(api API, token string) {
	if token == "" {
		return
	}
	m.revokes.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = api.Logout(ctx, token)
	})
}

// session is what the credential store holds. The expiry is kept with the
// token because the server tells it only at sign-in.
type session struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at,omitzero"`
}

// read returns the session under key. One that cannot be understood counts
// as absent.
func (m *Manager) read(key string) (session, error) {
	raw, err := m.store.Get(key)
	if err != nil {
		return session{}, err
	}
	var s session
	if json.Unmarshal(raw, &s) != nil || s.Token == "" {
		return session{}, credentials.ErrNotFound
	}
	return s, nil
}

func (m *Manager) write(key string, s session) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return m.store.Set(key, raw)
}

func (m *Manager) remove(key string) error {
	if err := m.store.Delete(key); err != nil && !errors.Is(err, credentials.ErrNotFound) {
		return err
	}
	return nil
}

// tokenKey scopes a stored token to its server, so one server's session is
// never offered to another.
func tokenKey(s endpoint.Server) string { return "butter-session-" + s.Key() }
