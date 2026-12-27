package mongo_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"google.golang.org/adk/v2/session"

	mongosession "go.orx.me/apps/butter/internal/runtime/session/mongo"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/workspace"
)

// testDB connects to the MongoDB named by BUTTER_TEST_MONGO_URI and hands the
// test a throwaway database. Without the env var the test is skipped, so the
// default test run needs no infrastructure.
func testDB(t *testing.T) *mongo.Database {
	t.Helper()
	uri := os.Getenv("BUTTER_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("BUTTER_TEST_MONGO_URI not set; skipping mongo integration test")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetTimeout(10 * time.Second))
	if err != nil {
		t.Fatalf("connect mongo: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })

	db := client.Database(fmt.Sprintf("butter_session_test_%d", time.Now().UnixNano()))
	t.Cleanup(func() { _ = db.Drop(context.Background()) })
	return db
}

func newService(t *testing.T, db *mongo.Database) *mongosession.Service {
	t.Helper()
	svc, err := mongosession.New(context.Background(), db)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return svc
}

func getSession(t *testing.T, svc *mongosession.Service, appName, userID, sessionID string) session.Session {
	t.Helper()
	resp, err := svc.Get(context.Background(), &session.GetRequest{
		AppName:   appName,
		UserID:    userID,
		SessionID: sessionID,
	})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return resp.Session
}

func TestSetSessionTitle_PersistsWithoutTouchingLastUpdateTime(t *testing.T) {
	svc := newService(t, testDB(t))
	ctx := context.Background()

	created, err := svc.Create(ctx, &session.CreateRequest{
		AppName: "web", UserID: "u1", SessionID: "s1",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	sid := created.Session.ID()

	before := getSession(t, svc, "web", "u1", sid).LastUpdateTime()

	result, err := svc.SetSessionTitle(ctx, "web", "u1", sid, "My Chat")
	if err != nil {
		t.Fatalf("SetSessionTitle: %v", err)
	}
	if result.Title != "My Chat" {
		t.Fatalf("expected returned title %q, got %q", "My Chat", result.Title)
	}

	after := getSession(t, svc, "web", "u1", sid)
	titled, ok := after.(interface{ Title() string })
	if !ok {
		t.Fatal("session does not expose Title()")
	}
	if titled.Title() != "My Chat" {
		t.Fatalf("Get did not surface persisted title: got %q", titled.Title())
	}
	if !after.LastUpdateTime().Equal(before) {
		t.Fatalf("rename must not change last_update_time: before=%v after=%v", before, after.LastUpdateTime())
	}
}

func TestSetSessionTitle_ManualUpdateReplacesExistingTitle(t *testing.T) {
	svc := newService(t, testDB(t))
	ctx := context.Background()

	if _, err := svc.Create(ctx, &session.CreateRequest{AppName: "web", UserID: "u1", SessionID: "s1"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := svc.SetSessionTitle(ctx, "web", "u1", "s1", "First"); err != nil {
		t.Fatalf("first SetSessionTitle: %v", err)
	}
	result, err := svc.SetSessionTitle(ctx, "web", "u1", "s1", "Second")
	if err != nil {
		t.Fatalf("second SetSessionTitle: %v", err)
	}
	if result.Title != "Second" {
		t.Fatalf("expected replaced title %q, got %q", "Second", result.Title)
	}
}

func TestSetSessionTitle_ListSurfacesTitle(t *testing.T) {
	svc := newService(t, testDB(t))
	ctx := context.Background()

	if _, err := svc.Create(ctx, &session.CreateRequest{AppName: "web", UserID: "u1", SessionID: "s1"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := svc.SetSessionTitle(ctx, "web", "u1", "s1", "Listed"); err != nil {
		t.Fatalf("SetSessionTitle: %v", err)
	}

	resp, err := svc.List(ctx, &session.ListRequest{AppName: "web", UserID: "u1"})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(resp.Sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(resp.Sessions))
	}
	titled, ok := resp.Sessions[0].(interface{ Title() string })
	if !ok {
		t.Fatal("listed session does not expose Title()")
	}
	if titled.Title() != "Listed" {
		t.Fatalf("List did not surface persisted title: got %q", titled.Title())
	}
}

func TestSetSessionTitle_MissingSessionReturnsErrSessionNotFound(t *testing.T) {
	svc := newService(t, testDB(t))

	_, err := svc.SetSessionTitle(context.Background(), "web", "u1", "does-not-exist", "x")
	if !errors.Is(err, sessionstore.ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}
}

func TestSetSessionTitleIfEmpty_WritesWhenEmpty(t *testing.T) {
	svc := newService(t, testDB(t))
	ctx := context.Background()

	if _, err := svc.Create(ctx, &session.CreateRequest{AppName: "web", UserID: "u1", SessionID: "s1"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	before := getSession(t, svc, "web", "u1", "s1").LastUpdateTime()

	result, generated, err := svc.SetSessionTitleIfEmpty(ctx, "web", "u1", "s1", "Auto Title")
	if err != nil {
		t.Fatalf("SetSessionTitleIfEmpty: %v", err)
	}
	if !generated {
		t.Fatal("expected generated=true when title was empty")
	}
	if result.Title != "Auto Title" {
		t.Fatalf("expected title %q, got %q", "Auto Title", result.Title)
	}

	after := getSession(t, svc, "web", "u1", "s1")
	if !after.LastUpdateTime().Equal(before) {
		t.Fatalf("CAS must not change last_update_time: before=%v after=%v", before, after.LastUpdateTime())
	}
}

func TestSetSessionTitleIfEmpty_DoesNotOverwriteExisting(t *testing.T) {
	svc := newService(t, testDB(t))
	ctx := context.Background()

	if _, err := svc.Create(ctx, &session.CreateRequest{AppName: "web", UserID: "u1", SessionID: "s1"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := svc.SetSessionTitle(ctx, "web", "u1", "s1", "Manual Title"); err != nil {
		t.Fatalf("SetSessionTitle: %v", err)
	}

	result, generated, err := svc.SetSessionTitleIfEmpty(ctx, "web", "u1", "s1", "Auto Title")
	if err != nil {
		t.Fatalf("SetSessionTitleIfEmpty: %v", err)
	}
	if generated {
		t.Fatal("expected generated=false when title already set")
	}
	if result.Title != "Manual Title" {
		t.Fatalf("expected existing title %q, got %q", "Manual Title", result.Title)
	}
}

func TestSetSessionTitleIfEmpty_LegacyStateTitleBlocksWrite(t *testing.T) {
	svc := newService(t, testDB(t))
	ctx := context.Background()

	if _, err := svc.Create(ctx, &session.CreateRequest{
		AppName:   "web",
		UserID:    "u1",
		SessionID: "s1",
		State:     map[string]any{"title": "Legacy Title"},
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	result, generated, err := svc.SetSessionTitleIfEmpty(ctx, "web", "u1", "s1", "Auto Title")
	if err != nil {
		t.Fatalf("SetSessionTitleIfEmpty: %v", err)
	}
	if generated {
		t.Fatal("expected generated=false when legacy state title exists")
	}
	if result.Title != "" {
		t.Fatalf("first-class title must stay empty, got %q", result.Title)
	}
}

func TestSetSessionTitleIfEmpty_ConcurrentOneWinner(t *testing.T) {
	svc := newService(t, testDB(t))
	ctx := context.Background()

	if _, err := svc.Create(ctx, &session.CreateRequest{AppName: "web", UserID: "u1", SessionID: "s1"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	before := getSession(t, svc, "web", "u1", "s1").LastUpdateTime()

	const n = 10
	type casResult struct {
		title     string
		generated bool
		err       error
	}
	results := make(chan casResult, n)
	for i := 0; i < n; i++ {
		go func(idx int) {
			title := fmt.Sprintf("Title-%d", idx)
			r, g, e := svc.SetSessionTitleIfEmpty(ctx, "web", "u1", "s1", title)
			if e != nil {
				results <- casResult{err: e}
				return
			}
			results <- casResult{title: r.Title, generated: g}
		}(i)
	}

	winners := 0
	var winnerTitle string
	for i := 0; i < n; i++ {
		r := <-results
		if r.err != nil {
			t.Fatalf("CAS error: %v", r.err)
		}
		if r.generated {
			winners++
			winnerTitle = r.title
		}
	}
	if winners != 1 {
		t.Fatalf("expected exactly 1 winner, got %d", winners)
	}

	after := getSession(t, svc, "web", "u1", "s1")
	titled, ok := after.(interface{ Title() string })
	if !ok {
		t.Fatal("session does not expose Title()")
	}
	if titled.Title() != winnerTitle {
		t.Fatalf("persisted title %q != winner %q", titled.Title(), winnerTitle)
	}
	if !after.LastUpdateTime().Equal(before) {
		t.Fatalf("CAS must not change last_update_time: before=%v after=%v", before, after.LastUpdateTime())
	}
}

func TestSetSessionTitleIfEmpty_MissingSessionReturnsNotFound(t *testing.T) {
	svc := newService(t, testDB(t))

	_, _, err := svc.SetSessionTitleIfEmpty(context.Background(), "web", "u1", "does-not-exist", "x")
	if !errors.Is(err, sessionstore.ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}
}

func TestListByWorkspace_NarrowsToUserAndApp(t *testing.T) {
	svc := newService(t, testDB(t))
	wsAlpha := workspace.WithID(context.Background(), "ws-alpha")
	wsBeta := workspace.WithID(context.Background(), "ws-beta")

	// Created oldest first; the pause keeps last_update_time distinct at
	// Mongo's millisecond precision, so the newest-first order is defined.
	for _, c := range []struct {
		ctx           context.Context
		app, user, id string
	}{
		{wsAlpha, "agui", "u1", "agui-old"},
		{wsAlpha, "web-chat", "u1", "chat"},
		{wsAlpha, "agui", "u2", "agui-other-user"},
		{wsBeta, "agui", "u1", "agui-other-workspace"},
		{wsAlpha, "agui", "u1", "agui-new"},
	} {
		if _, err := svc.Create(c.ctx, &session.CreateRequest{AppName: c.app, UserID: c.user, SessionID: c.id}); err != nil {
			t.Fatalf("Create %s: %v", c.id, err)
		}
		time.Sleep(5 * time.Millisecond)
	}

	ids := func(userID, appName string) string {
		t.Helper()
		sessions, err := svc.ListByWorkspace(context.Background(), "ws-alpha", userID, appName)
		if err != nil {
			t.Fatalf("ListByWorkspace(%q, %q): %v", userID, appName, err)
		}
		var out []string
		for _, sess := range sessions {
			out = append(out, sess.ID())
		}
		return fmt.Sprint(out)
	}

	if got, want := ids("u1", "agui"), "[agui-new agui-old]"; got != want {
		t.Fatalf("u1 in agui: got %s, want %s", got, want)
	}
	if got, want := ids("u1", ""), "[agui-new chat agui-old]"; got != want {
		t.Fatalf("u1 in any app: got %s, want %s", got, want)
	}
	if got, want := ids("", "agui"), "[agui-new agui-other-user agui-old]"; got != want {
		t.Fatalf("any user in agui: got %s, want %s", got, want)
	}
}

// stateKeys is what ADK's tool search stores: a key per discovered tool, whose
// name can hold dots, and a percent sign can come from an escaped agent name.
var stateKeys = map[string]any{
	"plain": "kept",
	"tool_search:discovered:agent:docs.search":  0,
	"tool_search:discovered:agent:docs.read.v2": 1,
	"tool_search:discovered:agent:docs":         2,
	"tool_search:discovered:a%2Fb:x.y":          3,
	"already%2Eescaped":                         "literal",
}

// assertStateKeys checks the reloaded state holds exactly stateKeys: the same
// keys (a dotted key must not come back as a nested document), with the
// positions as int64, the type ADK's discovery order recognizes.
func assertStateKeys(t *testing.T, sess session.Session) {
	t.Helper()
	got := map[string]any{}
	for k, v := range sess.State().All() {
		got[k] = v
	}
	if len(got) != len(stateKeys) {
		t.Fatalf("state has %d keys, want %d: %v", len(got), len(stateKeys), got)
	}
	for k, want := range stateKeys {
		v, ok := got[k]
		if !ok {
			t.Errorf("state key %q is missing after the reload: %v", k, got)
			continue
		}
		if n, isInt := want.(int); isInt {
			want = int64(n)
		}
		if v != want {
			t.Errorf("state[%q] = %#v (%T), want %#v (%T)", k, v, v, want, want)
		}
	}
}

func TestState_DottedKeysSurviveReload_FromCreate(t *testing.T) {
	svc := newService(t, testDB(t))
	ctx := context.Background()

	initial := map[string]any{}
	for k, v := range stateKeys {
		initial[k] = v
	}
	if _, err := svc.Create(ctx, &session.CreateRequest{AppName: "web", UserID: "u1", SessionID: "s1", State: initial}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	assertStateKeys(t, getSession(t, svc, "web", "u1", "s1"))
}

func TestState_DottedKeysSurviveReload_FromAppendEvent(t *testing.T) {
	svc := newService(t, testDB(t))
	ctx := context.Background()

	created, err := svc.Create(ctx, &session.CreateRequest{AppName: "web", UserID: "u1", SessionID: "s1"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	evt := session.NewEvent(ctx, "inv-1")
	evt.Author = "agent"
	evt.Actions.StateDelta = map[string]any{}
	for k, v := range stateKeys {
		evt.Actions.StateDelta[k] = v
	}
	if err := svc.AppendEvent(ctx, created.Session, evt); err != nil {
		t.Fatalf("AppendEvent: %v", err)
	}
	// The live session sees the keys as they were set.
	for k := range stateKeys {
		if _, err := created.Session.State().Get(k); err != nil {
			t.Errorf("live state key %q: %v", k, err)
		}
	}
	assertStateKeys(t, getSession(t, svc, "web", "u1", "s1"))

	// A second delta on an existing dotted key overwrites it; it never nests.
	next := session.NewEvent(ctx, "inv-2")
	next.Author = "agent"
	next.Actions.StateDelta = map[string]any{"tool_search:discovered:agent:docs.search": 7}
	if err := svc.AppendEvent(ctx, created.Session, next); err != nil {
		t.Fatalf("second AppendEvent: %v", err)
	}
	v, err := getSession(t, svc, "web", "u1", "s1").State().Get("tool_search:discovered:agent:docs.search")
	if err != nil || v != int64(7) {
		t.Fatalf("overwritten key = %#v, %v; want 7", v, err)
	}
}
