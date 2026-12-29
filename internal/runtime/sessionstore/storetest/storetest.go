// Package storetest is a conformance suite for sessionstore.Store: every
// backend must behave identically through this seam.
package storetest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/runtime/sessionshare"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/workspace"
)

// Factory returns a fresh, empty store for one subtest.
type Factory func(t *testing.T) sessionstore.Store

func create(ctx context.Context, t *testing.T, s sessionstore.Store, app, user, id string, state map[string]any) session.Session {
	t.Helper()
	resp, err := s.Create(ctx, &session.CreateRequest{AppName: app, UserID: user, SessionID: id, State: state})
	if err != nil {
		t.Fatalf("Create %s/%s/%s: %v", app, user, id, err)
	}
	return resp.Session
}

func get(t *testing.T, s sessionstore.Store, req session.GetRequest) session.Session {
	t.Helper()
	return getIn(context.Background(), t, s, req)
}

func getIn(ctx context.Context, t *testing.T, s sessionstore.Store, req session.GetRequest) session.Session {
	t.Helper()
	resp, err := s.Get(ctx, &req)
	if err != nil {
		t.Fatalf("Get %s/%s/%s: %v", req.AppName, req.UserID, req.SessionID, err)
	}
	return resp.Session
}

func textEvent(text string, at time.Time) *session.Event {
	return &session.Event{
		Timestamp:   at,
		Author:      "agent",
		LLMResponse: model.LLMResponse{Content: genai.NewContentFromText(text, genai.RoleModel)},
	}
}

// fullEvent sets every part of an event that ADK or Butter reads back.
func fullEvent(at time.Time) *session.Event {
	return &session.Event{
		ID: "event-1", Timestamp: at, InvocationID: "inv-1", Branch: "root.worker", IsolationScope: "task-1", Author: "worker",
		Actions: session.EventActions{
			StateDelta:        map[string]any{"phase": "done"},
			ArtifactDelta:     map[string]int64{"report.txt": 3},
			SkipSummarization: true,
			TransferToAgent:   "reviewer",
			Escalate:          true,
		},
		LongRunningToolIDs: []string{"call-1"},
		Routes:             []string{"approved"},
		RequestedInput:     &session.RequestInput{InterruptID: "ask-1", Message: "Approve?", Payload: map[string]any{"document": "draft"}},
		Output:             map[string]any{"status": "ok"},
		NodeInfo:           &session.NodeInfo{Path: "review", MessageAsOutput: true, OutputFor: []string{"review"}},
		LLMResponse: model.LLMResponse{
			Content: genai.NewContentFromParts([]*genai.Part{
				{Text: "done", ThoughtSignature: []byte{0, 0xff}},
				{InlineData: &genai.Blob{MIMEType: "image/png", Data: []byte{0x89, 'P', 'N', 'G', 0}}},
				{FunctionCall: &genai.FunctionCall{ID: "call-1", Name: "search", Args: map[string]any{"q": "x"}}},
			}, genai.RoleModel),
			CustomMetadata: map[string]any{"response_id": "resp-1"},
			UsageMetadata:  &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 7, CandidatesTokenCount: 2},
			TurnComplete:   true,
			Interrupted:    true,
			FinishReason:   genai.FinishReasonMaxTokens,
			ModelVersion:   "model-v1",
			AvgLogprobs:    -0.25,
		},
	}
}

func texts(sess session.Session) []string {
	out := []string{}
	for evt := range sess.Events().All() {
		out = append(out, evt.Content.Parts[0].Text)
	}
	return out
}

func ids(sessions []session.Session) []string {
	out := []string{}
	for _, s := range sessions {
		out = append(out, s.ID())
	}
	return out
}

func stateOf(sess session.Session) map[string]any {
	out := map[string]any{}
	for k, v := range sess.State().All() {
		out[k] = v
	}
	return out
}

// Run executes the conformance suite against the given store factory.
func Run(t *testing.T, factory Factory) {
	ctx := context.Background()
	// Whole milliseconds, the coarsest precision a backend keeps.
	base := time.Now().UTC().Truncate(time.Millisecond).Add(-time.Hour)

	t.Run("CreateGeneratesAnID", func(t *testing.T) {
		s := factory(t)
		sess := create(ctx, t, s, "app", "u", "", nil)
		if sess.ID() == "" {
			t.Fatal("no session ID generated")
		}
		get(t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: sess.ID()})
	})

	t.Run("MissingSessionIsNotFound", func(t *testing.T) {
		s := factory(t)
		_, getErr := s.Get(ctx, &session.GetRequest{AppName: "app", UserID: "u", SessionID: "nope"})
		_, titleErr := s.SetSessionTitle(ctx, "app", "u", "nope", "t")
		_, _, ifEmptyErr := s.SetSessionTitleIfEmpty(ctx, "app", "u", "nope", "t")
		_, readErr := s.MarkRead(ctx, "app", "u", "nope", base)
		_, wsErr := s.GetWorkspaceID(ctx, "app", "u", "nope")
		for name, err := range map[string]error{"Get": getErr, "SetSessionTitle": titleErr, "SetSessionTitleIfEmpty": ifEmptyErr, "MarkRead": readErr, "GetWorkspaceID": wsErr} {
			if !errors.Is(err, sessionstore.ErrSessionNotFound) {
				t.Errorf("%s: err = %v, want ErrSessionNotFound", name, err)
			}
		}
	})

	t.Run("StateRoundTripsAsPlainValues", func(t *testing.T) {
		s := factory(t)
		sess := create(ctx, t, s, "app", "u", "s", map[string]any{"kept": "x", "a.b": "old"})
		evt := textEvent("hi", base)
		evt.Actions.StateDelta = map[string]any{
			"a.b":    "new",
			"100%":   true,
			"count":  3,
			"nested": map[string]any{"id": "p1", "list": []any{"x", map[string]any{"n": 1}}},
		}
		if err := s.AppendEvent(ctx, sess, evt); err != nil {
			t.Fatalf("AppendEvent: %v", err)
		}
		if v, err := sess.State().Get("a.b"); err != nil || v != "new" {
			t.Errorf("the caller's session has a.b = %v, %v", v, err)
		}
		want := map[string]any{
			"kept":   "x",
			"a.b":    "new",
			"100%":   true,
			"count":  3,
			"nested": map[string]any{"id": "p1", "list": []any{"x", map[string]any{"n": 1}}},
		}
		if got := stateOf(get(t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"})); !reflect.DeepEqual(got, want) {
			t.Fatalf("state = %#v\nwant    %#v", got, want)
		}
	})

	t.Run("LoadedSessionsAreCopies", func(t *testing.T) {
		s := factory(t)
		nested := map[string]any{"id": "p1"}
		sess := create(ctx, t, s, "app", "u", "s", map[string]any{"nested": nested})
		nested["id"] = "changed"
		if err := sess.State().Set("extra", 1); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"nested": map[string]any{"id": "p1"}}
		if got := stateOf(get(t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"})); !reflect.DeepEqual(got, want) {
			t.Fatalf("state = %v, want %v", got, want)
		}
	})

	t.Run("EventsComeBackInTimeOrder", func(t *testing.T) {
		s := factory(t)
		sess := create(ctx, t, s, "app", "u", "s", nil)
		for _, e := range []struct {
			text string
			at   time.Duration
		}{{"one", 0}, {"three", 2 * time.Second}, {"two", time.Second}} {
			if err := s.AppendEvent(ctx, sess, textEvent(e.text, base.Add(e.at))); err != nil {
				t.Fatalf("AppendEvent: %v", err)
			}
		}
		req := session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"}
		all := get(t, s, req)
		if got := texts(all); !reflect.DeepEqual(got, []string{"one", "two", "three"}) {
			t.Fatalf("events = %v", got)
		}
		first := all.Events().At(0)
		if first.ID == "" || first.Author != "agent" || !first.Timestamp.Equal(base) {
			t.Fatalf("event envelope lost: %+v", first)
		}
		recent := req
		recent.NumRecentEvents = 2
		if got := texts(get(t, s, recent)); !reflect.DeepEqual(got, []string{"two", "three"}) {
			t.Fatalf("2 recent events = %v", got)
		}
		without := req
		without.ExcludeEvents = true
		without.NumRecentEvents = 2 // ignored
		if n := get(t, s, without).Events().Len(); n != 0 {
			t.Fatalf("ExcludeEvents returned %d events", n)
		}
		after := req
		after.After = base.Add(time.Second)
		if got := texts(get(t, s, after)); !reflect.DeepEqual(got, []string{"two", "three"}) {
			t.Fatalf("events from the second on = %v", got)
		}
	})

	t.Run("EventsOfOneInstantKeepTheirOrder", func(t *testing.T) {
		s := factory(t)
		sess := create(ctx, t, s, "app", "u", "s", nil)
		want := []string{"d", "a", "c", "b"}
		for _, text := range want {
			if err := s.AppendEvent(ctx, sess, textEvent(text, base)); err != nil {
				t.Fatal(err)
			}
		}
		req := session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"}
		if got := texts(get(t, s, req)); !reflect.DeepEqual(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
		req.NumRecentEvents = 3
		if got := texts(get(t, s, req)); !reflect.DeepEqual(got, want[1:]) {
			t.Errorf("3 recent events = %v, want %v", got, want[1:])
		}
	})

	t.Run("EventsRoundTripInFull", func(t *testing.T) {
		s := factory(t)
		sess := create(ctx, t, s, "app", "u", "s", nil)
		want := fullEvent(base)
		if err := s.AppendEvent(ctx, sess, want); err != nil {
			t.Fatal(err)
		}
		got := get(t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"}).Events().At(0)
		if !got.Timestamp.Equal(want.Timestamp) {
			t.Errorf("timestamp = %v, want %v", got.Timestamp, want.Timestamp)
		}
		got.Timestamp = want.Timestamp // the zone may differ
		if !reflect.DeepEqual(got, want) {
			t.Errorf("event = %#v\nwant    %#v", got, want)
		}
	})

	t.Run("LargeBinaryPartsRoundTrip", func(t *testing.T) {
		s := factory(t)
		sess := create(ctx, t, s, "app", "u", "s", nil)
		big := func(b byte) []byte { return bytes.Repeat([]byte{b, 0, 0xff}, 40<<10) }
		event := func() *session.Event {
			evt := textEvent("two images", base)
			evt.Content.Parts = append(evt.Content.Parts,
				&genai.Part{InlineData: &genai.Blob{MIMEType: "image/png", DisplayName: "a.png", Data: big(1)}},
				&genai.Part{FunctionResponse: &genai.FunctionResponse{ID: "call-1", Name: "draw", Response: map[string]any{"ok": true}, Parts: []*genai.FunctionResponsePart{
					{InlineData: &genai.FunctionResponseBlob{MIMEType: "image/png", Data: []byte("small")}},
					{InlineData: &genai.FunctionResponseBlob{MIMEType: "image/webp", Data: big(2)}},
				}}},
			)
			return evt
		}
		given := event()
		if err := s.AppendEvent(ctx, sess, given); err != nil {
			t.Fatal(err)
		}
		if want := event().Content; !reflect.DeepEqual(given.Content, want) || !reflect.DeepEqual(sess.Events().At(0).Content, want) {
			t.Error("storing the event changed the caller's")
		}
		if got := get(t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"}).Events().At(0); !reflect.DeepEqual(got.Content, event().Content) {
			t.Error("the loaded event differs")
		}
	})

	// Parallel leaves of one turn append to the session at the same time.
	t.Run("ConcurrentDeltasAllLand", func(t *testing.T) {
		s := factory(t)
		create(ctx, t, s, "app", "u", "s", map[string]any{"kept": "x"})
		req := session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"}
		const writers = 8
		want := map[string]any{"kept": "x"}
		var wg sync.WaitGroup
		for i := range writers {
			k := fmt.Sprintf("k%d", i)
			want[k] = i
			sess, evt := get(t, s, req), textEvent(k, base)
			evt.Actions.StateDelta = map[string]any{k: i}
			wg.Go(func() {
				if err := s.AppendEvent(ctx, sess, evt); err != nil {
					t.Errorf("writer %d: %v", i, err)
				}
			})
		}
		wg.Wait()
		got := get(t, s, req)
		if state := stateOf(got); !reflect.DeepEqual(state, want) {
			t.Errorf("state = %v, want %v", state, want)
		}
		if n := got.Events().Len(); n != writers {
			t.Errorf("%d events, want %d", n, writers)
		}
	})

	t.Run("NULCharacterInAnEventRoundTrips", func(t *testing.T) {
		s := factory(t)
		sess := create(ctx, t, s, "app", "u", "s", nil)
		if err := s.AppendEvent(ctx, sess, textEvent("a\x00b", base)); err != nil {
			t.Fatalf("AppendEvent: %v", err)
		}
		if got := texts(get(t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"})); !reflect.DeepEqual(got, []string{"a\x00b"}) {
			t.Fatalf("events = %q", got)
		}
	})

	t.Run("SessionIDsHaveOneHolderUnlessShared", func(t *testing.T) {
		s := factory(t)
		shared := sessionshare.Allow(ctx)
		attempt := func(ctx context.Context, user, id string) error {
			_, err := s.Create(ctx, &session.CreateRequest{AppName: "app", UserID: user, SessionID: id})
			return err
		}
		create(ctx, t, s, "app", "alice", "own", nil)
		if err := attempt(ctx, "bob", "own"); !errors.Is(err, sessionshare.ErrIDTaken) {
			t.Errorf("another user: err = %v, want ErrIDTaken", err)
		}
		if err := attempt(shared, "bob", "own"); !errors.Is(err, sessionshare.ErrIDTaken) {
			t.Errorf("sharing an exclusive ID: err = %v, want ErrIDTaken", err)
		}
		if err := attempt(ctx, "alice", "own"); err == nil || errors.Is(err, sessionshare.ErrIDTaken) {
			t.Errorf("the holder again: err = %v, want a duplicate that is not ErrIDTaken", err)
		}

		first := create(shared, t, s, "app", "alice", "group", nil)
		create(shared, t, s, "app", "bob", "group", nil)
		if err := s.AppendEvent(shared, first, textEvent("hello", base)); err != nil {
			t.Fatal(err)
		}
		if got := texts(get(t, s, session.GetRequest{AppName: "app", UserID: "bob", SessionID: "group"})); !reflect.DeepEqual(got, []string{"hello"}) {
			t.Errorf("the second holder sees %v", got)
		}
		if err := attempt(ctx, "carol", "group"); !errors.Is(err, sessionshare.ErrIDTaken) {
			t.Errorf("joining a shared ID without sharing: err = %v, want ErrIDTaken", err)
		}
	})

	t.Run("OneOfSeveralRacingUsersHoldsTheID", func(t *testing.T) {
		s := factory(t)
		const racers = 8
		errs := make([]error, racers)
		var wg sync.WaitGroup
		for i := range racers {
			wg.Go(func() {
				_, errs[i] = s.Create(ctx, &session.CreateRequest{AppName: "app", UserID: fmt.Sprintf("u%d", i), SessionID: "race"})
			})
		}
		wg.Wait()
		won := 0
		for i, err := range errs {
			if err == nil {
				won++
			} else if !errors.Is(err, sessionshare.ErrIDTaken) {
				t.Errorf("racer %d: err = %v, want ErrIDTaken", i, err)
			}
		}
		if won != 1 {
			t.Errorf("%d users hold the ID, want one", won)
		}
	})

	t.Run("StateBelongsToTheHolderWhoseTurnWroteIt", func(t *testing.T) {
		s := factory(t)
		shared := sessionshare.Allow(ctx)
		holders := []string{"alice", "bob", "carol"}
		load := func(user string) session.Session {
			return get(t, s, session.GetRequest{AppName: "app", UserID: user, SessionID: "group"})
		}
		for _, user := range holders {
			create(shared, t, s, "app", user, "group", nil)
		}
		for i, user := range holders {
			before := map[string]time.Time{}
			for _, other := range holders {
				before[other] = load(other).LastUpdateTime()
			}
			evt := textEvent(user, base.Add(time.Duration(i)*time.Second))
			evt.Actions.StateDelta = map[string]any{"binding": "of-" + user}
			if err := s.AppendEvent(shared, load(user), evt); err != nil {
				t.Fatalf("AppendEvent for %s: %v", user, err)
			}
			for _, other := range holders {
				if moved := !load(other).LastUpdateTime().Equal(before[other]); moved != (other == user) {
					t.Errorf("after %s's turn, LastUpdateTime of %s moved = %v", user, other, moved)
				}
			}
		}
		for _, user := range holders {
			got := load(user)
			if state := stateOf(got); !reflect.DeepEqual(state, map[string]any{"binding": "of-" + user}) {
				t.Errorf("state of %s = %v, want only its own", user, state)
			}
			if seen := texts(got); !reflect.DeepEqual(seen, holders) {
				t.Errorf("%s sees %v, want the whole conversation", user, seen)
			}
		}
	})

	t.Run("Titles", func(t *testing.T) {
		s := factory(t)
		before := create(ctx, t, s, "app", "u", "s", nil).LastUpdateTime()
		record, written, err := s.SetSessionTitleIfEmpty(ctx, "app", "u", "s", "generated")
		if err != nil || !written || record.Title != "generated" {
			t.Fatalf("SetSessionTitleIfEmpty = %+v, %v, %v", record, written, err)
		}
		record, written, err = s.SetSessionTitleIfEmpty(ctx, "app", "u", "s", "late")
		if err != nil || written || record.Title != "generated" {
			t.Fatalf("second SetSessionTitleIfEmpty = %+v, %v, %v", record, written, err)
		}
		record, err = s.SetSessionTitle(ctx, "app", "u", "s", "renamed")
		if err != nil || record.Title != "renamed" {
			t.Fatalf("SetSessionTitle = %+v, %v", record, err)
		}
		if d := record.LastUpdateTime.Sub(before).Abs(); d >= time.Millisecond {
			t.Errorf("a rename moved LastUpdateTime by %v", d)
		}

		create(ctx, t, s, "app", "u", "legacy", map[string]any{"title": "from state"})
		if _, written, err := s.SetSessionTitleIfEmpty(ctx, "app", "u", "legacy", "x"); err != nil || written {
			t.Errorf("a legacy title was shadowed: %v, %v", written, err)
		}
		create(ctx, t, s, "app", "u", "blank", map[string]any{"title": ""})
		if _, written, err := s.SetSessionTitleIfEmpty(ctx, "app", "u", "blank", "x"); err != nil || !written {
			t.Errorf("a blank legacy title blocked the write: %v, %v", written, err)
		}
	})

	t.Run("MarkRead", func(t *testing.T) {
		s := factory(t)
		ws := workspace.WithID(ctx, "ws")
		create(ws, t, s, "app", "u", "s", nil)
		record, err := s.MarkRead(ws, "app", "u", "s", base)
		if err != nil || record.LastReadAt == nil || !record.LastReadAt.Equal(base) || record.WorkspaceID != "ws" {
			t.Fatalf("MarkRead = %+v, %v", record, err)
		}
		sess, ok := getIn(ws, t, s, session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"}).(*sessionstore.Session)
		if !ok || sess.LastReadAt() == nil || !sess.LastReadAt().Equal(base) {
			t.Fatal("the loaded session does not carry the read time")
		}
	})

	t.Run("Listing", func(t *testing.T) {
		s := factory(t)
		ws := workspace.WithID(ctx, "ws")
		older := create(ws, t, s, "app", "u", "older", nil)
		create(ws, t, s, "app", "u2", "newer", nil)
		create(ws, t, s, "app2", "u", "other-app", nil)
		create(ctx, t, s, "app", "u", "no-workspace", nil)
		time.Sleep(5 * time.Millisecond)
		if err := s.AppendEvent(ctx, older, textEvent("bump", time.Now())); err != nil {
			t.Fatal(err)
		}

		inWS, err := s.ListByWorkspace(ctx, "ws", "", "app")
		if err != nil {
			t.Fatal(err)
		}
		if got := ids(inWS); !reflect.DeepEqual(got, []string{"older", "newer"}) {
			t.Errorf("workspace sessions of app = %v, want the updated one first", got)
		}
		narrowed, err := s.ListByWorkspace(ctx, "ws", "u", "app2")
		if err != nil {
			t.Fatal(err)
		}
		if got := ids(narrowed); !reflect.DeepEqual(got, []string{"other-app"}) {
			t.Errorf("workspace sessions of u in app2 = %v", got)
		}
		all, err := s.List(ctx, &session.ListRequest{})
		if err != nil {
			t.Fatal(err)
		}
		mine, err := s.List(ctx, &session.ListRequest{AppName: "app", UserID: "u"})
		if err != nil {
			t.Fatal(err)
		}
		if len(all.Sessions) != 4 || len(mine.Sessions) != 2 {
			t.Errorf("List found %d in all and %d of app/u, want 4 and 2", len(all.Sessions), len(mine.Sessions))
		}
		if n, err := s.CountSessions(ctx); err != nil || n != 4 {
			t.Errorf("CountSessions = %d, %v", n, err)
		}
		if id, err := s.GetWorkspaceID(ctx, "app", "u", "older"); err != nil || id != "ws" {
			t.Errorf("GetWorkspaceID = %q, %v", id, err)
		}
		if id, err := s.GetWorkspaceID(ctx, "app", "u", "no-workspace"); err != nil || id != "" {
			t.Errorf("GetWorkspaceID without a workspace = %q, %v", id, err)
		}
	})

	t.Run("DeleteRemovesTheConversation", func(t *testing.T) {
		s := factory(t)
		sess := create(ctx, t, s, "app", "u", "s", nil)
		if err := s.AppendEvent(ctx, sess, textEvent("secret", base)); err != nil {
			t.Fatal(err)
		}
		if err := s.Delete(ctx, &session.DeleteRequest{AppName: "app", UserID: "u", SessionID: "s"}); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		create(ctx, t, s, "app", "u2", "s", nil)
		if got := texts(get(t, s, session.GetRequest{AppName: "app", UserID: "u2", SessionID: "s"})); len(got) != 0 {
			t.Fatalf("a new holder of the ID reads %v", got)
		}
	})

	t.Run("DeleteConversationRemovesEveryHolder", func(t *testing.T) {
		s := factory(t)
		shared := sessionshare.Allow(ctx)
		say := func(app, user, id string) {
			t.Helper()
			evt := textEvent("from "+user, base)
			evt.Actions.StateDelta = map[string]any{"k": user}
			if err := s.AppendEvent(shared, create(shared, t, s, app, user, id, nil), evt); err != nil {
				t.Fatal(err)
			}
		}
		say("app", "alice", "group")
		say("app", "bob", "group")
		say("app", "alice", "other")
		say("app2", "alice", "group")

		if err := s.DeleteConversation(ctx, "app", "group"); err != nil {
			t.Fatalf("DeleteConversation: %v", err)
		}
		for _, user := range []string{"alice", "bob"} {
			if _, err := s.Get(ctx, &session.GetRequest{AppName: "app", UserID: user, SessionID: "group"}); !errors.Is(err, sessionstore.ErrSessionNotFound) {
				t.Errorf("Get for %s: err = %v, want ErrSessionNotFound", user, err)
			}
		}
		for _, kept := range []session.GetRequest{
			{AppName: "app", UserID: "alice", SessionID: "other"},
			{AppName: "app2", UserID: "alice", SessionID: "group"},
		} {
			if got := texts(get(t, s, kept)); !reflect.DeepEqual(got, []string{"from alice"}) {
				t.Errorf("%s/%s kept %v", kept.AppName, kept.SessionID, got)
			}
		}
		create(shared, t, s, "app", "bob", "group", nil)
		fresh := get(t, s, session.GetRequest{AppName: "app", UserID: "bob", SessionID: "group"})
		if len(texts(fresh)) != 0 || len(stateOf(fresh)) != 0 {
			t.Errorf("starting over finds messages %v and state %v", texts(fresh), stateOf(fresh))
		}
		if err := s.DeleteConversation(ctx, "app", "never-existed"); err != nil {
			t.Errorf("a conversation nobody holds: %v", err)
		}
	})
}

// RunWorkspaces is the part of the suite for backends in which each workspace
// has session IDs of its own.
func RunWorkspaces(t *testing.T, factory Factory) {
	ctx := context.Background()
	places := map[string]context.Context{
		"a": workspace.WithID(ctx, "a"),
		"b": workspace.WithID(ctx, "b"),
		"":  ctx,
	}
	request := session.GetRequest{AppName: "app", UserID: "u", SessionID: "main"}
	// fill has the same user hold the same ID everywhere.
	fill := func(t *testing.T, s sessionstore.Store) {
		t.Helper()
		for name, in := range places {
			sess := create(in, t, s, "app", "u", "main", map[string]any{"from": name})
			evt := textEvent("said in "+name, time.Now())
			evt.Actions.StateDelta = map[string]any{"turn": name}
			// The session says where the event belongs, not the context.
			if err := s.AppendEvent(ctx, sess, evt); err != nil {
				t.Fatalf("AppendEvent in %q: %v", name, err)
			}
		}
	}
	untouched := func(t *testing.T, s sessionstore.Store, names ...string) {
		t.Helper()
		for _, name := range names {
			got := getIn(places[name], t, s, request)
			if seen := texts(got); !reflect.DeepEqual(seen, []string{"said in " + name}) {
				t.Errorf("%q reads %v", name, seen)
			}
			if state := stateOf(got); !reflect.DeepEqual(state, map[string]any{"from": name, "turn": name}) {
				t.Errorf("the state in %q is %v", name, state)
			}
			if ws := got.(*sessionstore.Session).WorkspaceID(); ws != name {
				t.Errorf("the session in %q is in %q", name, ws)
			}
		}
	}
	gone := func(t *testing.T, s sessionstore.Store, name string) {
		t.Helper()
		if _, err := s.Get(places[name], &request); !errors.Is(err, sessionstore.ErrSessionNotFound) {
			t.Errorf("Get in %q: err = %v, want ErrSessionNotFound", name, err)
		}
	}

	t.Run("AnIDNamesASessionPerWorkspace", func(t *testing.T) {
		s := factory(t)
		fill(t, s)
		untouched(t, s, "a", "b", "")
		// Whose it is counts per workspace too.
		if _, err := s.Create(places["a"], &session.CreateRequest{AppName: "app", UserID: "other", SessionID: "main"}); !errors.Is(err, sessionshare.ErrIDTaken) {
			t.Errorf("another user in a: err = %v, want ErrIDTaken", err)
		}
		c := workspace.WithID(ctx, "c")
		create(c, t, s, "app", "other", "main", nil)
		if _, err := s.Get(c, &request); !errors.Is(err, sessionstore.ErrSessionNotFound) {
			t.Errorf("the user reads another's session in c: err = %v", err)
		}
	})

	t.Run("AppendFollowsTheContextForAForeignSession", func(t *testing.T) {
		s := factory(t)
		fill(t, s)
		wrapped := struct{ session.Session }{getIn(places["a"], t, s, request)}
		if err := s.AppendEvent(places["a"], wrapped, textEvent("more", time.Now())); err != nil {
			t.Fatal(err)
		}
		if seen := texts(getIn(places["a"], t, s, request)); !reflect.DeepEqual(seen, []string{"said in a", "more"}) {
			t.Errorf("a reads %v", seen)
		}
		untouched(t, s, "b", "")
	})

	t.Run("Deletion", func(t *testing.T) {
		s := factory(t)
		fill(t, s)
		if err := s.Delete(places["a"], &session.DeleteRequest{AppName: "app", UserID: "u", SessionID: "main"}); err != nil {
			t.Fatal(err)
		}
		gone(t, s, "a")
		untouched(t, s, "b", "")
		if err := s.DeleteConversation(places["b"], "app", "main"); err != nil {
			t.Fatal(err)
		}
		gone(t, s, "b")
		untouched(t, s, "")
		if fresh := create(places["a"], t, s, "app", "u", "main", nil); len(texts(fresh)) != 0 {
			t.Errorf("a new session starts with %v", texts(fresh))
		}
		if seen := texts(getIn(places["a"], t, s, request)); len(seen) != 0 {
			t.Errorf("a new session reads %v", seen)
		}
	})

	t.Run("TitlesAndReadState", func(t *testing.T) {
		s := factory(t)
		fill(t, s)
		if _, err := s.SetSessionTitle(places["a"], "app", "u", "main", "of a"); err != nil {
			t.Fatal(err)
		}
		if record, written, err := s.SetSessionTitleIfEmpty(places["b"], "app", "u", "main", "of b"); err != nil || !written || record.WorkspaceID != "b" {
			t.Fatalf("SetSessionTitleIfEmpty in b = %+v, %v, %v", record, written, err)
		}
		if record, written, err := s.SetSessionTitleIfEmpty(places["a"], "app", "u", "main", "late"); err != nil || written || record.Title != "of a" {
			t.Errorf("SetSessionTitleIfEmpty in a = %+v, %v, %v", record, written, err)
		}
		if _, err := s.MarkRead(places["b"], "app", "u", "main", time.Now()); err != nil {
			t.Fatal(err)
		}
		for name, title := range map[string]string{"a": "of a", "b": "of b", "": ""} {
			got := getIn(places[name], t, s, request).(*sessionstore.Session)
			if got.Title() != title || (got.LastReadAt() != nil) != (name == "b") {
				t.Errorf("in %q: title %q, read at %v", name, got.Title(), got.LastReadAt())
			}
		}
	})

	t.Run("WhereASessionIs", func(t *testing.T) {
		s := factory(t)
		where := func(in context.Context) string {
			id, err := s.GetWorkspaceID(in, "app", "u", "main")
			switch {
			case errors.Is(err, sessionstore.ErrSessionNotFound):
				return "nowhere"
			case errors.Is(err, sessionstore.ErrSeveralWorkspaces):
				return "several"
			case err != nil:
				t.Fatal(err)
			}
			return "in " + id
		}
		check := func(when, inA, inB, anywhere string) {
			t.Helper()
			for in, want := range map[string]string{"a": inA, "b": inB, "": anywhere} {
				if got := where(places[in]); got != want {
					t.Errorf("%s, from %q: %s, want %s", when, in, got, want)
				}
			}
		}
		check("without a session", "nowhere", "nowhere", "nowhere")
		create(places["a"], t, s, "app", "u", "main", nil)
		check("with one in a", "in a", "nowhere", "in a")
		create(places["b"], t, s, "app", "u", "main", nil)
		check("with another in b", "in a", "in b", "several")
		create(ctx, t, s, "app", "u", "main", nil)
		check("with one outside", "in a", "in b", "in ")
	})
}
