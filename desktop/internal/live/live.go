// Package live keeps one conversation up to date while it is open: it reads
// it, sends turns, follows the runs and waits for those that cannot be
// followed (ADR-0016).
//
// A run belongs to the server. Leaving a conversation, a lost connection and
// quitting only end the watching. Nothing is ever sent twice by itself,
// unless the server said that it did not take it.
package live

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/chat"
)

// Phase is what goes on in a conversation.
type Phase int

const (
	// Idle is a conversation in which no run goes on, as far as is known.
	Idle Phase = iota
	// Sending is a turn on its way: the server has not answered yet.
	Sending
	// Replying is a run that is followed.
	Replying
	// Waiting is a run that goes on and cannot be followed. The
	// conversation is read until it has ended.
	Waiting
)

// State is what the window shows.
type State struct {
	// Conversation is nil until it was read.
	Conversation *chat.Conversation
	Phase        Phase
	// Reading is whether the conversation is being read because of Open or
	// Refresh.
	Reading bool
	// Stopping is whether the run was asked to stop, and has not ended yet.
	Stopping bool
	// Err is why the conversation could not be read.
	Err error
	// StopErr is why the run could not be stopped.
	StopErr error
}

// CanSend reports whether Send takes a turn.
func (s State) CanSend() bool { return s.Phase == Idle && s.Conversation != nil }

// Limit is a turn that the server refused because of a quota. Its text is
// the server's.
type Limit struct{ Text string }

func (l *Limit) Error() string { return l.Text }

// Observer hears of what happens. Its methods run on background goroutines;
// Changed never runs twice at the same time.
type Observer interface {
	Changed(State)
	// Returned hands back a turn that did not run. why is a *Limit or a
	// *chat.SendError, whose Unknown says that it may have run after all;
	// sending it again under the same RunID is safe. It is also called
	// after Close.
	Returned(turn chat.Turn, why error)
	// Found takes back a Returned with Unknown: the turn had arrived.
	Found(turn chat.Turn)
	// Began is called when a turn was accepted.
	Began(turn chat.Turn)
	// Ended is called when a run that was going on has ended.
	Ended(chat.End)
}

// Events is the stream of a run; *chat.Stream is one.
type Events interface {
	// Next returns io.EOF after the last event.
	Next() (chat.Event, error)
	Close() error
}

// API is the server.
type API interface {
	Read(context.Context, chat.Thread) (*chat.Conversation, error)
	// Attach returns nil if there is no run to follow.
	Attach(context.Context, chat.Thread) (Events, error)
	// Start fails with a *chat.SendError.
	Start(context.Context, chat.Thread, chat.Turn) (Events, error)
	Stop(context.Context, chat.Thread) (bool, error)
}

// Client makes an API of a chat.Client.
func Client(c *chat.Client) API { return client{c} }

type client struct{ *chat.Client }

func (c client) Attach(ctx context.Context, t chat.Thread) (Events, error) {
	s, err := c.Client.Attach(ctx, t)
	if s == nil {
		return nil, err
	}
	return s, err
}

func (c client) Start(ctx context.Context, t chat.Thread, turn chat.Turn) (Events, error) {
	s, err := c.Client.Start(ctx, t, turn)
	if s == nil {
		return nil, err
	}
	return s, err
}

const (
	// frame is how often a growing reply is shown.
	frame = 40 * time.Millisecond
	// replay is how long a run that is attached to may take to get to
	// where it is now, before it replaces what was shown of it.
	replay = 150 * time.Millisecond
	// release is how long to wait for the end of a stream after that of
	// its run: only then does the server take the next turn.
	release = 10 * time.Second
	// stopLimit is how long a run that was stopped may take to say so.
	stopLimit = 5 * time.Second
	// readings is how often reading is tried before the failure is shown.
	readings = 3
	// busyTries is how often a turn is sent again that was refused because
	// of a run that has ended.
	busyTries = 5
	// busyPause is how long to wait before the second try; it grows.
	busyPause = 400 * time.Millisecond
)

// Session is one conversation that is open. Its methods do not wait for
// the server.
type Session struct {
	api    API
	thread chat.Thread
	on     Observer

	// showing is held while Changed runs, to keep the states in order.
	showing sync.Mutex

	mu    sync.Mutex
	state State
	// base is the conversation without the reply of the run that goes on.
	base *chat.Conversation
	// reply is what was last seen of a run.
	reply *chat.Reply
	// fresh is a conversation that the server does not have yet.
	fresh bool
	// runID is the run that goes on.
	runID string
	// doubt is a turn that was returned as Unknown.
	doubt *sent
	// lost has the runs that the server cannot follow to their end.
	lost map[string]bool
	// task is what is being done.
	task   *task
	closed bool
}

type sent struct {
	turn   chat.Turn
	before *chat.Conversation
	// began is whether the server has taken it.
	began bool
}

var errBroken = errors.New("live: the stream broke off")

// task is one thing that is being done. The next one ends it.
type task struct {
	s   *Session
	ctx context.Context
	end context.CancelFunc
	// hurry ends the pause between two readings.
	hurry chan struct{}
	// cut ends the stream that is being followed, nil without one.
	cut func()
	// spent has the runs that were attached to. One attempt is enough.
	spent map[string]bool
}

// Open opens conversation t and reads it.
func Open(api API, t chat.Thread, on Observer) *Session {
	s := &Session{api: api, thread: t, on: on, lost: map[string]bool{}}
	s.Refresh()
	return s
}

// New opens a conversation that does not exist yet: the first turn makes it.
func New(api API, t chat.Thread, on Observer) *Session {
	s := &Session{api: api, thread: t, on: on, lost: map[string]bool{}, fresh: true, base: chat.Blank()}
	s.state.Conversation = s.base
	return s
}

// State returns the state as it is now.
func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// begin makes fn what is being done. The caller holds mu.
func (s *Session) begin(fn func(*task)) {
	if s.task != nil {
		s.task.end()
	}
	ctx, end := context.WithCancel(context.Background())
	t := &task{s: s, ctx: ctx, end: end, hurry: make(chan struct{}, 1), spent: map[string]bool{}}
	s.task, s.state.Stopping, s.state.StopErr = t, false, nil
	go func() {
		defer end()
		s.show()
		fn(t)
	}()
}

// Refresh reads the conversation again, and attaches anew to the run that
// goes on. It does nothing while a turn is being sent, nor in a
// conversation that does not exist yet.
func (s *Session) Refresh() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.fresh || s.state.Phase == Sending {
		return
	}
	s.state.Reading = true
	s.begin(func(t *task) { t.follow(nil, nil) })
}

// Send sends turn. It reports false, and does nothing, if the conversation
// does not take one now.
func (s *Session) Send(turn chat.Turn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.state.CanSend() {
		return false
	}
	before := s.state.Conversation
	s.base, s.reply, s.doubt, s.runID = before.WithTurn(turn), nil, nil, turn.RunID
	s.state = State{Conversation: s.base, Phase: Sending}
	s.begin(func(t *task) { t.send(sent{turn: turn, before: before}) })
	return true
}

// Stop asks the server to stop the run.
func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.task
	if s.closed || s.state.Stopping || (s.state.Phase != Replying && s.state.Phase != Waiting) {
		return
	}
	s.state.Stopping, s.state.StopErr = true, nil
	runID := s.runID
	go func() {
		s.show()
		ok, err := s.api.Stop(context.Background(), s.thread)
		if err != nil {
			t.set(func(st *State) {
				if s.runID == runID {
					st.Stopping, st.StopErr = false, err
				}
			})
			return
		}
		if ok {
			// It ends by itself, which its stream says.
			t.wake()
			select {
			case <-t.ctx.Done():
				return
			case <-time.After(stopLimit):
			}
		}
		// It has ended already, or does not say so: reading tells.
		t.set(func(st *State) {
			if s.runID == runID && st.Phase == Replying && t.cut != nil {
				t.spent[runID] = true
				t.cut()
			}
			if !ok && s.runID == runID {
				st.Stopping = false
			}
		})
		t.wake()
	}()
}

// Close ends the watching. A run goes on, and a turn that is on its way
// still gets its answer.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.task != nil {
		s.task.end()
	}
}

func (s *Session) show() {
	s.showing.Lock()
	defer s.showing.Unlock()
	s.mu.Lock()
	state, closed := s.state, s.closed
	s.mu.Unlock()
	if !closed {
		s.on.Changed(state)
	}
}

// set changes the state and shows it. It reports false, without doing
// either, if something else is being done by now.
func (t *task) set(change func(*State)) bool {
	s := t.s
	s.mu.Lock()
	if s.task != t || s.closed {
		s.mu.Unlock()
		return false
	}
	change(&s.state)
	s.mu.Unlock()
	s.show()
	return true
}

func (t *task) wake() {
	select {
	case t.hurry <- struct{}{}:
	default:
	}
}

// pause waits before the next reading, longer with each attempt.
func (t *task) pause(attempt int) (hurried bool) {
	select {
	case <-t.ctx.Done():
	case <-t.hurry:
		return true
	case <-time.After(min(time.Second<<min(attempt, 3), 5*time.Second)):
	}
	return false
}

// --- Reading and following --------------------------------------------------

// follow reads the conversation until no run goes on in it, and follows
// the runs it finds. It begins with events, if there is a stream already,
// which is that of the run that own started.
func (t *task) follow(events Events, own *sent) {
	s := t.s
	failures, attempt := 0, 0
	settling := false // whether a run has just ended
	for {
		if events != nil {
			var refused *Limit
			refused, settling = t.play(events, own)
			if refused != nil {
				t.giveBack(*own, refused)
			}
			if refused != nil || own != nil && own.began {
				own = nil
			}
			events, attempt = nil, 0
		}
		if t.ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		nothing := s.fresh && s.state.Phase == Idle
		s.mu.Unlock()
		if nothing {
			return // its first turn was refused
		}
		conv, err := s.api.Read(t.ctx, s.thread)
		if t.ctx.Err() != nil {
			return
		}
		if err != nil {
			failures++
			again := false
			t.set(func(st *State) {
				again = passing(err) && (st.Phase != Idle || settling && failures < readings)
				if !again {
					st.Phase, st.Stopping, s.runID = Idle, false, ""
				}
				if !again || failures >= readings {
					st.Err, st.Reading = err, false
				}
			})
			if !again {
				if own != nil {
					t.giveBack(*own, &chat.SendError{Unknown: true, Err: err})
				}
				return
			}
			if t.pause(attempt) {
				attempt = 0
			} else {
				attempt++
			}
			continue
		}
		failures = 0
		if own != nil {
			// The stream broke off before it said whether the run began.
			if arrived(conv, *own) {
				t.accepted(own)
			} else {
				t.giveBack(*own, &chat.SendError{Unknown: true, Err: errBroken})
			}
			own = nil
		}
		if !t.read(conv) {
			return
		}
		run := conv.Running
		if run == nil {
			return
		}
		s.mu.Lock()
		attach := conv.Attachable && !t.spent[run.RunID] && !s.lost[run.RunID]
		t.spent[run.RunID] = true
		s.mu.Unlock()
		if attach {
			if events, err = s.api.Attach(t.ctx, s.thread); err == nil && events != nil {
				continue
			}
			events = nil
		}
		t.set(func(st *State) { st.Phase = Waiting })
		if t.pause(attempt) {
			attempt = 0
		} else {
			attempt++
		}
	}
}

// read takes in what the server has. It reports false if something else is
// being done by now.
func (t *task) read(conv *chat.Conversation) bool {
	s := t.s
	var found *sent
	var ended, last = false, chat.Finished
	ok := t.set(func(st *State) {
		if d := s.doubt; d != nil && arrived(conv, *d) {
			s.doubt, found = nil, d
		}
		s.base = conv.Following(st.Conversation)
		st.Conversation, st.Err, st.Reading = s.base, nil, false
		if conv.Running == nil {
			// Unless its end was seen, which said so.
			ended = st.Phase != Idle
			if conv.LastRun != nil {
				last = chat.Failed
				if conv.LastRun.Stopped {
					last = chat.Stopped
				}
			}
			st.Phase, st.Stopping, st.StopErr, s.runID, s.reply = Idle, false, nil, "", nil
			return
		}
		if s.runID != conv.Running.RunID {
			s.runID, s.reply, st.Stopping, st.StopErr = conv.Running.RunID, nil, false, nil
		}
		if s.reply != nil { // what was seen of it stays until there is more
			st.Conversation = s.base.WithReply(s.reply)
		}
		if st.Phase != Replying {
			st.Phase = Waiting
		}
	})
	if found != nil {
		s.on.Found(found.turn)
	}
	if ok && ended {
		s.on.Ended(last)
	}
	return ok
}

// passing reports whether err may be gone at the next attempt.
func passing(err error) bool {
	switch authapi.KindOf(err) {
	case authapi.KindNetwork, authapi.KindTimeout, authapi.KindUnavailable, authapi.KindServer:
		return true
	}
	return false
}

// play shows the run of events until it ends, and reports whether it did.
// Otherwise the stream broke off, or is of another run than the one that
// goes on, or the run was refused.
func (t *task) play(events Events, own *sent) (refused *Limit, ended bool) {
	s := t.s
	type next struct {
		chat.Event
		err error
	}
	stream, closed := make(chan next, 64), make(chan struct{})
	cut, stop := context.WithCancel(t.ctx)
	var fold *chat.Fold
	var base *chat.Conversation
	var runID string
	if !t.set(func(st *State) {
		st.Phase, t.cut = Replying, stop
		base, runID = s.base, s.runID
		fold = base.NewFold()
	}) {
		stop()
		_ = events.Close()
		return nil, false
	}
	defer func() {
		stop()
		close(closed)
		_ = events.Close()
		s.mu.Lock()
		t.cut = nil
		s.mu.Unlock()
	}()
	go func() {
		for {
			e, err := events.Next()
			select {
			case stream <- next{e, err}:
			case <-closed:
				return
			}
			if err != nil {
				return
			}
		}
	}()

	// A reply is shown a few times a second, and less often if that takes
	// long, as with a very long one.
	wait := frame
	if own == nil {
		wait = replay
	}
	var due <-chan time.Time
	show := func() bool {
		due = nil
		begin := time.Now()
		reply := fold.Reply()
		ok := t.set(func(st *State) {
			s.reply = reply
			st.Conversation = base.WithReply(reply)
			if reply.End != chat.Going {
				s.base = st.Conversation
				st.Stopping = false
			}
		})
		wait = min(max(frame, 4*time.Since(begin)), time.Second)
		return ok
	}
	for {
		select {
		case <-cut.Done():
			return nil, false
		case <-due:
			if !show() {
				return nil, false
			}
		case n := <-stream:
			if n.err != nil {
				if due != nil {
					show()
				}
				return nil, false
			}
			if n.Lost() {
				s.mu.Lock()
				s.lost[runID] = true
				s.mu.Unlock()
				if due != nil {
					show()
				}
				return nil, false
			}
			fold.Apply(n.Event)
			if fold.RunID() != runID {
				return nil, false
			}
			if own != nil && !own.began && fold.Began() {
				t.accepted(own)
			}
			if !n.Ends() {
				if due == nil {
					due = time.After(wait)
				}
				continue
			}
			end := fold.End()
			switch {
			case end == chat.Going, end == chat.Refused && own == nil:
				return nil, false
			case end == chat.Refused:
				return &Limit{Text: fold.Reply().Error}, false
			}
			if !show() {
				return nil, false
			}
			if own != nil {
				// The server takes the next turn once the stream is over.
				limit := time.After(release)
			drain:
				for {
					select {
					case n := <-stream:
						if n.err != nil {
							break drain
						}
					case <-limit:
						break drain
					case <-cut.Done():
						break drain
					}
				}
			}
			if t.set(func(st *State) { st.Phase, s.runID, s.reply = Idle, "", nil }) {
				s.on.Ended(end)
			}
			return nil, true
		}
	}
}

// --- Sending ------------------------------------------------------------------

// send sends a turn and follows its run. The turn goes on its way also when
// the conversation is left meanwhile: the server drops a request whose
// client is gone, and nobody would know.
func (t *task) send(own sent) {
	s := t.s
	detached := context.WithoutCancel(t.ctx)
	for attempt := 1; ; attempt++ {
		events, err := s.api.Start(detached, s.thread, own.turn)
		if err == nil {
			if t.ctx.Err() != nil {
				_ = events.Close()
				return
			}
			t.follow(events, &own)
			return
		}
		var why *chat.SendError
		if !errors.As(err, &why) {
			why = &chat.SendError{Err: err}
		}
		switch {
		case why.Ran(): // it was sent before, and did arrive
			t.accepted(&own)
			t.follow(nil, nil)
			return
		case why.Busy() && attempt < busyTries:
			// A run that has ended holds the conversation a moment longer.
			if conv, err := s.api.Read(detached, s.thread); err == nil && conv.Running == nil {
				time.Sleep(time.Duration(attempt) * busyPause)
				continue
			}
		case why.Unknown:
			time.Sleep(busyPause) // it may be at the server's door
			if conv, err := s.api.Read(detached, s.thread); err == nil && arrived(conv, own) {
				t.accepted(&own)
				t.follow(nil, nil)
				return
			}
		}
		t.giveBack(own, why)
		t.follow(nil, nil)
		return
	}
}

// arrived reports whether conv, read after a turn was sent, has it.
func arrived(conv *chat.Conversation, own sent) bool {
	return conv.Running != nil && conv.Running.RunID == own.turn.RunID || conv.Has(own.turn, own.before)
}

func (t *task) accepted(own *sent) {
	own.began = true
	t.s.mu.Lock()
	t.s.fresh = false
	t.s.mu.Unlock()
	t.s.on.Began(own.turn)
}

// giveBack takes back a turn that did not run.
func (t *task) giveBack(own sent, why error) {
	s := t.s
	t.set(func(st *State) {
		s.base, s.reply, s.runID = own.before, nil, ""
		*st = State{Conversation: own.before}
		var e *chat.SendError
		if errors.As(why, &e) && e.Unknown {
			s.doubt = &own
		}
	})
	s.on.Returned(own.turn, why)
}
