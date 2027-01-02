package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/sse"
)

// The server's limits on one turn (internal/userinput).
const (
	MaxTextBytes  = 1 << 20
	MaxImageBytes = 10 << 20
	MaxImages     = 10
	MaxTurnBytes  = 20 << 20
)

// Turn is what the user sends: a message, or the answer to one question.
type Turn struct {
	// RunID names the run that the turn starts. The server runs an ID only
	// once, so sending a turn again under the same one is safe.
	RunID  string
	Text   string
	Images []Image
	// Before is set for a turn that was sent before under this RunID, and may
	// have arrived then: the conversation as it was. What the server has more
	// than that can be this turn.
	Before *Conversation
	// Answer is set for the answer to one question. Without it, the server
	// takes a message as the answer to the oldest one, if there is any.
	Answer *Answer
}

// Answer says which question a Turn answers: with its Text, or with Values
// for the fields of Form.
type Answer struct {
	QuestionID string
	// SurfaceID and Form are those of the form.
	SurfaceID string
	Form      *a2ui.Form
	Values    map[string]string
}

// localTurn begins the ID of a turn that was sent here, until the server's
// is known.
const localTurn = "turn "

// Message is the turn as the server will show it in the history.
func (t Turn) Message() Message {
	m := Message{ID: localTurn + t.RunID, Role: RoleUser, Answer: t.Answer != nil}
	text := strings.TrimSpace(t.Text)
	if t.Answer != nil && t.Answer.Form != nil {
		text = t.Answer.Form.Readable(t.Answer.Values)
	}
	if text != "" {
		m.Parts = append(m.Parts, Text(text))
	}
	for _, img := range t.Images {
		m.Parts = append(m.Parts, img)
	}
	return m
}

// Same reports whether t and o say the same.
func (t Turn) Same(o Turn) bool { return sameTurn(t.Message(), o.Message()) }

// body is the request. Only this turn goes out: the server has the others.
func (t Turn) body(threadID string) ([]byte, error) {
	type source struct {
		Type     string `json:"type"`
		Value    string `json:"value"`
		MIMEType string `json:"mimeType"`
	}
	type part struct {
		Type   string  `json:"type"`
		Text   string  `json:"text,omitempty"`
		Source *source `json:"source,omitempty"`
	}
	messages, resume := []any{}, []any{}
	if a := t.Answer; a != nil {
		var payload any = strings.TrimSpace(t.Text)
		if a.Form != nil {
			values := map[string]string{}
			for i := range a.Form.Fields {
				f := &a.Form.Fields[i]
				values[f.Name] = f.Clean(a.Values[f.Name])
			}
			payload = map[string]any{"butterForm": map[string]any{
				"version": a2ui.Version, "surfaceId": a.SurfaceID, "revision": a.Form.Revision, "token": a.Form.Token, "values": values,
			}}
		}
		resume = append(resume, map[string]any{"interruptId": a.QuestionID, "status": "resolved", "payload": payload})
	} else {
		var content any = strings.TrimSpace(t.Text)
		if len(t.Images) > 0 {
			var parts []part
			if content != "" {
				parts = append(parts, part{Type: "text", Text: strings.TrimSpace(t.Text)})
			}
			for _, img := range t.Images {
				parts = append(parts, part{Type: "image", Source: &source{"data", base64.StdEncoding.EncodeToString(img.Data), img.MIMEType}})
			}
			content = parts
		}
		messages = append(messages, map[string]any{"id": t.RunID, "role": "user", "content": content})
	}
	req := map[string]any{
		"threadId": threadID, "runId": t.RunID, "messages": messages,
		"tools": []any{}, "context": []any{}, "state": nil,
		"forwardedProps": map[string]any{
			"butterRun":  map[string]any{"detach": true},
			"butterA2UI": map[string]any{"version": a2ui.Version, "catalogs": []string{"butter-basic-v1"}},
		},
	}
	if len(resume) > 0 {
		req["resume"] = resume
	}
	return json.Marshal(req)
}

// SendError is a turn that the server did not take, as far as Unknown
// allows to say.
type SendError struct {
	// Unknown is whether the turn may have arrived all the same: it went
	// out, and no answer of the server came back.
	Unknown bool
	// Status and Code are the server's, where it answered.
	Status int
	Code   string
	// Fields has what the server found wrong with a form, by field.
	Fields map[string]string
	Err    error
}

func (e *SendError) Error() string { return e.Err.Error() }
func (e *SendError) Unwrap() error { return e.Err }

// Busy reports whether another run was going on in the conversation.
func (e *SendError) Busy() bool { return e.Status == http.StatusConflict && e.Code == "" }

// Ran reports whether the turn had been sent before and did run.
func (e *SendError) Ran() bool { return e.Code == "run_exists" }

// Final reports whether the turn did not run before either. The server looks
// for a run of the same ID before it looks at a form.
func (e *SendError) Final() bool { return strings.HasPrefix(e.Code, "form_") }

// Start sends turn and returns the events of the run that it starts. The
// run is the server's from then on: it goes on when the stream is closed.
// Any error is a *SendError.
func (c *Client) Start(ctx context.Context, t Thread, turn Turn) (*Stream, error) {
	body, err := turn.body(t.ID)
	if err != nil {
		return nil, &SendError{Err: err}
	}
	ctx, cancel := context.WithCancel(ctx)
	// A body that did not go out whole is no request that the server takes.
	var sent atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) {
		if i.Err == nil {
			sent.Store(true)
		}
	}})
	address := fmt.Sprintf("%s/agui/%s", c.access.APIBase(), url.PathEscape(t.AgentID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		cancel()
		return nil, &SendError{Err: authapi.Classify("send", err)}
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	res, err := c.access.Do(req)
	if err != nil {
		cancel()
		return nil, &SendError{Unknown: sent.Load(), Err: authapi.Classify("send", err)}
	}
	if res.StatusCode == http.StatusOK && hasType(res, "text/event-stream") {
		return newStream(res, cancel), nil
	}
	defer cancel()
	defer res.Body.Close()
	return nil, refusal(res)
}

// refusal reads why the server did not take a turn.
func refusal(res *http.Response) *SendError {
	var answer struct {
		Error  string            `json:"error"`
		Code   string            `json:"code"`
		Fields map[string]string `json:"fieldErrors"`
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	butter := json.Unmarshal(raw, &answer) == nil && answer.Error != ""
	e := &SendError{Status: res.StatusCode, Code: answer.Code, Fields: answer.Fields, Err: authapi.StatusError("send", res.StatusCode)}
	// What stands between can give up on a request that did arrive.
	e.Unknown = !butter && (res.StatusCode < 400 || res.StatusCode >= 500)
	return e
}

// Stop asks the server to end the run that is going on in conversation t,
// whichever it is. It reports false if there is none that can be stopped.
func (c *Client) Stop(ctx context.Context, t Thread) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	res, err := c.do(ctx, http.MethodPost, t, "stop", "application/json")
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusAccepted:
		return true, nil
	case http.StatusNoContent:
		return false, nil
	}
	return false, authapi.StatusError("stop", res.StatusCode)
}

func newStream(res *http.Response, cancel context.CancelFunc) *Stream {
	idle := time.AfterFunc(streamIdle, cancel)
	return &Stream{
		body:   res.Body,
		events: sse.NewReader(watched{res.Body, idle}, 0),
		cancel: func() { idle.Stop(); cancel() },
	}
}

// recorded is a turn's text as the server notes it for a run that fails:
// the texts joined, and cut after 4096 bytes. It notes none for the answer
// to one question.
func recorded(m Message) string {
	const limit = 4096
	if m.Answer {
		return ""
	}
	var texts []string
	for _, p := range m.Parts {
		if t, ok := p.(Text); ok {
			texts = append(texts, string(t))
		}
	}
	s := strings.Join(texts, " ")
	if len(s) <= limit {
		return s
	}
	cut := limit
	for !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// Restorable returns what the last run was to answer, to be sent again,
// unless it succeeded or there is nothing that can be.
func (c *Conversation) Restorable() (Turn, bool) {
	if c.LastRun == nil || c.Running != nil {
		return Turn{}, false
	}
	for i := len(c.turns) - 1; i >= 0; i-- {
		if c.turns[i].Role != RoleUser {
			continue
		}
		if c.turns[i].Answer {
			return Turn{}, false
		}
		if recorded(c.turns[i]) != c.LastRun.Input {
			break
		}
		turn := turnOf(c.turns[i])
		return turn, turn.Text != "" || len(turn.Images) > 0
	}
	return Turn{Text: c.LastRun.Input}, strings.TrimSpace(c.LastRun.Input) != ""
}

func turnOf(m Message) Turn {
	var t Turn
	var texts []string
	for _, p := range m.Parts {
		switch p := p.(type) {
		case Text:
			texts = append(texts, string(p))
		case Image:
			if p.Data != nil {
				t.Images = append(t.Images, p)
			}
		}
	}
	t.Text = strings.Join(texts, "\n\n")
	return t
}

var errNoEvents = errors.New("the answer is not an event stream")
