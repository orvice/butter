//go:build darwin

package app

import (
	"math"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
)

// viewSurface shows a card or a form. Its texts are plain text: the catalog
// has no Markdown, links or pictures.
func (v *conversation) viewSurface(sf *a2ui.Surface) {
	switch {
	case sf.Form != nil:
		v.viewForm(sf)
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

var tones = map[string]s.Color{
	"info":    s.Palette.Accent,
	"success": success,
	"warning": warning,
	"error":   danger,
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
		el := ui.Text(n.Text).Style(variants[n.Variant])
		if l := slices.Index([]string{"h1", "h2", "h3", "h4", "h5"}, n.Variant); l >= 0 {
			el.Role(ui.RoleHeading).Level(l + 2)
		}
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
			ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(n.Title).Style(fine)
				ui.Button("复制").Label("复制代码").OnClick(func() { ui.Current().WriteClipboard(n.Text) })
			})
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
	case "AnalyticsChart":
		viewChart(n)
	case "FluidAIWorkloads":
		ui.Text("［示意图：AI 工作负载］").Style(small)
	default:
		ui.Text(n.Label).Style(small)
	}
}

// viewChart draws the values as bars. Each has its value as text, which is
// also what a screen reader reads.
func viewChart(n *a2ui.Node) {
	longest := 0.0
	for _, p := range n.Points {
		longest = max(longest, math.Abs(p.Value))
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		if n.Title != "" {
			ui.Text(n.Title).Style(small)
		}
		if len(n.Points) == 0 {
			ui.Text("没有数据").Style(small)
		}
		for _, p := range n.Points {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Text(p.Label).Style(s.TextColor(s.Palette.TextMuted), s.Width(120), oneLine)
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(10)).Children(func() {
					if longest == 0 {
						return
					}
					color := s.Palette.Accent
					if p.Value < 0 {
						color = s.Palette.Danger
					}
					ui.Box().Style(s.Width(s.Percent(float32(math.Abs(p.Value)/longest*100))), s.Height(10), s.Radius(3), s.Background(color))
				})
				ui.Text(strconv.FormatFloat(p.Value, 'f', -1, 64)).Style(s.TextAlign(s.End), s.NoWrap(true))
			})
		}
	})
}
