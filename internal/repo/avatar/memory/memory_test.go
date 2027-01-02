package memory

import (
	"testing"

	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/repo/avatar/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(_ *testing.T, objects objectstore.Store) repotest.Fixture {
		return repotest.Fixture{Repository: New(objects), Cleanup: func(*testing.T) {}}
	})
}
