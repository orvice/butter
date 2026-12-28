package postgres

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	"go.orx.me/apps/butter/internal/repo/telegram/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) telegramrepo.Repository {
		client, _ := pgtest.New(t)
		return New(client)
	})
}

// Deleting a channel must never leave a destination without one.
func TestDeletingAChannelWhileDestinationsAreCreated(t *testing.T) {
	client, _ := pgtest.New(t)
	store := New(client)
	for round := range 10 {
		id := fmt.Sprintf("ch-%d", round)
		if _, err := store.CreateChannel(t.Context(), "ws", &agentsv1.TelegramChannel{Id: id, Key: id, BotId: id}, telegramrepo.ChannelCredentials{}); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for i := range 3 {
			name := fmt.Sprintf("%s-%d", id, i)
			wg.Go(func() {
				_, err := store.CreateDestination(t.Context(), "ws", &agentsv1.TelegramDestination{Id: name, Key: name, ChannelId: id, ChatId: name})
				if err != nil && !errors.Is(err, telegramrepo.ErrNotFound) {
					t.Errorf("CreateDestination: %v", err)
				}
			})
		}
		wg.Go(func() {
			if err := store.DeleteChannel(t.Context(), "ws", id); err != nil && !errors.Is(err, telegramrepo.ErrChannelInUse) {
				t.Errorf("DeleteChannel: %v", err)
			}
		})
		wg.Wait()
		_, err := store.FindChannel(t.Context(), id)
		left, listErr := store.ListDestinations(t.Context(), "ws", id)
		if listErr != nil {
			t.Fatal(listErr)
		}
		if errors.Is(err, telegramrepo.ErrNotFound) && len(left) > 0 {
			t.Fatalf("round %d: the channel is gone, but %d destinations refer to it", round, len(left))
		}
	}
}
