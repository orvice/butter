package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	"go.orx.me/apps/butter/internal/runtime/session/postgres"
	"go.orx.me/apps/butter/internal/runtime/sessionshare"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/runtime/sessionstore/storetest"
)

func newStore(t *testing.T) *postgres.Store {
	client, _ := pgtest.New(t)
	return postgres.New(client, objectstore.NewMemory())
}

func TestStoreConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T) sessionstore.Store { return newStore(t) })
}

func TestStorage(t *testing.T) {
	storetest.RunStorage(t, func(t *testing.T) (sessionstore.Store, quota.Repository) {
		client, _ := pgtest.New(t)
		return postgres.New(client, objectstore.NewMemory()), quotapostgres.New(client)
	})
}

func say(text string) *session.Event {
	return &session.Event{Author: "user", LLMResponse: model.LLMResponse{Content: genai.NewContentFromText(text, genai.RoleUser)}}
}

func mustCreate(ctx context.Context, t *testing.T, s *postgres.Store, user, id string) session.Session {
	t.Helper()
	resp, err := s.Create(ctx, &session.CreateRequest{AppName: "app", UserID: user, SessionID: id})
	if err != nil {
		t.Fatal(err)
	}
	return resp.Session
}

// messages is what a new holder of the session ID would read.
func messages(t *testing.T, s *postgres.Store, id string) int {
	t.Helper()
	mustCreate(t.Context(), t, s, "newcomer", id)
	resp, err := s.Get(t.Context(), &session.GetRequest{AppName: "app", UserID: "newcomer", SessionID: id})
	if err != nil {
		t.Fatal(err)
	}
	return resp.Session.Events().Len()
}

func TestAppendToADeletedSessionIsRefused(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	sess := mustCreate(ctx, t, s, "u", "s")
	if err := s.Delete(ctx, &session.DeleteRequest{AppName: "app", UserID: "u", SessionID: "s"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(ctx, sess, say("too late")); !errors.Is(err, sessionstore.ErrSessionNotFound) {
		t.Errorf("err = %v, want ErrSessionNotFound", err)
	}
	if n := sess.Events().Len(); n != 0 {
		t.Errorf("the caller's session took the refused event")
	}
	if n := messages(t, s, "s"); n != 0 {
		t.Errorf("the next holder reads %d messages", n)
	}
}

func TestDeleteLeavesNothingOfAppendsInFlight(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	for round := range 10 {
		id := fmt.Sprintf("s%d", round)
		sess := mustCreate(ctx, t, s, "u", id)
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for range 10 {
					if err := s.AppendEvent(ctx, sess, say("x")); err != nil {
						if !errors.Is(err, sessionstore.ErrSessionNotFound) {
							t.Errorf("AppendEvent: %v", err)
						}
						return
					}
				}
			})
		}
		time.Sleep(3 * time.Millisecond)
		if err := s.DeleteConversation(ctx, "app", id); err != nil {
			t.Error(err)
		}
		wg.Wait()
		if n := messages(t, s, id); n != 0 {
			t.Fatalf("round %d: the next holder reads %d messages", round, n)
		}
	}
}

// The exclusive index alone does not stop a shared creation from joining an
// exclusive one that is not committed yet.
func TestExclusiveAndSharedCreationsRace(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	for round := range 30 {
		id := fmt.Sprintf("s%d", round)
		var exclusive, shared error
		var wg sync.WaitGroup
		wg.Go(func() {
			_, exclusive = s.Create(ctx, &session.CreateRequest{AppName: "app", UserID: "alice", SessionID: id})
		})
		wg.Go(func() {
			_, shared = s.Create(sessionshare.Allow(ctx), &session.CreateRequest{AppName: "app", UserID: "bob", SessionID: id})
		})
		wg.Wait()
		if (exclusive == nil) == (shared == nil) {
			t.Fatalf("round %d: exclusive err = %v, shared err = %v; want one winner", round, exclusive, shared)
		}
	}
}

// State is jsonb, which has no NUL character.
func TestNULInStateIsReplaced(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	sess := mustCreate(ctx, t, s, "u", "s")
	evt := say("a\x00b")
	evt.Actions.StateDelta = map[string]any{"out\x00put": "a\x00b"}
	if err := s.AppendEvent(ctx, sess, evt); err != nil {
		t.Fatal(err)
	}
	resp, err := s.Get(ctx, &session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := resp.Session.State().Get("out\ufffdput"); err != nil || v != "a\ufffdb" {
		t.Errorf("state = %q, %v", v, err)
	}
	if got := resp.Session.Events().At(0).Content.Parts[0].Text; got != "a\x00b" {
		t.Errorf("event text = %q, want it unchanged", got)
	}
}
