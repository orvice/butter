//go:build darwin

package app

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
)

// viewSurface shows a card, or what a form asks. Its texts are plain text:
// the catalog has no Markdown, links or pictures.
func viewSurface(sf *a2ui.Surface) {
	switch {
	case sf.Form != nil:
		viewForm(sf.Form)
	case sf.Root == nil:
		viewFallback(sf)
	default:
		// A card that cannot be drawn still has its text.
		ui.Errored(func(error, func()) { viewFallback(sf) }, func() {
			ui.Column().Style(s.Margin(4, 0)).Children(func() { viewNode(sf.Root) })
		})
	}
}

func viewFallback(sf *a2ui.Surface) {
	ui.Column().Style(box).Children(func() {
		ui.Text("这张卡片无法显示").Style(fine)
		if sf.Fallback != "" {
			ui.Text(sf.Fallback)
		}
	})
}

// viewForm shows an open form without its inputs, which come with M2.
func viewForm(f *a2ui.Form) {
	ui.Column().Style(box, s.Gap(8)).Children(func() {
		ui.Text("Agent 在等待填写表单").Style(fine)
		if f.Title != "" {
			ui.Text(f.Title).Style(s.FontWeight(s.Semibold))
		}
		if f.Question != "" {
			ui.Text(f.Question)
		}
		for _, field := range f.Fields {
			label := "· " + field.Label
			if field.Required {
				label += "（必填）"
			}
			for i, o := range field.Options {
				if i == 0 {
					label += "："
				} else {
					label += "、"
				}
				label += o.Label
			}
			ui.Text(label).Style(small)
			if field.Hint != "" {
				ui.Text(field.Hint).Style(fine, s.Padding(0, 0, 0, 10))
			}
		}
		ui.Text("请在网页版里填写。").Style(fine)
	})
}

var tones = map[string]s.Color{
	"info":    s.Palette.Accent,
	"success": s.Palette.Success,
	"warning": warning,
	"error":   s.Palette.Danger,
}

func tone(name string) s.Color {
	if c, ok := tones[name]; ok {
		return c
	}
	return s.Palette.Text
}

var variants = map[string]s.Attr{
	"h1":      s.Of(s.FontSize(18), s.FontWeight(s.Semibold)),
	"h2":      s.Of(s.FontSize(16), s.FontWeight(s.Semibold)),
	"h3":      s.FontWeight(s.Semibold),
	"h4":      s.FontWeight(s.Medium),
	"h5":      s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted)),
	"caption": small,
}

var (
	justify = map[string]s.Attr{
		"center": s.Justify(s.Center), "end": s.Justify(s.End),
		"spaceBetween": s.Justify(s.SpaceBetween), "spaceAround": s.Justify(s.SpaceBetween), "spaceEvenly": s.Justify(s.SpaceBetween),
	}
	align = map[string]s.Attr{
		"start": s.Align(s.Start), "center": s.Align(s.Center), "end": s.Align(s.End), "stretch": s.Align(s.Stretch),
	}
)

func viewNode(n *a2ui.Node) {
	children := func() {
		for _, c := range n.Children {
			viewNode(c)
		}
	}
	switch n.Component {
	case "Card":
		ui.Column().Style(box).Children(children)
	case "Column":
		ui.Column().Style(s.Gap(8), s.MinWidth(0), justify[n.Justify], align[n.Align]).Children(children)
	case "Row":
		ui.Row().Style(s.Gap(8), s.MinWidth(0), s.Wrap(true), justify[n.Justify], align[n.Align]).Children(children)
	case "Text":
		ui.Text(n.Text).Style(variants[n.Variant])
	case "Divider":
		if n.Vertical {
			ui.Box().Style(s.Width(1), s.AlignSelf(s.Stretch), s.Background(s.Palette.Border))
			return
		}
		ui.Box().Style(s.Height(1), s.AlignSelf(s.Stretch), s.Background(s.Palette.Border))
	case "KeyValue":
		ui.Row().Style(s.Gap(16), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(n.Label).Style(s.TextColor(s.Palette.TextMuted))
			ui.Text(n.Text).Style(s.FontWeight(s.Medium), s.MinWidth(0), s.TextAlign(s.End))
		})
	case "Status":
		ui.Row().Children(func() {
			ui.Text(n.Text).Style(s.FontSize(12), s.TextColor(tone(n.Tone)), s.Padding(2, 8), s.Radius(999), s.BorderWidth(1), s.BorderColor(tone(n.Tone)))
		})
	case "CodeBlock":
		ui.Column().Style(box).Children(func() {
			if n.Title != "" {
				ui.Text(n.Title).Style(fine)
			}
			ui.Text(n.Text).Style(mono)
		})
	case "HaloProgress":
		name := n.Label
		if name == "" {
			name = "进度"
		}
		ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
			ui.Row().Style(s.Gap(16), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(n.Label)
				ui.Textf("%d%%", n.Percent).Style(s.TextColor(tone(n.Tone)))
			})
			ui.ProgressBar(float64(n.Percent) / 100).Label(name)
		})
	case "AnalyticsChart": // its values; whether to draw it is for M2
		ui.Column().Style(s.Gap(4)).Children(func() {
			if n.Title != "" {
				ui.Text(n.Title).Style(small)
			}
			if len(n.Points) == 0 {
				ui.Text("没有数据").Style(small)
			}
			for _, p := range n.Points {
				ui.Row().Style(s.Gap(16), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(p.Label).Style(s.TextColor(s.Palette.TextMuted), s.MinWidth(0))
					ui.Text(strconv.FormatFloat(p.Value, 'f', -1, 64))
				})
			}
		})
	case "FluidAIWorkloads":
		ui.Text("［示意图：AI 工作负载］").Style(small)
	default:
		ui.Text(n.Label).Style(small)
	}
}
