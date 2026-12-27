// Package repotest is a conformance suite for cryptokey.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/repo/cryptokey"
)

// Factory returns a fresh, empty repository for one subtest.
type Factory func(t *testing.T) cryptokey.Repository

func same(a, b cryptokey.MasterKey) bool {
	return a.ID == b.ID && bytes.Equal(a.Material, b.Material)
}

// Run executes the conformance suite against the given repository factory.
func Run(t *testing.T, factory Factory) {
	ctx := context.Background()
	generated := func(id string) (cryptokey.MasterKey, func() (cryptokey.MasterKey, error)) {
		// Key material is arbitrary bytes, NUL and invalid UTF-8 included.
		key := cryptokey.MasterKey{ID: id, Material: append([]byte{0, 0xff, 0xfe}, id...)}
		return key, func() (cryptokey.MasterKey, error) { return key, nil }
	}

	t.Run("TheFirstKeyStaysActive", func(t *testing.T) {
		repo := factory(t)
		want, generate := generated("k1")
		if got, err := repo.EnsureActive(ctx, generate); err != nil || !same(got, want) {
			t.Fatalf("EnsureActive = %v, %v, want %v", got, err, want)
		}
		got, err := repo.EnsureActive(ctx, func() (cryptokey.MasterKey, error) {
			t.Error("generated a key although one is active")
			return cryptokey.MasterKey{}, errors.New("unused")
		})
		if err != nil || !same(got, want) {
			t.Errorf("EnsureActive again = %v, %v, want %v", got, err, want)
		}
		if got, err := repo.Get(ctx, "k1"); err != nil || !same(got, want) {
			t.Errorf("Get = %v, %v, want %v", got, err, want)
		}
	})

	t.Run("MissingKeyIsNotFound", func(t *testing.T) {
		repo := factory(t)
		for _, id := range []string{"nope", ""} {
			if _, err := repo.Get(ctx, id); !errors.Is(err, cryptokey.ErrNotFound) {
				t.Errorf("Get(%q): err = %v, want ErrNotFound", id, err)
			}
		}
	})

	t.Run("AFailedGenerateStoresNothing", func(t *testing.T) {
		repo := factory(t)
		boom := errors.New("no entropy")
		if _, err := repo.EnsureActive(ctx, func() (cryptokey.MasterKey, error) { return cryptokey.MasterKey{}, boom }); !errors.Is(err, boom) {
			t.Fatalf("err = %v, want the generator's", err)
		}
		want, generate := generated("k1")
		if got, err := repo.EnsureActive(ctx, generate); err != nil || !same(got, want) {
			t.Errorf("EnsureActive afterwards = %v, %v, want %v", got, err, want)
		}
	})

	// Credentials sealed under a key that then lost the race could never be
	// opened again. Callers meet inside generate, when each has seen that there
	// is no key yet; a backend that lets only one in at a time gets by on the
	// timeout.
	t.Run("ConcurrentCallersGetOneKey", func(t *testing.T) {
		repo := factory(t)
		const callers = 8
		got := make([]cryptokey.MasterKey, callers)
		var arrived atomic.Int32
		everyone := make(chan struct{})
		var wg sync.WaitGroup
		for i := range callers {
			_, generate := generated(fmt.Sprintf("k%d", i))
			wg.Go(func() {
				key, err := repo.EnsureActive(ctx, func() (cryptokey.MasterKey, error) {
					if arrived.Add(1) == callers {
						close(everyone)
					}
					select {
					case <-everyone:
					case <-time.After(500 * time.Millisecond):
					}
					return generate()
				})
				if err != nil {
					t.Errorf("caller %d: %v", i, err)
				}
				got[i] = key
			})
		}
		wg.Wait()
		for i := range got {
			if got[i].ID == "" || !same(got[i], got[0]) {
				t.Errorf("caller %d got %q, caller 0 got %q", i, got[i].ID, got[0].ID)
			}
		}
		if key, err := repo.Get(ctx, got[0].ID); err != nil || !same(key, got[0]) {
			t.Errorf("Get of the winner = %v, %v", key, err)
		}
	})
}
