//go:build darwin

package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/account"
	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/prefs"
)

// fakeAPI is a server with one account. err, when set, fails every call
// but Login.
type fakeAPI struct {
	mu         sync.Mutex
	err        error
	workspaces []authapi.Workspace
	logouts    int
}

func (f *fakeAPI) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeAPI) Login(_ context.Context, username, password string) (authapi.Session, error) {
	if password != "secret" {
		return authapi.Session{}, &authapi.Error{Kind: authapi.KindInvalidCredentials, Op: "login", Err: errors.New("401")}
	}
	return authapi.Session{Token: "tok", User: authapi.User{ID: "u1", Username: username}, Workspaces: f.workspaces}, nil
}

func (f *fakeAPI) Me(context.Context, string) (authapi.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return authapi.User{ID: "u1", Username: "lion"}, f.err
}

func (f *fakeAPI) Workspaces(context.Context, string) ([]authapi.Workspace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.workspaces, f.err
}

func (f *fakeAPI) Logout(context.Context, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logouts++
	return f.err
}

// window is the app without a window: the test runs what background work
// posts to the main thread.
type window struct {
	*ui.Tester
	t     *testing.T
	app   *App
	ctx   *ui.Context
	posts chan func()
}

func open(t *testing.T, opts Options, api *fakeAPI) *window {
	t.Helper()
	opts.Dial = func(string) account.API { return api }
	a := New(opts)
	w := &window{t: t, app: a, posts: make(chan func(), 1)}
	a.post = func(fn func()) { w.posts <- fn }
	w.Tester = ui.NewTester(func() {
		w.ctx = ui.Current()
		a.view()
	}, 460, 560)
	t.Cleanup(func() {
		if u := w.Untracked(); len(u) > 0 {
			t.Errorf("untracked reads: %v", u)
		}
		w.Close()
	})
	return w
}

// settle waits for the background work that is under way.
func (w *window) settle() {
	w.t.Helper()
	select {
	case fn := <-w.posts:
		w.ctx.Post(fn) // all at once, as Window.Update does
		w.Frame()
	case <-time.After(5 * time.Second):
		w.t.Fatal("no result arrived")
	}
}

func (w *window) click(label string) {
	w.t.Helper()
	if err := w.Click(label); err != nil {
		w.t.Fatal(err)
	}
}

func (w *window) typeInto(label, text string) {
	w.t.Helper()
	if err := w.Focus(label); err != nil {
		w.t.Fatal(err)
	}
	w.Type(text)
}

func (w *window) want(texts ...string) {
	w.t.Helper()
	for _, s := range texts {
		if !w.HasText(s) {
			w.t.Fatalf("%q is not shown, but %q", s, w.Texts())
		}
	}
}

var two = []authapi.Workspace{{ID: "w1", Name: "Default", Slug: "default"}, {ID: "w2", Name: "Team", Slug: "team"}}

func offline() error {
	return &authapi.Error{Kind: authapi.KindNetwork, Op: "me", Err: errors.New("offline")}
}

func TestSignInChooseWorkspaceAndRestart(t *testing.T) {
	store := credentials.NewMemory()
	path := filepath.Join(t.TempDir(), "desktop.json")
	api := &fakeAPI{workspaces: two}
	w := open(t, Options{Store: store, PrefsPath: path}, api)
	w.want("登录到你的 Butter 服务器", "只用 GitHub 或 Google 登录的账号没有密码")
	if !w.Focused("用户名") {
		t.Error("the username has not the focus")
	}

	w.typeInto("服务器地址", "butter.example.com")
	w.typeInto("用户名", "lion")
	w.typeInto("密码", "wrong")
	w.click("登录")
	w.settle()
	w.want("用户名或密码错误")
	if !w.Focused("密码") {
		t.Error("after a wrong password, typing goes nowhere")
	}
	if w.app.password.Peek() != "" {
		t.Error("the password is still in the window")
	}

	w.typeInto("密码", "secret")
	w.click("登录")
	w.settle()
	w.want("选择工作区", "Team（team）")
	w.click("Team（team）")
	w.Frame()
	w.want("已登录：lion", "工作区：Team")

	saved, err := prefs.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := (prefs.Data{Server: "https://butter.example.com", Username: "lion", WorkspaceID: "w2"}); saved != want {
		t.Fatalf("saved %+v, want %+v", saved, want)
	}

	// The next start is signed in, in the same workspace.
	w = open(t, Options{Store: store, PrefsPath: path, Prefs: saved}, api)
	w.app.restore()
	w.Frame()
	w.want("正在恢复会话…")
	w.settle()
	w.want("已登录：lion", "工作区：Team")
	if again, _ := prefs.Load(path); again != saved {
		t.Fatalf("the restart changed the preferences to %+v", again)
	}

	w.click("切换工作区")
	w.Frame()
	w.click("Default（default）")
	w.Frame()
	w.want("工作区：Default")
	if again, _ := prefs.Load(path); again.WorkspaceID != "w1" {
		t.Fatalf("saved %+v after switching", again)
	}
}

func TestRestoreFailureCanBeRetried(t *testing.T) {
	store := credentials.NewMemory()
	api := &fakeAPI{workspaces: two[:1]}
	saved := prefs.Data{Server: "https://butter.example.com", Username: "lion"}
	w := open(t, Options{Store: store, Prefs: saved}, api)
	if !w.Focused("密码") {
		t.Error("with a known username, the password has not the focus")
	}
	w.typeInto("密码", "secret")
	w.click("登录")
	w.settle()
	w.want("工作区：Default")
	if w.HasText("切换工作区") {
		t.Error("offers to switch between one workspace")
	}

	api.fail(offline())
	w = open(t, Options{Store: store, Prefs: saved}, api)
	w.app.restore()
	w.settle()
	w.want("没能完成登录", "无法连接服务器")
	api.fail(nil)
	w.click("重试")
	w.settle()
	w.want("已登录：lion")
	if w.HasText("无法连接服务器") {
		t.Error("the old error is still shown")
	}

	api.fail(&authapi.Error{Kind: authapi.KindSessionExpired, Op: "me", Err: errors.New("401")})
	w = open(t, Options{Store: store, Prefs: saved}, api)
	w.app.restore()
	w.settle()
	w.want("登录到你的 Butter 服务器", "登录已过期")
	if len(store.Keys()) != 0 {
		t.Error("the refused token is still stored")
	}
}

type lockedStore struct {
	*credentials.Memory
	locked bool
}

func (s *lockedStore) Delete(key string) error {
	if s.locked {
		return errors.New("keychain is locked")
	}
	return s.Memory.Delete(key)
}

func TestSignOutSaysWhatHappened(t *testing.T) {
	store := &lockedStore{Memory: credentials.NewMemory(), locked: true}
	api := &fakeAPI{workspaces: two}
	w := open(t, Options{Store: store, Prefs: prefs.Data{Server: "https://butter.example.com", Username: "lion", WorkspaceID: "w1"}}, api)
	w.typeInto("密码", "secret")
	w.click("登录")
	w.settle()

	w.click("退出登录")
	w.settle()
	w.want("你仍处于登录状态", "已登录：lion")
	w.click("切换工作区")
	w.Frame()
	if w.HasText("你仍处于登录状态") {
		t.Error("the error of the sign-out is shown over the workspaces")
	}
	w.click("Default（default）")
	w.Frame()
	if api.logouts != 0 {
		t.Error("ended the session of an account that is still signed in")
	}

	store.locked = false
	api.fail(offline())
	w.click("退出登录")
	w.settle()
	w.want("已在本机退出，但没能通知服务器", "登录到你的 Butter 服务器")
}

func TestSignInWithoutTheWorkspaceListCanBeRetried(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	api := &fakeAPI{}
	api.fail(offline())
	w := open(t, Options{Store: credentials.NewMemory(), PrefsPath: path, Prefs: prefs.Data{Server: "https://butter.example.com", Username: "lion", WorkspaceID: "w2"}}, api)
	w.typeInto("密码", "secret")
	w.click("登录")
	w.settle()
	w.want("没能完成登录", "无法连接服务器")
	if saved, _ := prefs.Load(path); saved.WorkspaceID != "w2" {
		t.Errorf("saved %+v: the workspace is lost", saved)
	}
	api.fail(nil)
	api.workspaces = two
	w.click("重试")
	w.settle()
	w.want("工作区：Team")
}

func TestLongWorkspaceListScrolls(t *testing.T) {
	var many []authapi.Workspace
	for i := range 40 {
		many = append(many, authapi.Workspace{ID: fmt.Sprint(i), Name: fmt.Sprintf("Workspace %d", i)})
	}
	w := open(t, Options{Store: credentials.NewMemory(), Prefs: prefs.Data{Server: "https://butter.example.com", Username: "admin"}}, &fakeAPI{workspaces: many})
	w.typeInto("密码", "secret")
	w.click("登录")
	w.settle()
	if err := w.Click("Workspace 39"); err == nil {
		t.Fatal("the last workspace fits; the test needs more of them")
	}
	w.Scroll(ui.Point{X: 200, Y: 300}, 0, 5000)
	w.Advance(time.Second)
	w.click("Workspace 39")
	w.Frame()
	w.want("工作区：Workspace 39")
}

func TestHTTPToAnotherMachineIsRefused(t *testing.T) {
	w := open(t, Options{Store: credentials.NewMemory(), Prefs: prefs.Data{Username: "lion"}}, &fakeAPI{})
	w.typeInto("服务器地址", "http://butter.example.com")
	w.typeInto("密码", "secret")
	w.click("登录")
	w.settle()
	w.want("请使用 https 地址")
	if !w.Focused("服务器地址") {
		t.Error("the address to correct has not the focus")
	}
	if s := strings.Join(w.Texts(), " "); strings.Contains(s, "secret") {
		t.Error("the password is shown")
	}
}
