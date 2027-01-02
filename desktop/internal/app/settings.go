//go:build darwin

package app

import (
	"fmt"
	"math"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/prefs"
	"go.orx.me/apps/butter/desktop/internal/version"
)

// themes are the values of prefs.Data.Theme, in the order of the control.
var themes = []string{"", "light", "dark"}

func setTheme(name string) {
	source := mygo.ThemeSystem
	switch name {
	case "light":
		source = mygo.ThemeLight
	case "dark":
		source = mygo.ThemeDark
	}
	mygo.Theme.SetSource(source)
}

// viewSettings is a dialog over whatever the window shows.
func (a *App) viewSettings() {
	ui.Dialog(a.settings, func(panel ui.Element) {
		panel.Label("设置").Style(s.Width(440), s.Gap(16))
		ui.Text("设置").Style(s.FontSize(16), s.FontWeight(s.Bold)).Role(ui.RoleHeading).Level(1)

		// In a small window the sections scroll, and the rest stays in view.
		ui.ScrollView().Style(s.Width(s.Fill), s.Gap(16), s.MaxHeight(func() float32 { return max(a.ui.Size().Get().Height-180, 80) })).Children(func() {
			section("外观", func() {
				ui.Segmented(a.theme, "跟随系统", "浅色", "深色").FillEqually().Label("外观")
			})
			section("文字和界面大小", func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Button("缩小").OnClick(func() { a.zoomBy(-1) })
					ui.Text(func() string { return fmt.Sprintf("%.0f%%", a.zoom.Get()*100) }).Role(ui.RoleStatus)
					ui.Button("放大").OnClick(func() { a.zoomBy(1) })
				})
				ui.Text("窗口太窄时按能放下的大小显示。").Style(fine)
			})
			// Made anew as the account changes: it is a handful of texts.
			ui.Dynamic(func() {
				st := a.state.Get()
				section("服务器", func() {
					if st.Server == "" {
						ui.Text("还没有连接服务器").Style(small)
						return
					}
					ui.Text(st.Server).Selectable()
					ui.Text("要连接另一台服务器，请先退出登录。").Style(fine)
				})
				if !st.SignedIn() {
					return
				}
				section("账号", func() {
					name := st.User.Username
					if st.User.DisplayName != "" && st.User.DisplayName != name {
						name = st.User.DisplayName + "（" + name + "）"
					}
					ui.Text(name).Selectable()
					if ws := workspaceLabel(st); ws != "" {
						ui.Textf("工作区：%s", ws).Style(small)
					}
					if !st.ExpiresAt.IsZero() {
						ui.Textf("登录有效期至 %s，到期后需要重新登录", st.ExpiresAt.Local().Format("2006-01-02 15:04")).Style(small)
					}
					ui.Row().Children(func() {
						ui.Button("退出登录").AccessDisabled(a.busy).OnClick(a.signOut)
					})
				})
			})
		})
		a.viewMessages()
		ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text(version.String(mygo.App.Version())).Style(fine)
			ui.PrimaryButton("完成").OnClick(func() { a.settings.Set(false) })
		})
	})
}

// zooms are the steps of App.zoom.
var zooms = []float32{0.9, 1, 1.1, 1.25, 1.5, 1.75, 2}

// zoomWidth is how wide the content has to stay for its controls to fit.
const zoomWidth = 560

func nearestZoom(z float32) float32 {
	if z == 0 {
		return 1
	}
	best := zooms[0]
	for _, have := range zooms {
		if math.Abs(float64(have-z)) < math.Abs(float64(best-z)) {
			best = have
		}
	}
	return best
}

func (a *App) zoomBy(steps int) {
	i := slices.Index(zooms, a.zoom.Peek()) + steps
	a.zoom.Set(zooms[min(max(i, 0), len(zooms)-1)])
}

// applyZoom keeps the window at the size that was chosen, or the largest
// that fits it.
func (a *App) applyZoom() {
	c := a.ui
	ui.Watch(func() float32 {
		// Rounded: the size is that of the window divided by the zoom, which
		// this changes, and the rest of the division would wake it for ever.
		width := float32(math.Round(float64(c.Size().Get().Width * c.Zoom())))
		return max(min(a.zoom.Get(), width/zoomWidth), min(a.zoom.Get(), 1))
	}, func(z, _ float32) { c.SetZoom(z) })
	onChange(a.zoom.Get, func(z float32) { a.remember(func(d *prefs.Data) { d.Zoom = z }) })
}

func section(title string, content func()) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold)).Role(ui.RoleHeading).Level(2)
		content()
	})
}
