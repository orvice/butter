package contract

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"

	"go.orx.me/apps/butter/desktop/internal/account"
	"go.orx.me/apps/butter/desktop/internal/authapi"
	"go.orx.me/apps/butter/desktop/internal/chat"
	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/transcript"
)

// pixel is a PNG of one pixel.
const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

const card = `tool:render_ui {"fallback":"Card fallback","messages":[{"updateComponents":{"components":[
	{"id":"root","component":"Card","child":"c"},{"id":"c","component":"Column","children":["h","k","s","p"]},
	{"id":"h","component":"Text","text":"Contract card","variant":"h2"},{"id":"k","component":"KeyValue","label":"Region","value":{"path":"/region"}},
	{"id":"s","component":"Status","text":"Healthy","tone":"success"},{"id":"p","component":"HaloProgress","value":3,"max":4,"label":"Done"}]}},
	{"updateDataModel":{"path":"/","value":{"region":"eu-west"}}}]}`

// kinds names what a conversation shows, one word a row.
func kinds(c *chat.Conversation) string {
	names := map[transcript.Kind]string{
		transcript.Author: "author", transcript.UserText: "user", transcript.Markdown: "markdown", transcript.Picture: "picture",
		transcript.Tool: "tool", transcript.Surface: "surface", transcript.Earlier: "earlier", transcript.Question: "question",
		transcript.CardsFailed: "cards-failed", transcript.LastRun: "last-run", transcript.Unsaved: "unsaved",
	}
	var out []string
	for _, r := range transcript.Rows(c) {
		out = append(out, names[r.Kind])
	}
	return strings.Join(out, " ")
}

func TestReadWhatOtherClientsWrote(t *testing.T) {
	url := startServer(t)
	m := account.New(credentials.NewMemory(), nil)
	m.PreferWorkspace("chat")
	if _, err := m.UseServer(url); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SignIn(t.Context(), username, password); err != nil {
		t.Fatal(err)
	}
	access, err := m.Access()
	if err != nil {
		t.Fatal(err)
	}
	client := chat.New(access)
	token, _ := m.Token()
	s := newSeeder(t, url, token, "chat")

	read := func(agent, id string) *chat.Conversation {
		t.Helper()
		c, err := client.Read(t.Context(), chat.Thread{ID: id, AgentID: agent})
		if err != nil {
			t.Fatalf("read %s: %v", id, err)
		}
		if c.SurfacesErr != nil {
			t.Fatalf("read %s: the cards: %v", id, c.SurfacesErr)
		}
		return c
	}
	shows := func(c *chat.Conversation, want string) {
		t.Helper()
		if got := kinds(c); got != want {
			t.Errorf("shows %q, want %q", got, want)
		}
	}

	t.Run("text and a picture", func(t *testing.T) {
		s.say("talker", "text", []any{
			map[string]any{"type": "text", "text": "markdown, look"},
			map[string]any{"type": "image", "source": map[string]any{"type": "data", "value": pixel, "mimeType": "image/png"}},
		})
		c := read("talker", "text")
		shows(c, "author user picture author markdown markdown markdown")
		if img := c.Messages[0].Parts[1].(chat.Image); img.MIMEType != "image/png" || len(img.Data) == 0 {
			t.Errorf("the picture is %q with %d bytes", img.MIMEType, len(img.Data))
		}
	})

	t.Run("a card", func(t *testing.T) {
		s.say("talker", "card", card)
		c := read("talker", "card")
		shows(c, "author user author surface markdown")
		sf := c.Messages[1].Surfaces[0]
		if sf.Err != nil || sf.Fallback != "Card fallback" {
			t.Fatalf("surface %+v", sf)
		}
		col := sf.Root.Children[0].Children
		if col[0].Text != "Contract card" || col[1].Text != "eu-west" || col[2].Tone != "success" || col[3].Percent != 75 {
			t.Errorf("card %+v %+v %+v %+v", col[0], col[1], col[2], col[3])
		}
	})

	t.Run("tools", func(t *testing.T) {
		s.fileAgent("filer")
		s.say("filer", "tools", `tool:agent_files_read_file {"path":"/docs/guide.md"}`)
		s.say("filer", "tools", `tool:agent_files_read_file {"path":"/docs/missing.md"}`)
		c := read("filer", "tools")
		shows(c, "author user author tool markdown author user author tool markdown")
		ok, failed := c.Messages[1].Parts[1].(*chat.ToolCall), c.Messages[3].Parts[1].(*chat.ToolCall)
		if ok.State != chat.ToolDone || !strings.Contains(ok.Result, "mounted content") || !strings.Contains(ok.Args, "guide.md") {
			t.Errorf("the call that worked: %+v", ok)
		}
		if failed.State != chat.ToolFailed || !strings.Contains(failed.Args, "missing.md") {
			t.Errorf("the call that failed: %+v", failed)
		}
	})

	t.Run("a form", func(t *testing.T) {
		s.formAgent("approval")
		s.say("approval", "form", "write a post")
		c := read("approval", "form")
		shows(c, "author user author markdown surface")
		f := c.Messages[1].Surfaces[0].Form
		if f == nil || f.Question != "Deploy this draft?" || len(f.Fields) != 2 || f.Fields[0].Label != "Environment" || f.Fields[0].Options[1].Label != "Staging" || !f.CanFill() {
			t.Errorf("form %+v", f)
		}
	})

	t.Run("runs that go on, are stopped and fail", func(t *testing.T) {
		release := s.boxAgent("slow")
		held := s.start("slow", "stopped", "take your time")
		defer held.Close()
		c := read("slow", "stopped")
		shows(c, "author user")
		if !c.Attachable {
			t.Error("the messages do not name the run")
		}

		th := chat.Thread{ID: "stopped", AgentID: "slow"}
		stream, err := client.Attach(t.Context(), th)
		if err != nil || stream == nil {
			t.Fatalf("attach: %v, %v", stream, err)
		}
		defer stream.Close()
		if ev, err := stream.Next(); err != nil || ev.Type != "RUN_STARTED" || !strings.Contains(string(ev.Raw), c.Running.RunID) {
			t.Fatalf("the first event is %s, %v", ev.Raw, err)
		}
		s.do(http.MethodPost, "/api/agui/slow/threads/stopped/stop", nil, http.StatusAccepted).Close()
		var last chat.Event
		for {
			ev, err := stream.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			last = ev
		}
		if !last.Ends() || last.Type != "RUN_ERROR" {
			t.Errorf("the last event is %s", last.Raw)
		}
		c = read("slow", "stopped")
		shows(c, "author user last-run")
		if !c.LastRun.Stopped || c.LastRun.Input != "take your time" {
			t.Errorf("last run %+v", c.LastRun)
		}

		broken := s.start("slow", "failed", "break")
		defer broken.Close()
		release()
		_, _ = io.Copy(io.Discard, broken)
		if c := read("slow", "failed"); c.LastRun == nil || c.LastRun.Stopped || c.LastRun.Error == "" {
			t.Errorf("last run %+v", c.LastRun)
		}
	})

	t.Run("the list", func(t *testing.T) {
		if _, err := s.sessions.UpdateSessionTitle(t.Context(), connect.NewRequest(&agentsv1.UpdateSessionTitleRequest{
			AppName: "agui", UserId: access.UserID(), SessionId: "agui-card", Title: "Named",
		})); err != nil {
			t.Fatal(err)
		}
		if _, err := s.agents.DeleteAgent(t.Context(), connect.NewRequest(&agentsv1.DeleteAgentRequest{AgentId: "filer"})); err != nil {
			t.Fatal(err)
		}
		list, err := client.List(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		threads := list.Threads
		var agents []string
		for _, a := range list.Agents {
			agents = append(agents, a.ID)
		}
		slices.Sort(agents)
		if want := []string{"approval", "approval-draft", "slow", "talker"}; !slices.Equal(agents, want) { // not the deleted one
			t.Errorf("agents %q", agents)
		}
		var got []string
		for i, th := range threads {
			got = append(got, fmt.Sprint(th.ID, " ", th.AgentID, " ", th.Title, " ", th.AgentGone))
			if i > 0 && th.Updated.After(threads[i-1].Updated) {
				t.Errorf("%s is newer than the one before it", th.ID)
			}
		}
		slices.Sort(got)
		// Not "legacy", which is bound to no agent.
		want := []string{"card talker Named false", "failed slow  false", "form approval  false", "stopped slow  false", "text talker  false", "tools filer  true"}
		if !slices.Equal(got, want) {
			t.Errorf("threads %q", got)
		}
		if _, err := client.Read(t.Context(), chat.Thread{ID: "tools", AgentID: "filer"}); !authapi.Is(err, authapi.KindNotFound) {
			t.Errorf("a conversation whose agent is deleted: %v", err)
		}
	})

	t.Run("what is not there", func(t *testing.T) {
		if c := read("talker", "nope"); !c.Empty() {
			t.Errorf("an unknown conversation: %+v", c)
		}
		if stream, err := client.Attach(t.Context(), chat.Thread{ID: "nope", AgentID: "talker"}); stream != nil || err != nil {
			t.Errorf("attach to nothing: %v, %v", stream, err)
		}
	})

	t.Run("a session that ended elsewhere", func(t *testing.T) {
		expired := false
		m.OnExpired(func() { expired = true })
		if err := authapi.New(access.APIBase(), nil).Logout(t.Context(), token); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Read(t.Context(), chat.Thread{ID: "text", AgentID: "talker"}); !authapi.Is(err, authapi.KindSessionExpired) {
			t.Errorf("read: %v", err)
		}
		if !expired || m.SignedIn() || access.Current() {
			t.Error("the client still counts as signed in")
		}
		if _, err := client.List(t.Context()); !errors.Is(err, account.ErrStale) {
			t.Errorf("a request after that: %v", err)
		}
	})
}
