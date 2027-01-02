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
		ui.DynamicOn(v.draft.note.Get, func(n *note) {
			if n != nil {
				v.viewNote(n)
			}
		})
		ui.Show(func() bool { return v.stopErr.Get() != "" }, func() {
			ui.Text(v.stopErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger)).Role(ui.RoleAlert)
		})
		ui.Show(func() bool { return v.oldest.Get() != "" }, func() {
			ui.Text(func() string {
				return "发送的消息会作为对这个问题的回答：" + clip(v.oldest.Get(), 120)
			}).Style(fine)
		})
		v.viewAttachments()
		v.viewInput()
	})
}

func (v *conversation) viewNote(n *note) {
	ui.Column().Style(box, s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
			ui.Text(n.text).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0)).Selectable().Role(ui.RoleAlert)
			if !n.unknown {
				ui.Button("关闭").Label("关闭提示").OnClick(func() { v.draft.note.Set(nil) })
			}
		})
		if n.turn == nil {
			return
		}
		if text := clip(turnText(*n.turn), 300); text != "" {
			ui.Text(text).Style(small)
		}
		ui.Row().Style(s.Gap(8)).Children(func() {
			idle := func() bool { return v.phase.Get() == live.Idle && v.loaded.Get() }
			if n.unknown {
				ui.Button("再发一次").Disabled(func() bool { return !idle() }).OnClick(func() { v.start(*n.turn) })
			}
			if n.turn.Answer == nil {
				ui.Button("放回输入框").Tooltip("会替换输入框里现有的内容").OnClick(func() {
					v.draft.restore(v.c.a, *n.turn)
					v.draft.note.Set(nil)
					v.composer.Focus()
				})
			}
			if n.unknown {
				ui.Button("不再提示").OnClick(func() { v.draft.note.Set(nil) })
			}
		})
	})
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
					ui.Button("移除").Label("移除 " + at.name).OnClick(func() { d.remove(at) })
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
		v.composer = ui.TextArea(d.text).Lines(1, 8).Placeholder("写消息；按 Return 发送，Shift+Return 换行").
			OnTextKey(sendKey(v.send)).
			OnPaste(func(text string) bool { return d.paste(v.c.a, ctx.Clipboard(), text) })
		input := v.composer.Label("消息").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
		if v.fresh.Peek() {
			// Not for the others: arrow keys go on through the list.
			input.AutoFocus()
		}
		ui.DynamicOn(func() bool { return v.phase.Get() == live.Idle }, func(idle bool) {
			if !idle {
				ui.Button("停止").Label("停止回复").Tooltip("⌘.").
					Disabled(func() bool { return v.phase.Get() == live.Sending || v.stopping.Get() }).
					OnClick(v.stop)
				return
			}
			ui.PrimaryButton("发送").Disabled(func() bool {
				// The first word is not in the text while it is composed.
				empty := strings.TrimSpace(d.text.Get()) == "" && len(d.pictures.Get()) == 0 && !v.composer.Composing()
				return empty || !v.loaded.Get()
			}).OnClick(func() {
				v.send()
				v.composer.Focus()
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
