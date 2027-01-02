package account

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/endpoint"
)

// ErrNoWorkspace reports a signed-in account that uses no workspace.
var ErrNoWorkspace = errors.New("account: no workspace selected")

// WorkspaceHeader is the header that names the workspace of a request.
const WorkspaceHeader = "X-Workspace-ID"

// Access is the right to talk to one server as one account in one
// workspace. Every request after signing in goes through one, so that all
// of them carry the token and the workspace and are treated alike when the
// server refuses the token.
//
// An Access ends when any of the three changes: its requests are cut
// short, later ones fail with ErrStale, and Current is false. Whoever
// applies a result asks Current first, on the main thread.
type Access struct {
	m      *Manager
	gen    uint64
	server endpoint.Server
	base   *url.URL
	token  string

	userID      string
	workspaceID string

	ctx context.Context
	end context.CancelCauseFunc
}

// Access returns the access of the current account and workspace. It is the
// same one until the account, server or workspace changes.
func (m *Manager) Access() (*Access, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.token == "":
		return nil, ErrNotSignedIn
	case m.state.WorkspaceID == "":
		return nil, ErrNoWorkspace
	case m.access != nil:
		return m.access, nil
	}
	base, err := url.Parse(m.server.APIBase())
	if err != nil {
		return nil, fmt.Errorf("account: %w", err)
	}
	a := &Access{
		m: m, gen: m.generation, server: m.server, base: base, token: m.token,
		userID: m.state.User.ID, workspaceID: m.state.WorkspaceID,
	}
	a.ctx, a.end = context.WithCancelCause(context.Background())
	m.access = a
	return a, nil
}

// OnExpired sets what is called, on any goroutine, after the server refused
// the session of an Access and the manager forgot it.
func (m *Manager) OnExpired(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onExpired = fn
}

// endAccess ends the access of the context that is being left. The caller
// holds mu.
func (m *Manager) endAccess() {
	if m.access != nil {
		m.access.end(ErrStale)
		m.access = nil
	}
}

// APIBase is the base URL of the server's API.
func (a *Access) APIBase() string { return a.base.String() }

// UserID is the account's ID.
func (a *Access) UserID() string { return a.userID }

// WorkspaceID is the workspace's ID.
func (a *Access) WorkspaceID() string { return a.workspaceID }

// Current reports whether the account, server and workspace are still those
// of a.
func (a *Access) Current() bool { return a.ctx.Err() == nil }

// Do sends req with the account's token and workspace. It refuses an
// address outside the server's API, and follows no redirect. A 401 makes
// the manager forget the session, unless the user has left it already; the
// answer is returned all the same. Do sets no time limit: that of ordinary
// requests is the caller's, and a stream has none.
func (a *Access) Do(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != a.base.Scheme || req.URL.Host != a.base.Host || !strings.HasPrefix(req.URL.Path, a.base.Path+"/") {
		return nil, errors.New("account: the request is not for this server's API")
	}
	if !a.Current() {
		return nil, ErrStale
	}
	ctx, cancel := context.WithCancelCause(req.Context())
	stop := context.AfterFunc(a.ctx, func() { cancel(ErrStale) })
	release := func() {
		stop()
		cancel(nil)
	}
	req = req.Clone(ctx)
	req.Header.Set(authapi.TokenHeader, authapi.Bearer(a.token))
	req.Header.Set(WorkspaceHeader, a.workspaceID)
	res, err := a.m.http.Do(req)
	if err != nil {
		release()
		if !a.Current() {
			return nil, ErrStale
		}
		return nil, err
	}
	// The context also holds the body, so it ends with it.
	res.Body = &body{ReadCloser: res.Body, access: a, release: release}
	if res.StatusCode == http.StatusUnauthorized {
		a.m.expire(a.gen, a.server)
	}
	return res, nil
}

// CheckExpiry asks the server whether it still accepts the session, once
// the time at which it expires has come by this machine's clock. Without
// it, an open window would show a session that has ended until its next
// request. The clock can be wrong, so only the server's refusal counts.
func (a *Access) CheckExpiry(ctx context.Context) {
	at := a.m.Snapshot().ExpiresAt
	// Without the monotonic reading, which stands still while the Mac sleeps.
	if at.IsZero() || !a.Current() || time.Now().Round(0).Before(at) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, signOutTimeout)
	defer cancel()
	if _, err := a.m.dial(a.APIBase()).Me(ctx, a.token); authapi.Is(err, authapi.KindSessionExpired) {
		a.m.expire(a.gen, a.server)
	}
}

// expire forgets the session of generation gen, which the server refused.
func (m *Manager) expire(gen uint64, srv endpoint.Server) {
	m.storeMu.Lock()
	if !m.current(gen) {
		m.storeMu.Unlock()
		return
	}
	// A token that stays behind is refused again at the next start.
	_ = m.remove(tokenKey(srv))
	m.forget()
	m.mu.Lock()
	fn := m.onExpired
	m.mu.Unlock()
	m.storeMu.Unlock()
	if fn != nil {
		fn()
	}
}

// body reports ErrStale when reading stopped because the access ended.
type body struct {
	io.ReadCloser
	access  *Access
	release func()
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF && !b.access.Current() {
		err = ErrStale
	}
	return n, err
}

func (b *body) Close() error {
	b.release()
	return b.ReadCloser.Close()
}
