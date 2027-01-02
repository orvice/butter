package postgres_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"go.orx.me/apps/butter/internal/postgres"
)

func TestTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var turns postgres.Turns
		var inTurn atomic.Int32
		save := func(ctx context.Context, workspaceID string) error {
			leave, err := turns.Take(ctx, workspaceID)
			if err != nil {
				return err
			}
			defer leave()
			if n := inTurn.Add(1); workspaceID == "a" && n > 2 {
				t.Errorf("%d saves at once", n)
			}
			time.Sleep(time.Minute)
			inTurn.Add(-1)
			return nil
		}
		start := time.Now()
		var saves sync.WaitGroup
		for range 6 {
			saves.Go(func() {
				if err := save(t.Context(), "a"); err != nil {
					t.Error(err)
				}
			})
		}
		synctest.Wait()
		// Who stops waiting takes no turn.
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := save(ctx, "a"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("after a second: %v", err)
		}
		saves.Wait()
		if took := time.Since(start); took != 3*time.Minute {
			t.Errorf("six saves of a minute took %v, want 3m", took)
		}

		for range 2 {
			saves.Go(func() { _ = save(t.Context(), "a") })
		}
		synctest.Wait()
		start = time.Now()
		if leave, err := turns.Take(t.Context(), "b"); err != nil || time.Since(start) != 0 {
			t.Errorf("another workspace waits %v, %v", time.Since(start), err)
		} else {
			leave()
		}
		saves.Wait()
	})
}
