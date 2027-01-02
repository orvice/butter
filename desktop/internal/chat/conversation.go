package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
	"go.orx.me/apps/butter/desktop/internal/authapi"
)

// Role is who a message is from.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Conversation is one thread as it is shown. It begins as what the server
// has, and a run adds to it: each step returns a new one and leaves the one
// before as it was.
type Conversation struct {
	Messages []Message
	// Questions are what the agent waits to have answered, the oldest
	// first. Those that a form asks are in a message's Surfaces instead.
	Questions []Question
	// Loose are the cards and forms that belong to no message.
	Loose []a2ui.Surface
	// SurfacesErr says why the cards and forms could not be read.
	SurfacesErr error
	// Running is the run that is going on. The messages then end with the
	// turn it answers.
	Running *Run
	// Attachable is whether that holds: only the cards may have named the
	// run, which then began after the messages were read.
	Attachable bool
	// LastRun is how the last run ended, if it failed or was stopped.
	LastRun *LastRun

	// turns are all messages, also those with nothing to show.
	turns []Message
	// asks are all open questions, also those of the forms.
	asks []Question
	// places has the message of each surface.
	places map[string]string
	store  *a2ui.Store
}

// Blank returns a conversation that has not begun.
func Blank() *Conversation {
	return &Conversation{places: map[string]string{}, store: a2ui.NewStore()}
}

// Empty reports whether there is nothing to show.
func (c *Conversation) Empty() bool {
	return len(c.Messages) == 0 && len(c.Questions) == 0 && len(c.Loose) == 0 &&
		c.SurfacesErr == nil && c.Running == nil && c.LastRun == nil
}

// Oldest is the question that a plain message answers.
func (c *Conversation) Oldest() (Question, bool) {
	if len(c.asks) == 0 {
		return Question{}, false
	}
	return c.question(c.asks[0]), true
}

// question is q as the agent asks it. That of a form comes with
// instructions for those who cannot see the form.
func (c *Conversation) question(q Question) Question {
	for _, s := range c.store.Surfaces() {
		if s.Form != nil && s.Form.InterruptID == q.ID {
			q.Text = s.Form.Question
			if q.Text == "" {
				q.Text = s.Form.Title
			}
		}
	}
	return q
}

// Message is one turn.
type Message struct {
	ID   string
	Role Role
	// Key names the message in the window, where that is not its ID: one
	// that was sent or streamed here gets another ID from the server.
	Key string
	// Live is whether Parts came from a run that was followed here. They
	// are then in the order in which they came.
	Live bool
	// Unsaved is what the server does not have because its run failed or was
	// stopped: a reply, or the end of one, or the turn itself.
	Unsaved bool
	// Answer is whether it answers one question and no other. It cannot be
	// sent as a message.
	Answer   bool
	Parts    []Part
	Surfaces []a2ui.Surface
}

// Name is the message's name in the window.
func (m *Message) Name() string {
	if m.Key != "" {
		return m.Key
	}
	return m.ID
}

// Part is a piece of a message: Text, Image, *ToolCall or Place.
type Part interface{ part() }

// Text is text: Markdown in a reply, and as it was typed in a user's turn.
type Text string

// Image is a picture that the user sent. Data is nil if it cannot be shown.
type Image struct {
	MIMEType string
	Data     []byte
}

// ToolCall is a tool that the agent used.
type ToolCall struct {
	ID   string
	Name string
	// Args and Result are as the server has them, usually JSON.
	Args, Result string
	State        ToolState
}

// Place is where in a live reply the surface with this ID came.
type Place string

func (Place) part()     {}
func (Text) part()      {}
func (Image) part()     {}
func (*ToolCall) part() {}

// ToolState is how far a tool call is.
type ToolState int

const (
	// ToolWaiting is a call whose result somebody still has to give.
	ToolWaiting ToolState = iota
	// ToolCalling is a call that the agent waits for.
	ToolCalling
	ToolDone
	ToolFailed
	// ToolLost is a call whose run ended before its result came.
	ToolLost
)

// Question is an open question of the agent.
type Question struct {
	ID   string
	Text string
}

// Run is a run that is going on.
type Run struct {
	RunID        string `json:"runId"`
	InvocationID string `json:"invocationId"`
}

// LastRun is a run that did not succeed.
type LastRun struct {
	// Stopped is whether a person ended it; otherwise it failed.
	Stopped bool
	Error   string
	// Input is the beginning of the text it was to answer.
	Input string
}

// Parse makes a conversation of the two answers of the server.
func Parse(messages, ui []byte) (*Conversation, error) {
	h, err := parseHistory(messages)
	if err != nil {
		return nil, err
	}
	surfaces, running, err := parseUI(ui)
	return h.with(surfaces, running, err), nil
}

// with returns the conversation of h and what came with it.
func (h *history) with(surfaces *a2ui.Store, running *Run, surfacesErr error) *Conversation {
	c := h.conversation(surfaces, surfacesErr)
	if c.Attachable = c.Running != nil; !c.Attachable {
		c.Running = running
	}
	return c
}

// Read returns conversation t. The server answers for a conversation that
// it does not have, or that expired, as for an empty one.
//
// Messages and surfaces are two requests, and a run can start or end
// between them. Read then asks again, so that no card is shown without its
// message, or the other way round.
func (c *Client) Read(ctx context.Context, t Thread) (*Conversation, error) {
	const attempts = 3
	for attempt := 1; ; attempt++ {
		var (
			history     *history
			historyErr  error
			surfaces    *a2ui.Store
			running     *Run
			surfacesErr error
			both        sync.WaitGroup
		)
		both.Go(func() {
			raw, err := c.getJSON(ctx, t, "ui", maxSnapshotBytes)
			if err == nil {
				surfaces, running, err = parseUI(raw)
			}
			surfacesErr = err
		})
		raw, err := c.getJSON(ctx, t, "messages", maxHistoryBytes)
		if err == nil {
			history, err = parseHistory(raw)
		}
		historyErr = err
		both.Wait()
		// The refusal of one request ends the access and with it the other
		// request, which then fails for that reason only.
		if authapi.Is(surfacesErr, authapi.KindSessionExpired) {
			return nil, surfacesErr
		}
		if historyErr != nil {
			return nil, historyErr
		}
		if surfacesErr != nil || attempt == attempts || history.agrees(surfaces, running) {
			return history.with(surfaces, running, surfacesErr), nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
		}
	}
}

// history is the answer to …/messages.
type history struct {
	Messages   []historyMessage `json:"-"`
	Interrupts []struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	} `json:"interrupts"`
	Surfaces []struct {
		SurfaceID string `json:"surfaceId"`
		MessageID string `json:"messageId"`
	} `json:"surfaces"`
	Running *Run `json:"running"`
	LastRun *struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Input  string `json:"input"`
	} `json:"lastRun"`
}

type historyMessage struct {
	ID         string          `json:"id"`
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"toolCallId"`
	ToolCalls  []struct {
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"toolCalls"`
}

func parseHistory(raw []byte) (*history, error) {
	var in struct {
		history
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, notButter("messages", err)
	}
	if in.Messages == nil {
		return nil, notButter("messages", errors.New("the answer has no messages"))
	}
	h := &in.history
	for _, item := range in.Messages {
		var m historyMessage
		// One that cannot be read, as from a newer server, must not cost
		// the others.
		if json.Unmarshal(item, &m) == nil {
			h.Messages = append(h.Messages, m)
		}
	}
	return h, nil
}

func parseUI(raw []byte) (*a2ui.Store, *Run, error) {
	var head struct {
		Running *Run `json:"running"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, nil, notButter("ui", err)
	}
	surfaces, err := a2ui.ParseSnapshot(raw)
	return surfaces, head.Running, err
}

// agrees reports whether the two answers are of the same moment, as far as
// they tell.
func (h *history) agrees(surfaces *a2ui.Store, running *Run) bool {
	if (h.Running == nil) != (running == nil) || (running != nil && *running != *h.Running) {
		return false
	}
	have := map[string]bool{}
	for _, s := range surfaces.Surfaces() {
		have[s.ID] = true
	}
	for _, p := range h.Surfaces {
		if !have[p.SurfaceID] {
			return false
		}
	}
	return true
}

func (h *history) conversation(surfaces *a2ui.Store, surfacesErr error) *Conversation {
	c := &Conversation{Running: h.Running, SurfacesErr: surfacesErr, store: surfaces, places: map[string]string{}}
	if c.store == nil {
		c.store = a2ui.NewStore()
	}
	// The calls without a result so far, by ID. Some models count their
	// calls anew in each answer, so that an ID comes again, in a later
	// message and also within one, which holds all the steps of a run. The
	// results come in the order of the calls.
	calls := map[string][]*ToolCall{}
	for _, m := range h.Messages {
		msg := Message{ID: m.ID, Role: Role(m.Role)}
		switch msg.Role {
		case RoleUser:
			msg.Parts = userParts(m.Content)
		case RoleAssistant:
			if s := text(m.Content); s != "" {
				msg.Parts = append(msg.Parts, Text(s))
			}
			for _, tc := range m.ToolCalls {
				delete(calls, tc.ID) // one of an earlier message
			}
			for _, tc := range m.ToolCalls {
				call := &ToolCall{ID: tc.ID, Name: tc.Function.Name, Args: tc.Function.Arguments}
				calls[tc.ID] = append(calls[tc.ID], call)
				msg.Parts = append(msg.Parts, call)
			}
		case "tool":
			if open := calls[m.ToolCallID]; len(open) > 0 {
				open[0].Result = text(m.Content)
				open[0].State = resultState(open[0].Result)
				calls[m.ToolCallID] = open[1:]
			}
			continue
		default: // one that this client does not know
			continue
		}
		c.turns = append(c.turns, msg)
	}

	// The history says where a surface belongs: the message ID in the
	// snapshot is that of the live run, which the history renames.
	for _, p := range h.Surfaces {
		c.places[p.SurfaceID] = p.MessageID
	}
	for _, q := range h.Interrupts {
		c.asks = append(c.asks, Question{ID: q.ID, Text: q.Message})
	}
	if h.LastRun != nil {
		c.LastRun = &LastRun{Stopped: h.LastRun.Status == "cancelled", Error: h.LastRun.Error, Input: h.LastRun.Input}
	}
	c.arrange()
	return c
}

// arrange puts the surfaces and the questions where they are shown.
func (c *Conversation) arrange() {
	turns := slices.Clone(c.turns)
	at := map[string]int{}
	for i := range turns {
		turns[i].Surfaces = nil
		at[turns[i].ID] = i
	}
	c.Loose, c.Questions = nil, nil
	asked := map[string]bool{}
	for _, s := range c.store.Surfaces() {
		if s.Form != nil {
			asked[s.Form.InterruptID] = true
		}
		if i, ok := at[c.places[s.ID]]; ok {
			turns[i].Surfaces = append(turns[i].Surfaces, s)
		} else {
			c.Loose = append(c.Loose, s)
		}
	}
	for _, q := range c.asks {
		if !asked[q.ID] {
			c.Questions = append(c.Questions, q)
		}
	}
	// What is left of a message that only held what could not be read, or
	// what is gone.
	c.Messages = slices.DeleteFunc(turns, func(m Message) bool {
		return len(m.Surfaces) == 0 && !slices.ContainsFunc(m.Parts, func(p Part) bool { _, place := p.(Place); return !place })
	})
}

// text is the content of a message that has only text.
func text(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var out []string
	for _, p := range userParts(content) {
		if t, ok := p.(Text); ok {
			out = append(out, string(t))
		}
	}
	return strings.Join(out, "\n\n")
}

// userParts is the content of a user's turn: text, or a list of parts once
// it has a picture.
func userParts(content json.RawMessage) []Part {
	var s string
	if json.Unmarshal(content, &s) == nil {
		if s == "" {
			return nil
		}
		return []Part{Text(s)}
	}
	var list []json.RawMessage
	_ = json.Unmarshal(content, &list)
	var parts []Part
	for _, raw := range list {
		var p struct {
			Type   string `json:"type"`
			Text   string `json:"text"`
			Source struct {
				Type     string `json:"type"`
				Value    string `json:"value"`
				MIMEType string `json:"mimeType"`
			} `json:"source"`
		}
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		switch p.Type {
		case "text":
			if p.Text != "" {
				parts = append(parts, Text(p.Text))
			}
		case "image":
			img := Image{}
			if p.Source.Type == "data" {
				img = picture(p.Source.Value)
			}
			parts = append(parts, img)
		}
	}
	return parts
}

// picture decodes an inline picture. What its bytes are counts, not what
// the message calls them.
func picture(encoded string) Image {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return Image{}
	}
	switch t := http.DetectContentType(data); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return Image{MIMEType: t, Data: data}
	}
	return Image{}
}

// resultState tells a failure by what ADK answers for one: an object whose
// "error" says something.
func resultState(result string) ToolState {
	var r struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal([]byte(result), &r) != nil {
		return ToolDone
	}
	switch string(bytes.TrimSpace(r.Error)) {
	case "", "null", `""`, "false", "{}", "[]":
		return ToolDone
	}
	return ToolFailed
}
