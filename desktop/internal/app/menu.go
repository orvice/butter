//go:build darwin

package app

import (
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// command is something the keyboard can do anywhere in the window. The menu
// bar has them all: it takes their keys before the window sees them, and a
// key it does not have would be known to nobody.
type command struct {
	label       string
	accelerator string
	key         ui.Key // with Command, for the tests, which have no menu bar
	run         func()
}

// inChats runs fn on the open workspace, unless a dialog is over it.
func (a *App) inChats(fn func(*chats)) func() {
	return func() {
		if c := a.chats.Peek(); c != nil && a.phase.Peek() == PhaseSignedIn && !a.settings.Peek() && !a.leaving.Peek() {
			fn(c)
		}
	}
}

func (a *App) settingsCommand() command {
	return command{"设置…", "CmdOrCtrl+,", ui.KeyComma, func() { a.settings.Set(true) }}
}

func (a *App) chatCommands() []command {
	return []command{
		{"新对话", "CmdOrCtrl+N", ui.KeyN, a.inChats((*chats).compose)},
		{"刷新", "CmdOrCtrl+R", ui.KeyR, a.inChats((*chats).refresh)},
		{"停止回复", "CmdOrCtrl+.", ui.KeyPeriod, a.inChats(func(c *chats) {
			if v := c.open.Peek(); v != nil {
				v.stop()
			}
		})},
	}
}

func (a *App) viewCommands() []command {
	return []command{
		{"放大", "CmdOrCtrl+=", ui.KeyEqual, func() { a.zoomBy(1) }},
		{"缩小", "CmdOrCtrl+-", ui.KeyMinus, func() { a.zoomBy(-1) }},
		{"实际大小", "CmdOrCtrl+0", ui.Key0, func() { a.zoom.Set(1) }},
	}
}

// commands are all of them.
func (a *App) commands() []command {
	return append(append([]command{a.settingsCommand()}, a.chatCommands()...), a.viewCommands()...)
}

const homepage = "https://github.com/orvice/butter"

// menu is the menu bar. MyGo's own has items for web pages, which do
// nothing here, and takes ⌘R for one of them.
func (a *App) menu() []*mygo.MenuItem {
	items := func(commands ...command) (out []*mygo.MenuItem) {
		for _, c := range commands {
			out = append(out, &mygo.MenuItem{Label: c.label, Accelerator: c.accelerator, Click: func(*mygo.MenuItem, *mygo.Window) { a.update(c.run) }})
		}
		return out
	}
	sep := mygo.Separator
	return []*mygo.MenuItem{
		{Label: mygo.App.Name(), Submenu: append(append([]*mygo.MenuItem{{Role: mygo.RoleAbout}, sep()}, items(a.settingsCommand())...),
			sep(), &mygo.MenuItem{Role: mygo.RoleServices}, sep(),
			&mygo.MenuItem{Role: mygo.RoleHide}, &mygo.MenuItem{Role: mygo.RoleHideOthers}, &mygo.MenuItem{Role: mygo.RoleUnhide},
			sep(), &mygo.MenuItem{Role: mygo.RoleQuit})},
		{Label: "对话", Submenu: append(items(a.chatCommands()...), sep(), &mygo.MenuItem{Role: mygo.RoleClose})},
		{Role: mygo.RoleEditMenu},
		{Label: "显示", Submenu: append(items(a.viewCommands()...), sep(), &mygo.MenuItem{Role: mygo.RoleToggleFullScreen})},
		{Role: mygo.RoleWindowMenu},
		{Role: mygo.RoleHelp, Label: "帮助", Submenu: []*mygo.MenuItem{
			{Label: "项目主页", Click: func(*mygo.MenuItem, *mygo.Window) { _ = mygo.Shell.OpenExternal(homepage) }},
			{Label: "许可证", Click: func(*mygo.MenuItem, *mygo.Window) { a.openResource("LICENSE.txt") }},
			{Label: "第三方软件的许可证", Click: func(*mygo.MenuItem, *mygo.Window) { a.openResource("THIRD_PARTY_LICENSES.txt") }},
		}},
	}
}

// openResource shows a file of the app's bundle in another app.
func (a *App) openResource(name string) {
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil {
		_ = mygo.Shell.OpenPath(filepath.Join(dir, name))
	}
}
