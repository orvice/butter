//go:build darwin

// Package app is the MyGo window: sign in, choose a workspace, and talk to
// its agents. It holds no transport of its own; everything goes through
// account.Manager and, once signed in, chat.Client and live.Session.
package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/account"
	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/endpoint"
	"go.orx.me/apps/butter/desktop/internal/prefs"
	"go.orx.me/apps/butter/desktop/internal/version"
)

// Phase is what the window shows.
type Phase int

const (
	// PhaseLoading restores a stored session.
	PhaseLoading Phase = iota
	// PhaseRestoreFailed has a stored session it could not check, as when
	// the server is out of reach, and offers to try again.
	PhaseRestoreFailed
	// PhaseSignedOut asks for a server and credentials.
	PhaseSignedOut
	// PhaseChooseWorkspace asks which workspace to use.
	PhaseChooseWorkspace
	// PhaseSignedIn shows the conversations of the workspace.
	PhaseSignedIn
)

var (
	small = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	fine  = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
)

// Options configures the window.
type Options struct {
	// Prefs is the state saved by the previous run.
	Prefs prefs.Data
	// PrefsPath is where the window saves it; empty disables saving.
	PrefsPath string
	// Store keeps the session token.
	Store credentials.Store
	// Dial builds an API per server; nil uses the real ConnectRPC client.
	Dial func(apiBase string) account.API
}

// App is the window's state. It is read on the main thread only; background
// results come back through Window.Update.
type App struct {
	m *account.Manager
	// prefs are the preferences as they are, and saved as they are on disk.
	prefs, saved prefs.Data
	prefsPath    string

	win *mygo.Window
	// post runs fn on the main thread; nil uses the window's Update.
	post func(fn func())
	// setTheme applies a theme of the preferences.
	setTheme func(name string)

	phase    *ui.Signal[Phase]
	server   *ui.Signal[string]
	username *ui.Signal[string]
	password *ui.Signal[string]
	state    *ui.Signal[account.State]
	busy     *ui.Signal[bool]
	errText  *ui.Signal[string]
	notice   *ui.Signal[string]

	serverField, usernameField, passwordField ui.Element

	// chats is the workspace that is open, nil without one.
	chats *ui.Signal[*chats]
	// opened is the conversation last open in each workspace, so that
	// signing in again returns to it.
	opened map[string]string
	// drafts are what was written and not sent, by place and conversation.
	// They outlive a session that expires, since they name its account.
	drafts map[string]*draft
	// pick asks the user for pictures.
	pick func() ([]string, error)

	settings *ui.Signal[bool]
	// leaving asks whether to quit with something unsent. mayLeave is that
	// this was answered, and waiting that a turn is on its way.
	leaving           *ui.Signal[bool]
	mayLeave, waiting bool
	// flying are the turns on their way, by run. One that comes back is
	// among them until it is in its draft again.
	flying map[string]bool
	host   host
	// zoom is how much larger everything is than it was made.
	zoom *ui.Signal[float32]
	ui   *ui.Context

	theme        *ui.Signal[int]
	sidebarWidth *ui.Signal[float32]
}

// New returns an app for opts.
func New(opts Options) *App {
	if opts.Store == nil {
		opts.Store = credentials.NewSystem("go.orx.me/apps/butter/desktop")
	}
	m := account.New(opts.Store, opts.Dial)
	m.PreferWorkspace(opts.Prefs.WorkspaceID)
	width := opts.Prefs.SidebarWidth
	if width < sidebarMin || width > sidebarMax {
		width = 280
	}
	a := &App{
		m:            m,
		prefs:        opts.Prefs,
		saved:        opts.Prefs,
		prefsPath:    opts.PrefsPath,
		setTheme:     setTheme,
		chats:        ui.NewSignal[*chats](nil),
		opened:       map[string]string{},
		drafts:       map[string]*draft{},
		flying:       map[string]bool{},
		settings:     ui.NewSignal(false),
		leaving:      ui.NewSignal(false),
		zoom:         ui.NewSignal(nearestZoom(opts.Prefs.Zoom)),
		theme:        ui.NewSignal(max(0, slices.Index(themes, opts.Prefs.Theme))),
		sidebarWidth: ui.NewSignal(width),

		phase:    ui.NewSignal(PhaseSignedOut),
		server:   ui.NewSignal(opts.Prefs.Server),
		username: ui.NewSignal(opts.Prefs.Username),
		password: ui.NewSignal(""),
		busy:     ui.NewSignal(false),
		errText:  ui.NewSignal(""),
		notice:   ui.NewSignal(""),
		state:    ui.NewSignalFunc(account.State{Server: opts.Prefs.Server}, nil),
	}
	a.pick = a.pickPictures
	m.OnExpired(func() { a.update(a.expired) })
	return a
}

// Start creates the window and restores a stored session. It runs on the
// main thread, from mygo.App.WhenReady.
func (a *App) Start() {
	// The texts here are Chinese whatever the system's language is, so those
	// of MyGo, such as the menus and the button that copies code, are too.
	mygo.App.SetLanguages("zh-Hans")
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Butter Desktop",
		Width:     1080,
		Height:    720,
		MinWidth:  680,
		MinHeight: 440,
		StateKey:  "main",
		Content:   ui.View(a.view),
	})
	mygo.App.SetMenu(mygo.NewMenu(a.menu()))
	a.protect()
	a.win.OnFocus(a.returned)
	mygo.Power.OnResume(func() { a.update(a.returned) })
	mygo.App.OnSecondInstance(func([]string, string) { a.update(a.host.show) })
	a.restore()
	go func() {
		for range time.Tick(time.Minute) {
			a.checkExpiry()
		}
	}()
}

// checkExpiry finds out about a session that ended while nothing was asked
// of the server. It waits for the server.
func (a *App) checkExpiry() {
	if access, err := a.m.Access(); err == nil {
		access.CheckExpiry(context.Background())
	}
}

// returned brings the lists up to date when the user comes back to the
// window after a while.
func (a *App) returned() {
	if c := a.chats.Peek(); c != nil && time.Since(c.refreshed) > time.Minute {
		c.refresh()
	}
}

// expired asks to sign in again after the server refused the session.
func (a *App) expired() {
	if a.m.SignedIn() {
		return // the user was faster
	}
	a.closeChats()
	a.settings.Set(false)
	a.state.Set(a.m.Snapshot())
	a.phase.Set(PhaseSignedOut)
	a.notice.Set("")
	a.errText.Set("登录已过期，请重新登录")
}

// restore signs in again from the Keychain, if the previous run left a
// session there.
func (a *App) restore() {
	server := a.server.Peek()
	if server == "" || a.busy.Peek() {
		return
	}
	a.busy.Set(true)
	a.errText.Set("")
	a.notice.Set("")
	a.phase.Set(PhaseLoading)
	go func() {
		if _, err := a.m.UseServer(server); err != nil {
			a.update(func() {
				a.busy.Set(false)
				a.phase.Set(PhaseSignedOut)
				a.errText.Set(message(err))
			})
			return
		}
		st, err := a.m.Restore(context.Background())
		a.update(func() {
			a.busy.Set(false)
			switch {
			case err == nil:
				a.apply(st)
			case errors.Is(err, account.ErrNoSession), errors.Is(err, account.ErrStale):
				a.phase.Set(PhaseSignedOut)
			case authapi.Is(err, authapi.KindSessionExpired), errors.Is(err, credentials.ErrUnsupported):
				a.phase.Set(PhaseSignedOut)
				a.errText.Set(message(err))
			default:
				a.phase.Set(PhaseRestoreFailed)
				a.errText.Set(message(err))
			}
		})
	}()
}

// login runs in the background; the result is applied on the main thread.
func (a *App) login() {
	if a.busy.Peek() {
		return
	}
	server, username, password := a.server.Peek(), a.username.Peek(), a.password.Peek()
	a.busy.Set(true)
	a.errText.Set("")
	a.notice.Set("")
	go func() {
		if _, err := a.m.UseServer(server); err != nil {
			a.update(func() {
				a.busy.Set(false)
				a.errText.Set(message(err))
				a.serverField.Focus()
			})
			return
		}
		st, err := a.m.SignIn(context.Background(), username, password)
		a.update(func() {
			a.busy.Set(false)
			a.password.Set("")
			switch {
			case err == nil:
				a.apply(st)
			case errors.Is(err, account.ErrNoWorkspaceList):
				// Signed in: the next start can restore it, and so can a retry.
				a.remember(func(d *prefs.Data) {
					d.Server, d.Username, d.WorkspaceID = st.Server, st.User.Username, a.m.PreferredWorkspace()
				})
				a.phase.Set(PhaseRestoreFailed)
				a.errText.Set(message(err))
			default:
				a.errText.Set(message(err))
				a.passwordField.Focus()
			}
		})
	}()
}

// signOut forgets the session here and ends it on the server when it can.
func (a *App) signOut() {
	if a.busy.Peek() {
		return
	}
	a.busy.Set(true)
	a.errText.Set("")
	a.notice.Set("")
	go func() {
		revoked, err := a.m.SignOut(context.Background())
		a.update(func() {
			a.busy.Set(false)
			if err != nil {
				a.errText.Set("无法删除钥匙串里的登录信息，你仍处于登录状态，请重试")
				return
			}
			a.closeChats()
			clear(a.opened)
			a.drafts = map[string]*draft{} // what still comes back is lost
			a.settings.Set(false)
			a.errText.Set("") // of a session that expired meanwhile
			a.state.Set(account.State{Server: a.server.Peek()})
			a.phase.Set(PhaseSignedOut)
			if revoked {
				a.notice.Set("已退出登录")
			} else {
				a.notice.Set("已在本机退出，但没能通知服务器；那边的会话到期前仍然有效")
			}
			a.ui.Announce(a.notice.Peek()) // it is there when the page comes up
		})
	}()
}

// selectWorkspace is local: the server's membership list is the limit.
func (a *App) selectWorkspace(id string) {
	st, err := a.m.SelectWorkspace(id)
	if err != nil {
		a.errText.Set(message(err))
		return
	}
	a.errText.Set("")
	a.apply(st)
}

func (a *App) apply(st account.State) {
	a.state.Set(st)
	a.errText.Set("")
	a.notice.Set("")
	a.openChats()
	switch {
	case !st.SignedIn():
		a.phase.Set(PhaseSignedOut)
	case st.WorkspaceID == "" && len(st.Workspaces) > 0:
		a.phase.Set(PhaseChooseWorkspace)
	case st.WorkspaceID == "":
		a.phase.Set(PhaseSignedIn)
		a.notice.Set("该账号没有可访问的工作区")
	default:
		a.phase.Set(PhaseSignedIn)
	}
	a.remember(func(d *prefs.Data) {
		d.Server, d.Username, d.WorkspaceID = st.Server, st.User.Username, st.WorkspaceID
	})
}

// openChats opens the conversations of the current workspace, unless they
// are open.
func (a *App) openChats() {
	access, err := a.m.Access()
	if c := a.chats.Peek(); c != nil && c.access == access {
		return
	}
	a.closeChats()
	if err != nil {
		return // no account or no workspace
	}
	c := newChats(a, access)
	a.chats.Set(c)
	c.relist()
	c.refresh()
}

func (a *App) closeChats() {
	if c := a.chats.Peek(); c != nil {
		c.close()
		a.chats.Set(nil)
	}
}

// remember changes the preferences and saves them. What could not be saved
// is tried again with the next change.
func (a *App) remember(change func(*prefs.Data)) {
	change(&a.prefs)
	if a.prefsPath == "" {
		return
	}
	if a.prefs != a.saved {
		if err := prefs.Save(a.prefsPath, a.prefs); err != nil {
			a.notice.Set(unsaved)
			return
		}
		a.saved = a.prefs
	}
	if a.notice.Peek() == unsaved {
		a.notice.Set("")
	}
}

const unsaved = "设置没能保存，重启后会丢失。请检查磁盘空间。"

func (a *App) update(fn func()) {
	if a.post != nil {
		a.post(fn)
		return
	}
	a.win.Update(fn)
}

func (a *App) view() {
	a.ui = ui.Current()
	a.applyZoom()
	ui.Watch(a.theme.Get, func(i, was int) {
		a.setTheme(themes[i])
		a.remember(func(d *prefs.Data) { d.Theme = themes[i] })
	})
	ui.DynamicOn(func() *chats {
		if a.phase.Get() == PhaseSignedIn {
			return a.chats.Get()
		}
		return nil
	}, func(c *chats) {
		if c != nil {
			c.view()
			return
		}
		a.viewAccount()
	})
	a.viewSettings()
	a.viewLeaving()
}

// viewAccount shows everything up to an open workspace, in the middle of
// the window.
func (a *App) viewAccount() {
	// A global admin can have more workspaces than fit.
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(48, 24), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(400), s.Gap(12)).Children(func() {
			ui.Text("Butter Desktop").Style(s.FontSize(20), s.FontWeight(s.Bold)).Role(ui.RoleHeading).Level(1)
			ui.Text(a.subtitle).Style(small)

			ui.DynamicOn(a.phase.Get, func(p Phase) {
				switch p {
				case PhaseLoading:
					ui.Text("正在恢复会话…")
				case PhaseRestoreFailed:
					a.viewRestoreFailed()
				case PhaseSignedOut:
					a.viewSignedOut()
				case PhaseChooseWorkspace:
					a.viewWorkspaces()
				case PhaseSignedIn: // without a workspace
					ui.Row().Children(func() {
						ui.Button("退出登录").AccessDisabled(a.busy).OnClick(a.signOut)
					})
				}
			})
			a.viewMessages()
			ui.Text(version.String(mygo.App.Version())).Style(fine)
		})
	})
}

// viewMessages shows what went wrong, or well, last.
func (a *App) viewMessages() {
	ui.Show(func() bool { return a.errText.Get() != "" }, func() {
		ui.Text(a.errText).Style(s.FontSize(12), s.TextColor(danger)).Role(ui.RoleAlert)
	})
	ui.Show(func() bool { return a.notice.Get() != "" }, func() {
		ui.Text(a.notice).Style(small).Role(ui.RoleStatus)
	})
}

// subtitle follows the phase and the account.
func (a *App) subtitle() string {
	switch a.phase.Get() {
	case PhaseLoading:
		return "正在连接"
	case PhaseRestoreFailed:
		return "没能完成登录"
	case PhaseChooseWorkspace:
		return "选择工作区"
	case PhaseSignedIn:
		if name := a.state.Get().User.Username; name != "" {
			return name
		}
		return "已登录"
	default:
		return "登录到你的 Butter 服务器"
	}
}

func (a *App) viewRestoreFailed() {
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Textf("服务器：%s", a.server.Peek()).Style(small)
		ui.Text("登录信息还保存在钥匙串里，可以直接重试。").Style(small)
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.PrimaryButton("重试").AutoFocus().OnClick(a.restore)
			ui.Button("重新登录或更换服务器").OnClick(func() {
				a.errText.Set("")
				a.phase.Set(PhaseSignedOut)
			})
		})
	})
}

func (a *App) viewSignedOut() {
	known := a.username.Peek() != ""
	// Read-only while a sign-in is under way, not disabled: a disabled field
	// loses the focus and cannot take it back in the same update.
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Text("服务器地址：").Style(fine).AccessHidden(true)
		ui.TextInput(a.server).
			OnSubmit(func() { a.usernameField.Focus() }).
			Ref(&a.serverField).
			Placeholder("https://butter.example.com").
			Label("服务器地址").
			Style(s.Width(360)).
			ReadOnly(a.busy)
		ui.Text("用户名：").Style(fine).AccessHidden(true)
		username := ui.TextInput(a.username).
			Placeholder("用户名").
			OnSubmit(a.login).
			Ref(&a.usernameField).
			Label("用户名").
			Style(s.Width(360)).
			ReadOnly(a.busy)
		ui.Text("密码：").Style(fine).AccessHidden(true)
		password := ui.TextInput(a.password).
			Placeholder("密码").
			Password(true).
			OnSubmit(a.login).
			Label("密码").
			Ref(&a.passwordField).
			Style(s.Width(360)).
			ReadOnly(a.busy)
		if known {
			password.AutoFocus()
		} else {
			username.AutoFocus()
		}
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.PrimaryButton("登录").AccessDisabled(a.busy).OnClick(a.login)
			ui.Show(a.busy, func() { ui.Text("正在登录…").Style(small).Role(ui.RoleStatus) })
		})
		ui.Text("密码只用于这一次登录，不会保存在本机；会话 token 存在系统钥匙串里。").Style(fine)
		ui.Text("只用 GitHub 或 Google 登录的账号没有密码，需要先请管理员设置一个。").Style(fine)
	})
}

func (a *App) viewWorkspaces() {
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Text("该账号可以访问多个工作区，请选择一个：").Style(s.FontSize(12))
		ui.For(func() []authapi.Workspace { return a.state.Get().Workspaces },
			func(w authapi.Workspace) string { return w.ID },
			func(w authapi.Workspace) {
				label := w.Name
				if w.Slug != "" && w.Slug != w.Name {
					label = fmt.Sprintf("%s（%s）", w.Name, w.Slug)
				}
				b := ui.Button(label).Style(s.MaxWidth(s.Percent(100)), oneLine).AccessDisabled(a.busy).OnClick(func() {
					if !a.busy.Peek() {
						a.selectWorkspace(w.ID)
					}
				})
				if st := a.state.Peek(); w.ID == st.WorkspaceID || st.WorkspaceID == "" && w.ID == st.Workspaces[0].ID {
					b.AutoFocus()
				}
			})
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Show(func() bool { return a.chats.Get() != nil }, func() {
				ui.Button("返回").OnClick(func() {
					a.errText.Set("")
					a.phase.Set(PhaseSignedIn)
				})
			})
			ui.Button("退出登录").AccessDisabled(a.busy).OnClick(a.signOut)
		})
	})
}

func workspaceLabel(st account.State) string {
	for _, w := range st.Workspaces {
		if w.ID == st.WorkspaceID {
			if w.Name != "" {
				return w.Name
			}
			return w.Slug
		}
	}
	return st.WorkspaceID
}

// message turns a failure into text for the window, without server
// internals or anything secret.
func message(err error) string {
	var apiErr *authapi.Error
	if errors.As(err, &apiErr) {
		return apiErr.Message()
	}
	switch {
	case errors.Is(err, endpoint.ErrInsecure):
		return "请使用 https 地址；http 只能用于本机的服务器"
	case errors.Is(err, endpoint.ErrInvalid):
		return "服务器地址无效，例如 https://butter.example.com"
	case errors.Is(err, account.ErrStale):
		return "服务器已切换，请重新登录"
	case errors.Is(err, account.ErrNoServer):
		return "请先填写服务器地址"
	case errors.Is(err, account.ErrNoSession):
		return "没有已保存的登录状态，请重新登录"
	case errors.Is(err, account.ErrUnknownWorkspace):
		return "该工作区不可用，请重新选择"
	case errors.Is(err, credentials.ErrUnsupported):
		return "系统没有可用的凭据存储，无法保存登录状态"
	case errors.Is(err, credentials.ErrDenied):
		return "无法使用钥匙串，登录没有完成。请解锁“登录”钥匙串，允许 Butter Desktop 访问，然后重试。"
	case errors.Is(err, context.DeadlineExceeded):
		return "请求超时，请检查网络"
	case errors.Is(err, context.Canceled):
		return "已取消"
	}
	return "操作失败，请重试"
}
