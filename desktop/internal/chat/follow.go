package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/sse"
)

// The server sends a heartbeat while a run is quiet, so a stream without
// any byte for this long is dead.
const streamIdle = 60 * time.Second

// Event is one AG-UI event.
type Event struct {
	Type string
	// Name is set for a CUSTOM event.
	Name string
	// Raw is the whole event.
	Raw json.RawMessage
}

// Ends reports whether the stream has nothing more to tell after e: the run
// ended, or the server cannot follow it to its end.
func (e Event) Ends() bool {
	switch e.Type {
	case "RUN_FINISHED", "RUN_ERROR":
		return true
	case "CUSTOM":
		return e.Name == "butter.fallback"
	}
	return false
}

// Stream is the events of a run.
type Stream struct {
	body   io.Closer
	events *sse.Reader
	cancel context.CancelFunc
}

// Next returns the next event, and io.EOF at the end of the stream. What
// cannot be read as an event is skipped.
func (s *Stream) Next() (Event, error) {
	for {
		ev, err := s.events.Next()
		if err == io.EOF {
			return Event{}, io.EOF
		}
		if err != nil {
			return Event{}, authapi.Classify("run", err)
		}
		var head struct {
			Type string `json:"type"`
			Name string `json:"name"`
		}
		if json.Unmarshal([]byte(ev.Data), &head) != nil || head.Type == "" {
			continue
		}
		return Event{Type: head.Type, Name: head.Name, Raw: json.RawMessage(ev.Data)}, nil
	}
}

// Close stops following the run, which goes on.
func (s *Stream) Close() error {
	s.cancel()
	return s.body.Close()
}

// Attach follows the run of conversation t, from its start. It returns nil
// when the server has no run that can be followed.
func (c *Client) Attach(ctx context.Context, t Thread) (*Stream, error) {
	ctx, cancel := context.WithCancel(ctx)
	res, err := c.get(ctx, t, "run", "text/event-stream")
	if err != nil {
		cancel()
		return nil, err
	}
	switch {
	case res.StatusCode == http.StatusNoContent:
		err = nil
	case res.StatusCode != http.StatusOK:
		err = authapi.StatusError("run", res.StatusCode)
	case !hasType(res, "text/event-stream"):
		err = notButter("run", errors.New("the answer is not an event stream"))
	default:
		idle := time.AfterFunc(streamIdle, cancel)
		return &Stream{
			body:   res.Body,
			events: sse.NewReader(watched{res.Body, idle}, 0),
			cancel: func() { idle.Stop(); cancel() },
		}, nil
	}
	cancel()
	_ = res.Body.Close()
	return nil, err
}

// watched puts off idle with every byte that arrives.
type watched struct {
	io.Reader
	idle *time.Timer
}

func (w watched) Read(p []byte) (int, error) {
	n, err := w.Reader.Read(p)
	if n > 0 {
		w.idle.Reset(streamIdle)
	}
	return n, err
}

// WaitForRun waits until the run that is going on in conversation t has
// ended, as far as it can tell, and returns then. It follows the run where
// the server offers that, and else waits a while that grows with attempt,
// which counts from 0. Either way the caller reads the conversation again,
// which says whether a run is going on.
func (c *Client) WaitForRun(ctx context.Context, t Thread, attempt int) error {
	if attempt == 0 && c.follow(ctx, t) {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(pause(attempt)):
		return nil
	}
}

func pause(attempt int) time.Duration {
	return min(time.Second<<min(attempt, 3), 5*time.Second)
}

// follow reports whether it saw the run end.
func (c *Client) follow(ctx context.Context, t Thread) bool {
	s, err := c.Attach(ctx, t)
	if err != nil || s == nil {
		return false
	}
	defer s.Close()
	for {
		ev, err := s.Next()
		if err != nil {
			return false
		}
		if ev.Ends() {
			return ev.Type != "CUSTOM"
		}
	}
}
