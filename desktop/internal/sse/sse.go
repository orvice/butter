// Package sse reads Server-Sent Events from a response body.
//
// The AG-UI Go SDK has an SSE client, but it only sends POST requests and
// does not report the status of the response, so the desktop client reads
// the streams itself.
package sse

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// MaxEventBytes bounds one event. The server ends a run's log at 8 MiB, so
// no event of one is larger.
const MaxEventBytes = 16 << 20

var (
	// ErrTooLarge reports an event longer than the reader's limit. The
	// stream is of no more use.
	ErrTooLarge = errors.New("sse: an event is too large")
	// ErrEncoding reports a line that is not UTF-8.
	ErrEncoding = errors.New("sse: the stream is not UTF-8")
)

// Event is one dispatched event.
type Event struct {
	// Name is the "event" field, "message" when there is none.
	Name string
	// ID is the event's own "id" field, empty when it has none.
	ID string
	// Data is the "data" lines, joined with a newline.
	Data string
}

// Reader splits a stream into events.
type Reader struct {
	r      *bufio.Reader
	limit  int
	skipLF bool
	begun  bool
	line   []byte
}

// NewReader returns a reader of r that refuses an event of more than limit
// bytes; 0 means MaxEventBytes.
func NewReader(r io.Reader, limit int) *Reader {
	if limit <= 0 {
		limit = MaxEventBytes
	}
	return &Reader{r: bufio.NewReaderSize(r, 32<<10), limit: limit}
}

// Next returns the next event that has data. Comments, such as the server's
// heartbeat, and events without data are skipped. At the end of the stream
// it returns io.EOF; an event that the stream did not complete is dropped,
// as the specification says.
func (r *Reader) Next() (Event, error) {
	var (
		ev      Event
		data    strings.Builder
		hasData bool
	)
	for {
		line, err := r.readLine(data.Len())
		if err != nil {
			return Event{}, err
		}
		if line == "" {
			if !hasData {
				ev = Event{}
				continue
			}
			ev.Data = data.String()
			if ev.Name == "" {
				ev.Name = "message"
			}
			return ev, nil
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field { // "" is a comment
		case "data":
			if hasData {
				data.WriteByte('\n')
			}
			hasData = true
			data.WriteString(value)
		case "event":
			ev.Name = value
		case "id":
			if !strings.ContainsRune(value, 0) {
				ev.ID = value
			}
		}
	}
}

// readLine returns the next line without its end: LF, CRLF or CR. A CR ends
// the line at once; whether an LF follows is only seen with the next line,
// so that an event is not held back until more arrives.
func (r *Reader) readLine(held int) (string, error) {
	r.line = r.line[:0]
	for {
		b, err := r.r.ReadByte()
		if err != nil {
			return "", err
		}
		if b == '\n' && r.skipLF {
			r.skipLF = false
			continue
		}
		r.skipLF = b == '\r'
		if b != '\n' && b != '\r' {
			r.line = append(r.line, b)
			if held+len(r.line) > r.limit {
				return "", fmt.Errorf("%w: more than %d bytes", ErrTooLarge, r.limit)
			}
			continue
		}
		if !utf8.Valid(r.line) {
			return "", ErrEncoding
		}
		line := string(r.line)
		if !r.begun {
			r.begun = true
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		return line, nil
	}
}
