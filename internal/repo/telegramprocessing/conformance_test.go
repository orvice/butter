package telegramprocessing_test

import (
	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/telegramprocessing"
	"go.orx.me/apps/butter/internal/repo/telegramprocessing/memory"
	"go.orx.me/apps/butter/internal/repo/telegramprocessing/mongo"
	pgstore "go.orx.me/apps/butter/internal/repo/telegramprocessing/postgres"
	"go.orx.me/apps/butter/internal/repo/telegramprocessing/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"testing"
	"time"
)

func TestConformance(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		repotest.Run(t, func(*testing.T) telegramprocessing.Repository { return memory.New() })
	})
	t.Run("mongo", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) telegramprocessing.Repository {
			store := mongo.New(mongotest.New(t))
			if err := store.EnsureIndexes(t.Context()); err != nil {
				t.Fatalf("EnsureIndexes: %v", err)
			}
			return store
		})
	})
	t.Run("postgres", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) telegramprocessing.Repository {
			client, _ := pgtest.New(t)
			return pgstore.New(client)
		})
	})
}

func TestPostgresRetention(t *testing.T) {
	client, db := pgtest.New(t)
	store := pgstore.New(client)
	now := time.Now()
	claim := func(at time.Time, r *agentsv1.TelegramProcessingRecord) *agentsv1.TelegramProcessingRecord {
		t.Helper()
		record, _, err := store.Claim(t.Context(), r, "lease", at, at.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	old := claim(now.Add(-telegramprocessing.RetentionPeriod-time.Minute), &agentsv1.TelegramProcessingRecord{WorkspaceId: "ws", ChannelId: "c", UpdateId: 1})
	kept := claim(now.Add(-telegramprocessing.RetentionPeriod+time.Minute), &agentsv1.TelegramProcessingRecord{WorkspaceId: "ws", ChannelId: "c", UpdateId: 2})
	check := func(when string) {
		t.Helper()
		if rows, err := store.List(t.Context(), telegramprocessing.Filter{WorkspaceID: "ws"}); err != nil || len(rows) != 1 || rows[0].GetId() != kept.GetId() {
			t.Errorf("%s: List = %v, %v, want only the record that has not expired", when, rows, err)
		}
		if _, err := store.Get(t.Context(), "ws", old.GetId()); err == nil {
			t.Errorf("%s: the expired record can be read", when)
		}
	}
	check("before a janitor pass")
	if ran, err := postgres.NewJanitor(db, pgstore.CleanupTasks()...).RunOnce(t.Context()); err != nil || !ran {
		t.Fatalf("RunOnce = %v, %v", ran, err)
	}
	check("after it")
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM telegram_processing_records`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d rows left, %v, want 1", n, err)
	}
}
