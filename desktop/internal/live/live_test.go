package live

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/chat"
)

var thread = chat.Thread{ID: "t", AgentID: "a"}

// server is an API that does what a test says. Everything takes a moment.
type server struct {
	t *testing.T

	mu sync.Mutex
	// history is what …/messages answers, or err.
	history string
	err     error
	// attach and start answer these calls in turn; the last one stays.
	attach, start []func() (Events, error)
	stop          func() (bool, error)
	log           []string
	turns         []chat.Turn
}

func (s *server) note(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log = append(s.log, what)
}

// count is how often something was asked for.
func (s *server) count(what string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, l := range s.log {
		if l == what {
			n++
		}
	}
	return n
}

func (s *server) set(history string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history, s.err = history, err
}

func (s *server) Read(ctx context.Context, _ chat.Thread) (*chat.Conversation, error) {
	s.note("read")
	select {
	case <-time.After(time.Millisecond):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return chat.Parse([]byte(s.history), []byte(`{"surfaces":[]`+runningOf(s.history)+`}`))
}

// runningOf lets the cards name the same run as the messages.
func runningOf(history string) string {
	if i := strings.Index(history, `,"running":{`); i >= 0 {
		return history[i : i+strings.Index(history[i:], "}")+1]
	}
	return ""
}

func next(list *[]func() (Events, error)) func() (Events, error) {
	if len(*list) == 0 {
		return nil
	}
	fn := (*list)[0]
	if len(*list) > 1 {
		*list = (*list)[1:]
	}
	return fn
}

func (s *server) Attach(context.Context, chat.Thread) (Events, error) {
	s.note("attach")
	s.mu.Lock()
	fn := next(&s.attach)
	s.mu.Unlock()
	if fn == nil {
		return nil, nil
	}
	return fn()
}

func (s *server) Start(ctx context.Context, _ chat.Thread, turn chat.Turn) (Events, error) {
	s.note("start")
	s.mu.Lock()
	s.turns = append(s.turns, turn)
	fn := next(&s.start)
	s.mu.Unlock()
	time.Sleep(time.Millisecond)
	if ctx.Err() != nil {
		s.t.Error("the turn was called off")
	}
	return fn()
}

func (s *server) Stop(context.Context, chat.Thread) (bool, error) {
	s.note("stop")
	time.Sleep(time.Millisecond)
	s.mu.Lock()
	fn := s.stop
	s.mu.Unlock()
	return fn()
}

// wire is a stream that a test writes. Its channels are made when it is
// first used, since they have to belong to the bubble of the test.
type wire struct {
	first  []string
	ends   bool
	events chan string
	closed chan struct{}
	make   sync.Once
	once   sync.Once
}

func newWire(events ...string) *wire { return &wire{first: events} }

func (w *wire) init() {
	w.make.Do(func() {
		w.events, w.closed = make(chan string, 2000), make(chan struct{})
		for _, e := range w.first {
			w.events <- e
		}
		if w.ends {
			close(w.events)
		}
	})
}

func (w *wire) send(events ...string) {
	w.init()
	for _, e := range events {
		w.events <- e
	}
}

// end is the end of the stream after what was written.
func (w *wire) end() {
	w.init()
	close(w.events)
}

func (w *wire) Next() (chat.Event, error) {
	select {
	case raw, ok := <-w.events:
		if !ok {
			return chat.Event{}, io.EOF
		}
		if raw == "broken" {
			return chat.Event{}, &authapi.Error{Kind: authapi.KindNetwork, Err: errors.New("lost")}
		}
		var head struct{ Type, Name string }
		_ = json.Unmarshal([]byte(raw), &head)
		return chat.Event{Type: head.Type, Name: head.Name, Raw: json.RawMessage(raw)}, nil
	case <-w.closed:
		return chat.Event{}, errors.New("closed")
	}
}

func (w *wire) Close() error { w.init(); w.once.Do(func() { close(w.closed) }); return nil }

func (w *wire) isClosed() bool {
	w.init()
	select {
	case <-w.closed:
		return true
	default:
		return false
	}
}

func (w *wire) open() (Events, error) { w.init(); return w, nil }

func none() (Events, error) { return nil, nil }

func fails(err error) func() (Events, error) {
	return func() (Events, error) { return nil, err }
}

// window is an Observer.
type window struct {
	mu   sync.Mutex
	log  []string
	seen []State
	back chat.Turn // the last that was returned
}

func (w *window) add(format string, args ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.log = append(w.log, fmt.Sprintf(format, args...))
}

func (w *window) Changed(s State) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seen = append(w.seen, s)
}

func (w *window) Returned(turn chat.Turn, why error) {
	var e *chat.SendError
	w.mu.Lock()
	w.back = turn
	w.mu.Unlock()
	w.add("returned %s %v", turn.Text, errors.As(why, &e) && e.Unknown)
}
func (w *window) Found(turn chat.Turn) { w.add("found %s", turn.Text) }
func (w *window) Began(turn chat.Turn) { w.add("began") }
func (w *window) Ended(e chat.End) {
	w.add("ended %s", map[chat.End]string{chat.Finished: "well", chat.Failed: "failed", chat.Stopped: "stopped"}[e])
}

func (w *window) heard() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.log, ", ")
}

// lookAt is the conversation in one line, as the window has it now.
func (w *window) lookAt() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.seen) == 0 {
		return ""
	}
	s := w.seen[len(w.seen)-1]
	out := []string{map[Phase]string{Idle: "idle", Sending: "sending", Replying: "replying", Waiting: "waiting"}[s.Phase]}
	if s.Reading {
		out = append(out, "reading")
	}
	if s.Stopping {
		out = append(out, "stopping")
	}
	if s.Err != nil {
		out = append(out, "error")
	}
	if s.StopErr != nil {
		out = append(out, "not stopped")
	}
	line := strings.Join(out, "+") + ":"
	if s.Conversation == nil {
		return line + " nothing"
	}
	for _, m := range s.Conversation.Messages {
		who := " <"
		if m.Role == chat.RoleUser {
			who = " >"
		}
		if m.Unsaved {
			who = " ?"
		}
		for _, p := range m.Parts {
			if t, ok := p.(chat.Text); ok {
				line += who + string(t)
			}
		}
	}
	if r := s.Conversation.LastRun; r != nil {
		line += " !" + r.Error
		if r.Stopped {
			line += "stopped"
		}
	}
	return line
}

const (
	started  = `{"type":"RUN_STARTED","runId":"r"}`
	state    = `{"type":"STATE_SNAPSHOT","snapshot":{}}`
	finished = `{"type":"RUN_FINISHED","outcome":{"type":"success"}}`
	fallback = `{"type":"CUSTOM","name":"butter.fallback","value":{"reason":"truncated"}}`
	stopped  = `{"type":"RUN_ERROR","code":"stopped","message":"stopped by user"}`
	refused  = `{"type":"RUN_ERROR","code":"quota_exceeded","message":"limit reached"}`
)

func says(text string) string {
	return fmt.Sprintf(`{"type":"TEXT_MESSAGE_CONTENT","delta":%q}`, text)
}

// has is a history: turns of the user begin with ">".
func has(more string, turns ...string) string {
	var out []map[string]string
	for i, t := range turns {
		m := map[string]string{"id": fmt.Sprint("h", i), "role": "assistant", "content": t}
		if text, ok := strings.CutPrefix(t, ">"); ok {
			m["role"], m["content"] = "user", text
		}
		out = append(out, m)
	}
	raw, _ := json.Marshal(out)
	if out == nil {
		raw = []byte("[]")
	}
	return `{"messages":` + string(raw) + more + `}`
}

const running = `,"running":{"runId":"r","invocationId":"i"}`

var (
	network = &authapi.Error{Kind: authapi.KindNetwork, Err: errors.New("no network")}
	busy    = &chat.SendError{Status: http.StatusConflict, Err: errors.New("busy")}
	lost    = &chat.SendError{Unknown: true, Err: network}
	notNow  = &chat.SendError{Status: http.StatusServiceUnavailable, Err: errors.New("not ready")}
	ran     = &chat.SendError{Status: http.StatusConflict, Code: "run_exists", Err: errors.New("ran")}
)

// scene is one conversation with its server and window.
type scene struct {
	*testing.T
	*server
	window
	session *Session
}

// play runs fn with an open conversation that has history, in a bubble with
// a clock of its own.
func scenario(t *testing.T, history string, prepare func(*scene), fn func(*scene)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		sc := &scene{T: t, server: &server{t: t, history: history}}
		if prepare != nil {
			prepare(sc)
		}
		sc.session = Open(sc.server, thread, &sc.window)
		synctest.Wait()
		time.Sleep(2 * time.Millisecond)
		synctest.Wait()
		fn(sc)
		sc.session.Close()
		for _, fn := range append(sc.attach, sc.start...) { // what is still open
			if fn != nil {
				if e, _ := fn(); e != nil {
					_ = e.Close()
				}
			}
		}
	})
}

func (sc *scene) after(d time.Duration, want string) {
	sc.Helper()
	time.Sleep(d)
	synctest.Wait()
	if got := sc.lookAt(); got != want {
		sc.Errorf("after %v\n got %s\nwant %s", d, got, want)
	}
}

func (sc *scene) heardOnly(want string) {
	sc.Helper()
	if got := sc.heard(); got != want {
		sc.Errorf("heard %q, want %q", got, want)
	}
}

func (sc *scene) asked(what string, want int) {
	sc.Helper()
	if got := sc.count(what); got != want {
		sc.Errorf("%d times %s, want %d", got, what, want)
	}
}

func hi(id string) chat.Turn { return chat.Turn{RunID: id, Text: "hi"} }

func TestSendAndFollow(t *testing.T) {
	w := newWire()
	scenario(t, has("", ">a", "b"), func(sc *scene) { sc.start = append(sc.start, w.open) }, func(sc *scene) {
		sc.after(0, "idle: >a <b")
		if !sc.session.Send(hi("r")) || sc.session.Send(hi("r2")) {
			t.Error("one turn at a time")
		}
		synctest.Wait()
		sc.after(0, "sending: >a <b >hi")
		sc.after(time.Millisecond, "sending: >a <b >hi") // it can still be refused
		sc.heardOnly("")
		w.send(started, state, says("He"))
		sc.after(frame, "replying: >a <b >hi <He")
		sc.heardOnly("began")
		w.send(says("llo"), finished)
		// The server lets go of the conversation with the end of the stream.
		sc.after(time.Second, "replying: >a <b >hi <Hello")
		sc.set(has("", ">a", "b", ">hi", "Hello"), nil)
		w.end()
		sc.after(2*time.Millisecond, "idle: >a <b >hi <Hello")
		sc.heardOnly("began, ended well")
		sc.asked("start", 1)
		sc.asked("attach", 0)
		sc.asked("read", 2)
		if !w.isClosed() {
			t.Error("the stream is still open")
		}
	})
}

// The final reading is not needed to go on.
func TestTheEndWithoutAReading(t *testing.T) {
	w := newWire(started, state, says("Hello"), finished)
	w.ends = true
	scenario(t, has("", ">a", "b"), func(sc *scene) { sc.start = append(sc.start, w.open) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set("", network)
		sc.after(10*time.Millisecond, "idle: >a <b >hi <Hello")
		sc.after(time.Minute, "idle+error: >a <b >hi <Hello")
		sc.asked("read", 1+readings)
		if !sc.session.State().CanSend() {
			t.Error("cannot go on")
		}
	})
}

func TestTheStreamBreaksOff(t *testing.T) {
	first, second := newWire(started, state, says("Hel"), "broken"), newWire()
	scenario(t, has("", ">a"), func(sc *scene) {
		sc.start = append(sc.start, first.open)
		sc.attach = append(sc.attach, second.open)
	}, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set(has(running, ">a", ">hi"), nil)
		sc.after(10*time.Millisecond, "replying: >a >hi <Hel")
		// The replay begins anew, and nothing shows twice.
		second.send(started, state, says("Hel"), says("lo"))
		sc.after(replay, "replying: >a >hi <Hello")
		sc.asked("attach", 1)
		// It breaks off again: no third attempt.
		second.send("broken")
		sc.after(2*time.Millisecond, "waiting: >a >hi <Hello")
		sc.after(time.Second, "waiting: >a >hi <Hello")
		sc.set(has("", ">a", ">hi", "Hello there"), nil)
		sc.after(5*time.Second, "idle: >a >hi <Hello there")
		sc.asked("start", 1)
		sc.asked("attach", 1)
		sc.heardOnly("began, ended well")
	})
}

// A network that is gone for a while costs nothing.
func TestTheNetworkIsGone(t *testing.T) {
	w := newWire(started, state, says("Hel"), "broken")
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, w.open) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set("", network)
		sc.after(time.Minute, "replying+error: >a >hi <Hel")
		sc.set(has("", ">a", ">hi", "Hello"), nil)
		sc.after(6*time.Second, "idle: >a >hi <Hello")
		sc.asked("start", 1)
	})
}

func TestARunThatCannotBeFollowed(t *testing.T) {
	w := newWire(started, state, says("long"), fallback)
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, w.open) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set(has(running, ">a", ">hi"), nil)
		sc.after(time.Second, "waiting: >a >hi <long")
		sc.session.Refresh() // also not anew
		sc.after(time.Second, "waiting: >a >hi <long")
		sc.asked("attach", 0)
		reads := sc.count("read")
		sc.after(time.Minute, "waiting: >a >hi <long")
		if n := sc.count("read") - reads; n < 11 || n > 14 {
			t.Errorf("%d readings in a minute", n)
		}
		sc.set(has("", ">a", ">hi", "longer"), nil)
		sc.after(5*time.Second, "idle: >a >hi <longer")
		// The next run is followed again.
		sc.attach = append(sc.attach, none)
		sc.set(has(strings.Replace(running, `"r"`, `"r2"`, 1), ">a", ">hi", "longer", ">more"), nil)
		sc.session.Refresh()
		sc.after(time.Second, "waiting: >a >hi <longer >more")
		sc.asked("attach", 1)
	})
}

func TestOpenWhileARunGoesOn(t *testing.T) {
	w := newWire(started, state, says("so far"))
	scenario(t, has(running, ">a"), func(sc *scene) { sc.attach = append(sc.attach, w.open) }, func(sc *scene) {
		sc.after(replay, "replying: >a <so far")
		if sc.session.Send(hi("x")) {
			t.Error("sent during a run")
		}
		sc.set(has("", ">a", "so far, so good"), nil)
		w.send(says(", so good"), finished)
		sc.after(5*time.Millisecond, "idle: >a <so far, so good")
		sc.heardOnly("ended well")
		sc.asked("start", 0)
	})
}

func TestAttachingIsNotPossible(t *testing.T) {
	other := newWire(strings.Replace(started, `"r"`, `"another"`, 1), says("not mine"))
	for name, attach := range map[string]func() (Events, error){"no run": none, "fails": fails(network), "another run": other.open} {
		t.Run(name, func(t *testing.T) {
			scenario(t, has(running, ">a"), func(sc *scene) { sc.attach = append(sc.attach, attach) }, func(sc *scene) {
				sc.after(500*time.Millisecond, "waiting: >a")
				sc.set(has(`,"lastRun":{"status":"failed","error":"boom","input":"a"}`, ">a"), nil)
				sc.after(5*time.Second, "idle: >a !boom")
				sc.asked("attach", 1)
				sc.heardOnly("ended failed")
			})
		})
	}
}

// A run that only the cards name began after the messages were read.
func TestARunWhoseTurnIsMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc := &scene{T: t, server: &server{t: t, history: has("", ">a")}}
		s := newSession(unplaced{sc.server}, thread, &sc.window)
		s.Refresh()
		sc.after(500*time.Millisecond, "waiting: >a")
		sc.asked("attach", 0)
		s.Close()
	})
}

type unplaced struct{ *server }

func (u unplaced) Read(context.Context, chat.Thread) (*chat.Conversation, error) {
	return chat.Parse([]byte(u.history), []byte(`{"surfaces":[]`+running+`}`))
}

func TestStop(t *testing.T) {
	yes := func() (bool, error) { return true, nil }
	for name, tt := range map[string]struct {
		stop  func() (bool, error)
		then  func(*scene, *wire)
		soon  string
		later string
		heard string
	}{
		"accepted": {yes, func(sc *scene, w *wire) {
			sc.set(has(`,"lastRun":{"status":"cancelled","input":"hi"}`, ">a", ">hi"), nil)
			w.send(stopped)
			w.end()
		}, "replying+stopping: >a >hi <Hel", "idle: >a >hi ?Hel !stopped", "began, ended stopped"},
		"accepted, and no end is heard": {yes, func(sc *scene, _ *wire) {
			sc.set(has(`,"lastRun":{"status":"cancelled","input":"hi"}`, ">a", ">hi"), nil)
		}, "replying+stopping: >a >hi <Hel", "idle: >a >hi ?Hel !stopped", "began, ended stopped"},
		"it had ended": {func() (bool, error) { return false, nil }, func(sc *scene, _ *wire) {},
			"idle: >a >hi <Hello", "idle: >a >hi <Hello", "began, ended well"},
		"refused": {func() (bool, error) { return false, network }, func(sc *scene, w *wire) { w.send(says("lo")) },
			"replying+not stopped: >a >hi <Hel", "replying+not stopped: >a >hi <Hello", "began"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWire(started, state, says("Hel"))
			scenario(t, has("", ">a"), func(sc *scene) {
				sc.start = append(sc.start, w.open)
				sc.stop = tt.stop
			}, func(sc *scene) {
				sc.session.Stop() // nothing goes on
				sc.session.Send(hi("r"))
				synctest.Wait()
				sc.session.Stop() // nor yet
				sc.after(time.Second, "replying: >a >hi <Hel")
				sc.set(has("", ">a", ">hi", "Hello"), nil)
				sc.session.Stop()
				sc.session.Stop()
				sc.after(10*time.Millisecond, tt.soon)
				tt.then(sc, w)
				sc.after(6*time.Second, tt.later)
				sc.heardOnly(tt.heard)
				sc.asked("stop", 1)
			})
		})
	}
}

// Stopping while polling does not wait for the next turn to ask.
func TestStopWhileWaiting(t *testing.T) {
	scenario(t, has(running, ">a"), func(sc *scene) {
		sc.stop = func() (bool, error) {
			sc.set(has(`,"lastRun":{"status":"cancelled","input":"a"}`, ">a"), nil)
			return true, nil
		}
	}, func(sc *scene) {
		sc.after(10*time.Second, "waiting: >a")
		sc.session.Stop()
		sc.after(5*time.Millisecond, "idle: >a !stopped")
	})
}

func TestATurnThatIsNotTaken(t *testing.T) {
	limit := newWire(started, refused)
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(notNow), limit.open) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(5*time.Millisecond, "idle: >a")
		sc.heardOnly("returned hi false")
		sc.session.Send(hi("r"))
		sc.after(5*time.Millisecond, "idle: >a")
		sc.heardOnly("returned hi false, returned hi false")
		sc.asked("start", 2)
	})
}

// Without a connection there is nothing to read either, and no second error.
func TestSendingWithoutAConnection(t *testing.T) {
	scenario(t, has("", ">a"), func(sc *scene) {
		sc.start = append(sc.start, fails(&chat.SendError{Err: network}))
	}, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set("", network)
		sc.after(time.Second, "idle: >a")
		sc.heardOnly("returned hi false")
		sc.asked("read", 1)
	})
}

func TestABusyConversation(t *testing.T) {
	// Held by a run that has just ended: the same turn goes again.
	w := newWire(started, state, says("ok"), finished)
	w.ends = true
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(busy), fails(busy), w.open) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(5*time.Second, "idle: >a")
		sc.asked("start", 3)
		if sc.turns[2].RunID != "r" {
			t.Error("another run")
		}
		sc.heardOnly("began, ended well")
	})
	// By one from elsewhere: the turn comes back, and that run is followed.
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(busy)) }, func(sc *scene) {
		sc.set(has(running, ">a", ">from the phone"), nil)
		sc.session.Send(hi("mine"))
		sc.after(time.Second, "waiting: >a >from the phone")
		sc.heardOnly("returned hi false")
		sc.asked("start", 1)
	})
}

// A turn that may have arrived is looked for, and never sent again.
func TestATurnWithoutAnAnswer(t *testing.T) {
	run := newWire(started, state, says("Hello"))
	scenario(t, has("", ">a"), func(sc *scene) {
		sc.start, sc.attach = append(sc.start, fails(lost)), append(sc.attach, run.open)
	}, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set(has(running, ">a", ">hi"), nil)
		sc.after(time.Second, "replying: >a >hi <Hello")
		sc.heardOnly("began")
		sc.asked("start", 1)
	})
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost)) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set(has("", ">a", ">hi", "done"), nil)
		sc.after(time.Second, "idle: >a >hi <done")
		sc.heardOnly("began, ended well")
	})
	// Not there: the user has it back, and decides.
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost), fails(ran)) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle: >a")
		sc.heardOnly("returned hi true")
		sc.asked("start", 1)
		// It was only late.
		sc.set(has("", ">a", ">hi", "done"), nil)
		sc.session.Refresh()
		sc.after(time.Second, "idle: >a >hi <done")
		sc.heardOnly("returned hi true, found hi")
	})
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost), fails(ran)) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set("", network)
		sc.after(time.Second, "idle+error: >a")
		sc.heardOnly("returned hi true")
		// Sent again under the same name, and it had arrived.
		sc.set(has("", ">a", ">hi", "done"), nil)
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle: >a >hi <done")
		sc.heardOnly("returned hi true, began, ended well")
	})
}

// The stream opened, and broke off before it said whether the run began.
func TestAStreamWithoutABeginning(t *testing.T) {
	for _, arrived := range []bool{true, false} {
		w := newWire("broken")
		scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, w.open) }, func(sc *scene) {
			sc.session.Send(hi("r"))
			if arrived {
				sc.set(has("", ">a", ">hi", "done"), nil)
				sc.after(time.Second, "idle: >a >hi <done")
				sc.heardOnly("began, ended well")
				return
			}
			sc.after(time.Second, "idle: >a")
			sc.heardOnly("returned hi true")
		})
	}
}

func TestANewConversation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limit, w := newWire(started, refused), newWire(started, state, says("Hello"), finished)
		w.ends = true
		sc := &scene{T: t, server: &server{t: t, history: has("")}}
		sc.start = append(sc.start, limit.open, w.open)
		sc.session = New(sc.server, thread, &sc.window)
		sc.session.Refresh()
		synctest.Wait()
		sc.asked("read", 0)
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle:")
		sc.heardOnly("returned hi false")
		sc.asked("read", 0) // there is nothing to read yet
		sc.session.Send(hi("r"))
		sc.set(has("", ">hi", "Hello"), nil)
		sc.after(time.Second, "idle: >hi <Hello")
		sc.asked("read", 1)
		sc.session.Close()
	})
}

// Leaving ends the watching and nothing else.
func TestLeaving(t *testing.T) {
	w := newWire(started, state, says("Hel"))
	scenario(t, has("", ">a"), func(sc *scene) {
		sc.start = append(sc.start, w.open)
		sc.stop = func() (bool, error) { t.Error("stopped"); return false, nil }
	}, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(time.Second, "replying: >a >hi <Hel")
		sc.session.Close()
		synctest.Wait()
		if !w.isClosed() {
			t.Error("the stream is still open")
		}
		w.send(says("lo"), finished)
		sc.after(time.Minute, "replying: >a >hi <Hel")
		sc.asked("read", 1)
		if sc.session.Send(hi("x")) {
			t.Error("sent after it was closed")
		}
	})
	// A turn on its way goes on, and comes back if it was not taken.
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(notNow)) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		synctest.Wait()
		sc.session.Close()
		sc.after(time.Second, "sending: >a >hi")
		sc.heardOnly("returned hi false")
		sc.asked("start", 1)
	})
	// What the stream says about it counts as well.
	for heard, events := range map[string][]string{
		"began": {started, state}, "returned hi false": {started, refused}, "returned hi true": {started, "broken"},
	} {
		w := newWire(events...)
		scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, w.open) }, func(sc *scene) {
			sc.session.Send(hi("r"))
			synctest.Wait()
			sc.session.Close()
			sc.after(time.Minute, "sending: >a >hi")
			if sc.heardOnly(heard); !w.isClosed() {
				t.Error("the stream is still open")
			}
		})
	}
	// A stream that says nothing does not stay open for ever.
	w = newWire(started)
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, w.open) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(time.Minute, "idle: >a")
		if sc.heardOnly("returned hi true"); !w.isClosed() {
			t.Error("the stream is still open")
		}
	})
}

// A turn in doubt stays in doubt until the conversation or the server tells.
func TestDoubt(t *testing.T) {
	away := fails(&chat.SendError{Err: network})
	// Sent again without a connection: it may still have arrived before.
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost), away, fails(notNow)) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set("", network)
		sc.after(time.Second, "idle+error: >a")
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle: >a")
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle+error: >a")
		sc.heardOnly("returned hi true, returned hi true, returned hi true")
		sc.set(has("", ">a", ">hi", "done"), nil)
		sc.session.Refresh()
		sc.after(time.Second, "idle: >a >hi <done")
		sc.heardOnly("returned hi true, returned hi true, returned hi true, found hi")
	})
	// Also in a session that has not seen the first attempt.
	again := hi("r")
	again.Before = chat.Blank()
	limit := newWire(started, refused)
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, away, limit.open) }, func(sc *scene) {
		sc.session.Send(again)
		sc.after(time.Second, "idle: >a")
		sc.session.Send(again) // a quota comes after the question whether it ran
		sc.after(time.Second, "idle: >a")
		sc.heardOnly("returned hi true, returned hi false")
	})
	// Sent again while it runs: the conversation is busy with that very turn.
	run := newWire(started, state, says("Hello"))
	scenario(t, has("", ">a"), func(sc *scene) {
		sc.start, sc.attach = append(sc.start, fails(lost), fails(busy)), append(sc.attach, run.open)
	}, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle: >a")
		sc.set(has(running, ">a", ">hi"), nil)
		sc.session.Send(hi("r"))
		sc.after(time.Second, "replying: >a >hi <Hello")
		sc.heardOnly("returned hi true, began")
	})
	// Sent again although it is there, and had failed.
	const failed = `,"lastRun":{"status":"failed","error":"boom","input":"hi"}`
	scenario(t, has(failed, ">a", ">hi"), func(sc *scene) { sc.start = append(sc.start, fails(ran)) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle: >a >hi !boom")
	})
	// Only the run names the turn, which is not stored yet.
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost)) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.set(has(running, ">a"), nil)
		sc.after(900*time.Millisecond, "waiting: >a >hi")
		sc.heardOnly("began")
	})
}

// A doubt outlasts other turns, and the session.
func TestADoubtLasts(t *testing.T) {
	one, two := chat.Turn{RunID: "1", Text: "one"}, chat.Turn{RunID: "2", Text: "two"}
	w := newWire(strings.Replace(started, `"r"`, `"2"`, 1), state, finished)
	w.ends = true
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost), fails(notNow), w.open) }, func(sc *scene) {
		sc.session.Send(one)
		sc.after(time.Second, "idle: >a")
		sc.session.Send(two)
		sc.after(time.Second, "idle: >a")
		sc.session.Send(two)
		sc.set(has("", ">a", ">one", "done", ">two"), nil)
		sc.after(time.Second, "idle: >a >one <done >two")
		sc.heardOnly("returned one true, returned two false, began, ended well, found one")
	})
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost)) }, func(sc *scene) {
		sc.session.Send(one)
		sc.after(time.Second, "idle: >a")
		sc.session.Close()
		sc.set(has("", ">a", ">one", "done"), nil)
		sc.session = Open(sc.server, thread, &sc.window, sc.back)
		sc.after(time.Second, "idle: >a >one <done")
		sc.heardOnly("returned one true, found one")
	})
}

// What is shown stays when the turn cannot be sent again.
func TestSendingAgainGoesNotBackInTime(t *testing.T) {
	scenario(t, has("", ">a"), func(sc *scene) {
		sc.start = append(sc.start, fails(lost), fails(&chat.SendError{Err: network}))
	}, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle: >a")
		sc.set(has("", ">a", "b", ">phone", "c"), nil)
		sc.session.Refresh()
		sc.after(time.Second, "idle: >a <b >phone <c")
		sc.session.Send(sc.back)
		sc.after(time.Second, "idle: >a <b >phone <c")
	})
}

// Busy says that this turn was not taken, whoever said the same.
func TestBusyWithTheSameText(t *testing.T) {
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(busy)) }, func(sc *scene) {
		sc.set(has(running, ">a", ">hi"), nil)
		sc.session.Send(hi("mine"))
		sc.after(900*time.Millisecond, "waiting: >a >hi")
		sc.heardOnly("returned hi false")
	})
}

// A form is looked at after the question whether the turn ran.
func TestAFormSettlesTheDoubt(t *testing.T) {
	answered := &chat.SendError{Status: http.StatusConflict, Code: "form_answered", Err: errors.New("x")}
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost), fails(answered)) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle: >a")
		sc.session.Send(sc.back)
		sc.after(time.Second, "idle: >a")
		sc.heardOnly("returned hi true, returned hi false")
	})
}

// A turn whose run failed before it was stored is only here.
func TestPicturesOfATurnInDoubt(t *testing.T) {
	look := chat.Turn{RunID: "r", Text: "look", Images: []chat.Image{{MIMEType: "image/png", Data: []byte("x")}}}
	restores := func(sc *scene, text string) {
		sc.Helper()
		if got, ok := sc.session.State().Conversation.Restorable(); !ok || got.Text != text || len(got.Images) != 1 {
			sc.Errorf("restores %q with %d pictures", got.Text, len(got.Images))
		}
	}
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost)) }, func(sc *scene) {
		sc.session.Send(look)
		sc.after(time.Second, "idle: >a")
		sc.set(has(`,"lastRun":{"status":"failed","error":"boom","input":"look"}`, ">a"), nil)
		sc.session.Refresh()
		sc.after(time.Second, "idle: >a ?look !boom")
		sc.heardOnly("returned look true, found look")
		restores(sc, "look")
	})
	const failed = `,"lastRun":{"status":"failed","error":"boom","input":"look"}`
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost)) }, func(sc *scene) {
		sc.session.Send(look)
		sc.after(time.Second, "idle: >a")
		sc.session.Close()
		sc.set(has(failed, ">a"), nil)
		sc.session = Open(sc.server, thread, &sc.window, sc.back)
		sc.after(time.Second, "idle: >a ?look !boom")
		restores(sc, "look")
	})
	scenario(t, has(strings.Replace(failed, "look", "a", 1), ">a"), func(sc *scene) {
		sc.start = append(sc.start, fails(lost), fails(ran))
	}, func(sc *scene) {
		sc.session.Send(look)
		sc.after(time.Second, "idle: >a !boom")
		sc.set(has(failed, ">a"), nil)
		sc.session.Send(sc.back)
		sc.after(time.Second, "idle: >a ?look !boom")
		restores(sc, "look")
	})
	look.Text = ""
	// The run that failed was of an answer, for which the server notes nothing.
	other := newWire(strings.Replace(started, `"r"`, `"B"`, 1), state, says("half a rep"), `{"type":"RUN_ERROR","message":"boom"}`)
	other.ends = true
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost), other.open) }, func(sc *scene) {
		sc.session.Send(look)
		sc.after(time.Second, "idle: >a")
		sc.session.Send(chat.Turn{RunID: "B", Text: "yes", Answer: &chat.Answer{QuestionID: "q"}})
		sc.set(has(`,"lastRun":{"status":"failed","error":"boom","input":""}`, ">a", ">yes"), nil)
		sc.after(time.Second, "idle: >a >yes ?half a rep !boom")
		if got, ok := sc.session.State().Conversation.Restorable(); ok {
			t.Errorf("restores %+v", got)
		}
	})
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost), fails(ran)) }, func(sc *scene) {
		sc.session.Send(look)
		sc.after(time.Second, "idle: >a")
		sc.set(has(`,"lastRun":{"status":"failed","error":"boom","input":""}`, ">a"), nil)
		sc.session.Send(sc.back)
		sc.after(time.Second, "idle: >a !boom")
		restores(sc, "")
	})
}

func picture(id, text, data string) chat.Turn {
	return chat.Turn{RunID: id, Text: text, Images: []chat.Image{{MIMEType: "image/png", Data: []byte(data)}}}
}

// Another picture is another turn, however little it says.
func TestAnotherPictureIsAnotherTurn(t *testing.T) {
	const b = "\x89PNG\r\n\x1a\nB"
	history := `{"messages":[{"id":"h0","role":"user","content":"a"},{"id":"h1","role":"user","content":[{"type":"image","source":{"type":"data","value":"` +
		base64.StdEncoding.EncodeToString([]byte(b)) + `"}}]},{"id":"h2","role":"assistant","content":"B it is"}]}`
	w := newWire(strings.Replace(started, `"r"`, `"B"`, 1), state, says("B it is"), finished)
	w.ends = true
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost), w.open) }, func(sc *scene) {
		sc.session.Send(picture("A", "", "\x89PNG\r\n\x1a\nA"))
		sc.after(time.Second, "idle: >a")
		sc.session.Send(picture("B", "", b))
		sc.set(history, nil)
		sc.after(time.Second, "idle: >a <B it is")
		sc.heardOnly("returned  true, began, ended well")
	})
}

// Two turns that say the same need two of the server's.
func TestTwoDoubtsOfTheSameText(t *testing.T) {
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost)) }, func(sc *scene) {
		sc.session.Send(hi("1"))
		sc.after(time.Second, "idle: >a")
		sc.session.Send(hi("2"))
		sc.after(time.Second, "idle: >a")
		sc.set(has("", ">a", ">hi", "ho"), nil)
		sc.session.Refresh()
		sc.after(time.Second, "idle: >a >hi <ho")
		sc.heardOnly("returned hi true, returned hi true, found hi")
	})
}

// A turn in doubt that is found running shows before the server stored it.
func TestADoubtThatRuns(t *testing.T) {
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, fails(lost)) }, func(sc *scene) {
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle: >a")
		sc.set(has(running, ">a"), nil)
		sc.session.Refresh()
		sc.after(900*time.Millisecond, "waiting: >a >hi")
		sc.heardOnly("returned hi true, found hi")
	})
}

// The first turn of a conversation is looked for as well.
func TestDoubtInANewConversation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc := &scene{T: t, server: &server{t: t, err: network}}
		sc.start = append(sc.start, fails(lost))
		sc.session = New(sc.server, thread, &sc.window)
		sc.session.Send(hi("r"))
		sc.after(time.Second, "idle+error:")
		sc.set(has(""), nil)
		sc.session.Refresh()
		sc.after(time.Second, "idle:")
		sc.set(has("", ">hi", "done"), nil)
		sc.session.Refresh()
		sc.after(time.Second, "idle: >hi <done")
		sc.heardOnly("returned hi true, began, found hi")
		sc.session.Close()
	})
}

// A Stop names no run, so it must not reach the one after.
func TestALateStop(t *testing.T) {
	first := newWire(started, state, says("x"))
	var end error
	scenario(t, has("", ">a"), func(sc *scene) { sc.start = append(sc.start, first.open) }, func(sc *scene) {
		sc.session.api = slowStop{sc.server, &end}
		sc.session.Send(hi("r"))
		sc.after(time.Second, "replying: >a >hi <x")
		sc.session.Stop()
		first.send(finished)
		first.end()
		sc.set(has("", ">a", ">hi", "x"), nil)
		sc.after(time.Second, "idle: >a >hi <x")
		if end == nil {
			t.Error("the Stop is still on its way")
		}
	})
	// A refresh in between does not hide that it failed.
	second := newWire(started, state, says("x"))
	scenario(t, has("", ">a"), func(sc *scene) {
		sc.start, sc.attach = append(sc.start, second.open), append(sc.attach, none)
	}, func(sc *scene) {
		sc.stop = func() (bool, error) { time.Sleep(time.Second); return false, network }
		sc.session.Send(hi("r"))
		sc.after(100*time.Millisecond, "replying: >a >hi <x")
		sc.set(has(running, ">a", ">hi"), nil)
		sc.session.Stop()
		sc.session.Refresh()
		sc.after(500*time.Millisecond, "waiting+stopping: >a >hi <x")
		sc.after(time.Second, "waiting+not stopped: >a >hi <x")
	})
}

type slowStop struct {
	*server
	end *error
}

func (s slowStop) Stop(ctx context.Context, _ chat.Thread) (bool, error) {
	select {
	case <-ctx.Done():
		*s.end = ctx.Err()
		return false, ctx.Err()
	case <-time.After(time.Minute):
		return true, nil
	}
}

// What can pass is waited out, whatever it is.
func TestPollingGetsOverFailures(t *testing.T) {
	for _, kind := range []authapi.Kind{authapi.KindNetwork, authapi.KindTimeout, authapi.KindUnavailable, authapi.KindServer} {
		scenario(t, has(running, ">a"), nil, func(sc *scene) {
			sc.set("", &authapi.Error{Kind: kind, Err: errors.New("x")})
			sc.after(time.Minute, "waiting+error: >a")
			sc.set(has("", ">a", "done"), nil)
			sc.after(6*time.Second, "idle: >a <done")
		})
	}
}

// Refreshing during a run attaches anew, as after the Mac slept.
func TestRefreshDuringARun(t *testing.T) {
	first, second := newWire(started, state, says("Hel")), newWire(started, state, says("Hello"))
	scenario(t, has("", ">a"), func(sc *scene) {
		sc.start, sc.attach = append(sc.start, first.open), append(sc.attach, second.open)
	}, func(sc *scene) {
		sc.session.Send(hi("r"))
		synctest.Wait()
		sc.session.Refresh() // the turn is on its way
		sc.after(time.Second, "replying: >a >hi <Hel")
		sc.set(has(running, ">a", ">hi"), nil)
		sc.session.Refresh()
		synctest.Wait()
		sc.after(0, "replying+reading: >a >hi <Hel")
		sc.after(time.Second, "replying: >a >hi <Hello")
		if !first.isClosed() {
			t.Error("the first stream is still open")
		}
	})
}

// Many events make few changes of the window.
func TestALongReplyIsShownNowAndThen(t *testing.T) {
	w := newWire(started, state)
	scenario(t, has(""), func(sc *scene) { sc.start = append(sc.start, w.open) }, func(sc *scene) {
		before := len(sc.seen)
		sc.session.Send(hi("r"))
		for range 1000 {
			w.send(says("x"))
			time.Sleep(time.Millisecond)
		}
		sc.after(time.Second, "replying: >hi <"+strings.Repeat("x", 1000))
		if n := len(sc.seen) - before; n > 1000/int(frame.Milliseconds())+5 {
			t.Errorf("%d changes", n)
		}
	})
}

func TestReadingFails(t *testing.T) {
	scenario(t, "", func(sc *scene) { sc.err = network }, func(sc *scene) {
		sc.after(time.Minute, "idle+error: nothing")
		sc.asked("read", 1)
		if sc.session.Send(hi("r")) {
			t.Error("sent in a conversation that nobody has seen")
		}
		sc.set(has("", ">a"), nil)
		sc.session.Refresh()
		sc.after(time.Second, "idle: >a")
	})
	// What will not change is not waited for.
	scenario(t, has(running, ">a"), nil, func(sc *scene) {
		sc.set("", authapi.StatusError("messages", http.StatusNotFound))
		sc.after(5*time.Second, "idle+error: >a")
	})
}
