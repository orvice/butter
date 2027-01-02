package postgres_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/objectstore"
	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	"go.orx.me/apps/butter/internal/runtime/session/postgres"
	"go.orx.me/apps/butter/internal/runtime/sessionshare"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const retention = 90 * 24 * time.Hour

// objects is an object store that counts reads and fails on demand.
type objects struct {
	*objectstore.Memory
	gets        atomic.Int32
	putErr      error
	getErr      error
	deleteErr   error
	afterUpload func()
}

func (o *objects) Put(ctx context.Context, key, contentType string, data []byte) error {
	if o.putErr != nil {
		return o.putErr
	}
	err := o.Memory.Put(ctx, key, contentType, data)
	if o.afterUpload != nil {
		o.afterUpload()
	}
	return err
}

func (o *objects) Get(ctx context.Context, key string) ([]byte, error) {
	o.gets.Add(1)
	if o.getErr != nil {
		return nil, o.getErr
	}
	return o.Memory.Get(ctx, key)
}

func (o *objects) Delete(ctx context.Context, keys []string) error {
	if o.deleteErr != nil {
		return o.deleteErr
	}
	return o.Memory.Delete(ctx, keys)
}

type fixture struct {
	*postgres.Store
	t       *testing.T
	db      *sql.DB
	objects *objects
	restart func() *postgres.Store // the same data without what is in memory
}

func newFixture(t *testing.T) *fixture {
	client, db := pgtest.New(t)
	o := &objects{Memory: objectstore.NewMemory()}
	restart := func() *postgres.Store { return postgres.New(client, o) }
	return &fixture{Store: restart(), t: t, db: db, objects: o, restart: restart}
}

func (f *fixture) count(table string) int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) expect(when string, sessions, events, blobs, stored int) {
	f.t.Helper()
	got := [4]int{f.count("adk_sessions"), f.count("adk_events"), f.count("adk_blobs"), f.objects.Len()}
	if want := [4]int{sessions, events, blobs, stored}; got != want {
		f.t.Errorf("%s: sessions, events, blob rows, objects = %v, want %v", when, got, want)
	}
}

func (f *fixture) cleanup(keep time.Duration) error {
	f.t.Helper()
	ran, err := pgplumbing.NewJanitor(f.db, f.CleanupTasks(keep)...).RunOnce(f.t.Context())
	if !ran {
		f.t.Fatal("the janitor did not run")
	}
	return err
}

func (f *fixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

// idle makes a user's session look unused for the given time.
func (f *fixture) idle(user string, d time.Duration) {
	f.t.Helper()
	f.exec(`UPDATE adk_sessions SET last_update_time = $1 WHERE user_id = $2`, time.Now().Add(-d), user)
}

// outliveGrace lets the time an upload may take go by.
func (f *fixture) outliveGrace() {
	f.t.Helper()
	f.exec(`UPDATE adk_blobs SET delete_after = delete_after - interval '61 minutes'`)
}

func (f *fixture) join(user string) session.Session {
	f.t.Helper()
	return mustCreate(sessionshare.Allow(f.t.Context()), f.t, f.Store, user, "s")
}

func (f *fixture) load(user string) (session.Session, error) {
	resp, err := f.Get(f.t.Context(), &session.GetRequest{AppName: "app", UserID: user, SessionID: "s"})
	if err != nil {
		return nil, err
	}
	return resp.Session, nil
}

func image(size int) *session.Event {
	evt := say("look")
	evt.Content.Parts = append(evt.Content.Parts, &genai.Part{InlineData: &genai.Blob{MIMEType: "image/png", Data: bytes.Repeat([]byte{7}, size)}})
	return evt
}

func (f *fixture) append(sess session.Session, evt *session.Event) {
	f.t.Helper()
	if err := f.AppendEvent(f.t.Context(), sess, evt); err != nil {
		f.t.Fatal(err)
	}
}

// The largest turn Butter accepts carries 20 MiB of images.
func TestImagesAreKeptOutsideTheDatabase(t *testing.T) {
	f := newFixture(t)
	evt := image(10 << 20)
	evt.Content.Parts = append(evt.Content.Parts, image(10 << 20).Content.Parts[1])
	f.append(f.join("u"), evt)
	f.expect("after the turn", 1, 1, 2, 2)
	var size int
	if err := f.db.QueryRow(`SELECT octet_length(event::text) FROM adk_events`).Scan(&size); err != nil || size > 2000 {
		t.Errorf("the stored event has %d bytes, %v", size, err)
	}
	f.outliveGrace()
	if err := f.cleanup(retention); err != nil {
		t.Fatal(err)
	}
	f.expect("a cleanup keeps what is in use", 1, 1, 2, 2)

	f.Store = f.restart()
	for range 3 {
		sess, err := f.load("u")
		if err != nil {
			t.Fatal(err)
		}
		for i, part := range sess.Events().At(0).Content.Parts[1:] {
			if !bytes.Equal(part.InlineData.Data, evt.Content.Parts[i+1].InlineData.Data) {
				t.Errorf("image %d differs", i)
			}
		}
	}
	if n := f.objects.gets.Load(); n != 2 {
		t.Errorf("3 loads read %d objects, want each image once", n)
	}
}

func TestDeletingAConversationDeletesItsImages(t *testing.T) {
	for name, remove := range map[string]func(*fixture) error{
		"Delete": func(f *fixture) error {
			return f.Delete(f.t.Context(), &session.DeleteRequest{AppName: "app", UserID: "u", SessionID: "s"})
		},
		"DeleteConversation": func(f *fixture) error { return f.DeleteConversation(f.t.Context(), "app", "s") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.append(f.join("u"), image(100<<10))
			f.append(mustCreate(t.Context(), t, f.Store, "u", "other"), image(100<<10))
			if err := remove(f); err != nil {
				t.Fatal(err)
			}
			f.objects.deleteErr = errors.New("S3 is down")
			if err := f.cleanup(retention); err == nil {
				t.Error("the cleanup hid the failure")
			}
			f.expect("while S3 is down", 1, 1, 2, 2)
			f.objects.deleteErr = nil
			if err := f.cleanup(retention); err != nil {
				t.Fatal(err)
			}
			f.expect("afterwards", 1, 1, 1, 1)
		})
	}
}

// An upload whose event is never stored must not leave its object behind, and
// one still in progress must not lose it.
func TestAbandonedUploadsAreCleanedUp(t *testing.T) {
	ctx := context.Background()
	t.Run("the upload fails", func(t *testing.T) {
		f := newFixture(t)
		sess := f.join("u")
		f.objects.putErr = errors.New("S3 is down")
		if err := f.AppendEvent(ctx, sess, image(100<<10)); err == nil {
			t.Fatal("the event was stored without its image")
		}
		f.expect("after the failure", 1, 0, 1, 0)
	})
	t.Run("the session is deleted meanwhile", func(t *testing.T) {
		f := newFixture(t)
		sess := f.join("u")
		f.objects.afterUpload = func() {
			if err := f.DeleteConversation(ctx, "app", "s"); err != nil {
				t.Error(err)
			}
			if err := f.cleanup(retention); err != nil {
				t.Error(err)
			}
		}
		if err := f.AppendEvent(ctx, sess, image(100<<10)); !errors.Is(err, sessionstore.ErrSessionNotFound) {
			t.Fatalf("err = %v, want ErrSessionNotFound", err)
		}
		f.expect("within the grace period", 0, 0, 1, 1)
		f.outliveGrace()
		if err := f.cleanup(retention); err != nil {
			t.Fatal(err)
		}
		f.expect("after it", 0, 0, 0, 0)
	})
	t.Run("the upload outlives the grace period", func(t *testing.T) {
		f := newFixture(t)
		sess := f.join("u")
		f.objects.afterUpload = func() {
			f.outliveGrace()
			if err := f.cleanup(retention); err != nil {
				t.Error(err)
			}
		}
		if err := f.AppendEvent(ctx, sess, image(100<<10)); err == nil {
			t.Fatal("stored an event whose image is gone")
		}
		f.expect("afterwards", 1, 0, 0, 0)
	})
}

func TestAGeneratedImageWithoutRoomIsNotUploaded(t *testing.T) {
	ctx := workspace.WithID(t.Context(), "ws")
	f := newFixture(t)
	client := pgplumbing.NewClient(f.db)
	limits := quotapostgres.New(client)
	limit := func(most int64) {
		t.Helper()
		if _, err := limits.Change(ctx, "ws", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: most}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	used := func(want int64) {
		t.Helper()
		if got, err := limits.StorageUsed(ctx, "ws"); err != nil || got["ws"] != want {
			t.Errorf("there are %v bytes in use, %v, want %d", got, err, want)
		}
	}
	generated := func() *session.Event {
		evt := image(100 << 10)
		evt.Author = "agent"
		return evt
	}
	sess := mustCreate(ctx, t, f.Store, "u", "s")
	limit(100<<10 - 1)
	f.append(sess, generated())
	f.expect("when it is full", 1, 1, 0, 0)

	// Another image takes the room while this one is uploaded.
	limit(150 << 10)
	f.objects.afterUpload = func() {
		f.objects.afterUpload = nil
		used(0) // an upload does not count
		f.append(sess, generated())
	}
	f.append(sess, generated())
	used(100 << 10)
	f.expect("when the room went meanwhile", 1, 3, 2, 2)
	f.outliveGrace()
	if err := f.cleanup(retention); err != nil {
		t.Fatal(err)
	}
	f.expect("after the cleanup", 1, 3, 1, 1)
	notes := 0
	resp, err := f.Get(ctx, &session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"})
	if err != nil {
		t.Fatal(err)
	}
	for evt := range resp.Session.Events().All() {
		if strings.Contains(evt.Content.Parts[1].Text, "the storage of this workspace is full") {
			notes++
		}
	}
	if notes != 2 {
		t.Errorf("%d events say that their image is not there, want 2", notes)
	}
}

func TestLoadingWithoutAnImage(t *testing.T) {
	f := newFixture(t)
	evt := image(100 << 10)
	evt.Content.Parts = append(evt.Content.Parts, &genai.Part{FunctionResponse: &genai.FunctionResponse{Name: "draw", Parts: []*genai.FunctionResponsePart{
		{InlineData: &genai.FunctionResponseBlob{MIMEType: "image/png", Data: bytes.Repeat([]byte{1}, 100<<10)}},
		{InlineData: &genai.FunctionResponseBlob{MIMEType: "image/png", Data: []byte("small")}},
	}}})
	f.append(f.join("u"), evt)
	f.Store = f.restart()

	f.objects.getErr = errors.New("S3 is down")
	if _, err := f.load("u"); err == nil {
		t.Error("an outage was taken for a conversation without images")
	}
	if resp, err := f.Get(t.Context(), &session.GetRequest{AppName: "app", UserID: "u", SessionID: "s", ExcludeEvents: true}); err != nil || resp.Session == nil {
		t.Errorf("the session itself needs no image: %v", err)
	}
	f.objects.getErr = nil
	f.objects.Memory = objectstore.NewMemory() // the objects are lost
	sess, err := f.load("u")
	if err != nil {
		t.Fatalf("a lost image made the conversation unreadable: %v", err)
	}
	parts := sess.Events().At(0).Content.Parts
	if parts[0].Text != "look" || parts[1].InlineData != nil || parts[1].Text == "" {
		t.Errorf("parts = %+v, %+v", parts[0], parts[1])
	}
	if left := parts[2].FunctionResponse.Parts; len(left) != 1 || string(left[0].InlineData.Data) != "small" {
		t.Errorf("function response parts = %+v, want only the one still there", left)
	}
}

func TestUnusedSessionsExpire(t *testing.T) {
	const day = 24 * time.Hour
	f := newFixture(t)
	f.append(f.join("u"), image(100<<10))
	f.idle("u", 89*day)
	if err := f.cleanup(retention); err != nil {
		t.Fatal(err)
	}
	f.expect("after 89 days", 1, 1, 1, 1)
	f.idle("u", 91*day)
	if err := f.cleanup(0); err != nil {
		t.Fatal(err)
	}
	f.expect("without retention", 1, 1, 1, 1)
	if err := f.cleanup(retention); err != nil {
		t.Fatal(err)
	}
	f.expect("after 91 days", 0, 0, 0, 0)
}

// Members of a group share its messages, so they last as long as anyone's
// session does.
func TestAGroupKeepsItsMessagesWhileAnyoneIsActive(t *testing.T) {
	const day = 24 * time.Hour
	f := newFixture(t)
	f.append(f.join("alice"), image(100<<10))
	f.append(f.join("bob"), say("hi"))
	f.idle("alice", 100*day)
	if err := f.cleanup(retention); err != nil {
		t.Fatal(err)
	}
	f.expect("with bob still active", 1, 2, 1, 1)
	if sess, err := f.load("bob"); err != nil || sess.Events().Len() != 2 {
		t.Errorf("bob reads %v, %v; want alice's message too", sess, err)
	}
	if sess := f.join("alice"); sess == nil {
		t.Error("alice cannot come back")
	}
	f.idle("alice", 100*day)
	f.idle("bob", 100*day)
	if err := f.cleanup(retention); err != nil {
		t.Fatal(err)
	}
	f.expect("with everyone gone", 0, 0, 0, 0)
}

// The conversation of another workspace may have the same ID.
func TestOneWorkspacesConversationGoesAlone(t *testing.T) {
	a, b := workspace.WithID(t.Context(), "a"), workspace.WithID(t.Context(), "b")
	for name, remove := range map[string]func(f *fixture) error{
		"deleted": func(f *fixture) error { return f.DeleteConversation(a, "app", "s") },
		"expired": func(f *fixture) error {
			f.exec(`UPDATE adk_sessions SET last_update_time = $1 WHERE workspace_id = 'a'`, time.Now().Add(-100*24*time.Hour))
			return nil
		},
		// Both sessions of one ID in b, of which one has expired, stay out of it.
		"expired with one in b": func(f *fixture) error {
			mustCreate(sessionshare.Allow(b), f.t, f.Store, "idle", "s")
			f.exec(`UPDATE adk_sessions SET last_update_time = $1 WHERE workspace_id = 'a' OR user_id = 'idle'`, time.Now().Add(-100*24*time.Hour))
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			for _, ctx := range []context.Context{a, b} {
				f.append(mustCreate(sessionshare.Allow(ctx), t, f.Store, "u", "s"), image(100<<10))
			}
			if err := remove(f); err != nil {
				t.Fatal(err)
			}
			if err := f.cleanup(retention); err != nil {
				t.Fatal(err)
			}
			f.expect("afterwards", 1, 1, 1, 1)
			resp, err := f.restart().Get(b, &session.GetRequest{AppName: "app", UserID: "u", SessionID: "s"})
			if err != nil {
				t.Fatal(err)
			}
			if events := resp.Session.Events(); events.Len() != 1 || len(events.At(0).Content.Parts[1].InlineData.Data) != 100<<10 {
				t.Errorf("b reads %+v", events)
			}
		})
	}
}

func TestManySessionsExpireInOnePass(t *testing.T) {
	f := newFixture(t)
	for i := range 250 {
		mustCreate(t.Context(), t, f.Store, "u", fmt.Sprint(i))
	}
	mustCreate(t.Context(), t, f.Store, "active", "kept")
	f.idle("u", 100*24*time.Hour)
	if err := f.cleanup(retention); err != nil {
		t.Fatal(err)
	}
	f.expect("afterwards", 1, 0, 0, 0)
}

// A session that is used again while it expires is either kept with all its
// messages or gone with all of them; the user's next message is never lost
// silently.
func TestExpiryRacesWithANewTurn(t *testing.T) {
	f := newFixture(t)
	kept, expired := 0, 0
	for round := range 40 {
		sess := f.join("u")
		f.append(sess, say("old"))
		f.idle("u", 100*24*time.Hour)
		done := make(chan error, 1)
		go func() {
			// From before the cleanup starts until after it is done.
			time.Sleep(time.Duration(round%20) * 250 * time.Microsecond)
			done <- f.AppendEvent(context.Background(), sess, say("new"))
		}()
		if err := f.cleanup(retention); err != nil {
			t.Fatal(err)
		}
		switch err := <-done; {
		case err == nil:
			kept++
			loaded, err := f.load("u")
			if err != nil || loaded.Events().Len() != 2 {
				t.Fatalf("the turn was accepted, but the session holds %v, %v", loaded, err)
			}
			if err := f.DeleteConversation(t.Context(), "app", "s"); err != nil {
				t.Fatal(err)
			}
		case errors.Is(err, sessionstore.ErrSessionNotFound):
			expired++
		default:
			t.Fatal(err)
		}
		f.expect("after the round", 0, 0, 0, 0)
	}
	if kept == 0 || expired == 0 {
		t.Logf("no real race: kept %d, expired %d", kept, expired)
	}
}
