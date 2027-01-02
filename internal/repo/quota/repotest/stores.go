package repotest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"testing"

	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store is a store of something that is limited per workspace.
type Store struct {
	Limits quota.Repository // that it keeps to
	Create func(ctx context.Context, workspaceID, name string) error
	Delete func(ctx context.Context, workspaceID, name string) error
	Count  func(ctx context.Context, workspaceID string) (map[string]int64, error)
}

// RunStore executes the suite on how a store keeps to the limit on resource.
// taken is its error for a name that is in use. factory returns an empty store.
func RunStore(t *testing.T, resource agentsv1.QuotaResource, taken error, factory func(t *testing.T) Store) {
	start := func(t *testing.T, most int64) Store {
		t.Helper()
		s := factory(t)
		set(t, s, "", quota.Limits{resource: {Max: most}})
		return s
	}
	create := func(t *testing.T, s Store, workspaceID string, names ...string) {
		t.Helper()
		for _, name := range names {
			if err := s.Create(t.Context(), workspaceID, name); err != nil {
				t.Fatalf("create %s: %v", name, err)
			}
		}
	}
	refused := func(t *testing.T, err error, used, most int64) {
		t.Helper()
		var exceeded *quota.ExceededError
		if !errors.As(err, &exceeded) || *exceeded != (quota.ExceededError{Resource: resource, Used: used, Max: most}) {
			t.Errorf("err = %v, want that %d of %d are in use", err, used, most)
		}
	}
	counts := func(t *testing.T, s Store, workspaceID string, want map[string]int64) {
		t.Helper()
		if got, err := s.Count(t.Context(), workspaceID); err != nil || !maps.Equal(got, want) {
			t.Errorf("Count(%q) = %v, %v, want %v", workspaceID, got, err, want)
		}
	}

	t.Run("TheLimitIsPerWorkspace", func(t *testing.T) {
		s := start(t, 2)
		counts(t, s, "", map[string]int64{})
		create(t, s, "a", "1", "2")
		refused(t, s.Create(t.Context(), "a", "3"), 2, 2)
		create(t, s, "b", "1")
		counts(t, s, "", map[string]int64{"a": 2, "b": 1})
		counts(t, s, "a", map[string]int64{"a": 2})
		counts(t, s, "c", map[string]int64{})
	})

	t.Run("ATakenNameIsTheBetterAnswer", func(t *testing.T) {
		s := start(t, 1)
		create(t, s, "a", "1")
		if err := s.Create(t.Context(), "a", "1"); !errors.Is(err, taken) {
			t.Errorf("err = %v, want %v", err, taken)
		}
	})

	t.Run("DeletingMakesRoom", func(t *testing.T) {
		s := start(t, 1)
		create(t, s, "a", "1")
		if err := s.Delete(t.Context(), "a", "1"); err != nil {
			t.Fatal(err)
		}
		create(t, s, "a", "2")
	})

	t.Run("AChangeOfTheLimitHoldsAtOnce", func(t *testing.T) {
		s := start(t, 3)
		create(t, s, "a", "1", "2", "3")
		set(t, s, "", quota.Limits{resource: {Max: 1}})
		refused(t, s.Create(t.Context(), "a", "4"), 3, 1)
		counts(t, s, "a", map[string]int64{"a": 3}) // nothing goes
		set(t, s, "a", quota.Limits{resource: {Max: 4}})
		create(t, s, "a", "4")
		refused(t, s.Create(t.Context(), "a", "5"), 4, 4)
		set(t, s, "a", quota.Limits{resource: {Unlimited: true}})
		create(t, s, "a", "5")
		if _, err := s.Limits.Change(t.Context(), "a", nil, []agentsv1.QuotaResource{resource}); err != nil {
			t.Fatal(err)
		}
		refused(t, s.Create(t.Context(), "a", "6"), 5, 1)
		set(t, s, "b", quota.Limits{resource: {Max: 0}})
		refused(t, s.Create(t.Context(), "b", "1"), 0, 0)
	})

	t.Run("ManyAtOnceKeepToTheLimit", func(t *testing.T) {
		s := start(t, 3)
		results := make(chan error)
		for i := range 8 {
			go func() { results <- s.Create(t.Context(), "a", fmt.Sprint(i)) }()
		}
		created := 0
		for range 8 {
			if err := <-results; err == nil {
				created++
			} else {
				refused(t, err, 3, 3)
			}
		}
		if created != 3 {
			t.Errorf("%d were created, want 3", created)
		}
		counts(t, s, "a", map[string]int64{"a": 3})
	})
}

func set(t *testing.T, s Store, workspaceID string, limits quota.Limits) {
	t.Helper()
	if _, err := s.Limits.Change(t.Context(), workspaceID, limits, nil); err != nil {
		t.Fatal(err)
	}
}
