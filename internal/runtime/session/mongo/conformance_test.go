package mongo_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/runtime/sessionstore/storetest"
)

func TestStoreConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T) sessionstore.Store { return newService(t, testDB(t)) })
}
