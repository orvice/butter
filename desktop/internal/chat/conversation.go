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

// Conversation is what the server has of one thread.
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
	// LastRun is how the last run ended, if it failed or was stopped.
	LastRun *LastRun
}

// Empty reports whether there is nothing to show.
func (c *Conversation) Empty() bool {
	return len(c.Messages) == 0 && len(c.Questions) == 0 && len(c.Loose) == 0 &&
		c.SurfacesErr == nil && c.Running == nil && c.LastRun == nil
}

// Message is one turn.
type Message struct {
	ID       string
	Role     Role
	Parts    []Part
	Surfaces []a2ui.Surface
}

// Part is a piece of a message: Text, Image or *ToolCall.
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

func (Text) part()      {}
func (Image) part()     {}
func (*ToolCall) part() {}

// ToolState is how far a tool call is.
type ToolState int

const (
	// ToolWaiting is a call whose result somebody still has to give.
	ToolWaiting ToolState = iota
	ToolDone
	ToolFailed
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
			surfaces    []a2ui.Surface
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
			conv := history.conversation(surfaces, surfacesErr)
			if conv.Running == nil {
				conv.Running = running
			}
			return conv, nil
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

func parseUI(raw []byte) ([]a2ui.Surface, *Run, error) {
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
func (h *history) agrees(surfaces []a2ui.Surface, running *Run) bool {
	if (h.Running == nil) != (running == nil) || (running != nil && *running != *h.Running) {
		return false
	}
	have := map[string]bool{}
	for _, s := range surfaces {
		have[s.ID] = true
	}
	for _, p := range h.Surfaces {
		if !have[p.SurfaceID] {
			return false
		}
	}
	return true
}

func (h *history) conversation(surfaces []a2ui.Surface, surfacesErr error) *Conversation {
	c := &Conversation{Running: h.Running, SurfacesErr: surfacesErr}
	// The calls without a result so far, by ID. Some models count their
	// calls anew in each answer, so that an ID comes again, in a later
	// message and also within one, which holds all the steps of a run. The
	// results come in the order of the calls.
	calls := map[string][]*ToolCall{}
	at := map[string]int{}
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
		at[m.ID] = len(c.Messages)
		c.Messages = append(c.Messages, msg)
	}

	place := map[string]string{}
	for _, p := range h.Surfaces {
		place[p.SurfaceID] = p.MessageID
	}
	asked := map[string]bool{}
	for _, s := range surfaces {
		if s.Form != nil {
			asked[s.Form.InterruptID] = true
		}
		// The history says where a surface belongs: the message ID in the
		// snapshot is that of the live run, which the history renames.
		if i, ok := at[place[s.ID]]; ok {
			c.Messages[i].Surfaces = append(c.Messages[i].Surfaces, s)
		} else {
			c.Loose = append(c.Loose, s)
		}
	}
	for _, q := range h.Interrupts {
		if !asked[q.ID] {
			c.Questions = append(c.Questions, Question{ID: q.ID, Text: q.Message})
		}
	}
	// What is left of a message that only held what could not be read.
	c.Messages = slices.DeleteFunc(c.Messages, func(m Message) bool { return len(m.Parts) == 0 && len(m.Surfaces) == 0 })
	if h.LastRun != nil {
		c.LastRun = &LastRun{Stopped: h.LastRun.Status == "cancelled", Error: h.LastRun.Error, Input: h.LastRun.Input}
	}
	return c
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
