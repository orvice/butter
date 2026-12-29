package memory_test

import (
	"testing"

	sessionmemory "go.orx.me/apps/butter/internal/runtime/session/memory"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/runtime/sessionstore/storetest"
)

func TestStoreConformance(t *testing.T) {
	storetest.Run(t, func(*testing.T) sessionstore.Store { return sessionmemory.New() })
	storetest.RunWorkspaces(t, func(*testing.T) sessionstore.Store { return sessionmemory.New() })
}
