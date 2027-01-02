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
	"slices"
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
	// *chat.SendError. If that is Unknown, the turn may have run after all,
	// and has Before set; sending it again as it is, is safe. Returned is
	// also called after Close, as is Began.
	Returned(turn chat.Turn, why error)
	// Found is called when a turn that was in doubt turns out to have arrived.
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
	// admitLimit is how long a stream may take to say whether its run began.
	admitLimit = 30 * time.Second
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
	// doubts are turns that may have arrived.
	doubts []doubt
	// lost has the runs that the server cannot follow to their end.
	lost map[string]bool
	// stop calls off a Stop that is on its way.
	stop context.CancelFunc
	// task is what is being done.
	task   *task
	closed bool
}

type doubt struct {
	turn chat.Turn
	// ran is whether the server said that it did, which was reported. What
	// became of the turn is still to be read.
	ran bool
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

// Open opens conversation t and reads it. inDoubt are turns that were
// returned as Unknown, in an earlier session.
func Open(api API, t chat.Thread, on Observer, inDoubt ...chat.Turn) *Session {
	s := newSession(api, t, on)
	s.look(inDoubt)
	s.Refresh()
	return s
}

func newSession(api API, t chat.Thread, on Observer) *Session {
	return &Session{api: api, thread: t, on: on, lost: map[string]bool{}, stop: func() {}}
}

// New opens a conversation that does not exist yet: the first turn makes
// it, or one of inDoubt has made it.
func New(api API, t chat.Thread, on Observer, inDoubt ...chat.Turn) *Session {
	s := newSession(api, t, on)
	s.fresh, s.base = true, chat.Blank()
	s.state.Conversation = s.base
	if s.look(inDoubt); len(s.doubts) > 0 {
		s.Refresh()
	}
	return s
}

func (s *Session) look(turns []chat.Turn) {
	for _, t := range turns {
		if t.Before != nil {
			s.doubts = append(s.doubts, doubt{turn: t})
		}
	}
}

// Exists is called when the conversation turned out to exist.
func (s *Session) Exists() {
	s.mu.Lock()
	s.fresh = false
	s.mu.Unlock()
	s.Refresh()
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
	s.task = t
	go func() {
		defer end()
		defer func() {
			// An answer of the server must not be able to end the app.
			if r := recover(); r != nil {
				t.set(func(st *State) { st.Phase, st.Reading, st.Err = Idle, false, errPanic; s.over() })
			}
		}()
		s.show()
		fn(t)
	}()
}

// over ends the run that went on, as far as the session is concerned. A
// Stop names no run, so one that is late must not reach the next. The caller
// holds mu.
func (s *Session) over() {
	s.stop()
	s.runID, s.reply = "", nil
	s.state.Stopping = false
}

// Refresh reads the conversation again, and attaches anew to the run that
// goes on. It does nothing while a turn is being sent, nor in a
// conversation that cannot exist yet.
func (s *Session) Refresh() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.fresh && len(s.doubts) == 0 || s.state.Phase == Sending {
		return
	}
	s.state.Reading = true
	s.begin(func(t *task) { t.follow(nil) })
}

// Send sends turn. It reports false, and does nothing, if the conversation
// does not take one now.
func (s *Session) Send(turn chat.Turn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.state.CanSend() {
		return false
	}
	back := s.state.Conversation
	s.doubts = slices.DeleteFunc(s.doubts, func(d doubt) bool {
		if d.turn.RunID != turn.RunID {
			return false
		}
		turn.Before = d.turn.Before
		return true
	})
	s.over()
	s.base, s.runID = back.WithTurn(turn), turn.RunID
	s.state = State{Conversation: s.base, Phase: Sending}
	s.begin(func(t *task) { t.send(turn, back) })
	return true
}

// Stop asks the server to stop the run.
func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.state.Stopping || (s.state.Phase != Replying && s.state.Phase != Waiting) {
		return
	}
	s.state.Stopping, s.state.StopErr = true, nil
	runID := s.runID
	ctx, end := context.WithCancel(context.Background())
	s.stop = end
	// change is for what the server answered, if that run still goes on.
	change := func(fn func(*State)) {
		s.mu.Lock()
		if s.closed || s.runID != runID {
			s.mu.Unlock()
			return
		}
		fn(&s.state)
		s.mu.Unlock()
		s.show()
	}
	go func() {
		defer end()
		s.show()
		ok, err := s.api.Stop(ctx, s.thread)
		if err != nil {
			change(func(st *State) { st.Stopping, st.StopErr = false, err })
			return
		}
		if ok {
			// It ends by itself, which its stream says.
			change(func(*State) { s.task.wake() })
			select {
			case <-ctx.Done():
				return
			case <-time.After(stopLimit):
			}
		}
		// It has ended already, or does not say so: reading tells.
		change(func(st *State) {
			t := s.task
			if t.cut != nil {
				t.spent[runID] = true
				t.cut()
			}
			st.Stopping = ok
			t.wake()
		})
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
	if !t.change(change) {
		return false
	}
	t.s.show()
	return true
}

// change is set without showing it. change can panic, and must not take the
// lock with it.
func (t *task) change(change func(*State)) bool {
	s := t.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.task != t || s.closed {
		return false
	}
	change(&s.state)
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
// which is that of a turn sent here.
func (t *task) follow(events Events) {
	s := t.s
	own := events != nil
	failures, attempt := 0, 0
	settling := false // whether a run has just ended
	for {
		if events != nil {
			settling = t.play(events, own)
			events, own, attempt = nil, false, 0
		}
		if t.ctx.Err() != nil {
			return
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
					st.Phase = Idle
					s.over()
				}
				if !again || failures >= readings {
					st.Err, st.Reading = err, false
				}
			})
			if !again {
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
	var found []chat.Turn
	var ended, began, last = false, false, chat.Finished
	ok := t.set(func(st *State) {
		shown := st.Conversation
		s.doubts = slices.DeleteFunc(s.doubts, func(d doubt) bool {
			stored, noted := conv.Find(d.turn)
			for _, f := range found { // each accounts for one
				if f.Same(d.turn) {
					stored--
				}
			}
			runs := conv.Running != nil && conv.Running.RunID == d.turn.RunID
			noted = noted && (d.ran && !d.turn.Before.EndsWith(d.turn) || d.turn.Before.LastRun == nil && conv.LastRun.Input != "")
			if stored <= 0 && (noted || runs) {
				// The server does not have it, or not yet.
				if shown == nil {
					shown = d.turn.Before
				}
				shown = shown.WithTurn(d.turn)
			}
			if d.ran {
				return true
			}
			if stored > 0 || noted || runs {
				found = append(found, d.turn)
				return true
			}
			return false
		})
		if len(found) > 0 {
			began, s.fresh = s.fresh, false
		}
		s.base = conv.Following(shown)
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
			st.Phase, st.StopErr = Idle, nil
			s.over()
			return
		}
		if s.runID != conv.Running.RunID {
			s.over()
			s.runID, st.StopErr = conv.Running.RunID, nil
		}
		if s.reply != nil { // what was seen of it stays until there is more
			st.Conversation = s.base.WithReply(s.reply)
		}
		if st.Phase != Replying {
			st.Phase = Waiting
		}
	})
	for i, turn := range found {
		if began && i == 0 {
			s.on.Began(turn)
		}
		s.on.Found(turn)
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
// goes on. own is whether it is that of a turn sent here.
func (t *task) play(events Events, own bool) (ended bool) {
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
		return false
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
			e, err := nextOf(events)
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
	if !own {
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
		wait = min(max(frame, 4*time.Since(begin)), 5*time.Second)
		return ok
	}
	for {
		select {
		case <-cut.Done():
			return false
		case <-due:
			if !show() {
				return false
			}
		case n := <-stream:
			if n.err != nil {
				if due != nil {
					show()
				}
				return false
			}
			if n.Lost() {
				s.mu.Lock()
				s.lost[runID] = true
				s.mu.Unlock()
				if due != nil {
					show()
				}
				return false
			}
			fold.Apply(n.Event)
			if fold.RunID() != runID {
				return false
			}
			if !n.Ends() {
				if due == nil {
					due = time.After(wait)
				}
				continue
			}
			end := fold.End()
			if end == chat.Going || end == chat.Refused {
				return false
			}
			if !show() {
				return false
			}
			if own {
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
			if t.set(func(st *State) { st.Phase = Idle; s.over() }) {
				s.on.Ended(end)
			}
			return true
		}
	}
}

var errPanic = errors.New("live: the answer cannot be handled")

// nextOf is events.Next, in which a panic ends the stream.
func nextOf(events Events) (e chat.Event, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errPanic
		}
	}()
	return events.Next()
}

// --- Sending ------------------------------------------------------------------

// send sends own and follows its run; back is what is shown if it is not
// taken. The turn goes on its way also when the conversation is left
// meanwhile: the server drops a request whose client is gone, and nobody
// would know.
func (t *task) send(own chat.Turn, back *chat.Conversation) {
	s := t.s
	detached := context.WithoutCancel(t.ctx)
	// An earlier attempt may have arrived, whatever becomes of this one.
	doubtful := own.Before != nil
	if !doubtful {
		own.Before = back
	}
	settled := false // whether the observer was told what became of it
	defer func() {
		if settled {
			return
		}
		if r := recover(); r != nil {
			t.giveBack(own, back, &chat.SendError{Unknown: true, Err: errPanic})
		}
	}()
	for attempt := 1; ; attempt++ {
		events, err := s.api.Start(detached, s.thread, own)
		if err == nil {
			events, err = admit(events)
		}
		if err == nil {
			settled = true
			t.accepted(own)
			if t.ctx.Err() != nil {
				_ = events.Close()
				return
			}
			t.follow(events)
			return
		}
		var limit *Limit
		if errors.As(err, &limit) {
			// The server asks first whether the turn ran already, so this
			// one did not.
			settled = true
			t.giveBack(own, back, limit)
			t.reread()
			return
		}
		var why *chat.SendError
		if !errors.As(err, &why) {
			why = &chat.SendError{Err: err}
		}
		if why.Ran() {
			// What is shown may have it already, so it is not shown once
			// more until it is read.
			t.set(func(st *State) {
				s.base, st.Conversation = back, back
				s.doubts = append(s.doubts, doubt{own, true})
			})
			settled = true
			t.accepted(own)
			t.follow(nil)
			return
		}
		if why.Unknown {
			time.Sleep(busyPause) // it may be at the server's door
		}
		if why.Unknown || why.Busy() {
			conv, err := s.api.Read(detached, s.thread)
			if err == nil && arrived(conv, own, why.Unknown || doubtful) {
				settled = true
				t.accepted(own)
				t.follow(nil)
				return
			}
			if why.Busy() && err == nil && conv.Running == nil && attempt < busyTries {
				// A run that has ended holds the conversation a moment longer.
				time.Sleep(time.Duration(attempt) * busyPause)
				continue
			}
		}
		reachable := why.Unknown || why.Status != 0
		if doubtful && !why.Unknown && !why.Final() {
			// That it was not taken now says nothing of the time before.
			again := *why
			again.Unknown = true
			why = &again
		}
		settled = true
		t.giveBack(own, back, why)
		if reachable { // else there is nothing to read either
			t.reread()
		}
		return
	}
}

// reread reads the conversation after a turn was not taken, unless there is
// none.
func (t *task) reread() {
	t.s.mu.Lock()
	nothing := t.s.fresh && len(t.s.doubts) == 0
	t.s.mu.Unlock()
	if !nothing {
		t.follow(nil)
	}
}

// admit waits until the run of events has begun. It fails with a *Limit if
// a quota refused it, and with an Unknown *chat.SendError if the stream does
// not say.
func admit(events Events) (Events, error) {
	late := time.AfterFunc(admitLimit, func() { _ = events.Close() })
	defer late.Stop()
	defer func() {
		if r := recover(); r != nil {
			_ = events.Close()
			panic(r)
		}
	}()
	fold := chat.Blank().NewFold()
	var first []chat.Event
	for {
		e, err := events.Next()
		if err != nil {
			_ = events.Close()
			return nil, &chat.SendError{Unknown: true, Err: errBroken}
		}
		first = append(first, e)
		fold.Apply(e)
		switch {
		case fold.End() == chat.Refused:
			_ = events.Close()
			return nil, &Limit{Text: fold.Reply().Error}
		case fold.Began(), e.Lost():
			return &replayed{events, first}, nil
		}
	}
}

// replayed gives the events that were read already once more.
type replayed struct {
	Events
	first []chat.Event
}

func (r *replayed) Next() (chat.Event, error) {
	if len(r.first) > 0 {
		e := r.first[0]
		r.first = r.first[1:]
		return e, nil
	}
	return r.Events.Next()
}

// arrived reports whether conv, read after own was sent, has it. Its text
// counts only if it can have arrived: somebody else may have said the same.
func arrived(conv *chat.Conversation, own chat.Turn, possible bool) bool {
	if conv.Running != nil && conv.Running.RunID == own.RunID {
		return true
	}
	stored, noted := conv.Find(own)
	return possible && (stored > 0 || noted && own.Before.LastRun == nil && conv.LastRun.Input != "")
}

func (t *task) accepted(own chat.Turn) {
	t.s.mu.Lock()
	t.s.fresh = false
	t.s.mu.Unlock()
	t.set(func(st *State) { st.Phase = Replying })
	t.s.on.Began(own)
}

// giveBack takes back a turn that did not run.
func (t *task) giveBack(own chat.Turn, back *chat.Conversation, why error) {
	s := t.s
	var e *chat.SendError
	unknown := errors.As(why, &e) && e.Unknown
	if !unknown {
		own.Before = nil
	}
	t.set(func(st *State) {
		s.over()
		s.base = back
		*st = State{Conversation: back}
		if unknown {
			s.doubts = append(s.doubts, doubt{turn: own})
		}
	})
	s.on.Returned(own, why)
}
