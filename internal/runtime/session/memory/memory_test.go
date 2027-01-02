package memory_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	sessionmemory "go.orx.me/apps/butter/internal/runtime/session/memory"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/runtime/sessionstore/storetest"
)

func TestStoreConformance(t *testing.T) {
	storetest.Run(t, func(*testing.T) sessionstore.Store { return sessionmemory.New() })
}

func TestStorage(t *testing.T) {
	storetest.RunStorage(t, func(*testing.T) (sessionstore.Store, quota.Repository) {
		store, limits := sessionmemory.New(), quotamemory.New()
		store.SetStorage(limits)
		return store, limits
	})
}
