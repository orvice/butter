package chat

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
)

// End is how a run ended.
type End int

const (
	// Going is a run that has not ended, as far as its events tell.
	Going End = iota
	// Finished is a run that succeeded, also if it ended with a question.
	Finished
	// Failed is a run that failed.
	Failed
	// Stopped is a run that somebody stopped.
	Stopped
	// Refused is a run that did not begin, because of a limit. The server
	// keeps nothing of it, its turn included.
	Refused
)

// Reply is what a run has done so far.
type Reply struct {
	RunID string
	End   End
	// Error is why it failed or was refused.
	Error string
	// Began is whether the agent has done anything: until then, the run can
	// still be refused.
	Began bool
	parts []Part
	// asks are the questions open at the end.
	asks  []Question
	store *a2ui.Store
}

// Fold makes a Reply of the events of a run. A stream that is attached
// anew begins with RUN_STARTED, and so does the Fold.
type Fold struct {
	base  *a2ui.Store
	reply Reply
	// text is that of the last part, if open says that it is one.
	text strings.Builder
	open bool
	// calls are those without a result, by ID. IDs can come again.
	calls map[string][]*ToolCall
}

// NewFold returns the fold of a run in c, whose surfaces the run changes.
func (c *Conversation) NewFold() *Fold {
	f := &Fold{base: c.store}
	f.reset("")
	return f
}

func (f *Fold) reset(runID string) {
	f.reply = Reply{RunID: runID, store: f.base.Clone()}
	f.text, f.open = strings.Builder{}, false
	f.calls = map[string][]*ToolCall{}
}

// hidden is the tool that shows cards. Its call is of interest only when it
// failed, and the history has it never.
const hidden = "render_ui"

// Reply returns what the events so far amount to. It does not change when
// more are applied.
func (f *Fold) Reply() *Reply {
	r := f.reply
	r.store = f.reply.store.Clone()
	r.parts = nil
	for _, p := range f.reply.parts {
		if call, ok := p.(*ToolCall); ok {
			if call.Name == hidden && call.State != ToolFailed {
				continue
			}
			c := *call
			if c.State == ToolCalling && r.End != Going {
				c.State = ToolLost
			}
			p = &c
		}
		r.parts = append(r.parts, p)
	}
	if f.open {
		r.parts = append(r.parts, Text(f.text.String()))
	}
	return &r
}

// RunID is the run whose events come in, "" before the first.
func (f *Fold) RunID() string { return f.reply.RunID }

// End is how the run ended, if it has.
func (f *Fold) End() End { return f.reply.End }

// Began reports whether the agent has done anything.
func (f *Fold) Began() bool { return f.reply.Began }

// part ends the text before it.
func (f *Fold) part(p Part) {
	f.closeText()
	f.reply.parts = append(f.reply.parts, p)
}

func (f *Fold) closeText() {
	if f.open {
		f.reply.parts = append(f.reply.parts, Text(f.text.String()))
		f.text, f.open = strings.Builder{}, false
	}
}

// Apply takes the next event in. One that it does not know changes nothing.
func (f *Fold) Apply(e Event) {
	var in struct {
		RunID      string          `json:"runId"`
		Delta      json.RawMessage `json:"delta"`
		ToolCallID string          `json:"toolCallId"`
		ToolName   string          `json:"toolCallName"`
		Content    string          `json:"content"`
		Code       string          `json:"code"`
		Message    string          `json:"message"`
		Value      json.RawMessage `json:"value"`
		Outcome    struct {
			Interrupts []struct {
				ID      string `json:"id"`
				Message string `json:"message"`
			} `json:"interrupts"`
		} `json:"outcome"`
	}
	if json.Unmarshal(e.Raw, &in) != nil {
		return
	}
	var delta string
	_ = json.Unmarshal(in.Delta, &delta) // that of the state is a list
	if e.Type == "RUN_STARTED" {
		f.reset(in.RunID)
		return
	}
	if f.reply.End != Going {
		return
	}
	switch e.Type {
	case "RUN_ERROR":
		f.reply.Error = in.Message
		switch in.Code {
		case "stopped":
			f.reply.End = Stopped
		case "quota_exceeded":
			f.reply.End = Refused
			return
		default:
			f.reply.End = Failed
		}
	case "RUN_FINISHED":
		f.reply.End = Finished
		for _, q := range in.Outcome.Interrupts {
			if q.ID != "" {
				f.reply.asks = append(f.reply.asks, Question{ID: q.ID, Text: q.Message})
			}
		}
	case "TEXT_MESSAGE_CONTENT":
		// The server has one message a run, and does not say where a tool
		// came between two texts.
		if delta != "" {
			f.text.WriteString(delta)
			f.open = true
		}
	case "TOOL_CALL_START":
		call := &ToolCall{ID: in.ToolCallID, Name: in.ToolName, State: ToolCalling}
		f.calls[call.ID] = append(f.calls[call.ID], call)
		f.part(call)
	case "TOOL_CALL_ARGS":
		if open := f.calls[in.ToolCallID]; len(open) > 0 {
			open[len(open)-1].Args += delta
		}
	case "TOOL_CALL_RESULT":
		if open := f.calls[in.ToolCallID]; len(open) > 0 {
			open[0].Result, open[0].State = in.Content, resultState(in.Content)
			f.calls[in.ToolCallID] = open[1:]
		}
	case "CUSTOM":
		if e.Name == "butter.a2ui" {
			if id := f.reply.store.Apply(in.Value); id != "" {
				f.part(Place(id))
			}
		}
	case "STATE_SNAPSHOT": // the agent's own, of which nothing is shown
	default:
		return
	}
	f.reply.Began = true
}

// WithTurn returns c with a turn that was sent, before the server has it.
// The question that it answers is open no more.
func (c *Conversation) WithTurn(t Turn) *Conversation {
	out := *c
	out.LastRun = nil
	out.turns = slices.DeleteFunc(slices.Clone(c.turns), func(m Message) bool { return m.Unsaved })
	var answered Question
	ok := false
	if t.Answer != nil {
		answered, ok = Question{ID: t.Answer.QuestionID}, true
		for _, q := range c.asks {
			if q.ID == answered.ID {
				answered = c.question(q)
			}
		}
	} else if strings.TrimSpace(t.Text) != "" {
		answered, ok = c.Oldest()
	}
	if ok {
		out.asks = slices.DeleteFunc(slices.Clone(c.asks), func(q Question) bool { return q.ID == answered.ID })
		out.store = c.store.Clone()
		out.store.Answer(answered.ID)
		// As the history does: an answer without its question says little.
		if n := len(out.turns) - 1; n >= 0 && out.turns[n].Role == RoleAssistant && answered.Text != "" {
			out.turns[n].Parts = append(slices.Clone(out.turns[n].Parts), Text(answered.Text))
		}
	}
	out.turns = append(out.turns, t.Message())
	out.arrange()
	return &out
}

// WithReply returns c with what the run that answers its last turn has done
// so far.
func (c *Conversation) WithReply(r *Reply) *Conversation {
	out := *c
	out.store = r.store
	id := "reply " + r.RunID
	out.places = maps.Clone(c.places)
	for _, p := range r.parts {
		if surface, ok := p.(Place); ok {
			out.places[string(surface)] = id
		}
	}
	out.turns = append(slices.Clone(c.turns), Message{ID: id, Role: RoleAssistant, Live: true, Parts: r.parts})
	if r.End != Going {
		out.Running = nil
	}
	switch r.End {
	case Finished:
		// Those that were open before come last in it, but are older.
		out.asks = slices.Clone(r.asks)
		slices.SortStableFunc(out.asks, func(a, b Question) int { return c.age(a) - c.age(b) })
	case Failed, Stopped:
		out.LastRun = &LastRun{Stopped: r.End == Stopped, Error: r.Error}
		if i := lastTurn(c.turns); i >= 0 {
			out.LastRun.Input = recorded(c.turns[i].Parts)
		}
	}
	out.arrange()
	return &out
}

func (c *Conversation) age(q Question) int {
	if i := slices.IndexFunc(c.asks, func(have Question) bool { return have.ID == q.ID }); i >= 0 {
		return i
	}
	return len(c.asks)
}

// Has reports whether c, read after turn t was sent in before, has it: as
// its last turn, or as what a run that failed was to answer.
func (c *Conversation) Has(t Turn, before *Conversation) bool {
	m := t.Message()
	if i := lastTurn(c.turns); i >= 0 && userTurns(c.turns) > userTurns(before.turns) && sameTurn(c.turns[i], m) {
		return true
	}
	return c.LastRun != nil && before.LastRun == nil && t.Answer == nil && c.LastRun.Input != "" && c.LastRun.Input == recorded(m.Parts)
}

func userTurns(ms []Message) int {
	n := 0
	for _, m := range ms {
		if m.Role == RoleUser {
			n++
		}
	}
	return n
}

// Following returns c, just read from the server, so that it goes on from
// shown, which the window has of the same conversation.
//
// The server gives what was sent or streamed here other IDs, and has a
// reply as all its tools and then one text. What is the same keeps its name
// and order. What broke off is kept, since the server does not have it.
func (c *Conversation) Following(shown *Conversation) *Conversation {
	if shown == nil {
		return c
	}
	out := *c
	out.turns = slices.Clone(c.turns)
	had := map[string]Message{}
	for _, m := range shown.turns {
		if !m.Unsaved {
			had[m.ID] = m
		}
	}
	for i := range out.turns {
		if m, ok := had[out.turns[i].ID]; ok {
			out.turns[i].goOnFrom(m)
		}
	}
	// The last turn, and the reply to it.
	now, before := lastTurn(out.turns), lastTurn(shown.turns)
	if now < 0 || before < 0 || !sameTurn(out.turns[now], shown.turns[before]) {
		out.arrange()
		return &out
	}
	out.turns[now].goOnFrom(shown.turns[before])
	reply := len(out.turns) - 1
	for _, m := range shown.turns[before+1:] {
		if m.Role != RoleAssistant {
			continue
		}
		if reply > now && !m.Unsaved {
			out.turns[reply].goOnFrom(m)
		}
		if c.LastRun == nil {
			continue
		}
		if lost := missing(m, out.turns[now+1:]); len(lost) > 0 {
			id := m.ID
			if !m.Unsaved {
				id = "unsaved " + id
			}
			out.turns = append(out.turns, Message{ID: id, Role: RoleAssistant, Live: true, Unsaved: true, Parts: lost})
		}
	}
	out.arrange()
	return &out
}

// goOnFrom gives m the name of old, which shows the same message, and its
// order if it has one.
func (m *Message) goOnFrom(old Message) {
	m.Key = old.Name()
	if old.Live && !old.Unsaved && texts(m.Parts) == texts(old.Parts) && len(calls(m.Parts)) == len(calls(old.Parts)) {
		m.Parts, m.Live = old.Parts, true
	}
}

func lastTurn(ms []Message) int {
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].Role == RoleUser {
			return i
		}
	}
	return -1
}

// sameTurn reports whether a and b are one turn, as far as they tell.
func sameTurn(a, b Message) bool {
	return a.ID == b.ID || texts(a.Parts) == texts(b.Parts) && len(turnOf(a).Images) == len(turnOf(b).Images)
}

// texts are the texts of a message as the history joins them.
func texts(parts []Part) string {
	var out []string
	for _, p := range parts {
		if t, ok := p.(Text); ok {
			if s := strings.TrimSpace(string(t)); s != "" {
				out = append(out, s)
			}
		}
	}
	return strings.Join(out, "\n\n")
}

func calls(parts []Part) []*ToolCall {
	var out []*ToolCall
	for _, p := range parts {
		if c, ok := p.(*ToolCall); ok && c.Name != hidden {
			out = append(out, c)
		}
	}
	return out
}

// missing returns the texts of m that none of have contains.
func missing(m Message, have []Message) []Part {
	var all strings.Builder
	for _, h := range have {
		if h.Role == RoleAssistant {
			all.WriteString(texts(h.Parts) + "\n\n")
		}
	}
	var out []Part
	for _, p := range m.Parts {
		if t, ok := p.(Text); ok {
			if s := strings.TrimSpace(string(t)); s != "" && !strings.Contains(all.String(), s) {
				out = append(out, t)
			}
		}
	}
	return out
}
