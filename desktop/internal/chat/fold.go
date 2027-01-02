package chat

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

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
			out.LastRun.Input = recorded(c.turns[i])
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

// Find looks for turn t in c, which was read after t was sent. stored is how
// many of the turns that t.Before has not are like t. noted is whether the
// last run, which failed or was stopped, was to answer something like t: the
// server notes that also for a turn that it did not store.
func (c *Conversation) Find(t Turn) (stored int, noted bool) {
	m := t.Message()
	now, before := savedTurns(c.turns), savedTurns(t.Before.turns)
	for _, n := range now[min(len(before), len(now)):] {
		if sameTurn(n, m) {
			stored++
		}
	}
	return stored, c.LastRun != nil && t.Answer == nil && c.LastRun.Input == recorded(m)
}

// EndsWith reports whether t is the last turn of c already.
func (c *Conversation) EndsWith(t Turn) bool {
	i := lastTurn(c.turns)
	return i >= 0 && sameTurn(c.turns[i], t.Message())
}

// Asks reports whether question id is open.
func (c *Conversation) Asks(id string) bool {
	return slices.ContainsFunc(c.asks, func(q Question) bool { return q.ID == id })
}

func savedTurns(ms []Message) []Message {
	return slices.DeleteFunc(slices.Clone(ms), func(m Message) bool { return m.Role != RoleUser || m.Unsaved })
}

// Following returns c, just read from the server, so that it goes on from
// shown, which the window has of the same conversation.
//
// The server gives what was sent or streamed here other IDs, and has a
// reply as all its tools and then one text. What is the same keeps its name
// and order. What the server lost with a run that failed is kept.
func (c *Conversation) Following(shown *Conversation) *Conversation {
	if shown == nil {
		return c
	}
	out := *c
	out.turns = slices.Clone(c.turns)
	had := map[string]Message{}
	for _, m := range shown.turns {
		had[m.ID] = m
	}
	for i := range out.turns {
		if m, ok := had[out.turns[i].ID]; ok {
			out.turns[i].goOnFrom(m)
		}
	}
	defer out.arrange()

	// The last turn that is shown, and the reply to it.
	before := lastTurn(shown.turns)
	if before < 0 {
		return &out
	}
	turn := shown.turns[before]
	now := slices.IndexFunc(out.turns, func(m Message) bool { return m.ID == turn.ID })
	if last := lastTurn(out.turns); now < 0 && last >= 0 {
		// One that was sent here is a turn that was not there before.
		if _, old := had[out.turns[last].ID]; !old && sameTurn(out.turns[last], turn) {
			now = last
			out.turns[now].goOnFrom(turn)
		}
	}
	if now < 0 {
		// The server stores a turn a moment after its run began, and never if
		// the run ended before that.
		soon := c.Running != nil && turn.ID == localTurn+c.Running.RunID
		never := c.LastRun != nil && strings.HasPrefix(turn.ID, localTurn) && recorded(turn) == c.LastRun.Input
		if !soon && !never {
			return &out
		}
		turn.Unsaved = never
		now = len(out.turns)
		out.turns = append(out.turns, turn)
	}

	// The messages up to the next turn are the reply.
	end := now + 1
	for end < len(out.turns) && out.turns[end].Role != RoleUser {
		end++
	}
	var lost []Part
	id := ""
	for _, m := range shown.turns[before+1:] {
		switch {
		case m.Unsaved: // as it was found missing before
			if !strings.Contains(squash(joined(partsOf(out.turns[now+1:end]))), squash(joined(m.Parts))) || joined(m.Parts) == "" {
				lost = append(lost, m.Parts...)
			}
			id = m.ID
		case m.Live:
			lost = append(lost, missing(m, out.turns[now+1:end])...)
			id = "unsaved " + m.ID
			if now+1 < end {
				out.turns[now+1].goOnFrom(m)
			}
		}
	}
	if c.LastRun != nil && len(lost) > 0 && end == len(out.turns) {
		out.turns = append(out.turns, Message{ID: id, Role: RoleAssistant, Live: true, Unsaved: true, Parts: lost})
	}
	return &out
}

// goOnFrom gives m the name of old, which shows the same message, and the
// order of its parts if both say the same. What they are is the server's.
func (m *Message) goOnFrom(old Message) {
	m.Key, m.Answer = old.Name(), old.Answer
	text := joined(m.Parts)
	if !old.Live || old.Unsaved || squash(text) != squash(joined(old.Parts)) {
		return
	}
	calls := calls(m.Parts)
	var parts []Part
	for _, p := range old.Parts {
		switch p := p.(type) {
		case Text:
			// The server puts a blank line where one agent follows another.
			var own string
			own, text = cutLike(text, string(p))
			if own = strings.TrimSpace(own); own != "" {
				parts = append(parts, Text(own))
			}
		case *ToolCall:
			if i := slices.IndexFunc(calls, func(c *ToolCall) bool { return c.ID == p.ID }); i >= 0 {
				parts = append(parts, calls[i])
				calls = slices.Delete(calls, i, i+1)
			} else if p.Name == hidden {
				parts = append(parts, p)
			}
		default:
			parts = append(parts, p)
		}
	}
	for _, c := range calls {
		parts = append(parts, c)
	}
	m.Parts, m.Live = parts, true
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
	return squash(joined(a.Parts)) == squash(joined(b.Parts)) &&
		slices.EqualFunc(turnOf(a).Images, turnOf(b).Images, func(a, b Image) bool { return bytes.Equal(a.Data, b.Data) })
}

// joined is the text of a message in one piece, as the history has it.
func joined(parts []Part) string {
	var out []string
	for _, p := range parts {
		if t, ok := p.(Text); ok {
			out = append(out, string(t))
		}
	}
	return strings.Join(out, "\n\n")
}

// squash leaves the white space out: where the texts of a run are joined,
// the events and the history have a different amount of it.
func squash(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
}

// cutLike cuts from text what has as much in it as like, without white
// space.
func cutLike(text, like string) (own, rest string) {
	return cutRunes(text, utf8.RuneCountInString(squash(like)))
}

func calls(parts []Part) []*ToolCall {
	var out []*ToolCall
	for _, p := range parts {
		if c, ok := p.(*ToolCall); ok {
			out = append(out, c)
		}
	}
	return out
}

func partsOf(ms []Message) []Part {
	var out []Part
	for _, m := range ms {
		out = append(out, m.Parts...)
	}
	return out
}

// missing returns what m has of a reply and have, the server's, has not:
// the end of the text, and calls without a result. Somebody should know of
// those, since they may have done something.
func missing(m Message, have []Message) []Part {
	known := calls(partsOf(have))
	skip := covered([]rune(squash(joined(m.Parts))), joined(partsOf(have)))
	var out []Part
	for _, p := range m.Parts {
		switch p := p.(type) {
		case Text:
			rest := string(p)
			if n := utf8.RuneCountInString(squash(rest)); skip >= n {
				skip -= n
				continue
			} else if skip > 0 {
				_, rest = cutRunes(rest, skip)
				skip = 0
			}
			if strings.TrimSpace(rest) != "" {
				out = append(out, Text(rest))
			}
		case *ToolCall:
			if i := slices.IndexFunc(known, func(c *ToolCall) bool { return c.ID == p.ID }); i >= 0 {
				known = slices.Delete(known, i, i+1)
			} else if p.State == ToolLost {
				out = append(out, p)
			}
		}
	}
	return out
}

// covered returns how much of live, from its beginning, saved accounts for.
// Both are without white space but for the blank lines between the texts of
// saved, some of which may not have been streamed.
//
// Agents that talk at the same time have their texts mixed in live. What of
// them was not saved cannot be told then, and nothing is said of it.
func covered(live []rune, saved string) int {
	at := 0
	for block := range strings.SplitSeq(saved, "\n\n") {
		want, rest := []rune(squash(block)), live[at:]
		n := 0
		for n < len(want) && n < len(rest) && want[n] == rest[n] {
			n++
		}
		switch {
		case n == len(want), n == len(rest):
			at += n
		case mixed(rest, want):
			return len(live)
		}
	}
	return at
}

// mixed reports whether want is in live in pieces that are close together. A
// few letters, or letters far apart, are in any text.
func mixed(live, want []rune) bool {
	const few, apart = 6, 4
	if len(want) < few {
		return false
	}
	first, n := -1, 0
	for i, r := range live {
		if r != want[n] {
			continue
		}
		if first < 0 {
			first = i
		}
		if n++; n == len(want) {
			return i-first < apart*len(want)
		}
	}
	return false
}

// cutRunes cuts text after n runes that are no white space.
func cutRunes(text string, n int) (string, string) {
	for i, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		if n == 0 {
			return text[:i], text[i:]
		}
		n--
	}
	return text, ""
}
