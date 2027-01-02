//go:build darwin

package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/account"
	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/live"
	"go.orx.me/apps/butter/desktop/internal/prefs"
)

const (
	sidebarMin = 200
	sidebarMax = 420
)

// chats is one workspace's conversations: the list and the open one. It
// lasts as long as its access, so that nothing of one account or workspace
// can show up in another.
type chats struct {
	a      *App
	access *account.Access
	api    *chat.Client
	// drafts are App.drafts of this session: after signing out they are
	// others.
	drafts map[string]*draft

	threads *ui.Signal[[]chat.Thread]
	// fresh are the conversations that the server does not list, as their
	// first turn did not get there.
	fresh    *ui.Signal[[]chat.Thread]
	agents   *ui.Signal[[]chat.Agent]
	loading  *ui.Signal[bool]
	loaded   *ui.Signal[bool]
	errText  *ui.Signal[string]
	query    *ui.Signal[string]
	selected *ui.Signal[string]
	open     *ui.Signal[*conversation]
	// sent are those that were left while a turn was on its way, by ID.
	// They are gone back to, so that no other one is made without it.
	sent map[string]*conversation

	search ui.Element

	// stop ends the listing that is under way.
	stop context.CancelFunc
	// refreshed is when that began, without the monotonic reading, which
	// stands still while the Mac sleeps.
	refreshed time.Time
}

func newChats(a *App, access *account.Access) *chats {
	return &chats{
		a: a, access: access, api: chat.New(access), drafts: a.drafts,
		threads:  ui.NewSignalFunc(nil, slices.Equal[[]chat.Thread]),
		fresh:    ui.NewSignalFunc(nil, slices.Equal[[]chat.Thread]),
		agents:   ui.NewSignalFunc(nil, slices.Equal[[]chat.Agent]),
		loading:  ui.NewSignal(false),
		loaded:   ui.NewSignal(false),
		errText:  ui.NewSignal(""),
		query:    ui.NewSignal(""),
		selected: ui.NewSignal(""),
		open:     ui.NewSignal[*conversation](nil),
		sent:     map[string]*conversation{},
		stop:     func() {},
	}
}

func (c *chats) close() {
	c.stop()
	if v := c.open.Peek(); v != nil {
		v.session.Close()
	}
	for _, v := range c.sent {
		v.session.Close()
	}
}

// place names the workspace in App.opened.
func (c *chats) place() string {
	return c.access.APIBase() + " " + c.access.UserID() + " " + c.access.WorkspaceID()
}

// refresh reads the list again, and the open conversation.
func (c *chats) refresh() {
	c.list()
	if v := c.open.Peek(); v != nil {
		v.session.Refresh()
	}
}

// read is List, in which a panic is an error: an answer of the server must
// not be able to end the app.
func (c *chats) read(ctx context.Context) (list chat.List, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errUnreadable
		}
	}()
	return c.api.List(ctx)
}

func (c *chats) list() {
	c.stop()
	ctx, stop := context.WithCancel(context.Background())
	c.stop = stop
	c.refreshed = time.Now().Round(0)
	c.loading.Set(true)
	go func() {
		list, err := c.read(ctx)
		c.a.update(func() {
			if ctx.Err() != nil || !c.access.Current() {
				return
			}
			stop()
			c.loading.Set(false)
			if err != nil {
				c.errText.Set(readMessage(err))
				return
			}
			c.errText.Set("")
			c.threads.Set(list.Threads)
			c.agents.Set(list.Agents)
			for _, t := range list.Threads {
				if d := c.drafts[c.draftKey(t.ID)]; d != nil {
					d.fresh = nil
				}
			}
			c.relist()
			if !c.loaded.Peek() {
				c.loaded.Set(true)
				if c.open.Peek() == nil {
					c.selected.Set(c.a.opened[c.place()])
				}
			}
			v := c.open.Peek()
			if v == nil {
				return
			}
			if i := slices.IndexFunc(list.Threads, func(t chat.Thread) bool { return t.ID == v.thread.ID }); i >= 0 {
				v.thread = list.Threads[i]
				v.title.Set(title(v.thread))
				v.agent.Set(agentLabel(v.thread))
				v.gone.Set(v.thread.AgentGone)
				if v.fresh.Peek() { // it has begun after all
					v.fresh.Set(false)
					v.session.Exists()
				}
			} else if v.fresh.Peek() && v.thread.AgentID == "" {
				v.choose(c.likely())
			}
		})
	}()
}

// find returns the conversation id of the list.
func (c *chats) find(id string) (chat.Thread, bool) {
	for _, list := range [][]chat.Thread{c.fresh.Peek(), c.threads.Peek()} {
		if i := slices.IndexFunc(list, func(t chat.Thread) bool { return t.ID == id }); i >= 0 {
			return list[i], true
		}
	}
	return chat.Thread{}, false
}

// relist brings fresh up to date with the drafts. A conversation in which
// nothing is left goes, unless it is open.
func (c *chats) relist() {
	var out []chat.Thread
	for key, d := range c.drafts {
		f := d.fresh
		if f == nil || f.sent.IsZero() || !strings.HasPrefix(key, c.place()+" ") {
			continue
		}
		t := f.thread
		t.Updated = f.sent
		switch {
		case f.begun:
			t.Running = true
		case f.flying:
			t.Title = "新对话"
		case len(d.inDoubt()) > 0:
			t.Title = "新对话（没有确认）"
		default:
			if v := c.open.Peek(); d.empty() && (v == nil || v.draft != d) {
				delete(c.drafts, key)
				continue
			}
			t.Title = "新对话（没有发出）"
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b chat.Thread) int { return b.Updated.Compare(a.Updated) })
	c.fresh.Set(out)
}

// show opens conversation id. Arrow keys pass through many on their way, so
// the one before is given up: what runs in it goes on without the window.
func (c *chats) show(id string) {
	v := c.open.Peek()
	if v != nil && (v.thread.ID == id || id == "" && v.fresh.Peek()) {
		return
	}
	t, ok := c.find(id)
	if !ok {
		c.openThis(nil)
		return
	}
	c.a.opened[c.place()] = id
	if v := c.sent[id]; v != nil {
		delete(c.sent, id)
		c.openThis(v)
		return
	}
	d := c.draft(id)
	if d.fresh != nil {
		t = d.fresh.thread // without the title for the list
	}
	c.openThis(c.newConversation(t, d))
}

func (c *chats) openThis(v *conversation) {
	if was := c.open.Peek(); was != nil {
		if was.session.State().Phase == live.Sending {
			c.sent[was.thread.ID] = was
		} else {
			was.session.Close()
		}
	}
	was := c.open.Peek()
	c.open.Set(v)
	c.relist()
	if was != nil && was != v {
		was.draft.hidden(was)
	}
}

func (c *chats) draftKey(id string) string { return c.place() + " " + id }

// draft returns what is written in conversation id, or in the next new one.
func (c *chats) draft(id string) *draft {
	key := c.draftKey(id)
	d, ok := c.drafts[key]
	if !ok {
		d = newDraft()
		c.drafts[key] = d
	}
	return d
}

// compose opens a new conversation, or goes back to the one in which
// nothing was sent yet.
func (c *chats) compose() {
	d := c.draft("")
	if v := c.open.Peek(); v != nil && v.draft == d {
		v.focusComposer()
		return
	}
	if d.fresh == nil {
		d.fresh = &fresh{thread: chat.Thread{ID: uuid.New().String()}}
	}
	v := c.newConversation(d.fresh.thread, d)
	v.write = true
	c.openThis(v)
	if v.thread.AgentID == "" {
		v.choose(c.likely())
	}
	c.selected.Set("")
}

// sending is called with a turn of a conversation that the server does not
// list: with the first one it gets a place in the list here.
func (c *chats) sending(v *conversation) {
	f := v.draft.fresh
	f.flying = true
	if f.sent.IsZero() {
		f.sent = time.Now()
		delete(c.drafts, c.draftKey(""))
		c.drafts[c.draftKey(v.thread.ID)] = v.draft
	}
	c.relist()
	c.selected.Set(v.thread.ID)
}

// renamed is called when a conversation that was was gets another ID.
func (c *chats) renamed(v *conversation, was string) {
	if v.draft.fresh.sent.IsZero() {
		return
	}
	delete(c.drafts, c.draftKey(was))
	c.drafts[c.draftKey(v.thread.ID)] = v.draft
	c.relist()
	c.selected.Set(v.thread.ID)
}

// arrived is called when the server answered a turn of v. If v was left
// meanwhile, it is not needed any more.
func (c *chats) arrived(v *conversation) {
	if c.sent[v.thread.ID] == v {
		delete(c.sent, v.thread.ID)
		v.session.Close()
	}
}

// likely is the agent that a new conversation is probably with: the one
// used last, or the only one.
func (c *chats) likely() string {
	agents := c.agents.Peek()
	for _, t := range c.threads.Peek() {
		if slices.ContainsFunc(agents, func(a chat.Agent) bool { return a.ID == t.AgentID }) {
			return t.AgentID
		}
	}
	if len(agents) == 1 {
		return agents[0].ID
	}
	return ""
}

// shown is the list as the search field leaves it.
func (c *chats) shown() []chat.Thread {
	threads, query := slices.Concat(c.fresh.Get(), c.threads.Get()), strings.ToLower(strings.TrimSpace(c.query.Get()))
	if query == "" {
		return threads
	}
	var out []chat.Thread
	for _, t := range threads {
		if strings.Contains(strings.ToLower(title(t)), query) || strings.Contains(strings.ToLower(t.AgentName), query) {
			out = append(out, t)
		}
	}
	return out
}

// title is what a conversation is called: the server names it after its
// first run.
func title(t chat.Thread) string {
	if t.Title != "" {
		return t.Title
	}
	return "未命名对话"
}

func (c *chats) view() {
	ui.Watch(c.selected.Get, func(id, _ string) { c.show(id) })
	ctx, cancel := ui.Current(), func() {}
	onChange(c.a.sidebarWidth.Get, func(w float32) {
		// Once it stays: saving waits for the disk, and dragging changes the
		// width with every move.
		cancel()
		cancel = ctx.After(500*time.Millisecond, func() {
			c.a.remember(func(d *prefs.Data) { d.SidebarWidth = w })
		})
	})
	ui.Split(c.a.sidebarWidth, c.viewSidebar, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Role(ui.RoleMain).Children(func() {
			ui.DynamicOn(c.open.Get, func(v *conversation) {
				if v == nil {
					placeholder("选择左侧的一个对话，或开始一个新对话", "")
					return
				}
				v.view()
			})
		})
	}).Limits(ui.SplitLimits{FirstMin: sidebarMin, FirstMax: sidebarMax, SecondMin: 360}).
		Label("对话列表的宽度").
		Style(s.Width(s.Fill), s.Height(s.Fill))
}

func (c *chats) viewSidebar() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface)).Role(ui.RoleNavigation).Label("侧栏").Children(func() {
		ui.Column().Style(s.Padding(12), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(workspaceLabel(c.a.state.Peek())).
					Style(s.FontWeight(s.Semibold), s.Grow(1), s.MinWidth(0), oneLine)
				if len(c.a.state.Peek().Workspaces) > 1 {
					ui.Button("切换").Label("切换工作区").OnClick(func() {
						c.a.errText.Set("")
						c.a.phase.Set(PhaseChooseWorkspace)
					})
				}
			})
			ui.PrimaryButton("新对话").Tooltip("⌘N").Style(s.Width(s.Fill)).OnClick(c.compose)
			ui.SearchField(c.query).Placeholder("搜索对话").Ref(&c.search).Label("搜索对话").AutoFocus()
		})
		ui.Show(func() bool { return c.errText.Get() != "" }, func() {
			ui.Column().Style(s.Padding(8, 12), s.Gap(6)).Children(func() {
				ui.Text(c.errText).Style(s.FontSize(12), s.TextColor(danger)).Role(ui.RoleAlert)
				ui.Row().Children(func() { ui.Button("重试").Label("重新读取列表").OnClick(func() { c.search.Focus(); c.list() }) })
			})
		})
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			// Which of these it is changes seldom; the list stays as it is.
			ui.DynamicOn(func() string {
				switch {
				case len(c.shown()) > 0:
					return "list"
				case !c.loaded.Get() && c.errText.Get() == "":
					return "loading"
				case !c.loaded.Get():
					return ""
				case len(c.threads.Get()) > 0 || len(c.fresh.Get()) > 0:
					return "no match"
				}
				return "empty"
			}, func(what string) {
				switch what {
				case "list":
					c.viewList()
				case "loading":
					placeholder("正在读取对话…", "")
				case "no match":
					placeholder("没有匹配的对话", "")
				case "empty":
					placeholder("还没有对话", "点“新对话”开始第一个。")
				}
			})
		})
		ui.Show(func() bool { return c.a.notice.Get() != "" }, func() {
			ui.Text(c.a.notice).Style(small, s.Padding(8, 12)).Role(ui.RoleStatus)
		})
		ui.Row().Style(s.Padding(8, 12), s.Gap(8)).Children(func() {
			ui.Button("设置").Tooltip("⌘,").OnClick(func() { c.a.settings.Set(true) })
			ui.Button("刷新").Tooltip("⌘R").AccessDisabled(c.loading).OnClick(c.refresh)
		})
	})
}

func (c *chats) viewList() {
	// Faint by opacity: the text of the selected row has a color of its own.
	faint := s.Of(s.FontSize(11), s.Opacity(0.65))
	ui.List(c.shown, func(t chat.Thread) string { return t.ID }, func(t chat.Thread, _ ui.ListRow) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(8, 12)).Children(func() {
			ui.Text(title(t)).Style(oneLine)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text(agentLabel(t)).Style(faint, s.Grow(1), s.MinWidth(0), oneLine)
				if t.Running {
					ui.Text("正在回复").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.NoWrap(true))
				} else {
					ui.Text(when(t.Updated, time.Now())).Style(faint, s.NoWrap(true))
				}
			})
		})
	}).Select(c.selected).
		RowLabel(func(t chat.Thread) string {
			name := title(t) + "，" + agentLabel(t) + "，"
			if t.Running {
				return name + "正在回复"
			}
			return name + when(t.Updated, time.Now())
		}).
		SelectionColor(s.Palette.SurfacePressed).
		EstimatedRowHeight(50).
		Label("对话").
		Style(s.Grow(1))
}

func agentLabel(t chat.Thread) string {
	switch {
	case t.AgentID == "": // not chosen yet
		return ""
	case t.AgentName == "":
		return "Agent 已删除"
	case t.AgentGone:
		return t.AgentName + "（已删除）"
	}
	return t.AgentName
}

// when is a time as short as it can be and still be clear.
func when(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	switch {
	case t.Unix() <= 0:
		return ""
	case t.Year() == now.Year() && t.YearDay() == now.YearDay():
		return t.Format("15:04")
	case t.Year() == now.Year():
		return fmt.Sprintf("%d月%d日", t.Month(), t.Day())
	}
	return t.Format("2006-01-02")
}

// onChange calls fn when what get returns changes, but not for what it
// returns first, as ui.Watch does.
func onChange[T comparable](get func() T, fn func(T)) {
	first := true
	ui.Watch(get, func(v, _ T) {
		if first {
			first = false
			return
		}
		fn(v)
	})
}

// placeholder fills a pane that has nothing to show.
func placeholder(text, more string) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(24), s.Gap(6), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text(text).Style(s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
		if more != "" {
			ui.Text(more).Style(fine, s.TextAlign(s.Center))
		}
	})
}

// readMessage is why a list or a conversation could not be read.
func readMessage(err error) string {
	if errors.Is(err, errUnreadable) {
		return "这个对话的内容无法显示"
	}
	if authapi.Is(err, authapi.KindForbidden) {
		return "你已经不能访问这个工作区，请切换到其他工作区"
	}
	return message(err)
}
