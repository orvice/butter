package chat

import (
	"context"
	"encoding/json"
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
	}
	return e.Lost()
}

// Lost reports whether the server cannot follow the run any further, which
// may still be going on. It says so at the end of the stream, and attaching
// again would end the same way.
func (e Event) Lost() bool { return e.Type == "CUSTOM" && e.Name == "butter.fallback" }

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
	res, err := c.do(ctx, http.MethodGet, t, "run", "text/event-stream")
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
		err = notButter("run", errNoEvents)
	default:
		return newStream(res, cancel), nil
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
