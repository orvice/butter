//go:build darwin

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif" // for pictureHeight, as the two below
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	_ "golang.org/x/image/webp" // also for ui.DecodeBitmapScaled

	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/live"
	"go.orx.me/apps/butter/desktop/internal/transcript"
)

// Colors of MyGo's palette that have too little contrast for small text.
var (
	danger  = s.LightDark(s.Hex("#b91c1c"), s.Hex("#f87171"))
	success = s.LightDark(s.Hex("#15803d"), s.Hex("#22c55e"))
)

var (
	warning = s.LightDark(s.Hex("#9a6700"), s.Hex("#d29922"))
	box     = s.Of(s.Padding(10, 12), s.Gap(6), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	oneLine = s.SingleLine(true)
	mono    = s.Of(s.Font("monospace"), s.FontSize(12), s.BreakAll(true))
)

// row shows one row of the conversation.
func (v *conversation) row(r transcript.Row, md *markdown.Options) {
	switch r.Kind {
	case transcript.Author:
		ui.Text(func() string {
			if r.User {
				return "我"
			}
			return v.agent.Get()
		}).Unselectable().Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Padding(12, 0, 0), oneLine).Role(ui.RoleHeading).Level(2)
	case transcript.UserText:
		ui.Column().Style(s.Padding(8, 12), s.Radius(8), s.Background(s.Palette.Surface)).Children(func() {
			ui.Text(r.Text)
		})
	case transcript.Unsaved:
		ui.Text("这部分回复没有保存到服务器，离开这个对话后就看不到了：").Style(small, s.Padding(12, 0, 0))
	case transcript.Markdown:
		if r.Live {
			// Half-written syntax is completed until the run ends.
			markdown.Stream(signalOf(v.texts, r.Key), func() bool { return v.phase.Get() == live.Idle }, md)
		} else {
			markdown.View(r.Source(), md)
		}
		for _, l := range r.Images {
			viewLink(l)
		}
	case transcript.Picture:
		v.viewPicture(r)
	case transcript.Tool:
		v.viewTool(r.Key, r.Tool)
	case transcript.Surface:
		v.viewSurface(r.Surface)
	case transcript.Earlier:
		ui.Text("这个对话之前的卡片").Style(small, s.Padding(12, 0, 0))
	case transcript.Question:
		v.viewQuestion(r)
	case transcript.CardsFailed:
		ui.Row().Style(box, s.Align(s.Center)).Children(func() {
			ui.Text("这个对话的卡片和表单没能读取。").Style(small, s.Grow(1), s.MinWidth(0))
			ui.Button("重试").Label("重新读取卡片").AccessDisabled(v.loading).OnClick(func() { v.session.Refresh() })
		})
	case transcript.LastRun:
		v.viewLastRun(r)
	case transcript.Running:
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(8, 0)).Children(func() {
			ui.Spinner().AccessHidden(true)
			ui.Text(r.Text).Style(small)
		})
	}
}

// viewLink names a picture in a reply. It is not loaded: whoever wrote the
// reply could have put what it knows into the address (BUTTER-46).
func viewLink(l transcript.Link) {
	ui.Column().Style(box, s.Margin(4, 0)).Children(func() {
		if kind, data, ok := strings.Cut(l.URL, ","); ok && strings.HasPrefix(strings.ToLower(kind), "data:") {
			// The address is the picture itself, which can be megabytes.
			ui.Textf("回复里内嵌的图片，这个版本不显示（%s，约 %d KB）", clip(kind[len("data:"):], 60), (len(data)+1023)/1024).Style(fine)
			return
		}
		ui.Text("外部图片，没有自动加载").Style(fine)
		ui.Text(clip(l.URL, 2000)).Style(mono)
		if u, err := url.Parse(l.URL); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return
		}
		name := "在浏览器中打开图片"
		if l.Alt != "" {
			name += "：" + l.Alt
		}
		ui.Row().Children(func() {
			ui.Button("在浏览器中打开").Label(name).OnClick(func() { ui.Current().OpenURL(l.URL) })
		})
	})
}

func (v *conversation) viewLastRun(row transcript.Row) {
	r := row.LastRun
	ui.Column().Style(box).Children(func() {
		if r.Stopped {
			ui.Text("上一次回复被停止了").Style(s.FontWeight(s.Semibold))
		} else {
			ui.Text("上一次回复失败了").Style(s.FontWeight(s.Semibold), s.TextColor(danger))
			if r.Error != "" {
				ui.Text(clip(r.Error, 1000)).Style(small)
			}
		}
		if r.Input != "" {
			ui.Textf("当时的消息：%s", clip(r.Input, 300)).Style(small)
		}
		if row.Restorable && !v.gone.Peek() {
			ui.Text("再次发送会重新运行 Agent，它对外部系统做过的操作可能会重复。").Style(fine)
			ui.Row().Children(func() {
				ui.Button("恢复输入").Tooltip("会替换输入框里现有的内容").OnClick(func() {
					if turn, ok := v.shown.Restorable(); ok {
						v.draft.restore(v.c.a, turn)
						v.focusComposer()
					}
				})
			})
		}
	})
}

// --- Tool calls ---------------------------------------------------------------

// maxToolText is how much of a tool's arguments or result is shown.
const maxToolText = 4000

func (v *conversation) viewTool(key string, t *chat.ToolCall) {
	label := "工具 " + t.Name
	switch t.State {
	case chat.ToolDone:
		label += " · 完成"
	case chat.ToolFailed:
		label += " · 失败"
	case chat.ToolWaiting:
		label += " · 等待结果"
	case chat.ToolCalling:
		label += " · 正在执行"
	case chat.ToolLost:
		label += " · 没有结果"
	}
	open := v.fold(key)
	// Or the list would scroll to its end.
	onChange(open.Get, func(bool) { v.list.HoldPlace() })
	fold := ui.Collapsible(label, open, func() {
		ui.Column().Style(s.Padding(4, 0, 4, 16), s.Gap(8)).Children(func() {
			viewToolText("参数", t.Args)
			if t.State == chat.ToolDone || t.State == chat.ToolFailed {
				viewToolText("结果", t.Result)
			}
		})
	})
	if t.State == chat.ToolFailed {
		fold.Style(s.TextColor(danger))
	}
}

func viewToolText(name, raw string) {
	text := indent(raw)
	ui.Column().Style(box, s.TextColor(s.Palette.Text)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(name).Style(fine)
			ui.Button("复制").Label("复制" + name).OnClick(func() { ui.Current().WriteClipboard(text) })
		})
		shown := clip(text, maxToolText)
		ui.Text(shown).Style(mono)
		if shown != text {
			ui.Textf("只显示了开头；全文有 %d 个字符，可以复制查看。", len([]rune(text))).Style(fine)
		}
	})
}

// indent lays JSON out over lines; other text stays as it is.
func indent(raw string) string {
	var b bytes.Buffer
	if json.Indent(&b, []byte(raw), "", "  ") != nil {
		return raw
	}
	return b.String()
}

// clip is the first limit characters of text.
func clip(text string, limit int) string {
	n := 0
	for i := range text {
		if n++; n > limit {
			return text[:i] + "…"
		}
	}
	return text
}

// --- Pictures -----------------------------------------------------------------

// picture is one that the user sent, decoded when it is first in view.
type picture struct {
	image  *ui.Signal[ui.ImageSource]
	failed *ui.Signal[bool]
	used   int
}

// pictures keeps those shown last, by the key of their row: a row is made
// anew each time it comes into view.
type pictures map[string]*picture

const (
	// maxPictureSide bounds the decoded picture, which takes 4 bytes a pixel.
	maxPictureSide = 1280
	// maxPictures bounds how many of them are kept: up to 6.5 MB each. Two
	// or three are in view, and decoding one again takes a moment.
	maxPictures = 8
	// maxPictureHeight is how high one is shown.
	maxPictureHeight = 360
)

// get returns the picture of key, and whether it is a new one.
func (ps pictures) get(key string) (p *picture, isNew bool) {
	newest := 0
	for _, p := range ps {
		newest = max(newest, p.used)
	}
	p, ok := ps[key]
	if !ok {
		p = &picture{image: ui.NewSignal[ui.ImageSource](nil), failed: ui.NewSignal(false)}
		ps[key] = p
	}
	p.used = newest + 1
	if len(ps) > maxPictures {
		// A row in view holds on to its own.
		oldest := key
		for k, p := range ps {
			if p.used < ps[oldest].used {
				oldest = k
			}
		}
		delete(ps, oldest)
	}
	return p, !ok
}

func (v *conversation) viewPicture(r transcript.Row) {
	p, isNew := v.pictures.get(r.Key)
	height := pictureHeight(r.Picture.Data)
	if isNew && height == 0 {
		p.failed = ui.NewSignal(true)
	} else if isNew {
		go func() {
			img, err := decode(r.Picture.Data, maxPictureSide)
			v.c.a.update(func() {
				if err != nil {
					p.failed.Set(true)
					return
				}
				p.image.Set(img)
			})
		}()
	}
	ui.Show(p.failed, func() {
		ui.Row().Style(box).Children(func() { ui.Text("图片无法显示").Style(small) })
	}, func() {
		ui.Show(func() bool { return p.image.Get() != nil }, func() {
			ui.Row().Children(func() {
				ui.Image(func() ui.ImageSource { return p.image.Get() }).Fit(ui.Contain).
					Style(s.MaxWidth(s.Percent(100)), s.MaxHeight(maxPictureHeight), s.Radius(8)).Label("用户发送的图片")
			})
		}, func() {
			// As high as the picture will be, so that the rest stays in place.
			ui.Row().Style(s.Height(height), s.Align(s.Center)).Children(func() { ui.Spinner().Label("正在读取图片") })
		})
	})
}

// pictureHeight is about how high a picture is shown, from its header
// alone, and 0 if it has none.
func pictureHeight(data []byte) float32 {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width <= 0 || c.Height <= 0 {
		return 0
	}
	w, h := float32(c.Width), float32(c.Height)
	h *= min(1, maxPictureSide/max(w, h))
	return max(1, min(h, maxPictureHeight))
}

// decoding bounds how many pictures are decoded at the same time: a small
// file can be a picture of hundreds of megabytes.
var decoding = make(chan struct{}, 2)

func decode(data []byte, side int) (img ui.ImageSource, err error) {
	decoding <- struct{}{}
	defer func() { <-decoding }()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("app: decode a picture: %v", r)
		}
	}()
	b, err := ui.DecodeBitmapScaled(data, side)
	if err != nil {
		return nil, err
	}
	return b, nil
}
