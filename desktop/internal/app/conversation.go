//go:build darwin

package app

import (
	"context"
	"errors"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/transcript"
)

// errUnreadable is a conversation whose layout failed.
var errUnreadable = errors.New("app: the conversation cannot be laid out")

// conversation is the one that is open.
type conversation struct {
	c      *chats
	thread chat.Thread

	title   *ui.Signal[string]
	agent   *ui.Signal[string]
	loading *ui.Signal[bool]
	// loaded is whether rows are what the server has.
	loaded  *ui.Signal[bool]
	errText *ui.Signal[string]
	rows    *ui.Signal[[]transcript.Row]
	// read is what rows show.
	read *chat.Conversation

	// stop ends the reading that is under way, and reading counts them, to
	// tell its results from those of one before.
	stop    context.CancelFunc
	reading int
	// folds and pictures outlive their row, which goes when it scrolls out
	// of view.
	folds    map[string]*ui.Signal[bool]
	pictures pictures
	list     *ui.ListElement[transcript.Row, string]
	ui       *ui.Context
}

func newConversation(c *chats, t chat.Thread) *conversation {
	return &conversation{
		c: c, thread: t,
		title:    ui.NewSignal(title(t)),
		agent:    ui.NewSignal(agentLabel(t)),
		loading:  ui.NewSignal(false),
		loaded:   ui.NewSignal(false),
		errText:  ui.NewSignal(""),
		rows:     ui.NewSignalFunc[[]transcript.Row](nil, nil),
		stop:     func() {},
		folds:    map[string]*ui.Signal[bool]{},
		pictures: pictures{},
	}
}

// load reads the conversation, and again and again while a run is going on
// in it. Until it ends, the server leaves out what the run has written.
func (v *conversation) load() {
	v.stop()
	ctx, stop := context.WithCancel(context.Background())
	v.stop = stop
	v.reading++
	reading := v.reading
	v.loading.Set(true)
	api, thread := v.c.api, v.thread
	go func() {
		defer stop()
		runID, attempt, failures := "", 0, 0
		for {
			conv, rows, err := read(ctx, api, thread)
			if failures++; err == nil {
				failures = 0
			}
			again := err != nil && runID != "" && passing(err)
			if err == nil && conv.Running != nil {
				again = true
				if conv.Running.RunID != runID {
					runID, attempt = conv.Running.RunID, 0
				}
			}
			ended := err == nil && !again && runID != ""
			v.c.a.update(func() {
				// Given up, as for another conversation, or of an account
				// or workspace that has been left.
				if v.reading != reading || v.c.open.Peek() != v || !v.c.access.Current() {
					return
				}
				v.loading.Set(false)
				switch {
				case err == nil:
					v.errText.Set("")
					v.read = conv
					v.rows.Set(rows)
					v.loaded.Set(true)
				case !again || failures >= 3: // else it may be gone soon
					v.errText.Set(v.failure(err))
				}
				if ended {
					v.c.list() // its time, and maybe its title
					v.awaitTitle(titleDelays)
				}
			})
			if !again || api.WaitForRun(ctx, thread, attempt) != nil {
				return
			}
			attempt++
		}
	}()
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

// layOut is replaced in tests.
var layOut = transcript.Rows

func read(ctx context.Context, api *chat.Client, t chat.Thread) (conv *chat.Conversation, rows []transcript.Row, err error) {
	// What agents write must not be able to end the app.
	defer func() {
		if r := recover(); r != nil {
			err = errUnreadable
		}
	}()
	if conv, err = api.Read(ctx, t); err != nil {
		return nil, nil, err
	}
	return conv, layOut(conv), nil
}

// passing reports whether err may be gone at the next attempt.
func passing(err error) bool {
	switch authapi.KindOf(err) {
	case authapi.KindNetwork, authapi.KindTimeout, authapi.KindUnavailable, authapi.KindServer:
		return true
	}
	return false
}

func (v *conversation) failure(err error) string {
	if authapi.Is(err, authapi.KindNotFound) {
		return "这个对话的 Agent 已删除或不可用，无法打开对话"
	}
	return readMessage(err)
}

func (v *conversation) view() {
	v.ui = ui.Current()
	ui.Row().Style(s.Padding(12, 20), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(v.title).Style(s.FontSize(15), s.FontWeight(s.Semibold), oneLine)
			ui.Text(v.agent).Style(fine)
		})
		ui.Show(v.loading, func() { ui.Spinner().Label("正在读取对话") })
		copied := ui.NewSignal(false)
		ui.Button(func() string {
			if copied.Get() {
				return "已复制"
			}
			return "复制全文"
		}).Disabled(func() bool { return len(v.rows.Get()) == 0 }).OnClick(func() {
			c := ui.Current()
			c.WriteClipboard(transcript.Plain(v.read, v.agent.Peek()))
			copied.Set(true)
			c.After(2*time.Second, func() { copied.Set(false) })
		})
	})
	ui.Divider()
	ui.Show(func() bool { return v.errText.Get() != "" }, func() {
		ui.Row().Style(s.Padding(8, 20), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(v.errText).Style(s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Danger))
			ui.Button("重试").Label("重新读取对话").Disabled(v.loading).OnClick(v.load)
		})
	})
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.DynamicOn(func() string {
			switch {
			case len(v.rows.Get()) > 0:
				return "rows"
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
			case "empty":
				placeholder("这个对话没有内容", "它可能已被删除，或者因为太久没有使用而过期。")
			case "loading":
				placeholder("正在读取对话…", "")
			}
		})
	})
}

func (v *conversation) viewRows() {
	md := &markdown.Options{ShareSelection: true}
	v.list = ui.List(v.rows, func(r transcript.Row) string { return r.Key }, func(r transcript.Row, _ ui.ListRow) {
		// A row that cannot be shown leaves the others alone.
		ui.Errored(func(error, func()) {
			ui.Text("这部分内容无法显示").Style(small)
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760)).Children(func() { v.row(r, md) })
			})
		})
	}).FollowEnd().Label("消息").Style(s.Grow(1)).RowStyle(s.Padding(4, 20))
	v.list.Selectable().CopyData(markdown.CopyData)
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
