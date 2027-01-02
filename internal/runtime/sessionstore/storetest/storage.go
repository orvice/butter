package storetest

import (
	"bytes"
	"context"
	"fmt"
	"iter"
	"maps"
	"reflect"
	"testing"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/quota"
	"go.orx.me/apps/butter/internal/runtime/sessionshare"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	kib      = 1 << 10
	notSaved = "[image not saved: the storage of this workspace is full]"
)

func picture(size int) *genai.Part {
	return &genai.Part{InlineData: &genai.Blob{MIMEType: "image/png", Data: bytes.Repeat([]byte{1}, size)}}
}

// says is an event of author with these parts.
func says(author string, parts ...*genai.Part) *session.Event {
	evt := session.NewEvent(context.Background(), "i")
	evt.Author = author
	evt.Content = genai.NewContentFromParts(parts, genai.RoleUser)
	return evt
}

// images is a store with the limits it keeps to.
type images struct {
	sessionstore.Store
	t      *testing.T
	limits quota.Repository
}

func (s images) limit(most int64) {
	s.t.Helper()
	if _, err := s.limits.Change(s.t.Context(), "", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: most}}, nil); err != nil {
		s.t.Fatal(err)
	}
}

func (s images) used(want int64) {
	s.t.Helper()
	got, err := s.limits.StorageUsed(s.t.Context(), "ws")
	if err != nil || got["ws"] != want {
		s.t.Errorf("there are %v bytes in use, %v, want %d", got, err, want)
	}
}

func (s images) append(sess session.Session, evt *session.Event) {
	s.t.Helper()
	if err := s.AppendEvent(s.t.Context(), sess, evt); err != nil {
		s.t.Fatalf("AppendEvent: %v", err)
	}
}

// RunStorage executes the suite on what images count for the storage of a workspace.
// factory returns an empty store and the limits it keeps to.
func RunStorage(t *testing.T, factory func(t *testing.T) (sessionstore.Store, quota.Repository)) {
	start := func(t *testing.T) images {
		t.Helper()
		store, limits := factory(t)
		return images{store, t, limits}
	}
	ws := func(t *testing.T) context.Context { return workspace.WithID(t.Context(), "ws") }

	t.Run("OnlyLargeImagesCount", func(t *testing.T) {
		s := start(t)
		sess := create(ws(t), t, s, "app", "u", "s", nil)
		s.append(sess, says("user", &genai.Part{Text: string(bytes.Repeat([]byte("x"), 100*kib))}, picture(16*kib)))
		s.append(sess, says("agent", picture(1)))
		s.used(0)
		s.append(sess, says("user", picture(16*kib+1), picture(20*kib)))
		s.used(36*kib + 1)
		s.append(create(t.Context(), t, s, "app", "u", "outside of any workspace", nil), says("user", picture(20*kib)))
		if all, err := s.limits.StorageUsed(t.Context(), ""); err != nil || all["ws"] != 36*kib+1 {
			t.Errorf("in all workspaces there are %v bytes in use, %v", all, err)
		}
	})

	t.Run("DeletingMakesRoomAtOnce", func(t *testing.T) {
		s := start(t)
		for _, id := range []string{"a", "b"} {
			s.append(create(ws(t), t, s, "app", "u", id, nil), says("user", picture(20*kib)))
		}
		s.used(40 * kib)
		if err := s.Delete(ws(t), &session.DeleteRequest{AppName: "app", UserID: "u", SessionID: "a"}); err != nil {
			t.Fatal(err)
		}
		s.used(20 * kib)
		if err := s.DeleteConversation(ws(t), "app", "b"); err != nil {
			t.Fatal(err)
		}
		s.used(0)
	})

	// They were checked before the run.
	t.Run("ImagesOfAUserAreAlwaysStored", func(t *testing.T) {
		s := start(t)
		s.limit(0)
		sess := create(ws(t), t, s, "app", "u", "s", nil)
		s.append(sess, says("user", picture(20*kib)))
		s.used(20 * kib)
		if got := getIn(ws(t), t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"}).Events().At(0); len(got.Content.Parts[0].InlineData.Data) != 20*kib {
			t.Errorf("the image is %+v", got.Content.Parts[0])
		}
	})

	t.Run("ARunGoesOnWhenItsImagesHaveNoRoom", func(t *testing.T) {
		s := start(t)
		s.limit(50 * kib)
		drawn := says("agent", &genai.Part{Text: "two more"}, picture(40*kib), picture(100))
		called := says("agent", &genai.Part{FunctionResponse: &genai.FunctionResponse{ID: "1", Name: "draw", Response: map[string]any{"ok": true}, Parts: []*genai.FunctionResponsePart{
			{InlineData: &genai.FunctionResponseBlob{MIMEType: "image/png", Data: bytes.Repeat([]byte{1}, 40*kib)}},
			{InlineData: &genai.FunctionResponseBlob{MIMEType: "image/png", Data: []byte("small")}},
		}}})
		called.Actions.StateDelta = map[string]any{"kept": "x"}
		a, err := agent.New(agent.Config{Name: "agent", Run: func(ictx agent.InvocationContext) iter.Seq2[*session.Event, error] {
			return func(yield func(*session.Event, error) bool) {
				for _, evt := range []*session.Event{says("agent", picture(40*kib)), drawn, called, says("agent", &genai.Part{Text: "done"})} {
					evt.Timestamp = time.Now()
					if !yield(evt, nil) {
						return
					}
				}
			}
		}})
		if err != nil {
			t.Fatal(err)
		}
		r, err := runner.New(runner.Config{AppName: "app", Agent: a, SessionService: s, AutoCreateSession: true})
		if err != nil {
			t.Fatal(err)
		}
		var seen int // by who follows the run
		for evt, err := range r.Run(ws(t), "u", "s", genai.NewContentFromText("draw", genai.RoleUser), agent.RunConfig{}) {
			if err != nil {
				t.Fatalf("the run ended: %v", err)
			}
			for _, part := range evt.Content.Parts {
				if part.InlineData != nil {
					seen += len(part.InlineData.Data)
				}
			}
		}
		if seen != 80*kib+100 {
			t.Errorf("the run gave %d bytes of images", seen)
		}

		history := getIn(ws(t), t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"})
		if n := history.Events().Len(); n != 5 {
			t.Fatalf("there are %d events", n)
		}
		if got := history.Events().At(1).Content.Parts[0]; got.InlineData == nil || len(got.InlineData.Data) != 40*kib {
			t.Errorf("the image that had room is %+v", got)
		}
		parts := history.Events().At(2).Content.Parts
		if len(parts) != 3 || parts[0].Text != "two more" || parts[1].Text != notSaved || parts[1].InlineData != nil || len(parts[2].InlineData.Data) != 100 {
			t.Errorf("the history has %+v", parts)
		}
		response := history.Events().At(3).Content.Parts[0].FunctionResponse
		if want := map[string]any{"ok": true, "image_not_saved": notSaved}; !reflect.DeepEqual(response.Response, want) || len(response.Parts) != 1 || string(response.Parts[0].InlineData.Data) != "small" {
			t.Errorf("the history has the answer %+v of the tool", response)
		}
		if got := history.Events().At(4).Content.Parts[0].Text; got != "done" || stateOf(history)["kept"] != "x" {
			t.Errorf("the run ends with %q and the state %v", got, stateOf(history))
		}
		if want := (map[string]any{"ok": true}); !maps.Equal(called.Content.Parts[0].FunctionResponse.Response, want) || len(called.Content.Parts[0].FunctionResponse.Parts) != 2 {
			t.Error("storing the event changed the caller's")
		}
		s.used(40 * kib)
	})

	// When a paused workflow goes on, ADK takes the output of a node from its event.
	t.Run("TheNoteIsNotInTheOutputOfANode", func(t *testing.T) {
		s := start(t)
		s.limit(0)
		sess := create(ws(t), t, s, "app", "u", "s", nil)
		for _, of := range []*session.NodeInfo{{Path: "draw", MessageAsOutput: true}, {Path: "draw"}} {
			hidden := picture(20 * kib)
			hidden.Thought = true
			evt := says("agent", &genai.Part{Text: "let me see", Thought: true}, hidden, &genai.Part{Text: "app"}, picture(20*kib), &genai.Part{Text: "rove"})
			evt.Content.Role, evt.NodeInfo = genai.RoleModel, of
			s.append(sess, evt)
			if evt.Output != nil {
				t.Error("storing the event changed the caller's")
			}
		}
		events := getIn(ws(t), t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"}).Events()
		if got := events.At(0); got.Output != "approve" || got.Content.Parts[3].Text != notSaved {
			t.Errorf("the output is %v, of %+v", got.Output, got.Content.Parts)
		}
		if note := events.At(0).Content.Parts[1]; note.Text != notSaved || !note.Thought {
			t.Errorf("instead of a thought there is %+v", note)
		}
		if got := events.At(1).Output; got != nil {
			t.Errorf("a message that is no output has the output %v", got)
		}
	})

	t.Run("ManyGeneratedAtOnceKeepToTheLimit", func(t *testing.T) {
		s := start(t)
		s.limit(70 * kib)
		const runs = 8
		results := make(chan error)
		for i := range runs {
			sess := create(ws(t), t, s, "app", "u", fmt.Sprint(i), nil)
			go func() { results <- s.AppendEvent(t.Context(), sess, says("agent", picture(20*kib))) }()
		}
		for range runs {
			if err := <-results; err != nil {
				t.Errorf("AppendEvent: %v", err)
			}
		}
		s.used(60 * kib)
	})

	t.Run("TheSessionsWithTheMostImages", func(t *testing.T) {
		s := start(t)
		for i, holder := range []struct{ app, user, id string }{
			{"app", "ann", "small"}, {"app", "ann", "large"}, {"app", "bob", "his"}, {"automation:report", "automation", "run"}, {"automationx", "bob", "not one"},
		} {
			sess := create(ws(t), t, s, holder.app, holder.user, holder.id, nil)
			for range []int{1, 4, 3, 2, 5}[i] {
				s.append(sess, says("user", picture(20*kib)))
			}
			if _, err := s.SetSessionTitle(ws(t), holder.app, holder.user, holder.id, "title of "+holder.id); err != nil {
				t.Fatal(err)
			}
		}
		create(ws(t), t, s, "app", "ann", "without", nil)
		s.append(create(workspace.WithID(t.Context(), "other"), t, s, "app", "ann", "elsewhere", nil), says("user", picture(20*kib)))
		one := func(app, user, id string, n int64) *agentsv1.SessionStorage {
			return &agentsv1.SessionStorage{AppName: app, UserId: user, SessionId: id, Title: "title of " + id, Bytes: n * 20 * kib}
		}
		small, large, his := one("app", "ann", "small", 1), one("app", "ann", "large", 4), one("app", "bob", "his", 3)
		run, no := one("automation:report", "automation", "run", 2), one("automationx", "bob", "not one", 5)
		check := func(what string, reach sessionstore.Reach, limit int, want ...*agentsv1.SessionStorage) {
			t.Helper()
			total, got, err := s.ImageStorage(t.Context(), "ws", reach, limit)
			if err != nil || total != 15*20*kib || !proto.Equal(&agentsv1.GetWorkspaceStorageResponse{Sessions: got}, &agentsv1.GetWorkspaceStorageResponse{Sessions: want}) {
				t.Errorf("%s: %d, %v, %v, want %v", what, total, got, err, want)
			}
		}
		check("all", sessionstore.Reach{}, 20, no, large, his, run, small)
		check("the largest", sessionstore.Reach{}, 2, no, large)
		check("those ann reaches", sessionstore.Reach{UserID: "ann", AppPrefixes: []string{"cron:", "automation:"}}, 20, large, run, small)
		check("those nobody has", sessionstore.Reach{UserID: "zoe"}, 20)
	})

	// Like the members of a Telegram group.
	t.Run("ASharedSessionIsListedOnce", func(t *testing.T) {
		s := start(t)
		shared := sessionshare.Allow(ws(t))
		ann, bob := create(shared, t, s, "app", "ann", "s", nil), create(shared, t, s, "app", "bob", "s", nil)
		s.append(bob, says("user", picture(20*kib)))
		s.append(ann, says("user", picture(20*kib)))
		for reach, want := range map[string]string{"": "ann", "ann": "ann", "bob": "bob"} {
			_, got, err := s.ImageStorage(t.Context(), "ws", sessionstore.Reach{UserID: reach}, 20)
			if err != nil || len(got) != 1 || got[0].GetUserId() != want || got[0].GetBytes() != 40*kib {
				t.Errorf("for %q there is %v, %v, want that of %s", reach, got, err, want)
			}
		}
	})
}
