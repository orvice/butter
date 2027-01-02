package chat

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func ev(raw string) Event {
	var head struct{ Type, Name string }
	if err := json.Unmarshal([]byte(raw), &head); err != nil {
		panic(err)
	}
	return Event{Type: head.Type, Name: head.Name, Raw: json.RawMessage(raw)}
}

func delta(text string) string {
	return fmt.Sprintf(`{"type":"TEXT_MESSAGE_CONTENT","messageId":"m","delta":%q}`, text)
}

func call(id, name string) []string {
	return []string{
		fmt.Sprintf(`{"type":"TOOL_CALL_START","toolCallId":%q,"toolCallName":%q}`, id, name),
		fmt.Sprintf(`{"type":"TOOL_CALL_ARGS","toolCallId":%q,"delta":"{\"n\":1}"}`, id),
		fmt.Sprintf(`{"type":"TOOL_CALL_END","toolCallId":%q}`, id),
	}
}

func result(id, content string) string {
	return fmt.Sprintf(`{"type":"TOOL_CALL_RESULT","toolCallId":%q,"content":%q}`, id, content)
}

func surfaceEvent(id string, revision, seq int, envelope, more string) string {
	kind := "card"
	if more != "" {
		kind = "form"
	}
	return fmt.Sprintf(`{"type":"CUSTOM","name":"butter.a2ui","value":{"version":"v0.9.1","surfaceId":%q,"kind":%q,"revision":%d,"seq":%d,"envelope":{"version":"v0.9.1",%s}%s}}`, id, kind, revision, seq, envelope, more)
}

func card(id, text string) []string {
	return []string{
		surfaceEvent(id, 1, 0, `"createSurface":{}`, ""),
		surfaceEvent(id, 1, 1, fmt.Sprintf(`"updateComponents":{"components":[{"id":"root","component":"Text","text":%q}]}`, text), ""),
	}
}

const (
	started  = `{"type":"RUN_STARTED","runId":"r1"}`
	state    = `{"type":"STATE_SNAPSHOT","snapshot":{}}`
	finished = `{"type":"RUN_FINISHED","outcome":{"type":"success"}}`
)

func fold(c *Conversation, events ...any) *Reply {
	f := c.NewFold()
	for _, e := range events {
		switch e := e.(type) {
		case string:
			f.Apply(ev(e))
		case []string:
			for _, e := range e {
				f.Apply(ev(e))
			}
		}
	}
	return f.Reply()
}

// outline is what a message shows, in one line.
func outline(m Message) string {
	names := map[ToolState]string{ToolWaiting: "waiting", ToolCalling: "calling", ToolDone: "done", ToolFailed: "failed", ToolLost: "lost"}
	cards := map[string]string{}
	for _, s := range m.Surfaces {
		cards[s.ID] = s.ID
		if s.Root != nil {
			cards[s.ID] += "=" + s.Root.Text
		}
	}
	var out []string
	for _, p := range m.Parts {
		switch p := p.(type) {
		case Text:
			out = append(out, fmt.Sprintf("%q", string(p)))
		case *ToolCall:
			out = append(out, fmt.Sprintf("%s(%s)%s:%s", p.Name, p.Args, p.Result, names[p.State]))
		case Place:
			if c, ok := cards[string(p)]; ok {
				out = append(out, "card "+c)
				delete(cards, string(p))
			}
		case Image:
			out = append(out, "picture")
		}
	}
	for _, c := range cards {
		out = append(out, "also "+c)
	}
	return strings.Join(out, " ")
}

func last(c *Conversation) string {
	if len(c.Messages) == 0 {
		return ""
	}
	return outline(c.Messages[len(c.Messages)-1])
}

func TestTheReplyInTheOrderItCame(t *testing.T) {
	for name, tt := range map[string]struct {
		events []any
		want   string
		end    End
	}{
		"text grows": {[]any{started, state, delta("He"), delta("llo")}, `"Hello"`, Going},
		"text around a tool": {[]any{started, delta("Before."), call("c", "find"), result("c", "1"), delta("After."), finished},
			`"Before." find({"n":1})1:done "After."`, Finished},
		"calls at the same time": {[]any{started, call("a", "x"), call("b", "y"), result("b", "B"), result("a", `{"error":"no"}`)},
			`x({"n":1}){"error":"no"}:failed y({"n":1})B:done`, Going},
		"an ID that comes again": {[]any{started, call("c", "x"), result("c", "1"), call("c", "y"), result("c", "2")},
			`x({"n":1})1:done y({"n":1})2:done`, Going},
		"a card where it came": {[]any{started, delta("See"), call("u", "render_ui"), result("u", "{}"), card("s", "sunny"), delta("there"), finished},
			`"See" card s=sunny "there"`, Finished},
		"a card that failed":      {[]any{started, call("u", "render_ui"), result("u", `{"error":"bad"}`)}, `render_ui({"n":1}){"error":"bad"}:failed`, Going},
		"a call without a result": {[]any{started, call("c", "x"), `{"type":"RUN_ERROR","message":"boom"}`}, `x({"n":1}):lost`, Failed},
		"stopped":                 {[]any{started, delta("par"), `{"type":"RUN_ERROR","code":"stopped"}`, delta("late")}, `"par"`, Stopped},
		"a replay starts over":    {[]any{started, delta("old"), card("s", "old"), started, delta("new")}, `"new"`, Going},
		"what nobody knows": {[]any{started, `{"type":"NEW"}`, `{"type":"CUSTOM","name":"x"}`, result("?", "1"), `{"type":"TOOL_CALL_ARGS","toolCallId":"?","delta":"x"}`,
			`{"type":"STATE_DELTA","delta":[{"op":"add"}]}`, delta("ok")}, `"ok"`, Going},
	} {
		t.Run(name, func(t *testing.T) {
			r := fold(Blank(), tt.events...)
			if got := last(Blank().WithReply(r)); got != tt.want || r.End != tt.end || r.RunID != "r1" {
				t.Errorf("run %q, end %d\n got %s\nwant %s", r.RunID, r.End, got, tt.want)
			}
		})
	}
}

func TestARefusedRunDidNotBegin(t *testing.T) {
	r := fold(Blank(), started, `{"type":"RUN_ERROR","code":"quota_exceeded","message":"limit reached"}`)
	if r.End != Refused || r.Began || r.Error != "limit reached" {
		t.Errorf("got %+v", r)
	}
	if !fold(Blank(), started, state).Began {
		t.Error("a run with a state has begun")
	}
}

// A Reply that the window has must not change under it.
func TestAReplyStaysAsItIs(t *testing.T) {
	f := Blank().NewFold()
	for _, e := range append([]string{started, delta("a")}, call("c", "x")...) {
		f.Apply(ev(e))
	}
	r := f.Reply()
	before := last(Blank().WithReply(r))
	for _, e := range append([]string{result("c", "1"), delta("b")}, card("s", "x")...) {
		f.Apply(ev(e))
	}
	if got := last(Blank().WithReply(r)); got != before {
		t.Errorf("was %s, is %s", before, got)
	}
}

const askForm = `,"form":{"interruptId":"i2","token":"t","title":"Deploy","question":"Which env?","fields":[{"name":"e","label":"E","type":"text"}]}`

func questions(c *Conversation) string {
	var out []string
	for _, q := range c.Questions {
		out = append(out, q.ID+" "+q.Text)
	}
	return strings.Join(out, ", ")
}

func TestQuestionsAndAnswers(t *testing.T) {
	c := read(t, `{"messages":[{"id":"1","role":"user","content":"go"},{"id":"2","role":"assistant","content":"Draft"}],
		"interrupts":[{"id":"i1","message":"Sure?"},{"id":"i2","message":"Which env? (env: E)"}],"surfaces":[{"surfaceId":"f","messageId":"2"}],"lastRun":{"status":"failed"}}`,
		`{"surfaces":[{"surfaceId":"f","kind":"form"`+askForm+`,"envelopes":[{"version":"v0.9.1","updateComponents":{"components":[{"id":"root","component":"Text","text":"x"}]}}]}]}`)
	if q, ok := c.Oldest(); !ok || q.Text != "Sure?" || questions(c) != "i1 Sure?" {
		t.Fatalf("oldest %+v, questions %s", q, questions(c))
	}

	// A plain message answers the oldest, and not with only pictures.
	got := c.WithTurn(Turn{RunID: "r", Text: "yes"})
	if questions(got) != "" || outline(got.Messages[1]) != `"Draft" "Sure?" also f=x` || last(got) != `"yes"` || got.LastRun != nil {
		t.Errorf("questions %s, %s, %s", questions(got), outline(got.Messages[1]), last(got))
	}
	if got := c.WithTurn(Turn{RunID: "r", Images: []Image{{Data: png}}}); questions(got) != "i1 Sure?" {
		t.Errorf("a picture answered: %s", questions(got))
	}
	// The form goes with its answer, and its question is the short one.
	f := c.Messages[1].Surfaces[0].Form
	got = c.WithTurn(Turn{RunID: "r", Answer: &Answer{QuestionID: "i2", SurfaceID: "f", Form: f, Values: map[string]string{"e": "prod"}}})
	if outline(got.Messages[1]) != `"Draft" "Which env?"` || last(got) != `"Deploy\nE: prod"` || questions(got) != "i1 Sure?" {
		t.Errorf("%s, %s, %s", outline(got.Messages[1]), last(got), questions(got))
	}
	if len(c.Messages) != 2 || len(c.Messages[1].Surfaces) != 1 || outline(c.Messages[1]) != `"Draft" also f=x` {
		t.Errorf("the conversation before changed: %+v", c.Messages)
	}

	// At the end, this run's question comes first, but the other is older.
	end := got.WithReply(fold(got, started, `{"type":"RUN_FINISHED","outcome":{"type":"interrupt","interrupts":[{"id":"i3","message":"New?"},{"id":"i1","message":"Sure?"}]}}`))
	if questions(end) != "i1 Sure?, i3 New?" {
		t.Errorf("questions %s", questions(end))
	}
}

// A form that the run shows is asked for by the form alone.
func TestARunAsksWithAForm(t *testing.T) {
	c := Blank().WithTurn(Turn{RunID: "r1", Text: "go"})
	r := fold(c, started, delta("Draft"),
		surfaceEvent("f", 1, 0, `"createSurface":{}`, askForm), surfaceEvent("f", 1, 1, `"updateComponents":{"components":[{"id":"root","component":"Text","text":"x"}]}`, askForm),
		`{"type":"RUN_FINISHED","outcome":{"type":"interrupt","interrupts":[{"id":"i2","message":"long"}]}}`)
	got := c.WithReply(r)
	if last(got) != `"Draft" card f=x` || questions(got) != "" {
		t.Errorf("%s, %s", last(got), questions(got))
	}
	if q, ok := got.Oldest(); !ok || q.Text != "Which env?" {
		t.Errorf("oldest %+v", q)
	}
}

func TestFollowingWhatIsShown(t *testing.T) {
	old := read(t, `{"messages":[{"id":"0","role":"user","content":"hi"},{"id":"1","role":"assistant","content":"ho"}]}`, noUI)
	sent := old.WithTurn(Turn{RunID: "r1", Text: "find it "})
	names := func(c *Conversation) string {
		var out []string
		for _, m := range c.Messages {
			out = append(out, fmt.Sprintf("%s: %s", m.Name(), outline(m)))
		}
		return strings.Join(out, "\n")
	}
	const before = "0: \"hi\"\n1: \"ho\"\n"
	messages := func(reply, more string) string {
		return `{"messages":[{"id":"0","role":"user","content":"hi"},{"id":"1","role":"assistant","content":"ho"},{"id":"2","role":"user","content":"find it"}` + reply + `]` + more + `}`
	}
	tool := `,"toolCalls":[{"id":"c","function":{"name":"find","arguments":"{\"n\":1}"}}]},{"role":"tool","toolCallId":"c","content":"1"}`

	// The same reply keeps its name and the order in which it came.
	shown := sent.WithReply(fold(sent, started, delta("Before."), call("c", "find"), result("c", "1"), delta("After."), finished))
	want := before + "turn r1: \"find it\"\nreply r1: \"Before.\" find({\"n\":1})1:done \"After.\""
	got := read(t, messages(`,{"id":"3","role":"assistant","content":"Before.\n\nAfter."`+tool, ""), noUI).Following(shown)
	if names(got) != want {
		t.Errorf("the same reply:\n%s\nwant\n%s", names(got), want)
	}
	// And once more, as with a refresh.
	if got := read(t, messages(`,{"id":"3","role":"assistant","content":"Before.\n\nAfter."`+tool, ""), noUI).Following(got); names(got) != want {
		t.Errorf("read again:\n%s", names(got))
	}
	// Where the server has something else, it is right.
	if got := read(t, messages(`,{"id":"3","role":"assistant","content":"Before.\n\nAfter all."`+tool, ""), noUI).Following(shown); names(got) != before+"turn r1: \"find it\"\nreply r1: \"Before.\\n\\nAfter all.\" find({\"n\":1})1:done" {
		t.Errorf("another reply:\n%s", names(got))
	}

	// What broke off is not on the server.
	shown = sent.WithReply(fold(sent, started, delta("Before."), call("c", "find"), result("c", "1"), delta("Afte"), `{"type":"RUN_ERROR","code":"stopped"}`))
	stopped := `,"lastRun":{"status":"cancelled","input":"find it"}`
	got = read(t, messages(`,{"id":"3","role":"assistant","content":"Before."`+tool, stopped), noUI).Following(shown)
	want = before + "turn r1: \"find it\"\nreply r1: \"Before.\" find({\"n\":1})1:done\nunsaved reply r1: \"Afte\""
	for range 2 {
		if names(got) != want || !got.Messages[4].Unsaved || got.LastRun == nil {
			t.Fatalf("a reply that broke off:\n%s\nwant\n%s", names(got), want)
		}
		got = read(t, messages(`,{"id":"3","role":"assistant","content":"Before."`+tool, stopped), noUI).Following(got)
	}
	// The next turn is the end of it.
	if next := got.WithTurn(Turn{RunID: "r2", Text: "again"}); strings.Contains(names(next), "Afte") {
		t.Errorf("still there:\n%s", names(next))
	}
	// So is another turn from elsewhere.
	if other := read(t, messages(`,{"id":"9","role":"user","content":"from the phone"}`, ""), noUI).Following(got); strings.Contains(names(other), "Afte") {
		t.Errorf("still there:\n%s", names(other))
	}
	if got := old.Following(nil); got != old {
		t.Error("nothing was shown before")
	}
}

// How the server's texts are joined is no difference, and neither a reason to
// say that something was not saved.
func TestFollowingInDetail(t *testing.T) {
	quote := func(s string) string { raw, _ := json.Marshal(s); return string(raw) }
	result42 := func(text string) string {
		return `{"id":"2","role":"assistant","content":` + quote(text) + `,"toolCalls":[{"id":"c","function":{"name":"find","arguments":"{}"}}]},{"role":"tool","toolCallId":"c","content":"42"}`
	}
	const failed, cancelled = `{"type":"RUN_ERROR","message":"boom"}`, `{"type":"RUN_ERROR","code":"stopped"}`
	for name, tt := range map[string]struct {
		live  []any
		reply string // the server's, after the turn
		last  string // the status of its last run
		want  string
	}{
		"blank lines around a tool": {[]any{delta("Let me check.\n\n"), call("c", "find"), result("c", "42"), delta("\nIt is 42."), finished},
			result42("Let me check.\n\n\n\n\nIt is 42."), "", `"Let me check." find({})42:done "It is 42."`},
		"two agents in a row": {[]any{delta("First."), delta("Second."), finished},
			`{"id":"2","role":"assistant","content":"First.\n\nSecond."}`, "", `"First.\n\nSecond."`},
		"two agents, and the third fails": {[]any{delta("First."), delta("Second."), failed},
			`{"id":"2","role":"assistant","content":"First.\n\nSecond."}`, "failed", `"First.\n\nSecond."`},
		"and the third had begun": {[]any{delta("First."), delta("Second."), delta("Third par"), failed},
			`{"id":"2","role":"assistant","content":"First.\n\nSecond."}`, "failed", `"First.\n\nSecond." | ? "Third par"`},
		"agents at the same time": {[]any{delta("One"), delta("A"), delta(" two"), delta(" B"), failed},
			`{"id":"2","role":"assistant","content":"One two\n\nA B"}`, "failed", `"One two\n\nA B"`},
		"a result that came after the stream": {[]any{delta("Before."), call("c", "find")},
			result42("Before."), "", `"Before." find({})42:done`},
		"a call that was cut off": {[]any{delta("Before."), call("c", "pay"), cancelled},
			`{"id":"2","role":"assistant","content":"Before."}`, "cancelled", `"Before." | ? pay({"n":1}):lost`},
		"a card that failed": {[]any{call("u", "render_ui"), result("u", `{"error":"bad"}`), delta("Sorry."), finished},
			`{"id":"2","role":"assistant","content":"Sorry."}`, "", `render_ui({"n":1}){"error":"bad"}:failed "Sorry."`},
		"agents at the same time, and one is cut off": {[]any{delta("One"), delta("Alpha"), delta(" two."), delta(" beta."), delta("Third par"), failed},
			`{"id":"2","role":"assistant","content":"One two.\n\nAlpha beta."}`, "failed", `"One two.\n\nAlpha beta."`},
		"a text that was not streamed": {[]any{delta("First part."), delta("The rest is long enough to have an o and a k in it, and everything else"), failed},
			`{"id":"2","role":"assistant","content":"First part.\n\nok\n\nI am done with the work"}`, "failed",
			`"First part.\n\nok\n\nI am done with the work" | ? "The rest is long enough to have an o and a k in it, and everything else"`},
		"the server has more": {[]any{delta("First."), delta("Sec"), failed},
			`{"id":"2","role":"assistant","content":"First.\n\nSecond."}`, "failed", `"First.\n\nSecond."`},
		"nothing was saved": {[]any{delta("Par"), failed}, "", "failed", `? "Par"`},
	} {
		t.Run(name, func(t *testing.T) {
			sent := Blank().WithTurn(Turn{RunID: "r1", Text: "go"})
			shown := sent.WithReply(fold(sent, append([]any{started}, tt.live...)...))
			history := `{"messages":[{"id":"1","role":"user","content":"go"}`
			if tt.reply != "" {
				history += "," + tt.reply
			}
			history += `]`
			if tt.last != "" {
				history += `,"lastRun":{"status":"` + tt.last + `","input":"go"}`
			}
			for range 3 { // as it is read again and again
				shown = read(t, history+"}", noUI).Following(shown)
				var got []string
				for _, m := range shown.Messages[1:] {
					line := outline(m)
					if m.Unsaved {
						line = "? " + line
					}
					got = append(got, line)
				}
				if s := strings.Join(got, " | "); s != tt.want {
					t.Fatalf("got %s\nwant %s", s, tt.want)
				}
			}
		})
	}
}

// A run can end before the server stored what it was to answer.
func TestATurnThatTheServerNeverStored(t *testing.T) {
	old := read(t, `{"messages":[{"id":"0","role":"user","content":"hi"},{"id":"1","role":"assistant","content":"ho"}]}`, noUI)
	after := func(input string) *Conversation {
		return read(t, `{"messages":[{"id":"0","role":"user","content":"hi"},{"id":"1","role":"assistant","content":"ho"}],"lastRun":{"status":"cancelled","input":"`+input+`"}}`, noUI)
	}
	for _, text := range []string{"look", ""} {
		sent := old.WithTurn(Turn{RunID: "r1", Text: text, Images: []Image{{MIMEType: "image/png", Data: png}}})
		shown := sent.WithReply(fold(sent, started, state, `{"type":"RUN_ERROR","code":"stopped"}`))
		for range 2 {
			shown = after(text).Following(shown)
			if got, ok := shown.Restorable(); len(shown.Messages) != 3 || !ok || got.Text != text || len(got.Images) != 1 {
				t.Errorf("%q: %d messages, restores %+v", text, len(shown.Messages), got)
			}
		}
		if next := shown.WithTurn(Turn{RunID: "r2", Text: "next"}); len(next.Messages) != 3 {
			t.Errorf("%d messages after the next turn", len(next.Messages))
		}
	}
	// The last run was of another turn.
	sent := old.WithTurn(Turn{RunID: "r1", Text: "look"})
	if got := after("else").Following(sent); len(got.Messages) != 2 {
		t.Errorf("keeps %s", last(got))
	}
}

// While the run goes on, the turn is on its way into the history.
func TestATurnThatIsNotStoredYet(t *testing.T) {
	old := read(t, `{"messages":[{"id":"0","role":"user","content":"hi"}]}`, noUI)
	shown := old.WithTurn(Turn{RunID: "r1", Text: "look"})
	shown = read(t, `{"messages":[{"id":"0","role":"user","content":"hi"}],"running":{"runId":"r1"}}`, noUI).Following(shown)
	if len(shown.Messages) != 2 || shown.Messages[1].Unsaved {
		t.Fatalf("shows %+v", shown.Messages)
	}
	if got := read(t, `{"messages":[{"id":"0","role":"user","content":"hi"}],"running":{"runId":"r2"}}`, noUI).Following(shown); len(got.Messages) != 1 {
		t.Error("of another run")
	}
	shown = read(t, `{"messages":[{"id":"0","role":"user","content":"hi"},{"id":"1","role":"user","content":"look"}]}`, noUI).Following(shown)
	if len(shown.Messages) != 2 || shown.Messages[1].Name() != "turn r1" {
		t.Errorf("shows %+v", shown.Messages)
	}
}

// The same text again, from another client, is another turn.
func TestARepeatedTurnIsAnother(t *testing.T) {
	const first = `{"id":"2","role":"user","content":"continue"},{"id":"3","role":"assistant","content":"First answer"}`
	shown := read(t, `{"messages":[`+first+`]}`, noUI)
	got := read(t, `{"messages":[`+first+`,{"id":"4","role":"user","content":"continue"}],"lastRun":{"status":"failed","input":"continue"}}`, noUI).Following(shown)
	names := ""
	for _, m := range got.Messages {
		names += m.Name() + " "
	}
	if names != "2 3 4 " {
		t.Errorf("messages %s", names)
	}
}

// The answer to one question is no message that could be sent again.
func TestAnAnswerIsNotRestored(t *testing.T) {
	old := read(t, `{"messages":[{"id":"0","role":"user","content":"hi"}],"interrupts":[{"id":"i","message":"Sure?"}]}`, noUI)
	sent := old.WithTurn(Turn{RunID: "r1", Text: "yes", Answer: &Answer{QuestionID: "i"}})
	shown := sent.WithReply(fold(sent, started, state, `{"type":"RUN_ERROR","message":"boom"}`))
	if got, ok := shown.Restorable(); ok {
		t.Errorf("restores %+v", got)
	}
	shown = read(t, `{"messages":[{"id":"0","role":"user","content":"hi"},{"id":"1","role":"user","content":"yes"}],"lastRun":{"status":"failed"}}`, noUI).Following(shown)
	if got, ok := shown.Restorable(); ok || shown.Messages[1].Name() != "turn r1" {
		t.Errorf("restores %+v", got)
	}
}

// A turn whose fate is not known is found by what the server has now.
func TestFind(t *testing.T) {
	before := read(t, `{"messages":[{"id":"0","role":"user","content":"again"}]}`, noUI)
	turn := Turn{RunID: "r", Text: " again "}
	picture := Turn{RunID: "r", Images: []Image{{MIMEType: "image/png", Data: png}}}
	one := `{"type":"image","source":{"type":"data","value":"` + base64.StdEncoding.EncodeToString(png) + `"}}`
	other := strings.Replace(one, "AAAA\"", "AAAB\"", 1)
	failedBefore := read(t, `{"messages":[{"id":"0","role":"user","content":"again"}],"lastRun":{"status":"failed","input":"again"}}`, noUI)
	for name, tt := range map[string]struct {
		messages string
		turn     Turn
		before   *Conversation
		want     bool
	}{
		"nothing new":                     {`{"messages":[{"id":"0","role":"user","content":"again"}]}`, turn, before, false},
		"the same text":                   {`{"messages":[{"id":"0","role":"user","content":"again"},{"id":"1","role":"user","content":"again"}]}`, turn, before, true},
		"another":                         {`{"messages":[{"id":"0","role":"user","content":"again"},{"id":"1","role":"user","content":"else"}]}`, turn, before, false},
		"failed early":                    {`{"messages":[{"id":"0","role":"user","content":"again"}],"lastRun":{"status":"failed","input":"again"}}`, turn, before, true},
		"failed, of another":              {`{"messages":[{"id":"0","role":"user","content":"again"}],"lastRun":{"status":"failed","input":"else"}}`, turn, before, false},
		"had failed already":              {`{"messages":[{"id":"0","role":"user","content":"again"}],"lastRun":{"status":"failed","input":"again"}}`, turn, failedBefore, false},
		"a picture":                       {`{"messages":[{"id":"0","role":"user","content":"again"},{"id":"1","role":"user","content":[` + one + `]}]}`, picture, before, true},
		"two pictures":                    {`{"messages":[{"id":"0","role":"user","content":"again"},{"id":"1","role":"user","content":[` + one + `,` + one + `]}]}`, picture, before, false},
		"another picture":                 {`{"messages":[{"id":"0","role":"user","content":"again"},{"id":"1","role":"user","content":[` + other + `]}]}`, picture, before, false},
		"a picture, no text":              {`{"messages":[{"id":"0","role":"user","content":"again"}],"lastRun":{"status":"failed","input":""}}`, picture, before, false},
		"an answer, no text":              {`{"messages":[{"id":"0","role":"user","content":"again"}],"lastRun":{"status":"failed","input":"yes"}}`, Turn{RunID: "r", Text: "yes", Answer: &Answer{QuestionID: "i"}}, before, false},
		"with one after it":               {`{"messages":[{"id":"0","role":"user","content":"again"},{"id":"1","role":"user","content":"again"},{"id":"2","role":"user","content":"else"}]}`, turn, before, true},
		"after one that was never stored": {`{"messages":[{"id":"0","role":"user","content":"again"},{"id":"1","role":"user","content":"again"}]}`, turn, &Conversation{turns: append(slices.Clone(before.turns), Message{Role: RoleUser, Unsaved: true})}, true},
		"an answer that is there":         {`{"messages":[{"id":"0","role":"user","content":"again"},{"id":"1","role":"user","content":"yes"}]}`, Turn{RunID: "r", Text: "yes", Answer: &Answer{QuestionID: "i"}}, before, true},
	} {
		tt.turn.Before = tt.before
		c := read(t, tt.messages, noUI)
		stored, noted := c.Find(tt.turn)
		if got := stored > 0 || noted && tt.before.LastRun == nil && c.LastRun.Input != ""; got != tt.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
