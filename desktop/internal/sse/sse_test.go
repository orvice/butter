package sse

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func all(r *Reader) ([]Event, error) {
	var out []Event
	for {
		ev, err := r.Next()
		if err != nil {
			return out, err
		}
		out = append(out, ev)
	}
}

func TestNext(t *testing.T) {
	for name, tt := range map[string]struct {
		in   string
		want []Event
	}{
		"one event":            {"data: a\n\n", []Event{{Name: "message", Data: "a"}}},
		"name and id":          {"event: x\nid: 7\ndata: a\n\n", []Event{{Name: "x", ID: "7", Data: "a"}}},
		"lines of data":        {"data: a\ndata:\ndata:  b\n\n", []Event{{Name: "message", Data: "a\n\n b"}}},
		"CRLF":                 {"data: a\r\ndata: b\r\n\r\n", []Event{{Name: "message", Data: "a\nb"}}},
		"CR":                   {"data: a\r\rdata: b\r\r", []Event{{Name: "message", Data: "a"}, {Name: "message", Data: "b"}}},
		"mixed ends":           {"data: a\r\n\ndata: b\n\r\n", []Event{{Name: "message", Data: "a"}, {Name: "message", Data: "b"}}},
		"heartbeats":           {": heartbeat\n\n:\n\ndata: a\n: in between\ndata: b\n\n", []Event{{Name: "message", Data: "a\nb"}}},
		"no data":              {"event: x\nid: 1\n\ndata: a\n\n", []Event{{Name: "message", Data: "a"}}},
		"empty data":           {"data\n\n", []Event{{Name: "message"}}},
		"not completed":        {"data: a\n\ndata: b\n", []Event{{Name: "message", Data: "a"}}},
		"unknown field":        {"retry: 10\nfoo\ndata: a\n\n", []Event{{Name: "message", Data: "a"}}},
		"byte order mark":      {"\uFEFFdata: a\n\n", []Event{{Name: "message", Data: "a"}}},
		"more than one byte":   {"data: 你好，🦀\n\n", []Event{{Name: "message", Data: "你好，🦀"}}},
		"colons in data":       {"data: {\"a\":\"b: c\"}\n\n", []Event{{Name: "message", Data: `{"a":"b: c"}`}}},
		"id with a null":       {"id: a\x00\ndata: a\n\n", []Event{{Name: "message", Data: "a"}}},
		"nothing":              {"", nil},
		"a name does not stay": {"event: x\ndata: a\n\ndata: b\n\n", []Event{{Name: "x", Data: "a"}, {Name: "message", Data: "b"}}},
	} {
		t.Run(name, func(t *testing.T) {
			// Whole, and split between any two bytes.
			for _, r := range []io.Reader{strings.NewReader(tt.in), iotest.OneByteReader(strings.NewReader(tt.in))} {
				got, err := all(NewReader(r, 0))
				if err != io.EOF || !slices.Equal(got, tt.want) {
					t.Errorf("got %+v, %v; want %+v", got, err, tt.want)
				}
			}
		})
	}
}

func TestLimitHoldsForOneEvent(t *testing.T) {
	small := strings.Repeat("data: 12345\n\n", 100)
	if got, err := all(NewReader(strings.NewReader(small), 20)); err != io.EOF || len(got) != 100 {
		t.Errorf("small events: %d, %v", len(got), err)
	}
	for name, in := range map[string]string{
		"one line":         "data: " + strings.Repeat("x", 50),
		"many lines":       strings.Repeat("data: 12345\n", 10),
		"an endless line":  ":" + strings.Repeat("x", 50),
		"many empty lines": strings.Repeat("data:\n", 50),
	} {
		if _, err := all(NewReader(strings.NewReader(in), 20)); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBrokenStreams(t *testing.T) {
	if _, err := all(NewReader(strings.NewReader("data: \xff\n\n"), 0)); !errors.Is(err, ErrEncoding) {
		t.Errorf("not UTF-8: %v", err)
	}
	broken := errors.New("reset")
	r := NewReader(io.MultiReader(strings.NewReader("data: a\n\ndata: b"), iotest.ErrReader(broken)), 0)
	if got, err := all(r); !errors.Is(err, broken) || len(got) != 1 {
		t.Errorf("got %+v, %v", got, err)
	}
}

// An event that ends with CR is there before the next byte.
func TestNothingIsHeldBack(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	got := make(chan Event, 1)
	go func() {
		ev, _ := NewReader(pr, 0).Next()
		got <- ev
	}()
	_, _ = pw.Write([]byte("data: a\r\n\r"))
	select {
	case ev := <-got:
		if ev.Data != "a" {
			t.Errorf("got %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the event was held back")
	}
}
