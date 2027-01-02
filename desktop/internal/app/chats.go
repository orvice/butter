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

	threads  *ui.Signal[[]chat.Thread]
	agents   *ui.Signal[[]chat.Agent]
	loading  *ui.Signal[bool]
	loaded   *ui.Signal[bool]
	errText  *ui.Signal[string]
	query    *ui.Signal[string]
	selected *ui.Signal[string]
	open     *ui.Signal[*conversation]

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
		agents:   ui.NewSignalFunc(nil, slices.Equal[[]chat.Agent]),
		loading:  ui.NewSignal(false),
		loaded:   ui.NewSignal(false),
		errText:  ui.NewSignal(""),
		query:    ui.NewSignal(""),
		selected: ui.NewSignal(""),
		open:     ui.NewSignal[*conversation](nil),
		stop:     func() {},
	}
}

func (c *chats) close() {
	c.stop()
	if v := c.open.Peek(); v != nil {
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

func (c *chats) list() {
	c.stop()
	ctx, stop := context.WithCancel(context.Background())
	c.stop = stop
	c.refreshed = time.Now().Round(0)
	c.loading.Set(true)
	go func() {
		list, err := c.api.List(ctx)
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
			threads := list.Threads
			c.threads.Set(threads)
			c.agents.Set(list.Agents)
			if !c.loaded.Peek() {
				c.loaded.Set(true)
				if c.open.Peek() == nil {
					c.selected.Set(c.a.opened[c.place()])
				}
			}
			if d := c.drafts[c.draftKey("")]; d != nil && d.thread != nil && c.index(d.thread.ID) >= 0 {
				// It has begun after all: its first turn had arrived.
				c.drafts[c.draftKey(d.thread.ID)], d.thread = d, nil
				delete(c.drafts, c.draftKey(""))
			}
			if v := c.open.Peek(); v != nil {
				if i := c.index(v.thread.ID); i >= 0 {
					if v.fresh.Peek() {
						v.session.Refresh()
					}
					v.thread = threads[i]
					v.title.Set(title(threads[i]))
					v.agent.Set(agentLabel(threads[i]))
					v.gone.Set(threads[i].AgentGone)
					c.selected.Set(v.thread.ID) // a new one is listed now
				} else if v.fresh.Peek() && v.thread.AgentID == "" {
					v.choose(c.likely())
				}
			}
		})
	}()
}

func (c *chats) index(id string) int {
	return slices.IndexFunc(c.threads.Peek(), func(t chat.Thread) bool { return t.ID == id })
}

// show opens conversation id. Arrow keys pass through many on their way, so
// the one before is given up: what runs in it goes on without the window.
func (c *chats) show(id string) {
	v := c.open.Peek()
	if v != nil && (v.thread.ID == id || id == "" && !v.listed()) {
		return
	}
	i := c.index(id)
	if i < 0 {
		c.openThis(nil)
		return
	}
	c.a.opened[c.place()] = id
	c.openThis(c.newConversation(c.threads.Peek()[i], c.draft(id), false))
}

// listed reports whether the conversation is in the list. A new one is not.
func (v *conversation) listed() bool { return v.c.index(v.thread.ID) >= 0 }

func (c *chats) openThis(v *conversation) {
	if was := c.open.Peek(); was != nil {
		was.session.Close()
	}
	c.open.Set(v)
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

// compose opens a conversation that has not begun, or goes back to it.
func (c *chats) compose() {
	if v := c.open.Peek(); v != nil && v.fresh.Peek() {
		v.focusComposer()
		return
	}
	d := c.draft("")
	if d.thread == nil {
		d.thread = &chat.Thread{ID: uuid.New().String()}
	}
	v := c.newConversation(*d.thread, d, true)
	c.openThis(v)
	if v.thread.AgentID == "" {
		v.choose(c.likely())
	}
	for _, r := range d.returned.Peek() {
		if r.unknown && r.thread.ID == v.thread.ID {
			v.session.Look(r.turn)
		}
	}
	c.selected.Set("")
}

// sending is called with the first turn of a new conversation: its draft is
// its own from now on, and the next conversation begins with another.
func (c *chats) sending(v *conversation) {
	if key := c.draftKey(""); c.drafts[key] == v.draft {
		delete(c.drafts, key)
	}
	c.drafts[c.draftKey(v.thread.ID)] = v.draft
}

// notBegun returns the draft that takes a turn of v back. A conversation
// that has not begun is not in the list, so its draft is that of the next
// new one again, unless something is written there by now.
func (c *chats) notBegun(v *conversation) *draft {
	if !v.fresh.Peek() {
		return v.draft
	}
	key := c.draftKey("")
	if next := c.drafts[key]; next != nil && next != v.draft {
		if open := c.open.Peek(); !next.empty() || open != nil && open.draft == next {
			return next
		}
	}
	t := v.thread
	v.draft.thread = &t
	delete(c.drafts, c.draftKey(v.thread.ID))
	c.drafts[key] = v.draft
	return v.draft
}

// refreshOther reads the conversation that is open if it is the one of v,
// opened again meanwhile.
func (c *chats) refreshOther(v *conversation) {
	if open := c.open.Peek(); open != nil && open != v && open.thread.ID == v.thread.ID {
		open.session.Refresh()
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
	threads, query := c.threads.Get(), strings.ToLower(strings.TrimSpace(c.query.Get()))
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
	ui.Shortcut(ui.Cmd, ui.KeyR, c.refresh)
	ui.Shortcut(ui.Cmd, ui.KeyN, c.compose)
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
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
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
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface)).Children(func() {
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
			ui.SearchField(c.query).Placeholder("搜索对话").Label("搜索对话")
		})
		ui.Show(func() bool { return c.errText.Get() != "" }, func() {
			ui.Column().Style(s.Padding(8, 12), s.Gap(6)).Children(func() {
				ui.Text(c.errText).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				ui.Row().Children(func() { ui.Button("重试").Label("重新读取列表").OnClick(c.list) })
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
				case len(c.threads.Get()) > 0:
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
		ui.Row().Style(s.Padding(8, 12), s.Gap(8)).Children(func() {
			ui.Button("设置").Tooltip("⌘,").OnClick(func() { c.a.settings.Set(true) })
			ui.Button("刷新").Tooltip("⌘R").Disabled(c.loading).OnClick(c.refresh)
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
		RowLabel(func(t chat.Thread) string { return title(t) + "，" + agentLabel(t) }).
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
