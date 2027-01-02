// Package repotest is the conformance suite for avatar.Repository.
package repotest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/repo/avatar"
)

// Fixture is a repository on an object store. Cleanup deletes what is due.
type Fixture struct {
	avatar.Repository
	Cleanup func(t *testing.T)
}

const address = "https://cdn.example.com/"

func key(owner avatar.Owner, n int) string {
	return fmt.Sprintf("static/avatars/workspace-%s-user-%s-%03d.png", owner.WorkspaceID, owner.UserID, n)
}

// Run runs the suite. open returns a repository for the pictures in objects.
func Run(t *testing.T, open func(t *testing.T, objects objectstore.Store) Fixture) {
	ws, other, user := avatar.Owner{WorkspaceID: "ws"}, avatar.Owner{WorkspaceID: "other"}, avatar.Owner{UserID: "ws"}

	setup := func(t *testing.T) (store func(owner avatar.Owner, n int, inUse ...string), stored func(avatar.Owner) []int, repo Fixture) {
		objects := objectstore.NewMemory()
		repo = open(t, objects)
		store = func(owner avatar.Owner, n int, inUse ...string) {
			t.Helper()
			if err := repo.Store(t.Context(), owner, avatar.Picture{Key: key(owner, n), ContentType: "image/png", Data: []byte("x")}, inUse); err != nil {
				t.Fatalf("Store %d: %v", n, err)
			}
		}
		stored = func(owner avatar.Owner) (out []int) {
			t.Helper()
			repo.Cleanup(t)
			for n := range 100 {
				if _, err := objects.Get(t.Context(), key(owner, n)); err == nil {
					out = append(out, n)
				}
			}
			return out
		}
		return store, stored, repo
	}

	t.Run("KeepsWhatIsInUseAndTheNewest", func(t *testing.T) {
		store, stored, _ := setup(t)
		for n := range 30 {
			store(ws, n, address+key(ws, 0), address+key(ws, 3)+"?v=2", "https://example.com/of-somebody-else.png", "")
		}
		want := []int{0, 3, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29}
		if got := stored(ws); !slices.Equal(got, want) {
			t.Errorf("there are %v, want %v", got, want)
		}
		store(ws, 30) // nothing is in use any more
		if got := stored(ws); !slices.Equal(got, []int{21, 22, 23, 24, 25, 26, 27, 28, 29, 30}) {
			t.Errorf("there are %v when none is in use", got)
		}
	})

	t.Run("OneAddressKeepsOnePicture", func(t *testing.T) {
		store, stored, _ := setup(t)
		var all []string
		for n := range 30 {
			all = append(all, address+key(ws, n))
			store(ws, n, strings.Join(all, ","), strings.Join(all, "/"), strings.Join(all, "?"), strings.Join(all, "#"))
		}
		if got := stored(ws); len(got) > avatar.UnusedKept+4 {
			t.Errorf("four addresses keep %d pictures", len(got)-avatar.UnusedKept)
		}
	})

	t.Run("OwnersAreApart", func(t *testing.T) {
		store, stored, repo := setup(t)
		store(other, 1)
		store(user, 1)
		for n := range 30 {
			store(ws, n)
		}
		if err := repo.DeleteWorkspace(t.Context(), "ws"); err != nil {
			t.Fatal(err)
		}
		if got := stored(ws); len(got) > 0 {
			t.Errorf("the deleted workspace has %v", got)
		}
		for _, owner := range []avatar.Owner{other, user} {
			if got := stored(owner); !slices.Equal(got, []int{1}) {
				t.Errorf("%+v has %v", owner, got)
			}
		}
		if err := repo.DeleteWorkspace(t.Context(), "unknown"); err != nil {
			t.Errorf("deleting a workspace without icons: %v", err)
		}
	})

	t.Run("UploadsAtTheSameTime", func(t *testing.T) {
		store, stored, repo := setup(t)
		var wg sync.WaitGroup
		for n := range 40 {
			wg.Go(func() {
				if err := repo.Store(t.Context(), ws, avatar.Picture{Key: key(ws, n), ContentType: "image/png", Data: []byte("x")}, nil); err != nil {
					t.Errorf("Store: %v", err)
				}
			})
		}
		wg.Wait()
		store(ws, 40)
		if got := stored(ws); len(got) != avatar.UnusedKept {
			t.Errorf("%d are kept, want %d: %v", len(got), avatar.UnusedKept, got)
		}
	})

	t.Run("AFailedUploadLeavesNothing", func(t *testing.T) {
		objects := objectstore.NewMemory()
		repo := open(t, failing{objects})
		if err := repo.Store(t.Context(), ws, avatar.Picture{Key: key(ws, 1), Data: []byte("x")}, nil); !errors.Is(err, errDown) {
			t.Errorf("Store = %v", err)
		}
		repo.Cleanup(t)
		if objects.Len() > 0 {
			t.Error("the object of the failed upload is still there")
		}
	})

	t.Run("WithoutABucket", func(t *testing.T) {
		repo := open(t, nil)
		if err := repo.Store(t.Context(), ws, avatar.Picture{Key: key(ws, 1)}, nil); !errors.Is(err, avatar.ErrNoBucket) {
			t.Errorf("Store = %v", err)
		}
		repo.Cleanup(t)
		if err := repo.DeleteWorkspace(t.Context(), "ws"); err != nil {
			t.Errorf("DeleteWorkspace = %v", err)
		}
	})
}

var errDown = errors.New("the connection broke")

// failing stores an object and then does not say so.
type failing struct{ *objectstore.Memory }

func (f failing) Put(ctx context.Context, key, contentType string, data []byte) error {
	_ = f.Memory.Put(ctx, key, contentType, data)
	return errDown
}
