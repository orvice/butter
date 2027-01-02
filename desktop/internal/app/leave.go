//go:build darwin

package app

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// leaveLimit is how long quitting waits, with the window gone, for the
// server to answer a turn. Then it asks: a large picture on a slow connection
// takes longer.
const leaveLimit = 30 * time.Second

// host is what quitting does to the application; tests replace it.
type host struct {
	hide, show, quit func()
}

// closing is called when the window is to be closed, which quits the app,
// and reports whether it may. A turn that is on its way would be lost without
// a word: the server drops a request whose client is gone. What was written
// and not sent is kept nowhere else.
func (a *App) closing() bool {
	switch {
	case a.mayLeave:
		return true
	case len(a.flying) > 0:
		if !a.waiting {
			a.waiting = true
			a.host.hide()
			a.awaitSent(time.Now().Add(leaveLimit))
		}
		return false
	case a.unsent():
		a.host.show() // it can be minimized, and would seem not to quit
		a.leaving.Set(true)
		return false
	}
	return true
}

// awaitSent quits once nothing is on its way any more, or shows the window
// again if something came back or is still on its way.
func (a *App) awaitSent(until time.Time) {
	a.ui.After(100*time.Millisecond, func() {
		if len(a.flying) > 0 && time.Now().Before(until) {
			a.awaitSent(until)
			return
		}
		a.waiting = false
		if len(a.flying) > 0 || a.unsent() {
			a.host.show()
			a.leaving.Set(true)
			return
		}
		a.leave()
	})
}

func (a *App) leave() {
	a.mayLeave = true
	a.host.quit()
}

// unsent reports whether something is written and not sent.
func (a *App) unsent() bool {
	for _, d := range a.drafts {
		if !d.empty() || d.answering() {
			return true
		}
	}
	return false
}

// viewLeaving asks before what was written is lost.
func (a *App) viewLeaving() {
	ui.AlertDialog(a.leaving, "还有没发送的内容", "没有送达的消息，以及没发送的文字、图片和回答不会保存，退出后就没有了。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "仍然退出", Destructive: true, OnClick: a.leave})
}

// protect has the window and the application ask closing first.
func (a *App) protect() {
	a.host = host{hide: a.win.Hide, show: func() { a.win.Show(); a.win.Focus() }, quit: mygo.App.Quit}
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if !a.closing() {
			e.PreventDefault()
		}
	})
}
