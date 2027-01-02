//go:build darwin

package app

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/prefs"
)

// The acceptance of docs/desktop-macos-phase1.md, as far as it can be
// checked without a screen.

// --- The keyboard ---------------------------------------------------------------

// focused is the name of what has the focus, "" if nothing has it.
func (w *window) focused() string {
	w.Frame()
	for _, a := range w.AccessAll() {
		if a.Focused {
			return a.Name
		}
	}
	return ""
}

// press uses a control with the keyboard.
func (w *window) press(label string) {
	w.t.Helper()
	if err := w.Focus(label); err != nil {
		w.t.Fatal(err)
	}
	w.Key(0, ui.KeySpace)
}

func (w *window) keepsFocus(after string) {
	w.t.Helper()
	if w.focused() == "" {
		w.t.Errorf("after %s nothing has the focus, and the next Tab begins at the top", after)
	}
}

func TestTheFocusIsNeverLost(t *testing.T) {
	store := &lockedStore{Memory: credentials.NewMemory()}
	srv := serve(t)
	srv.threads = []string{"Plan"}
	w := open(t, Options{Store: store, Prefs: prefs.Data{Server: srv.URL, Username: "lion"}}, &fakeAPI{workspaces: two})
	w.typeInto("密码", "secret")
	w.Key(0, ui.KeyEnter)
	w.until("选择工作区")
	w.keepsFocus("signing in")
	w.press("Default（default）")
	w.until("Plan")
	w.keepsFocus("choosing a workspace")
	w.press("切换工作区")
	w.keepsFocus("切换工作区")
	w.press("返回")
	w.keepsFocus("返回")
	w.press("刷新")
	w.rest()
	w.keepsFocus("刷新")

	srv.set(func() { srv.status = http.StatusServiceUnavailable })
	w.press("刷新")
	w.until("服务器暂时不可用")
	srv.set(func() { srv.status = 0 })
	w.press("重新读取列表")
	w.rest()
	w.keepsFocus("重新读取列表")
	w.click("Plan") // it has no messages: 503
	w.until("重新读取对话")
	srv.set(func() { srv.messages["Plan"] = said("hello", "hi") })
	w.press("重新读取对话")
	w.until("hello")
	w.rest()
	w.keepsFocus("重新读取对话")

	d := w.conversation().draft
	for range 2 {
		d.add(w.app, source{"a.png", func() ([]byte, error) { return somePNG(), nil }})
	}
	w.until("移除 a.png")
	w.rest()
	w.press("移除 a.png")
	w.keepsFocus("移除")

	r := newRun()
	srv.set(func() { srv.runs = []*run{r} })
	w.write("go on")
	r.say("half")
	w.until("half")
	if err := w.Focus("停止回复"); err != nil {
		t.Fatal(err)
	}
	r.end()
	w.until("发送")
	w.rest()
	w.keepsFocus("the end of a reply")

	store.locked = true
	w.press("设置")
	w.Advance(time.Second)
	w.press("退出登录")
	w.until("你仍处于登录状态")
	w.keepsFocus("退出登录 that failed")
	store.locked = false
	w.press("退出登录")
	w.until("登录到你的 Butter 服务器")
	w.Advance(time.Second)
	w.keepsFocus("退出登录")
}

// What goes wrong is said, and not only shown.
func TestAScreenReaderHearsWhatHappens(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	w := open(t, Options{Store: credentials.NewMemory(), Prefs: prefs.Data{Server: srv.URL, Username: "lion"}}, &fakeAPI{workspaces: two[:1]})
	w.UseScreenReader()
	hears := func(want string) {
		t.Helper()
		w.Advance(time.Second)
		if got := strings.Join(append(w.Announcements(), w.Alerts()...), " | "); !strings.Contains(got, want) {
			t.Errorf("heard %q, want %q", got, want)
		}
	}
	w.typeInto("密码", "wrong")
	w.Key(0, ui.KeyEnter)
	w.until("用户名或密码错误")
	hears("用户名或密码错误")
	srv.set(func() { srv.status = http.StatusServiceUnavailable })
	w.typeInto("密码", "secret")
	w.Key(0, ui.KeyEnter)
	w.until("服务器暂时不可用")
	hears("服务器暂时不可用")
	srv.set(func() { srv.status = 0 })
	w.click("重新读取列表")
	w.until("Plan")
	w.click("Plan")
	w.until("重新读取对话")
	hears("服务器暂时不可用")
	srv.set(func() { srv.messages["Plan"] = said("hello", "hi") })
	w.click("重新读取对话")
	w.until("hi")
	w.click("复制全文")
	hears("已复制")
	w.app.signOut()
	w.until("已退出登录")
	hears("已退出登录")
}

// Tab finds what the list has not made yet.
func TestTabReachesWhatIsOutOfView(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan"}
	srv.messages["Plan"] = `{"messages":[{"id":"1","role":"assistant","toolCalls":[{"id":"c","function":{"name":"far","arguments":"{}"}}]},
		{"role":"tool","toolCallId":"c","content":"1"},{"id":"2","role":"assistant","content":"` + strings.Repeat(`line\n\n`, 200) + `the end"}]}`
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("the end")
	w.rest()
	if err := w.Focus("消息"); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		w.Key(ui.Shift, ui.KeyTab)
		if strings.HasPrefix(w.focused(), "工具 far") {
			return
		}
	}
	t.Error("Shift+Tab passes the tool that is scrolled out of view")
}

// --- The menu bar ---------------------------------------------------------------

func TestTheMenuBar(t *testing.T) {
	srv, w := plan(t, said("hello", "hi"))
	seen := map[string]bool{}
	var walk func(items []*mygo.MenuItem)
	walk = func(items []*mygo.MenuItem) {
		for _, i := range items {
			if i.Role == mygo.RoleReload || i.Role == mygo.RoleViewMenu || i.Role == mygo.RoleAppMenu || i.Role == mygo.RoleToggleDevTools {
				t.Errorf("%s has items for web pages", i.Role)
			}
			if i.Accelerator != "" {
				if seen[i.Accelerator] {
					t.Errorf("%s is there twice", i.Accelerator)
				}
				seen[i.Accelerator] = true
			}
			walk(i.Submenu)
		}
	}
	walk(w.app.menu())
	if len(seen) != len(w.app.commands()) {
		t.Errorf("%d keys for %d commands", len(seen), len(w.app.commands()))
	}
	// Not under a dialog, which the menu bar does not know of.
	w.Key(ui.Cmd, ui.KeyComma)
	w.Advance(time.Second)
	w.want("文字和界面大小")
	before := srv.requests("ListSessions")
	w.Key(ui.Cmd, ui.KeyR)
	w.Key(ui.Cmd, ui.KeyN)
	w.rest()
	if srv.requests("ListSessions") != before || w.conversation().fresh.Peek() {
		t.Error("the settings do not hold the other commands")
	}
}

// --- Leaving ----------------------------------------------------------------------

// close is what the window does when it is to be closed.
func (w *window) close() (closed bool) {
	closed = w.app.closing()
	w.rest()
	return closed
}

func TestQuitting(t *testing.T) {
	srv, w := plan(t, said("hello", "hi"))
	if !w.close() {
		t.Error("nothing is in the way")
	}
	// What is written is not lost without a question.
	w.typeInto("消息", "unsent")
	if w.close() || w.quit {
		t.Fatal("it is lost")
	}
	w.Advance(time.Second)
	w.want("还有没发送的内容")
	w.Key(0, ui.KeyEnter) // the safe answer
	w.Advance(time.Second)
	w.gone("还有没发送的内容")
	if w.quit {
		t.Error("Return quits")
	}

	// A turn on its way gets there first.
	r := newRun()
	release := srv.holdTurns(t, r)
	w.Key(0, ui.KeyEnter)
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 1 })
	if w.close() || !w.hidden {
		t.Fatal("the turn is given up")
	}
	w.Advance(5 * time.Second)
	if w.quit {
		t.Error("did not wait")
	}
	release()
	w.untilThat("sent", func() bool { w.Advance(200 * time.Millisecond); return w.quit })
	if !w.close() {
		t.Error("asks again")
	}
}

// One that comes back meanwhile is shown, and not lost either.
func TestQuittingWithATurnThatComesBack(t *testing.T) {
	srv, w := plan(t, said("hello", "hi"))
	release := srv.holdTurns(t, refuses(503, `{"error":"x"}`))
	w.write("keep me")
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 1 })
	w.close()
	if !w.hidden {
		t.Fatal("the window is still there")
	}
	release()
	w.untilThat("shown", func() bool { w.Advance(200 * time.Millisecond); return !w.hidden })
	w.Advance(time.Second)
	w.want("还有没发送的内容")
	if w.quit || w.composer() != "keep me" {
		t.Errorf("quit %v, the composer has %q", w.quit, w.composer())
	}
	w.click("仍然退出")
	w.Frame()
	if !w.quit {
		t.Error("does not quit")
	}
}

// One that is still on its way in the end is asked about.
func TestQuittingWithATurnThatTakesLong(t *testing.T) {
	srv, w := plan(t, said("hello", "hi"))
	release := srv.holdTurns(t, newRun())
	w.write("slow")
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 1 })
	w.app.awaitSent(time.Now()) // the limit
	w.Advance(200 * time.Millisecond)
	w.Advance(time.Second)
	w.want("还有没发送的内容")
	if w.quit {
		t.Error("the turn is given up")
	}
	release()
}

// What is written for a question counts as long as the question is open.
func TestQuittingWithAnAnswer(t *testing.T) {
	srv, w := formWindow(t)
	if !w.close() {
		t.Error("nothing is in the way")
	}
	w.typeInto("回答：Sure?", "yes")
	if w.close() {
		t.Fatal("the answer is lost")
	}
	w.Advance(time.Second)
	w.want("还有没发送的内容")
	w.click("取消")
	w.Advance(time.Second)

	// So does one that comes back.
	release := srv.holdTurns(t, refuses(503, `{"error":"x"}`))
	w.click("提交回答：Sure?")
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 1 })
	w.close()
	release()
	w.untilThat("shown", func() bool { w.Advance(200 * time.Millisecond); return !w.hidden || w.quit })
	if w.quit {
		t.Fatal("the answer that came back is lost")
	}
	w.Advance(time.Second)
	w.click("取消")
	w.Advance(time.Second)

	srv.set(func() { srv.messages["Plan"], srv.ui["Plan"] = said("deploy", "Draft", "no", "ok then"), "" })
	w.Key(ui.Cmd, ui.KeyR)
	w.until("ok then")
	w.rest()
	if !w.close() {
		t.Error("asks for an answer that nobody waits for")
	}
}

// --- Size ------------------------------------------------------------------------

// At any width: what does not fit changes the zoom, which changes the size.
func TestResizingWhileZoomed(t *testing.T) {
	for _, zoom := range zooms {
		a := New(Options{})
		a.post, a.setTheme = func(func()) {}, func(string) {}
		var c *ui.Context
		w := ui.NewTester(func() { c = ui.Current(); a.view() }, 1300, 500)
		c.Post(func() { a.zoom.Set(zoom) })
		w.Frame()
		for width := float32(1300); width >= 680; width-- {
			w.Resize(width, 500)
			w.Frame()
			if width/c.Zoom() < zoomWidth-1 {
				t.Fatalf("zoom %v at %v", c.Zoom(), width)
			}
		}
	}
}

// What could not be saved is saved with the next change.
func TestPreferencesAreSavedLater(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "butter")
	path := filepath.Join(dir, "desktop.json")
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // in the way
		t.Fatal(err)
	}
	a := New(Options{PrefsPath: path})
	a.remember(func(d *prefs.Data) { d.Zoom = 1.5 })
	if a.notice.Peek() != unsaved {
		t.Error("nothing is said")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	a.remember(func(d *prefs.Data) { d.Theme = "dark" })
	if saved, err := prefs.Load(path); err != nil || saved.Zoom != 1.5 || saved.Theme != "dark" || a.notice.Peek() != "" {
		t.Errorf("saved %+v, %v; notice %q", saved, err, a.notice.Peek())
	}
}

func TestZoom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	srv := serve(t)
	w := signIn(t, srv, Options{PrefsPath: path}, nil)
	for range 2 {
		w.Key(ui.Cmd, ui.KeyEqual)
	}
	w.Frame()
	if z := w.ctx.Zoom(); z != 1.25 {
		t.Errorf("zoom %v", z)
	}
	if saved, _ := prefs.Load(path); saved.Zoom != 1.25 {
		t.Errorf("saved %v", saved.Zoom)
	}
	for range 9 {
		w.Key(ui.Cmd, ui.KeyEqual)
	}
	w.Resize(680, 440)
	w.Frame()
	w.Frame()
	if z := w.ctx.Zoom(); z < 1.2 || z > 1.22 {
		t.Errorf("zoom %v in the smallest window", z)
	}
	w.Key(ui.Cmd, ui.Key0)
	w.Frame()
	if z := w.ctx.Zoom(); z != 1 {
		t.Errorf("zoom %v", z)
	}
}

// The composer stays in the window whatever is above it.
func TestTheComposerStaysInView(t *testing.T) {
	for _, zoom := range []float32{1, 2} {
		_, w := plan(t, said("hello", "hi"))
		w.app.zoom.Set(zoom)
		w.Resize(680, 412)
		d := w.conversation().draft
		var pics, bad []source
		for i := range 10 {
			pics = append(pics, source{fmt.Sprintf("IMG_%04d 一个很长的文件名.png", i), func() ([]byte, error) { return somePNG(), nil }})
			bad = append(bad, source{fmt.Sprintf("document %d.pdf", i), func() ([]byte, error) { return []byte("%PDF"), nil }})
		}
		d.add(w.app, pics...)
		w.until("IMG_0009")
		d.add(w.app, bad...)
		w.until("document 9.pdf")
		w.typeInto("消息", strings.Repeat("line ", 200))
		w.Frame()
		for _, name := range []string{"发送", "消息", "对话内容"} {
			a, ok := w.AccessNamed(name)
			b := a.UnclippedBounds
			if !ok || b.Y+b.H > 413 || b.X+b.W > 682 || b.H < 20 {
				t.Errorf("zoom %v: %s is at %+v", zoom, name, b)
			}
		}
	}
}

// Nor do the settings grow out of it.
func TestTheSettingsFit(t *testing.T) {
	_, w := plan(t, said("hello", "hi"))
	w.Resize(680, 412)
	w.Key(ui.Cmd, ui.KeyComma)
	w.Advance(time.Second)
	for _, name := range []string{"完成", "跟随系统"} {
		if a, ok := w.AccessNamed(name); !ok || a.UnclippedBounds.Y < 0 || a.UnclippedBounds.Y+a.UnclippedBounds.H > 412 {
			t.Errorf("%s is at %+v", name, a.UnclippedBounds)
		}
	}
	w.press("退出登录") // scrolls to it
	w.until("已退出登录")
}

func TestContrast(t *testing.T) {
	luminance := func(c s.Color) float64 {
		f := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
	}
	for name, theme := range map[string]*ui.Theme{"light": ui.LightTheme(), "dark": ui.DarkTheme()} {
		for what, pair := range map[string][2]s.Color{
			"errors": {danger, s.Palette.Background}, "errors in the sidebar": {danger, s.Palette.Surface},
			"success": {success, s.Palette.Background}, "warnings": {warning, s.Palette.Background},
			"small text": {s.Palette.TextMuted, s.Palette.Background},
		} {
			a, b := luminance(theme.Resolve(pair[0])), luminance(theme.Resolve(pair[1]))
			if r := (max(a, b) + 0.05) / (min(a, b) + 0.05); r < 4.5 {
				t.Errorf("%s, %s: contrast %.2f", name, what, r)
			}
		}
	}
}

// --- Long replies ------------------------------------------------------------------

// document is the one that the acceptance names: the first 25 KB of it.
func document(t *testing.T) string {
	t.Helper()
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/egoist/mygo").Output()
	if err != nil {
		t.Skip(err)
	}
	raw, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "ui/markdown/parser/testdata/llm.md"))
	if err != nil {
		t.Skip(err)
	}
	doc := strings.ToValidUTF8(string(raw[:25<<10]), "")
	return doc[:strings.LastIndex(doc, "\n\n")]
}

func heapNow() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func longReply(t *testing.T) (*window, string) {
	t.Helper()
	doc := document(t)
	srv := serve(t)
	srv.threads = []string{"Short", "Long"}
	srv.messages["Short"] = said("first question", doc[:3000], "second question", "last line")
	srv.messages["Long"] = said("first question", doc, "second question", "last line")
	w := signIn(t, srv, Options{}, nil)
	w.until("Long")
	return w, doc
}

// scroll goes through the whole conversation, up or down, and reports the
// most elements that were made for one frame.
func (w *window) scroll(dy float32) (made int) {
	r, _ := w.Find("对话内容")
	for still := 0; still < 5; still++ {
		before := w.Stats().Made
		first, last := w.conversation().list.Visible()
		w.Scroll(r.Center(), 0, dy)
		w.Frame()
		made = max(made, w.Stats().Made-before)
		if f, l := w.conversation().list.Visible(); f != first || l != last {
			still = 0
		}
	}
	return made
}

func TestALongReplyStaysInBudget(t *testing.T) {
	w, _ := longReply(t)
	w.click("Short")
	w.until("last line")
	w.scroll(-60)
	w.scroll(60)
	short := heapNow()
	w.click("Long")
	w.until("last line")
	w.rest()
	made := max(w.scroll(-60), w.scroll(60))
	if more := float64(heapNow()-short) / (1 << 20); more > 2 {
		t.Errorf("%.1f MB more than a short one", more)
	}
	// The time of a frame depends on the machine, and this does not.
	if made > 400 {
		t.Errorf("%d elements were made for one frame", made)
	}
}

// Shift and a click select what was scrolled through, and copy all of it.
func TestCopyingAcrossRowsOutOfView(t *testing.T) {
	w, doc := longReply(t)
	w.click("Long")
	w.until("last line")
	w.rest()
	w.scroll(-60)
	r, _ := w.Find("first question")
	w.ClickAt(ui.Point{X: r.X + 1, Y: r.Y + 5})
	w.scroll(60)
	r, _ = w.Find("last line")
	end := ui.Point{X: r.X + 50, Y: r.Y + 5}
	w.Press(end, ui.Shift)
	w.Release(end)
	w.Frame()
	w.SetClipboard("")
	w.Key(ui.Cmd, ui.KeyC)
	if got := w.Clipboard(); len(got) < len(doc)*8/10 {
		t.Errorf("copied %d bytes of %d", len(got), len(doc))
	}
}

// A draft outlasts the window's view of it, and must not hold on to that:
// with it go the decoded pictures of a conversation, which are large.
func TestDraftsDoNotKeepConversations(t *testing.T) {
	srv, w := formWindow(t)
	srv.set(func() {
		srv.threads = []string{"Plan", "Notes"}
		srv.messages["Notes"] = said("n", "notes text")
	})
	w.typeInto("消息", "for plan")
	w.Key(ui.Cmd, ui.KeyR)
	w.until("Notes")
	w.click("Notes")
	w.until("notes text")
	w.click("新对话")
	w.Frame()
	for key, d := range w.app.drafts {
		if d == w.conversation().draft {
			if d.input == nil {
				t.Error("the draft that is shown has no field")
			}
			continue
		}
		if d.input != nil {
			t.Errorf("%s keeps its field", key)
		}
		for _, a := range d.answers {
			if a.words != nil || len(a.inputs) > 0 {
				t.Errorf("%s keeps the fields of an answer", key)
			}
		}
	}
}
