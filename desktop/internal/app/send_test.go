//go:build darwin

package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/live"
)

// run is how the server answers a turn: with a refusal, or with events that
// the test writes.
type run struct {
	status int
	body   string
	events chan string
}

func refuses(status int, body string) *run { return &run{status: status, body: body} }

func newRun() *run { return &run{events: make(chan string, 1000)} }

func (r *run) say(text string) {
	r.events <- fmt.Sprintf(`{"type":"TEXT_MESSAGE_CONTENT","delta":%q}`, text)
}

func (r *run) end() {
	r.events <- `{"type":"RUN_FINISHED","outcome":{"type":"success"}}`
	close(r.events)
}

func (s *server) post(w http.ResponseWriter, req *http.Request) {
	raw, _ := io.ReadAll(req.Body)
	var in struct{ RunID string }
	_ = json.Unmarshal(raw, &in)
	s.mu.Lock()
	s.posted = append(s.posted, string(raw))
	if len(s.runs) == 0 {
		s.mu.Unlock()
		w.WriteHeader(http.StatusTeapot)
		return
	}
	r := s.runs[0]
	s.runs = s.runs[1:]
	gate := s.turnGate
	s.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if r.status != 0 {
		w.WriteHeader(r.status)
		_, _ = io.WriteString(w, r.body)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = fmt.Fprintf(w, "data: {\"type\":\"RUN_STARTED\",\"runId\":%q}\n\n", in.RunID)
	_ = http.NewResponseController(w).Flush()
	for {
		select {
		case e, ok := <-r.events:
			if !ok {
				return
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", e)
			_ = http.NewResponseController(w).Flush()
		case <-req.Context().Done():
			return
		}
	}
}

// bodies are the turns that were sent, without the IDs made for them.
func (s *server) bodies() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, b := range s.posted {
		out = append(out, regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}`).ReplaceAllString(b, "ID"))
	}
	return out
}

const snapshot = `{"type":"STATE_SNAPSHOT","snapshot":{}}`

// plan opens the conversation Plan, which has messages, on a server that
// answers with runs.
func plan(t *testing.T, messages string, runs ...*run) (*server, *window) {
	t.Helper()
	srv := serve(t)
	srv.threads, srv.runs = []string{"Plan"}, runs
	srv.messages["Plan"] = messages
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("复制全文")
	return srv, w
}

// write types a message and sends it with Return.
func (w *window) write(text string) {
	w.t.Helper()
	w.typeInto("消息", text)
	w.Key(0, ui.KeyEnter)
}

func (w *window) composer() string { return w.app.chats.Peek().open.Peek().draft.text.Peek() }

// untilThat waits for something that is not a text.
func (w *window) untilThat(what string, ok func() bool) {
	w.t.Helper()
	for range 50 {
		if ok() {
			return
		}
		select {
		case fn := <-w.posts:
			w.ctx.Post(fn)
			w.Frame()
		case <-time.After(100 * time.Millisecond):
		}
	}
	w.t.Fatalf("not %s: %q", what, w.Texts())
}

func TestSendAMessage(t *testing.T) {
	r := newRun()
	srv, w := plan(t, said("hello", "hi"), r)
	w.write("go **on**")
	w.until("go **on**", "停止")
	if w.composer() != "" {
		t.Errorf("the composer still has %q", w.composer())
	}
	w.Key(0, ui.KeyEnter) // nothing to send
	r.events <- snapshot
	r.say("first ")
	w.until("first")
	before := w.Stats().Made
	for i := range 20 {
		r.say(fmt.Sprintf("word%d ", i))
	}
	w.until("word19")
	if made := w.Stats().Made - before; made > 40 {
		t.Errorf("%d elements were made for one growing paragraph", made)
	}
	w.Type("next") // while the reply comes in
	w.Key(0, ui.KeyEnter)
	srv.set(func() { srv.messages["Plan"] = said("hello", "hi", "go **on**", "first and last") })
	r.end()
	w.until("first and last", "发送")
	w.rest()
	w.gone("停止")
	if w.composer() != "next" {
		t.Errorf("what was written meanwhile is %q", w.composer())
	}
	got := srv.bodies()
	if len(got) != 1 || !strings.Contains(got[0], `"messages":[{"content":"go **on**","id":"ID","role":"user"}]`) || !strings.Contains(got[0], `"detach":true`) || !strings.Contains(got[0], `"threadId":"Plan"`) {
		t.Errorf("sent %q", got)
	}
}

// Return that ends a composition is not for the message.
func TestReturnWhileComposing(t *testing.T) {
	srv, w := plan(t, said("hello", "hi"), refuses(503, `{"error":"x"}`))
	if err := w.Focus("消息"); err != nil {
		t.Fatal(err)
	}
	w.Compose("ni hao", 6)
	w.Key(0, ui.KeyEnter)
	w.Frame()
	if info, ok := w.AccessByRole(ui.RoleButton, "发送"); !ok || info.Disabled {
		t.Error("the button is off while the first word is composed")
	}
	w.Type("你好")
	w.Key(ui.Shift, ui.KeyEnter)
	w.Type("世界")
	w.rest()
	if len(srv.bodies()) != 0 || w.composer() != "你好\n世界" {
		t.Errorf("sent %q, wrote %q", srv.bodies(), w.composer())
	}
	w.Compose("ma", 2)
	w.click("发送") // takes what is composed along
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 1 })
	if got := srv.bodies(); !strings.Contains(got[0], `你好\n世界ma`) {
		t.Errorf("sent %q", got)
	}
}

func TestATurnComesBack(t *testing.T) {
	quota := newRun()
	quota.events <- `{"type":"RUN_ERROR","code":"quota_exceeded","message":"limit reached: at most 5 agent runs at the same time per workspace, and 5 are in use"}`
	close(quota.events)
	srv, w := plan(t, said("hello", "hi"), refuses(503, `{"error":"session lock unavailable"}`), quota)
	w.write("keep me")
	w.until("没有发送：服务器暂时不可用，请稍后重试")
	if w.composer() != "keep me" {
		t.Errorf("the composer has %q", w.composer())
	}
	w.Key(0, ui.KeyEnter)
	w.until("没有开始：同时运行的 Agent 已达上限（5 个）")
	w.gone("没有发送")
	if w.composer() != "keep me" || w.HasText("停止") {
		t.Errorf("the composer has %q", w.composer())
	}
	if got := srv.bodies(); len(got) != 2 {
		t.Errorf("sent %d times", len(got))
	}

	// What was written meanwhile is not lost for it.
	late := refuses(413, `{"error":"too large"}`)
	release := srv.holdTurns(t, late)
	w.Key(0, ui.KeyEnter)
	w.Frame()
	w.Type("something new")
	release()
	w.until("没有发送：消息太大", "keep me")
	if w.composer() != "something new" {
		t.Errorf("the composer has %q", w.composer())
	}
	w.click("放回输入框")
	w.Frame()
	if w.composer() != "keep me" || w.HasText("没有发送") {
		t.Errorf("the composer has %q", w.composer())
	}
}

// holdTurns answers the next turn with r once it is released.
func (s *server) holdTurns(t *testing.T, r *run) (release func()) {
	t.Helper()
	gate := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	})
	s.set(func() { s.runs = append(s.runs, r); s.turnGate = gate })
	return func() { close(gate) }
}

func TestATurnThatMayHaveArrived(t *testing.T) {
	again := newRun()
	srv, w := plan(t, said("hello", "hi"), refuses(502, "<html>"), again)
	w.write("once")
	w.until("服务器没有确认这条消息", "once")
	if w.composer() != "" {
		t.Error("it could be sent as another one by accident")
	}
	w.click("再发一次")
	again.events <- snapshot
	again.say("fine")
	w.until("fine")
	w.gone("服务器没有确认")
	srv.mu.Lock()
	first, second := srv.posted[0], srv.posted[1]
	srv.mu.Unlock()
	if first != second {
		t.Errorf("sent\n%s\nand then\n%s", first, second)
	}
}

func TestStopTheRun(t *testing.T) {
	r := newRun()
	srv, w := plan(t, said("hello", "hi"), r)
	srv.set(func() { srv.stop = http.StatusServiceUnavailable })
	w.write("go on")
	r.events <- snapshot
	r.say("half a sen")
	w.until("half a sen")
	w.Key(ui.Cmd, ui.KeyPeriod)
	w.until("没能停止：服务器暂时不可用")
	w.gone("停止了")
	srv.set(func() {
		srv.stop = http.StatusAccepted
		srv.messages["Plan"] = strings.TrimSuffix(said("hello", "hi", "go on"), "}") + `,"lastRun":{"status":"cancelled","input":"go on"}}`
	})
	w.click("停止")
	w.until("正在停止…")
	r.events <- `{"type":"RUN_ERROR","code":"stopped","message":"stopped by user"}`
	close(r.events)
	w.until("上一次回复被停止了", "这部分回复没有保存到服务器", "half a sen")
	w.gone("正在停止", "没能停止")
	w.click("恢复输入")
	w.Frame()
	if w.composer() != "go on" {
		t.Errorf("the composer has %q", w.composer())
	}
}

const formUI = `{"surfaces":[{"surfaceId":"f","kind":"form","fallback":"as text","form":{"interruptId":"i2","token":"t","revision":1,"title":"Deploy","question":"Which env?","fields":[
	{"name":"env","label":"Env","type":"single_choice","required":true,"options":[{"value":"p","label":"Prod"},{"value":"d","label":"Dev"}]},
	{"name":"why","label":"Why","type":"text","hint":"a word","maxLength":5}]},
	"envelopes":[{"version":"v0.9.1","updateComponents":{"components":[{"id":"root","component":"Text","text":"x"}]}}]}]}`

const formHistory = `{"messages":[{"id":"1","role":"user","content":"deploy"},{"id":"2","role":"assistant","content":"Draft"}],
	"interrupts":[{"id":"i1","message":"Sure?"},{"id":"i2","message":"Which env? (…)"}],"surfaces":[{"surfaceId":"f","messageId":"2"}]}`

func formWindow(t *testing.T, runs ...*run) (*server, *window) {
	t.Helper()
	srv := serve(t)
	srv.threads, srv.runs = []string{"Plan"}, runs
	srv.messages["Plan"], srv.ui["Plan"] = formHistory, formUI
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.Resize(1080, 1400)
	w.click("Plan")
	w.until("Env（必填）", "Sure?", "发送的消息会作为对这个问题的回答：Sure?")
	return srv, w
}

func TestFillInAForm(t *testing.T) {
	done := newRun()
	srv, w := formWindow(t, refuses(422, `{"error":"x","code":"form_invalid","fieldErrors":{"why":"must be at most 3 characters"}}`), done)
	w.click("提交")
	w.Frame()
	w.want("请先修改标出的内容", "请选择一项")
	w.click("Prod")
	w.click("Why")
	w.Type("much too long")
	w.Frame()
	w.want("最多 5 个字符，现在有 13 个")
	w.gone("请选择一项")
	w.click("提交")
	w.rest()
	if n := len(srv.bodies()); n != 0 {
		t.Fatalf("sent %d wrong forms", n)
	}
	w.click("Why")
	w.Key(ui.Cmd, ui.KeyA)
	w.Type(" now ")
	w.click("提交")
	w.until("有些内容需要修改。", "最多 3 个字符")
	w.click("Why")
	w.Type("x") // what is corrected is not wrong any more
	w.Frame()
	w.gone("最多 3 个字符")
	w.click("提交")
	w.until("Deploy\nEnv: Prod\nWhy: now x")
	w.gone("Env（必填）") // it is answered
	w.want("Sure?")   // and the other is not
	done.events <- snapshot
	done.say("deployed")
	w.until("deployed")
	got := srv.bodies()
	if want := `"resume":[{"interruptId":"i2","payload":{"butterForm":{"revision":1,"surfaceId":"f","token":"t","values":{"env":"p","why":"now x"},"version":"v0.9.1"}},"status":"resolved"}]`; len(got) != 2 || !strings.Contains(got[1], want) || !strings.Contains(got[1], `"messages":[]`) {
		t.Errorf("sent %q", got)
	}
}

// A form that is refused is there again with what was filled in.
func TestARefusedFormKeepsItsValues(t *testing.T) {
	quota := newRun()
	quota.events <- `{"type":"RUN_ERROR","code":"quota_exceeded","message":"limit reached: at most 9 agent runs in 24 hours per workspace, and 9 are in use"}`
	close(quota.events)
	srv, w := formWindow(t, quota)
	w.click("Dev")
	w.click("Why")
	w.Type("ok")
	w.Key(0, ui.KeyEnter) // submits from a one-line field
	w.until("没有开始：24 小时内的运行次数已达上限（9 次）", "Env（必填）")
	w.rest()
	values := w.app.chats.Peek().open.Peek().draft.answer("i2").values
	if values["env"].Peek() != "d" || values["why"].Peek() != "ok" || len(srv.bodies()) != 1 {
		t.Errorf("kept %q and %q", values["env"].Peek(), values["why"].Peek())
	}
}

func TestAnswerAQuestion(t *testing.T) {
	first, second := newRun(), newRun()
	srv, w := formWindow(t, first, second)
	w.click("提交回答：Sure?")
	w.Frame()
	w.want("请先写下回答")
	w.typeInto("回答：Sure?", "yes")
	w.Key(0, ui.KeyEnter)
	w.until("yes")
	first.events <- snapshot
	srv.set(func() {
		srv.messages["Plan"] = strings.Replace(formHistory, `{"id":"i1","message":"Sure?"},`, "", 1)
	})
	first.events <- `{"type":"RUN_FINISHED","outcome":{"type":"interrupt","interrupts":[{"id":"i2","message":"Which env?"}]}}`
	close(first.events)
	w.until("发送的消息会作为对这个问题的回答：Which env?")

	// A picture alone answers nothing.
	v := w.app.chats.Peek().open.Peek()
	v.draft.add(w.app, source{"a.png", func() ([]byte, error) { return somePNG(), nil }})
	w.until("a.png")
	w.Key(0, ui.KeyEnter)
	w.click("发送")
	w.Frame()
	w.want("请写下对问题的回答")
	w.write("prod")
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 2 })
	got := srv.bodies()
	if !strings.Contains(got[0], `"resume":[{"interruptId":"i1","payload":"yes","status":"resolved"}]`) || strings.Contains(got[1], "resume") || !strings.Contains(got[1], `"text":"prod"`) {
		t.Errorf("sent %q", got)
	}
}

// A form with an input that this version does not know is answered in words.
func TestAFormThatCannotBeShown(t *testing.T) {
	srv := serve(t)
	srv.threads, srv.runs = []string{"Plan"}, []*run{newRun()}
	srv.messages["Plan"], srv.ui["Plan"] = formHistory, strings.Replace(formUI, `"type":"text"`, `"type":"date"`, 1)
	w := signIn(t, srv, Options{}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("这个表单无法显示，可以用文字回答", "as text")
	w.typeInto("回答：as text", "Prod, today")
	w.click("提交回答：as text")
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 1 })
	if got := srv.bodies(); !strings.Contains(got[0], `"interruptId":"i2","payload":"Prod, today"`) {
		t.Errorf("sent %q", got)
	}
}

func TestStartANewConversation(t *testing.T) {
	r := newRun()
	srv := serve(t)
	srv.runs = []*run{refuses(503, `{"error":"x"}`), r}
	w := signIn(t, srv, Options{}, nil)
	w.until("还没有对话")
	w.Key(ui.Cmd, ui.KeyN)
	w.until("选择一个 Agent，然后写下第一条消息", "Helper") // the only one
	if !w.Focused("消息") {
		t.Error("the composer has not the focus")
	}
	w.write("hello there")
	w.until("没有发送")
	w.want("选择一个 Agent，然后写下第一条消息")
	if n := srv.requests("/messages"); n != 0 {
		t.Errorf("read %d times what is not there", n)
	}
	w.Key(0, ui.KeyEnter)
	var id string
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 2 })
	srv.set(func() {
		var in struct{ ThreadID string }
		_ = json.Unmarshal([]byte(srv.posted[1]), &in)
		id = in.ThreadID
		srv.threads, srv.titles[id] = []string{id}, ""
		srv.messages[id] = said("hello there", "welcome")
	})
	r.events <- snapshot
	r.say("welcome")
	w.until("welcome", "未命名对话")
	r.end()
	w.untilThat("selected", func() bool { return w.app.chats.Peek().selected.Peek() == id })
	w.rest()
	srv.set(func() { srv.titles[id] = "Greetings" })
	w.Advance(titleDelays[0])
	w.until("Greetings")
	w.want("welcome")

	// The next one begins empty.
	w.click("新对话")
	w.Frame()
	w.want("选择一个 Agent，然后写下第一条消息")
	w.gone("welcome")
	if w.composer() != "" {
		t.Errorf("it begins with %q", w.composer())
	}
}

// What was written stays with its conversation, also when the session ends.
func TestDraftsStayWhereTheyAre(t *testing.T) {
	srv := serve(t)
	srv.threads = []string{"Plan", "Notes"}
	srv.messages["Plan"], srv.messages["Notes"] = said("p", "plan text"), said("n", "notes text")
	w := signIn(t, srv, Options{Store: credentials.NewMemory()}, nil)
	w.until("Plan")
	w.click("Plan")
	w.until("plan text")
	w.typeInto("消息", "for plan")
	w.click("Notes")
	w.until("notes text")
	if w.composer() != "" {
		t.Errorf("Notes has %q", w.composer())
	}
	w.typeInto("消息", "for notes")
	w.click("新对话")
	w.Frame()
	w.typeInto("消息", "for a new one")
	w.click("Plan")
	w.until("plan text")
	if w.composer() != "for plan" {
		t.Errorf("Plan has %q", w.composer())
	}
	w.click("新对话")
	w.Frame()
	if w.composer() != "for a new one" {
		t.Errorf("the new one has %q", w.composer())
	}
	w.click("Notes")
	w.until("notes text")

	srv.set(func() { srv.status = http.StatusUnauthorized })
	w.Key(0, ui.KeyEnter)
	if err := w.Focus("消息"); err == nil {
		w.Key(0, ui.KeyEnter)
	}
	w.until("登录已过期，请重新登录")
	w.rest()
	srv.set(func() { srv.status = 0 })
	w.typeInto("密码", "secret")
	w.click("登录")
	w.until("notes text")
	w.rest()
	if w.composer() != "for notes" {
		t.Errorf("after signing in again Notes has %q", w.composer())
	}

	// Signing out forgets them.
	w.app.signOut()
	w.until("已退出登录")
	if len(w.app.drafts) != 0 {
		t.Errorf("keeps %d drafts", len(w.app.drafts))
	}
}

// A turn that is refused after its conversation was left goes back there.
func TestATurnComesBackToWhereItWasWritten(t *testing.T) {
	srv, w := plan(t, said("p", "plan text"))
	srv.set(func() {
		srv.threads = []string{"Plan", "Notes"}
		srv.messages["Notes"] = said("n", "notes text")
	})
	w.Key(ui.Cmd, ui.KeyR)
	w.until("Notes")
	w.rest()
	release := srv.holdTurns(t, refuses(503, `{"error":"x"}`))
	w.write("for plan")
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 1 })
	w.click("Notes")
	w.until("notes text")
	release()
	w.rest()
	if w.composer() != "" || w.HasText("没有发送") {
		t.Errorf("Notes has %q", w.composer())
	}
	w.click("Plan")
	w.until("plan text", "没有发送")
	if w.composer() != "for plan" {
		t.Errorf("Plan has %q", w.composer())
	}
}

func somePNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 20)))
	return b.Bytes()
}

func TestAddPictures(t *testing.T) {
	dir := t.TempDir()
	file := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good := file("good.png", somePNG())
	fake := file("fake.png", []byte("no picture at all"))
	large := file("large.png", append(somePNG(), make([]byte, chat.MaxImageBytes)...))

	r := newRun()
	srv, w := plan(t, said("hello", "hi"), r)
	w.app.pick = func() ([]string, error) { return []string{good, fake, large, dir, filepath.Join(dir, "gone")}, nil }
	w.click("添加图片")
	w.until("good.png", "fake.png：不是支持的图片", "large.png：超过 10 MB", "gone：无法读取")
	w.want(filepath.Base(dir) + "：不是支持的图片")
	pics := func() int { return len(w.app.chats.Peek().open.Peek().draft.pictures.Peek()) }
	if pics() != 1 {
		t.Errorf("%d pictures", pics())
	}

	// From the clipboard: files before their names, and text before a
	// picture of it.
	if err := w.Focus("消息"); err != nil {
		t.Fatal(err)
	}
	files, err := transfer.FileData(good)
	if err != nil {
		t.Fatal(err)
	}
	w.SetClipboardData(files)
	w.Key(ui.Cmd, ui.KeyV)
	w.untilThat("pasted", func() bool { return pics() == 2 })
	w.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, somePNG()))))
	w.Key(ui.Cmd, ui.KeyV)
	w.until("粘贴的图片")
	w.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("cells")), transfer.Bytes(transfer.PNG, somePNG()))))
	w.Key(ui.Cmd, ui.KeyV)
	w.rest()
	if w.composer() != "cells" || pics() != 3 {
		t.Errorf("wrote %q, %d pictures", w.composer(), pics())
	}

	// Dropped, and too many.
	var many []string
	for range 9 {
		many = append(many, good)
	}
	at, _ := w.Find("hi")
	w.DropFiles(at.Center(), many...)
	w.until("一条消息最多 10 张图片，其余 2 张没有添加")
	w.click("移除 粘贴的图片")
	w.Frame()
	if pics() != 9 {
		t.Errorf("%d pictures", pics())
	}

	w.click("发送")
	w.untilThat("sent", func() bool { return len(srv.bodies()) == 1 })
	body := srv.bodies()[0]
	if n := strings.Count(body, base64.StdEncoding.EncodeToString(somePNG())); n != 9 || !strings.Contains(body, `{"type":"text","text":"cells"}`) {
		t.Errorf("sent %d pictures", n)
	}
	if pics() != 0 || w.composer() != "" {
		t.Error("the composer is not empty")
	}
}

func TestPicturesTogetherAreTooLarge(t *testing.T) {
	_, w := plan(t, said("hello", "hi"))
	d := w.app.chats.Peek().open.Peek().draft
	big := append(somePNG(), make([]byte, 9<<20)...)
	src := source{"big.png", func() ([]byte, error) { return big, nil }}
	d.add(w.app, src, src, src)
	w.until("big.png：图片合计超过 20 MB")
	if n := len(d.pictures.Peek()); n != 2 {
		t.Errorf("%d pictures", n)
	}
}

func TestWhyATurnDidNotRun(t *testing.T) {
	refusal := func(status int, code string) error {
		return &chat.SendError{Status: status, Code: code, Err: errors.New("English text of the server")}
	}
	for _, tt := range []struct {
		why  error
		want string
	}{
		{&live.Limit{Text: "limit reached: at most 1.0 GiB of storage per workspace; 1020.0 MiB are in use, and this needs 5.5 MiB"}, "上限 1.0 GiB，已用 1020.0 MiB"},
		{&live.Limit{Text: "something new"}, "已达到使用上限"},
		{refusal(409, ""), "正在进行另一次回复"},
		{refusal(400, "thread_unbound"), "这个对话太旧"},
		{refusal(409, "form_answered"), "已经提交过了"},
		{refusal(409, "form_stale"), "已经变了或失效了"},
		{refusal(403, ""), "不能在这个对话里发送消息"},
		{refusal(404, ""), "Agent 已删除"},
		{refusal(400, ""), "没有接受这条消息"},
		{refusal(418, ""), "没有发送，请重试"},
		{&chat.SendError{Err: offline()}, "没有发送：无法连接服务器"},
	} {
		if got := sendMessage(tt.why); !strings.Contains(got, tt.want) || strings.Contains(got, "English") {
			t.Errorf("%v: %q, want %q", tt.why, got, tt.want)
		}
	}
}
