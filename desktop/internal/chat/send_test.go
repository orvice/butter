package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
	"go.orx.me/apps/butter/desktop/internal/authapi"
)

var form = &a2ui.Form{InterruptID: "i1", Token: "tok", Revision: 1, Title: "Deploy", Question: "Which?", Fields: []a2ui.Field{
	{Name: "env", Label: "Env", Type: a2ui.FieldChoice, Options: []a2ui.Option{{Value: "p", Label: "Production"}}},
	{Name: "why", Label: "Why", Type: a2ui.FieldText, MaxLength: 9},
}}

func TestTheRequest(t *testing.T) {
	img := Image{MIMEType: "image/png", Data: []byte("abc")}
	const head = `"runId":"r","state":null,"threadId":"t/1","tools":[]}`
	const props = `{"context":[],"forwardedProps":{"butterA2UI":{"catalogs":["butter-basic-v1"],"version":"v0.9.1"},"butterRun":{"detach":true}},"messages":`
	const pic = `{"type":"image","source":{"type":"data","value":"YWJj","mimeType":"image/png"}}`
	for name, tt := range map[string]struct {
		turn Turn
		want string
	}{
		"text":    {Turn{RunID: "r", Text: " hi\n"}, props + `[{"content":"hi","id":"r","role":"user"}],` + head},
		"both":    {Turn{RunID: "r", Text: "hi", Images: []Image{img, img}}, props + `[{"content":[{"type":"text","text":"hi"},` + pic + `,` + pic + `],"id":"r","role":"user"}],` + head},
		"picture": {Turn{RunID: "r", Text: " ", Images: []Image{img}}, props + `[{"content":[` + pic + `],"id":"r","role":"user"}],` + head},
		"answer": {Turn{RunID: "r", Text: "yes ", Answer: &Answer{QuestionID: "i"}},
			props + `[],"resume":[{"interruptId":"i","payload":"yes","status":"resolved"}],` + head},
		"form": {Turn{RunID: "r", Answer: &Answer{QuestionID: "i1", SurfaceID: "s", Form: form, Values: map[string]string{"env": "p", "why": " x ", "else": "?"}}},
			props + `[],"resume":[{"interruptId":"i1","payload":{"butterForm":{"revision":1,"surfaceId":"s","token":"tok","values":{"env":"p","why":"x"},"version":"v0.9.1"}},"status":"resolved"}],` + head},
	} {
		t.Run(name, func(t *testing.T) {
			var got string
			c := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				got = r.Method + " " + r.URL.EscapedPath() + " " + r.Header.Get("Content-Type") + " " + string(raw)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"type\":\"RUN_FINISHED\"}\n\n")
			}))
			s, err := c.Start(t.Context(), thread, tt.turn)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if ev, err := s.Next(); err != nil || ev.Type != "RUN_FINISHED" {
				t.Errorf("got %+v, %v", ev, err)
			}
			if want := "POST /api/agui/a%201 application/json " + tt.want; got != want {
				t.Errorf("sent\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// Whether a turn can have arrived decides if it may be given back.
func TestARefusedTurn(t *testing.T) {
	for name, tt := range map[string]struct {
		status  int
		body    string
		unknown bool
		kind    authapi.Kind
		check   func(*SendError) bool
	}{
		"busy":       {409, `{"error":"a run is already in progress"}`, false, authapi.KindUnknown, (*SendError).Busy},
		"ran":        {409, `{"error":"already ran","code":"run_exists"}`, false, authapi.KindUnknown, func(e *SendError) bool { return e.Ran() && !e.Busy() }},
		"form":       {422, `{"error":"x","code":"form_invalid","fieldErrors":{"env":"required"}}`, false, authapi.KindUnknown, func(e *SendError) bool { return e.Fields["env"] == "required" }},
		"no session": {401, `{"error":"unauthorized"}`, false, authapi.KindSessionExpired, nil},
		"not ready":  {503, `{"error":"session lock unavailable"}`, false, authapi.KindUnavailable, nil},
		"a proxy":    {502, `<html>`, true, authapi.KindUnavailable, nil},
		"its 503":    {503, ``, true, authapi.KindUnavailable, nil},
		"its 413":    {413, `<html>`, false, authapi.KindUnknown, nil},
		"a page":     {200, `<html>`, true, authapi.KindNotButter, nil},
	} {
		t.Run(name, func(t *testing.T) {
			c := serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			_, err := c.Start(t.Context(), thread, Turn{RunID: "r", Text: "x"})
			var e *SendError
			if !errors.As(err, &e) || e.Unknown != tt.unknown || authapi.KindOf(err) != tt.kind || (tt.check != nil && !tt.check(e)) {
				t.Errorf("got %+v, %v", e, err)
			}
		})
	}
}

func TestNoAnswerAtAll(t *testing.T) {
	var e *SendError
	// Nobody listens.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	_, err = New(fakeAccess{"http://" + l.Addr().String() + "/api"}).Start(t.Context(), thread, Turn{RunID: "r", Text: "x"})
	if !errors.As(err, &e) || e.Unknown {
		t.Errorf("not connected: %+v", e)
	}

	// It arrived, and the connection is lost.
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()
	_, err = New(fakeAccess{srv.URL + "/api"}).Start(t.Context(), thread, Turn{RunID: "r", Text: "x"})
	if !errors.As(err, &e) || !e.Unknown {
		t.Errorf("connection lost: %+v", e)
	}

	// Lost before all of it was sent: the server cannot read half of it.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	held := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadFull(r.Body, make([]byte, 10))
		cancel()
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	defer held.Close()
	_, err = New(fakeAccess{held.URL + "/api"}).Start(ctx, thread, Turn{RunID: "r", Images: []Image{{MIMEType: "image/png", Data: make([]byte, MaxImageBytes)}}})
	if !errors.As(err, &e) || e.Unknown {
		t.Errorf("half sent: %+v", e)
	}
}

func TestStop(t *testing.T) {
	for status, want := range map[int]struct {
		ok   bool
		kind authapi.Kind
	}{202: {true, authapi.KindUnknown}, 204: {false, authapi.KindUnknown}, 503: {false, authapi.KindUnavailable}} {
		var asked string
		ok, err := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked = r.Method + " " + r.URL.EscapedPath()
			w.WriteHeader(status)
		})).Stop(t.Context(), thread)
		if ok != want.ok || (err != nil) != (status == 503) || authapi.KindOf(err) != want.kind || asked != "POST /api/agui/a%201/threads/t%2F1/stop" {
			t.Errorf("%d: %v, %v, %s", status, ok, err, asked)
		}
	}
}

func TestRestorable(t *testing.T) {
	long := strings.Repeat("中", 2000) // 6000 bytes
	cut := strings.Repeat("中", 1365) + "…"
	pic := `{"type":"image","source":{"type":"data","value":"iVBORw0KGgoAAAAAAAAAAAAAAAAAAAAA"}}`
	quote := func(s string) string { raw, _ := json.Marshal(s); return string(raw) }
	for name, tt := range map[string]struct {
		content, input string
		text           string
		images         int
		ok             bool
	}{
		"the turn":            {quote("go on"), "go on", "go on", 0, true},
		"with a picture":      {`[{"type":"text","text":"look"},` + pic + `]`, "look", "look", 1, true},
		"two texts":           {`[{"type":"text","text":"a"},{"type":"text","text":"b"}]`, "a b", "a\n\nb", 0, true},
		"only a picture":      {`[` + pic + `]`, "", "", 1, true},
		"a long one":          {quote(long), cut, long, 0, true},
		"another turn":        {quote("before"), "never stored", "never stored", 0, true},
		"an answer to a form": {quote("Deploy\nEnv: p"), "", "", 0, false},
	} {
		c := read(t, `{"messages":[{"id":"0","role":"user","content":"first"},{"id":"1","role":"user","content":`+tt.content+`}],"lastRun":{"status":"failed","input":`+quote(tt.input)+`}}`, noUI)
		if got, ok := c.Restorable(); ok != tt.ok || got.Text != tt.text || len(got.Images) != tt.images {
			t.Errorf("%s: %q, %d pictures, %v", name, got.Text, len(got.Images), ok)
		}
	}
	if _, ok := read(t, `{"messages":[{"id":"1","role":"user","content":"x"}]}`, noUI).Restorable(); ok {
		t.Error("a run that did not fail")
	}
}
