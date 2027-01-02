package contract

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
	"go.orx.me/apps/butter/desktop/internal/account"
	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/live"
)

// line is a connection to the server that can break.
type line struct {
	*httptest.Server
	// drop has the next answer to a turn get lost: the server has the turn,
	// and the client does not hear of it.
	drop  atomic.Bool
	posts atomic.Int32
}

func newLine(t *testing.T, server string) *line {
	t.Helper()
	to, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	l := &line{}
	proxy := httputil.NewSingleHostReverseProxy(to)
	proxy.FlushInterval = -1
	proxy.ErrorLog = nil
	proxy.ModifyResponse = func(res *http.Response) error {
		if res.Request.Method == http.MethodPost && strings.Count(res.Request.URL.Path, "/") == 3 && strings.HasPrefix(res.Request.URL.Path, "/api/agui/") {
			l.posts.Add(1)
			if l.drop.CompareAndSwap(true, false) {
				return errDropped
			}
		}
		return nil
	}
	proxy.ErrorHandler = func(http.ResponseWriter, *http.Request, error) { panic(http.ErrAbortHandler) }
	l.Server = httptest.NewServer(proxy)
	t.Cleanup(l.Close)
	return l
}

var errDropped = errors.New("dropped")

// window is what the app's window would know.
type window struct {
	t        *testing.T
	session  *live.Session
	mu       sync.Mutex
	returned []error
}

func (w *window) Changed(live.State) {}
func (w *window) Found(chat.Turn)    {}
func (w *window) Began(chat.Turn)    {}
func (w *window) Ended(chat.End)     {}
func (w *window) Returned(_ chat.Turn, why error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.returned = append(w.returned, why)
}

func (w *window) now() (live.State, []error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.session.State(), w.returned
}

func (w *window) until(what string, ok func(live.State, []error) bool) live.State {
	w.t.Helper()
	for range 1000 {
		if s, r := w.now(); ok(s, r) {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	s, r := w.now()
	w.t.Fatalf("not %s: %s, returned %v, %+v", what, said(s.Conversation), r, s)
	return s
}

// idle waits for the end of what goes on.
func (w *window) idle() *chat.Conversation {
	w.t.Helper()
	return w.until("idle", func(s live.State, _ []error) bool { return s.Phase == live.Idle && !s.Reading && s.Conversation != nil }).Conversation
}

// said is the texts of a conversation.
func said(c *chat.Conversation) string {
	if c == nil {
		return ""
	}
	var out []string
	for _, m := range c.Messages {
		who := "<"
		if m.Role == chat.RoleUser {
			who = ">"
		}
		if m.Unsaved {
			who = "?"
		}
		// The server has the texts of a reply in one piece.
		var texts []string
		for _, p := range m.Parts {
			if t, ok := p.(chat.Text); ok {
				texts = append(texts, strings.TrimSpace(string(t)))
			}
		}
		if len(texts) > 0 {
			out = append(out, who+strings.Join(texts, "\n\n"))
		}
	}
	return strings.Join(out, " | ")
}

func turn(text string) chat.Turn { return chat.Turn{RunID: uuid.New().String(), Text: text} }

func TestTalkToTheServer(t *testing.T) {
	server := startServer(t)
	l := newLine(t, server)
	// in opens workspace ws over the line that can break.
	in := func(t *testing.T, ws string) (live.API, *seeder) {
		t.Helper()
		m := account.New(credentials.NewMemory(), nil)
		m.PreferWorkspace(ws)
		if _, err := m.UseServer(l.URL); err != nil {
			t.Fatal(err)
		}
		if _, err := m.SignIn(t.Context(), username, password); err != nil {
			t.Fatal(err)
		}
		access, err := m.Access()
		if err != nil {
			t.Fatal(err)
		}
		token, _ := m.Token()
		return live.Client(chat.New(access)), newSeeder(t, server, token, ws)
	}
	api, s := in(t, "chat")
	s.formAgent("approval")
	release := s.boxAgent("slow")
	start := func(t *testing.T, api live.API, agent string) (*live.Session, *window, chat.Thread) {
		w, th := &window{t: t}, chat.Thread{ID: uuid.New().String(), AgentID: agent}
		w.session = live.New(api, th, w)
		t.Cleanup(w.session.Close)
		return w.session, w, th
	}
	// reload is the conversation as another window reads it.
	reload := func(t *testing.T, th chat.Thread) *chat.Conversation {
		t.Helper()
		c, err := api.Read(t.Context(), th)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	t.Run("a conversation with pictures", func(t *testing.T) {
		session, w, th := start(t, api, "talker")
		pic, _ := base64.StdEncoding.DecodeString(pixel)
		first := turn(" markdown, look ")
		first.Images = []chat.Image{{MIMEType: "image/png", Data: pic}}
		session.Send(first)
		c := w.idle()
		if len(c.Messages) != 2 || !c.Messages[1].Live || said(c) != said(reload(t, th)) {
			t.Errorf("shows %q, the server has %q", said(c), said(reload(t, th)))
		}
		if got := kinds(c); got != "author user picture author markdown markdown markdown" {
			t.Errorf("shows %s", got)
		}
		// The next one goes at once.
		if !session.Send(turn("and again")) {
			t.Fatal("not sent")
		}
		if c = w.idle(); len(c.Messages) != 4 || !strings.Contains(said(c), ">and again | <") {
			t.Errorf("shows %q", said(c))
		}
		if _, r := w.now(); len(r) != 0 {
			t.Errorf("returned %v", r)
		}
	})

	t.Run("a card", func(t *testing.T) {
		session, w, th := start(t, api, "talker")
		session.Send(turn(card))
		c := w.idle()
		if got := kinds(c); got != "author user author surface markdown" || got != kinds(reload(t, th)) {
			t.Errorf("shows %s, and %s when it is read", got, kinds(reload(t, th)))
		}
	})

	t.Run("a form", func(t *testing.T) {
		session, w, th := start(t, api, "approval")
		session.Send(turn("write a post"))
		c := w.idle()
		sf := c.Messages[len(c.Messages)-1].Surfaces[0]
		if sf.Form == nil || !sf.Form.CanFill() || len(sf.Form.Fields) != 2 || sf.Form.Fields[1].MaxLength != 5 {
			t.Fatalf("form %+v", sf.Form)
		}
		submit := func(f *a2ui.Form, values map[string]string) {
			t.Helper()
			send := turn("")
			send.Answer = &chat.Answer{QuestionID: f.InterruptID, SurfaceID: sf.ID, Form: f, Values: values}
			if !session.Send(send) {
				t.Fatal("not sent")
			}
		}
		refused := func(n int) *chat.SendError {
			t.Helper()
			w.until("returned", func(s live.State, r []error) bool { return len(r) == n && s.CanSend() })
			_, r := w.now()
			var e *chat.SendError
			if !errors.As(r[n-1], &e) {
				t.Fatalf("returned %v", r[n-1])
			}
			return e
		}
		submit(sf.Form, map[string]string{"why": "much too long"})
		if e := refused(1); e.Code != "form_invalid" || e.Fields["env"] != "required" || e.Fields["why"] != "must be at most 5 characters" {
			t.Errorf("refused with %+v", e)
		}
		stale := *sf.Form
		stale.Revision = 7
		submit(&stale, map[string]string{"env": "prod"})
		if e := refused(2); e.Code != "form_stale" {
			t.Errorf("refused with %+v", e)
		}
		w.idle()
		submit(sf.Form, map[string]string{"env": "prod", "why": " now "})
		w.until("answered", func(s live.State, _ []error) bool {
			return s.Phase == live.Idle && strings.Contains(said(s.Conversation), ">Deploy approval\nEnvironment: Production\nReason: now")
		})
		c = w.idle()
		if said(c) != said(reload(t, th)) || strings.Contains(kinds(c), "surface") {
			t.Errorf("shows %q (%s), the server has %q", said(c), kinds(c), said(reload(t, th)))
		}
		submit(sf.Form, map[string]string{"env": "prod"})
		if e := refused(3); e.Code != "form_answered" {
			t.Errorf("refused with %+v", e)
		}
	})

	t.Run("an answer in words", func(t *testing.T) {
		session, w, th := start(t, api, "approval")
		session.Send(turn("write a post"))
		c := w.idle()
		if q, ok := c.Oldest(); !ok || q.Text != "Deploy this draft?" {
			t.Errorf("asks %+v", q)
		}
		session.Send(turn("prod"))
		w.until("answered", func(s live.State, _ []error) bool {
			return s.Phase == live.Idle && strings.Contains(said(s.Conversation), ">prod")
		})
		if c = w.idle(); said(c) != said(reload(t, th)) {
			t.Errorf("shows %q, the server has %q", said(c), said(reload(t, th)))
		}
		if _, ok := c.Oldest(); ok {
			t.Error("still asks")
		}
	})

	t.Run("a broken line", func(t *testing.T) {
		session, w, th := start(t, api, "slow")
		before := l.posts.Load()
		session.Send(turn("take your time"))
		follows := func(s live.State, _ []error) bool { return s.Phase == live.Replying }
		w.until("followed", follows)
		time.Sleep(100 * time.Millisecond)
		for range 2 { // attaches after the first time, and waits after the second
			l.CloseClientConnections()
			time.Sleep(300 * time.Millisecond)
		}
		s, _ := w.now()
		if s.Phase != live.Waiting || said(s.Conversation) != ">take your time" {
			t.Errorf("phase %d, shows %q", s.Phase, said(s.Conversation))
		}
		session.Stop()
		c := w.idle()
		if c.LastRun == nil || !c.LastRun.Stopped {
			t.Errorf("last run %+v", c.LastRun)
		}
		if again, ok := c.Restorable(); !ok || again.Text != "take your time" {
			t.Errorf("restores %+v", again)
		}
		if n := l.posts.Load() - before; n != 1 {
			t.Errorf("sent %d times", n)
		}

		// The answer to a turn is lost, and the turn is not.
		l.drop.Store(true)
		sent := turn("once more")
		session.Send(sent)
		w.until("followed", follows)
		release() // the box breaks, and so does the run
		c = w.until("failed", func(s live.State, _ []error) bool {
			return s.Phase == live.Idle && s.Conversation.LastRun != nil && !s.Conversation.LastRun.Stopped
		}).Conversation
		if c = w.idle(); said(c) != ">take your time | >once more" || said(reload(t, th)) != said(c) {
			t.Errorf("shows %q, the server has %q", said(c), said(reload(t, th)))
		}
		if n := l.posts.Load() - before; n != 2 {
			t.Errorf("sent %d times", n)
		}
		// Sending it again under the same name runs nothing.
		session.Send(sent)
		if c = w.idle(); said(c) != ">take your time | >once more" {
			t.Errorf("shows %q", said(c))
		}
		if _, r := w.now(); len(r) != 0 {
			t.Errorf("returned %v", r)
		}
	})

	t.Run("no runs left", func(t *testing.T) {
		spent, _ := in(t, "quota-spent")
		session, w, _ := start(t, spent, "spender")
		session.Send(turn("hi"))
		w.until("returned", func(s live.State, r []error) bool { return len(r) == 1 && s.CanSend() })
		s, r := w.now()
		var limit *live.Limit
		if !errors.As(r[0], &limit) || limit.Text != "limit reached: at most 0 agent runs in 24 hours per workspace, and 0 are in use" || !s.Conversation.Empty() {
			t.Errorf("returned %v, shows %q", r, said(s.Conversation))
		}
	})
}
