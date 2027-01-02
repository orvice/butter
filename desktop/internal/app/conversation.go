//go:build darwin

package app

import (
	"errors"
	"slices"
	"strings"
	"time"
	"uuid"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/live"
	"go.orx.me/apps/butter/desktop/internal/transcript"
)

// errUnreadable is a conversation whose layout failed.
var errUnreadable = errors.New("app: the conversation cannot be laid out")

// conversation is the one that is open.
type conversation struct {
	c       *chats
	thread  chat.Thread
	session *live.Session
	draft   *draft
	// fresh is whether the server does not have it yet.
	fresh *ui.Signal[bool]
	// gone is whether its agent was deleted.
	gone *ui.Signal[bool]

	title    *ui.Signal[string]
	agent    *ui.Signal[string]
	agentID  *ui.Signal[string]
	loading  *ui.Signal[bool]
	loaded   *ui.Signal[bool]
	errText  *ui.Signal[string]
	stopErr  *ui.Signal[string]
	phase    *ui.Signal[live.Phase]
	stopping *ui.Signal[bool]
	rows     *ui.Signal[[]transcript.Row]
	// oldest is the question that a message answers, "" without one.
	oldest *ui.Signal[string]
	// shown is what rows show.
	shown *chat.Conversation
	// texts are those of the live rows, by key. They change in place, so
	// that a growing reply keeps its rows and what is selected in them.
	texts map[string]*ui.Signal[string]

	back *background

	// folds and pictures outlive their row, which goes when it scrolls out
	// of view.
	folds    map[string]*ui.Signal[bool]
	pictures pictures
	list     *ui.ListElement[transcript.Row, string]
	composer *ui.TextAreaElement
	// write is whether the composer takes the focus when it is first shown.
	write      bool
	ui         *ui.Context
	stopButton ui.Element
	retry      ui.Element
}

// background is what only Changed uses, which runs on background goroutines,
// one at a time.
type background struct {
	layout transcript.Layout
	// laid are the rows of the last time.
	laid []transcript.Row
}

func (c *chats) newConversation(t chat.Thread, d *draft) *conversation {
	fresh := d.fresh != nil && !d.fresh.begun
	v := &conversation{
		c: c, thread: t, draft: d,
		fresh:    ui.NewSignal(fresh),
		gone:     ui.NewSignal(t.AgentGone && !fresh),
		title:    ui.NewSignal(title(t)),
		agent:    ui.NewSignal(agentLabel(t)),
		agentID:  ui.NewSignal(t.AgentID),
		loading:  ui.NewSignal(!fresh),
		loaded:   ui.NewSignal(fresh),
		errText:  ui.NewSignal(""),
		stopErr:  ui.NewSignal(""),
		phase:    ui.NewSignal(live.Idle),
		stopping: ui.NewSignal(false),
		rows:     ui.NewSignalFunc[[]transcript.Row](nil, nil),
		oldest:   ui.NewSignal(""),
		texts:    map[string]*ui.Signal[string]{},
		back:     &background{},
		folds:    map[string]*ui.Signal[bool]{},
		pictures: pictures{},
	}
	if fresh {
		v.title.Set("新对话")
		v.session = live.New(live.Client(c.api), t, v, d.inDoubt()...)
	} else {
		v.session = live.Open(live.Client(c.api), t, v, d.inDoubt()...)
	}
	return v
}

// choose makes another agent that of a conversation that has not begun.
func (v *conversation) choose(agentID string) {
	i := slices.IndexFunc(v.c.agents.Peek(), func(a chat.Agent) bool { return a.ID == agentID })
	if !v.fresh.Peek() || i < 0 || agentID == v.thread.AgentID || v.phase.Peek() != live.Idle || len(v.draft.inDoubt()) > 0 {
		return
	}
	v.session.Close()
	// Another one: a refused turn can have bound the first to its agent.
	was := v.thread.ID
	v.thread = chat.Thread{ID: uuid.New().String(), AgentID: agentID, AgentName: v.c.agents.Peek()[i].Name}
	v.draft.fresh.thread = v.thread
	v.c.renamed(v, was)
	v.agent.Set(agentLabel(v.thread))
	v.agentID.Set(agentID)
	v.session = live.New(live.Client(v.c.api), v.thread, v)
}

// --- What the session says, on background goroutines --------------------------

// Changed lays the state out and hands it to the window.
func (v *conversation) Changed(st live.State) {
	rows, err := v.laidOut(st)
	if err != nil {
		st.Err, rows = err, v.back.laid
	}
	changed := !slices.EqualFunc(rows, v.back.laid, transcript.Row.Equal)
	var grown []transcript.Row
	for i, r := range rows {
		if r.Live && (i >= len(v.back.laid) || v.back.laid[i].Key != r.Key || v.back.laid[i].Source() != r.Source()) {
			grown = append(grown, r)
		}
	}
	v.back.laid = rows
	oldest := ""
	if c := st.Conversation; c != nil && st.Phase == live.Idle {
		if q, ok := c.Oldest(); ok {
			if oldest = strings.TrimSpace(q.Text); oldest == "" {
				oldest = "Agent 的问题"
			}
		}
	}
	v.c.a.update(func() {
		if !v.c.access.Current() {
			return // of an account or workspace that has been left
		}
		v.loading.Set(st.Reading)
		v.stopping.Set(st.Stopping)
		v.oldest.Set(oldest)
		if st.Err != nil {
			v.errText.Set(v.failure(st.Err))
		} else if v.errText.Peek() != "" {
			if v.retry.Valid() && v.retry.Focused() {
				v.focusComposer() // the button goes
			}
			v.errText.Set("")
		}
		v.stopErr.Set("")
		if st.StopErr != nil {
			v.stopErr.Set("没能停止：" + message(st.StopErr))
		}
		for _, r := range grown {
			signalOf(v.texts, r.Key).Set(r.Source())
		}
		if st.Conversation != nil {
			v.shown = st.Conversation
			if st.Phase == live.Idle { // else the one that is answered is not among them
				v.draft.questions = nil
				for _, q := range v.shown.Questions {
					v.draft.questions = append(v.draft.questions, q.ID)
				}
			}
			v.loaded.Set(true)
		}
		if changed {
			v.rows.Set(rows)
		}
		if st.Phase == live.Idle && v.stopButton.Valid() && v.stopButton.Focused() {
			v.focusComposer()
		}
		v.phase.Set(st.Phase)
	})
}

// layOut is replaced in tests.
var layOut = (*transcript.Layout).Rows

func (v *conversation) laidOut(st live.State) (rows []transcript.Row, err error) {
	// What agents write must not be able to end the app.
	defer func() {
		if r := recover(); r != nil {
			err = errUnreadable
		}
	}()
	if st.Conversation == nil {
		return nil, nil
	}
	now := ""
	switch {
	case st.Stopping:
		now = "正在停止…"
	case st.Phase == live.Sending:
		now = "正在发送…"
	case st.Phase == live.Replying:
		now = "正在回复…"
	case st.Phase == live.Waiting:
		now = "正在回复，完成后会自动显示。"
	}
	return layOut(&v.back.layout, st.Conversation, now), nil
}

// Returned gives a turn back to where it was written, also when another
// conversation is open by now.
func (v *conversation) Returned(turn chat.Turn, why error) {
	v.c.a.update(func() {
		delete(v.c.a.flying, turn.RunID)
		v.draft.takeBack(v.c.a, turn, why)
		if f := v.draft.fresh; f != nil {
			f.flying = false
			v.c.relist()
		}
		// Its row is there again, and had the focus before. Unless the user
		// went on elsewhere by now, it goes on there.
		if turn.Answer != nil && v.c.open.Peek() == v && v.draft.blank() && v.composer.Focused() {
			v.draft.answer(turn.Answer.QuestionID).focus(turn.Answer)
		}
		v.c.arrived(v)
	})
}

// Found takes back that a turn may not have arrived.
func (v *conversation) Found(turn chat.Turn) {
	v.c.a.update(func() { v.draft.drop(turn.RunID) })
}

// Began shows a conversation in the list that it was not in before.
func (v *conversation) Began(turn chat.Turn) {
	v.c.a.update(func() {
		delete(v.c.a.flying, turn.RunID)
		if turn.Answer != nil {
			delete(v.draft.answers, turn.Answer.QuestionID)
		}
		if f := v.draft.fresh; f != nil {
			f.flying, f.begun = false, true
			v.c.relist()
		}
		v.fresh.Set(false)
		if !v.c.access.Current() {
			return
		}
		if v.c.open.Peek() == v {
			v.c.a.opened[v.c.place()] = v.thread.ID
			v.say("正在回复")
		}
		v.c.arrived(v)
		v.c.list()
	})
}

// Ended brings the list up to date.
func (v *conversation) Ended(end chat.End) {
	v.c.a.update(func() {
		if !v.c.access.Current() {
			return
		}
		v.c.list() // its time, and maybe its title
		if v.c.open.Peek() != v {
			return
		}
		question, asks := "", false
		if v.shown != nil {
			var q chat.Question
			q, asks = v.shown.Oldest()
			question = clip(q.Text, 300)
		}
		switch {
		case end == chat.Stopped:
			v.say("回复已停止")
		case end == chat.Failed:
			v.say("回复失败")
		case asks:
			v.say("Agent 在等待回答：" + question)
		default:
			v.say("回复完成")
		}
		v.awaitTitle(titleDelays)
	})
}

// say tells people who use a screen reader.
func (v *conversation) say(text string) {
	if v.ui != nil {
		v.ui.Announce(text)
	}
}

// titleDelays are when the list is read again after the first run of a
// conversation. The server gives it its title only then, and may ask a
// model for it.
var titleDelays = []time.Duration{3 * time.Second, 9 * time.Second}

func (v *conversation) awaitTitle(delays []time.Duration) {
	if len(delays) == 0 || v.ui == nil {
		return
	}
	v.ui.After(delays[0], func() {
		if v.thread.Title != "" || v.c.open.Peek() != v || !v.c.access.Current() {
			return
		}
		v.c.list()
		v.awaitTitle(delays[1:])
	})
}

func (v *conversation) failure(err error) string {
	if authapi.Is(err, authapi.KindNotFound) {
		return "这个对话的 Agent 已删除或不可用，无法打开对话"
	}
	return readMessage(err)
}

// --- Sending ------------------------------------------------------------------

// send sends what is in the composer.
func (v *conversation) send() {
	d := v.draft
	text := strings.TrimSpace(d.text.Peek())
	pics := d.pictures.Peek()
	total := len(text)
	turn := chat.Turn{RunID: uuid.New().String(), Text: text}
	for _, p := range pics {
		turn.Images = append(turn.Images, p.image)
		total += len(p.image.Data)
	}
	problem := ""
	switch {
	case v.phase.Peek() != live.Idle || text == "" && len(pics) == 0:
		return
	case v.thread.AgentID == "":
		problem = "请先选择一个 Agent。"
	case d.reading.Peek() > 0:
		problem = "图片还在读取，请稍等一下再发送。"
	case text == "" && v.oldest.Peek() != "":
		problem = "请写下对问题的回答，图片会一起发送。"
	case len(text) > chat.MaxTextBytes:
		problem = "文字太长，一条消息最多 1 MB。"
	case total > chat.MaxTurnBytes:
		problem = "文字和图片合计超过 20 MB，请减少一些。"
	}
	if problem != "" {
		d.note.Set(problem)
		return
	}
	if v.start(turn) {
		d.text.Set("")
		d.pictures.Set(nil)
	}
}

// start sends a turn and shows it at the end of the conversation.
func (v *conversation) start(turn chat.Turn) bool {
	if !v.c.access.Current() || !v.session.Send(turn) {
		return false
	}
	v.c.a.flying[turn.RunID] = true
	// At once, and not with the answer of the session: a second key press
	// comes sooner.
	v.phase.Set(live.Sending)
	v.draft.note.Set("")
	v.draft.drop(turn.RunID)
	if v.draft.fresh != nil {
		v.c.sending(v)
	}
	if v.list != nil && v.list.Valid() {
		v.list.ScrollToEnd()
	}
	return true
}

func (v *conversation) stop() {
	if p := v.phase.Peek(); p == live.Replying || p == live.Waiting {
		v.session.Stop()
	}
}

// --- The view -----------------------------------------------------------------

func (v *conversation) view() {
	v.ui = ui.Current()
	over := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).
		OnFileDrop(func(files []string) { v.draft.add(v.c.a, fileSources(files)...) }).
		OnFileDragOver(over.Set).
		Children(func() {
			v.viewHead()
			ui.Divider()
			ui.Show(func() bool { return v.errText.Get() != "" }, func() {
				ui.Row().Style(s.Padding(8, 20), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text(v.errText).Style(s.Grow(1), s.MinWidth(0), s.TextColor(danger)).Role(ui.RoleAlert)
					ui.Button("重试").Label("重新读取对话").Ref(&v.retry).AccessDisabled(v.loading).OnClick(func() { v.session.Refresh() })
				})
			})
			ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(v.viewBody)
			ui.Show(over, func() {
				ui.Text("松开鼠标，把图片加到消息里").Style(small, s.Padding(8, 20), s.TextAlign(s.Center))
			})
			v.viewComposer()
		})
}

func (v *conversation) viewHead() {
	ui.Row().Style(s.Padding(12, 20), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(v.title).Style(s.FontSize(15), s.FontWeight(s.Semibold), oneLine).Role(ui.RoleHeading).Level(1)
			ui.Text(v.agent).Style(fine, oneLine)
		})
		ui.Show(v.loading, func() { ui.Spinner().Label("正在读取对话") })
		ui.Show(func() bool { return len(v.rows.Get()) > 0 }, func() {
			copied := ui.NewSignal(false)
			ui.Button(func() string {
				if copied.Get() {
					return "已复制"
				}
				return "复制全文"
			}).OnClick(func() {
				c := ui.Current()
				c.WriteClipboard(transcript.Plain(v.shown, v.agent.Peek()))
				copied.Set(true)
				c.Announce("已复制")
				c.After(2*time.Second, func() { copied.Set(false) })
			})
		})
	})
}

func (v *conversation) viewBody() {
	ui.DynamicOn(func() string {
		switch {
		case len(v.rows.Get()) > 0:
			return "rows"
		case v.fresh.Get():
			return "new"
		case v.loaded.Get():
			return "empty"
		case v.errText.Get() == "":
			return "loading"
		}
		return ""
	}, func(what string) {
		switch what {
		case "rows":
			v.viewRows()
		case "new":
			v.viewStart()
		case "empty":
			placeholder("这个对话没有内容", "它可能已被删除，或者因为太久没有使用而过期。")
		case "loading":
			placeholder("正在读取对话…", "")
		}
	})
}

// viewStart asks which agent a new conversation is with.
func (v *conversation) viewStart() {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(24), s.Gap(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.DynamicOn(func() bool { return len(v.c.agents.Get()) > 0 }, func(some bool) {
			if !some {
				ui.Text("这个工作区还没有可用的 Agent").Style(s.TextColor(s.Palette.TextMuted))
				return
			}
			ui.Text("选择一个 Agent，然后写下第一条消息").Style(s.TextColor(s.Palette.TextMuted))
			onChange(v.agentID.Get, v.choose)
			ui.SelectNamed(v.agentID, func() []string {
				var ids []string
				for _, a := range v.c.agents.Get() {
					ids = append(ids, a.ID)
				}
				return ids
			}, func(id string) string {
				for _, a := range v.c.agents.Get() {
					if a.ID == id {
						return a.Name
					}
				}
				return "请选择 Agent"
			}).Label("Agent").Style(s.Width(280)).
				Disabled(func() bool { return v.phase.Get() != live.Idle || len(v.draft.inDoubt()) > 0 })
		})
	})
}

func (v *conversation) viewRows() {
	md := &markdown.Options{ShareSelection: true, Reveal: &markdown.Reveal{Unit: markdown.AtOnce}}
	v.list = ui.List(v.rows, func(r transcript.Row) string { return r.Key }, func(r transcript.Row, _ ui.ListRow) {
		// A row that cannot be shown leaves the others alone.
		ui.Errored(func(error, func()) {
			ui.Text("这部分内容无法显示").Style(small)
		}, func() {
			// A Row would have MyGo measure a long paragraph once more.
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760)).Children(func() { v.row(r, md) })
			})
		})
	}).FollowEnd().Label("对话内容").Style(s.Grow(1)).RowStyle(s.Padding(4, 20))
	texts := v.list.Selectable().CopyData(markdown.CopyData)
	v.list.Keep(v.nextControls)
	// MyGo makes the rows between the ends of a selection only when it lays
	// the list out again, which a selection alone does not cause: until then
	// copying would leave them out without a word.
	onChange(texts.Selecting, func(bool) { v.list.Keep(v.nextControls) })
	v.list.Focusable()
}

// fold is whether the part under key is open.
func (v *conversation) fold(key string) *ui.Signal[bool] {
	open, ok := v.folds[key]
	if !ok {
		open = ui.NewSignal(false)
		v.folds[key] = open
	}
	return open
}

// nextControls are the rows next to those in view that have something to
// operate. Tab finds only rows that are made, and would pass the others.
func (v *conversation) nextControls() (keep []int) {
	first, last := v.list.Visible()
	rows := v.rows.Get()
	controls := func(r transcript.Row) bool {
		switch r.Kind {
		case transcript.Tool, transcript.Surface, transcript.Question, transcript.CardsFailed, transcript.LastRun:
			return true
		case transcript.Markdown:
			return len(r.Images) > 0 || strings.Contains(r.Text, "](") || strings.Contains(r.Text, "```")
		}
		return false
	}
	for i := min(first, len(rows)) - 1; i >= 0; i-- {
		if controls(rows[i]) {
			if keep = append(keep, i); len(keep)%3 == 0 {
				break
			}
		}
	}
	for i := max(last, 0); i < len(rows); i++ {
		if controls(rows[i]) {
			if keep = append(keep, i); len(keep)%3 == 0 {
				break
			}
		}
	}
	return keep
}
