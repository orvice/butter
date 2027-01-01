package mcpgateway

import (
	"bytes"
	"io"
	"strconv"
	"time"
)

// maxField bounds what is kept of the name of an event and its ID.
const maxField = 1024

// eventSink takes the events of a stream.
type eventSink interface {
	// data takes the next part of the data of an event.
	data(event string, part []byte) error
	// end ends an event that had data.
	end() error
	// discard forgets an event that will not end.
	discard()
}

// eventParser reads a stream of server-sent events as it arrives, however long
// its lines are. IDs and retry times stay with the gateway, which resumes broken
// streams itself. Events without data, which only carry an ID, go no further.
type eventParser struct {
	sink eventSink

	field   []byte // the name of the field, until it is known
	known   bool
	value   []byte // of event, id and retry
	trimmed bool   // whether the space after the colon has been seen to
	afterCR bool

	event   string
	started bool // whether the event has data that is not empty
	lines   int  // of data
	id      string

	lastID string
	retry  time.Duration
	events int
	err    error
}

func (p *eventParser) write(chunk []byte) error {
	for len(chunk) > 0 && p.err == nil {
		if p.afterCR {
			p.afterCR = false
			if chunk[0] == '\n' {
				chunk = chunk[1:]
				continue
			}
		}
		i := bytes.IndexAny(chunk, "\r\n")
		if i < 0 {
			p.part(chunk)
			break
		}
		p.part(chunk[:i])
		p.afterCR = chunk[i] == '\r'
		chunk = chunk[i+1:]
		p.endLine()
	}
	return p.err
}

// atLineStart reports whether a line of the gateway's own may be written now.
func (p *eventParser) atLineStart() bool { return !p.started }

func (p *eventParser) part(part []byte) {
	if !p.known {
		name, rest, found := bytes.Cut(part, []byte(":"))
		if len(p.field)+len(name) <= 8 {
			p.field = append(p.field, name...)
		} else {
			p.field = append(p.field[:0], "other"...)
		}
		if !found {
			return
		}
		p.known, part = true, rest
	}
	if !p.trimmed && len(part) > 0 {
		p.trimmed = true
		part = bytes.TrimPrefix(part, []byte(" "))
	}
	if len(part) == 0 {
		return
	}
	switch string(p.field) {
	case "data":
		p.emit(part)
	case "event", "id", "retry":
		if len(p.value)+len(part) <= maxField {
			p.value = append(p.value, part...)
		}
	}
}

func (p *eventParser) emit(part []byte) {
	if !p.started {
		p.started = true
	} else if p.lines > 0 {
		p.err = p.sink.data(p.event, []byte("\n"))
	}
	p.lines = 0
	if p.err == nil {
		p.err = p.sink.data(p.event, part)
	}
}

func (p *eventParser) endLine() {
	field, blank := string(p.field), len(p.field) == 0 && !p.known
	switch field {
	case "data":
		p.lines++
	case "event":
		p.event = string(p.value)
	case "id":
		p.id = string(p.value)
	case "retry":
		if ms, err := strconv.Atoi(string(p.value)); err == nil && ms >= 0 {
			p.retry = time.Duration(ms) * time.Millisecond
		}
	}
	if blank {
		if p.id != "" {
			p.lastID = p.id
		}
		if p.started {
			p.events++
			p.err = p.sink.end()
		}
		p.event, p.started, p.lines = "", false, 0
	}
	p.field, p.value, p.known, p.trimmed = p.field[:0], p.value[:0], false, false
}

// drop forgets an event that the end of the stream cut off.
func (p *eventParser) drop() (cut bool) {
	cut = p.started
	p.sink.discard()
	*p = eventParser{sink: p.sink, lastID: p.lastID, retry: p.retry, events: p.events}
	return cut
}

// callSink passes the events of a call on as they arrive and finds its result.
type callSink struct {
	out  io.Writer
	scan scanner
	open bool
	done outcome
}

func (s *callSink) data(event string, part []byte) error {
	if !s.open {
		s.open = true
		if event != "" {
			if _, err := io.WriteString(s.out, "event: "+event+"\n"); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(s.out, "data: "); err != nil {
			return err
		}
	}
	s.scan.write(part)
	// A line break between lines of data is a space to JSON.
	if len(part) == 1 && part[0] == '\n' {
		part = []byte(" ")
	}
	_, err := s.out.Write(part)
	return err
}

func (s *callSink) end() error {
	if result := s.scan.outcome(); result != outcomeNone {
		s.done = result
	}
	s.scan, s.open = scanner{}, false
	_, err := io.WriteString(s.out, "\n\n")
	return err
}

func (s *callSink) discard() { s.scan, s.open = scanner{}, false }

// filterSink holds each event back until it has been filtered.
type filterSink struct {
	out    io.Writer
	filter func([]byte) ([]byte, outcome, error)
	event  string
	buf    bytes.Buffer
	done   outcome
}

func (s *filterSink) data(event string, part []byte) error {
	s.event = event
	if s.buf.Len()+len(part) > maxParsed {
		return errTooLarge
	}
	s.buf.Write(part)
	return nil
}

func (s *filterSink) end() error {
	defer s.buf.Reset()
	body, result, err := s.filter(s.buf.Bytes())
	if err != nil {
		return errMalformed
	}
	if result != outcomeNone {
		s.done = result
	}
	head := "data: "
	if s.event != "" {
		head = "event: " + s.event + "\n" + head
	}
	_, err = s.out.Write(append(append([]byte(head), body...), "\n\n"...))
	return err
}

func (s *filterSink) discard() { s.buf.Reset() }
