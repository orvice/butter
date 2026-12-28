package memory

import (
	"testing"

	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	"go.orx.me/apps/butter/internal/repo/telegram/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(*testing.T) telegramrepo.Repository {
		return New()
	})
}
