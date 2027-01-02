//go:build darwin

package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/live"
)

// viewComposer is where a message is written.
func (v *conversation) viewComposer() {
	ui.Divider()
	ui.Column().Style(s.Width(s.Fill), s.Padding(12, 20), s.Align(s.Center)).Children(func() {
		ui.Show(v.gone, func() {
			ui.Text("这个对话的 Agent 已删除，不能继续发送消息。").Style(small)
		}, v.viewWriting)
	})
}

func (v *conversation) viewWriting() {
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.Gap(8)).Children(func() {
		// These can be higher than the window, and the field stays in view.
		ui.ScrollView().Style(s.Width(s.Fill), s.Gap(8), s.MaxHeight(func() float32 { return v.ui.Size().Get().Height * 0.3 })).Children(func() {
			ui.For(v.draft.returned, func(r *returned) *returned { return r }, v.viewReturned)
			ui.Show(func() bool { return v.draft.note.Get() != "" }, func() {
				ui.Row().Style(box, s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text(v.draft.note).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0)).Selectable().Role(ui.RoleAlert)
					ui.Button("关闭").Label("关闭提示").OnClick(func() {
						v.draft.note.Set("")
						v.focusComposer()
					})
				})
			})
			ui.Show(func() bool { return v.stopErr.Get() != "" }, func() {
				ui.Text(v.stopErr).Style(s.FontSize(12), s.TextColor(danger)).Role(ui.RoleAlert)
			})
			ui.Show(func() bool { return v.oldest.Get() != "" }, func() {
				ui.Text(func() string {
					return "发送的消息会作为对这个问题的回答：" + clip(v.oldest.Get(), 120)
				}).Style(fine)
			})
			v.viewAttachments()
		})
		v.viewInput()
	})
}

// viewReturned shows a turn that came back, until the user says what to do
// with it.
func (v *conversation) viewReturned(r *returned) {
	idle := func() bool { return v.phase.Get() == live.Idle && v.loaded.Get() }
	ui.Column().Style(box, s.Gap(8)).Children(func() {
		ui.Text(r.why).Style(s.FontSize(12)).Selectable().Role(ui.RoleAlert)
		if text := clip(turnText(r.turn), 300); text != "" {
			ui.Text(text).Style(small)
		}
		ui.Row().Style(s.Gap(8)).Children(func() {
			gone := func() { // and the button that has the focus with it
				v.draft.drop(r.turn.RunID)
				v.focusComposer()
			}
			if r.unknown() {
				// As it is: the server runs it only once.
				ui.Button("再发一次").Disabled(func() bool { return !idle() }).OnClick(func() {
					v.start(r.turn)
					v.focusComposer()
				})
			}
			switch a := r.turn.Answer; {
			case a == nil:
				ui.Button("放回输入框").Tooltip("会替换输入框里现有的内容").OnClick(func() {
					gone()
					v.draft.restore(v.c.a, r.turn)
					v.draft.note.Set("")
					if r.unknown() {
						v.draft.note.Set("这条消息可能已经送达。现在发送是一次新的运行，Agent 做过的操作可能会重复。")
					}
				})
			case a.Form == nil && !r.unknown():
				ui.Button("放回回答").Tooltip("会替换现有的回答").OnClick(func() {
					gone()
					if v.shown == nil || !v.shown.Asks(a.QuestionID) {
						v.draft.restore(v.c.a, r.turn) // nobody asks any more
						return
					}
					w := v.draft.answer(a.QuestionID)
					w.restore(r.turn.Text)
					w.focus(a)
				})
			}
			ui.Button("丢弃").Label("丢弃这条消息").OnClick(gone)
		})
	})
}

func (v *conversation) focusComposer() {
	if v.composer != nil && v.composer.Valid() {
		v.composer.Focus()
	}
}

// turnText is a turn in a few words.
func turnText(t chat.Turn) string {
	var out []string
	for _, p := range t.Message().Parts {
		if text, ok := p.(chat.Text); ok {
			out = append(out, string(text))
		}
	}
	if n := len(t.Images); n > 0 {
		out = append(out, fmt.Sprintf("［%d 张图片］", n))
	}
	return strings.Join(out, "\n")
}

func (v *conversation) viewAttachments() {
	d := v.draft
	ui.Show(func() bool { return len(d.pictures.Get()) > 0 || d.reading.Get() > 0 }, func() {
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.For(d.pictures, func(at *attachment) string { return at.id }, func(at *attachment) {
				ui.Row().Style(s.Gap(6), s.Padding(4), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(48), s.Height(48), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
						ui.Show(func() bool { return at.thumb.Get() != nil }, func() {
							ui.Image(func() ui.ImageSource { return at.thumb.Get() }).Fit(ui.Cover).
								Style(s.Width(48), s.Height(48), s.Radius(6)).Label(at.name)
						})
					})
					ui.Text(at.name).Style(fine, s.MaxWidth(140), oneLine)
					ui.Button("移除").Label("移除 " + at.name).OnClick(func() { d.remove(at); v.focusComposer() })
				})
			})
			ui.Show(func() bool { return d.reading.Get() > 0 }, func() { ui.Spinner().Label("正在读取图片") })
		})
	})
}

func (v *conversation) viewInput() {
	d, ctx := v.draft, ui.Current()
	ui.Row().Style(s.Gap(8), s.Align(s.End)).Children(func() {
		ui.Button("图片").Label("添加图片").Tooltip("也可以粘贴，或拖到窗口里").OnClick(func() {
			go func() {
				paths, err := v.c.a.pick()
				if err != nil || len(paths) == 0 {
					return
				}
				v.c.a.update(func() { d.add(v.c.a, fileSources(paths)...) })
			}()
		})
		v.composer = ui.TextArea(d.text).Lines(1, 8).Placeholder("写消息，Return 发送，⇧Return 换行").
			OnTextKey(sendKey(v.send)).
			OnPaste(func(text string) bool { return d.paste(v.c.a, ctx.Clipboard(), text) })
		d.input = v.composer
		input := v.composer.Label("消息").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.MaxHeight(func() float32 { return ctx.Size().Get().Height * 0.35 }))
		if v.write { // else arrow keys go on through the list
			v.write = false
			input.AutoFocus()
		}
		ui.DynamicOn(func() bool { return v.phase.Get() == live.Idle }, func(idle bool) {
			if !idle {
				ui.Button("停止").Label("停止回复").Tooltip("⌘.").
					Ref(&v.stopButton).AccessDisabled(func() bool { return v.phase.Get() == live.Sending || v.stopping.Get() }).
					OnClick(func() {
						v.stop()
						v.focusComposer() // the button goes with the run
					})
				return
			}
			ui.PrimaryButton("发送").Disabled(func() bool {
				// The first word is not in the text while it is composed.
				empty := strings.TrimSpace(d.text.Get()) == "" && len(d.pictures.Get()) == 0 && !v.composer.Composing()
				return empty || !v.loaded.Get()
			}).OnClick(func() {
				v.send()
				v.focusComposer()
			})
		})
	})
}

// sendKey makes Return send, and leaves Shift+Return to the text. It is not
// asked while an input method composes.
func sendKey(send func()) func(ui.TextKey) bool {
	return func(k ui.TextKey) bool {
		if k.Key != ui.KeyEnter || k.Mods != 0 {
			return false
		}
		send()
		return true
	}
}
