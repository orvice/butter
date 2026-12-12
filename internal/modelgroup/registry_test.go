package modelgroup_test

import (
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/modelgroup"
)

func TestRegistryRotationDistinctTickets(t *testing.T) {
	reg := modelgroup.NewRegistry()
	if got := reg.NextTicket("ws", "g"); got != 0 {
		t.Fatalf("first ticket = %d, want 0", got)
	}
	if got := reg.NextTicket("ws", "g"); got != 1 {
		t.Fatalf("second ticket = %d, want 1", got)
	}
}

func TestRegistryRetainPrunesRemovedGroups(t *testing.T) {
	reg := modelgroup.NewRegistry()
	if reg.NextTicket("ws", "gone") != 0 {
		t.Fatal("first gone ticket")
	}
	if reg.NextTicket("ws", "stay") != 0 || reg.NextTicket("ws", "stay") != 1 {
		t.Fatal("stay tickets")
	}
	reg.Retain([]modelgroup.GroupKey{{WorkspaceID: "ws", GroupID: "stay"}})
	if got := reg.NextTicket("ws", "gone"); got != 0 {
		t.Fatalf("pruned group cursor reset, got ticket %d", got)
	}
	if got := reg.NextTicket("ws", "stay"); got != 2 {
		t.Fatalf("surviving group ticket = %d, want 2", got)
	}
}

func TestRegistryConcurrentTicketsUnique(t *testing.T) {
	reg := modelgroup.NewRegistry()
	const n = 32
	var wg sync.WaitGroup
	seen := make(chan uint64, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seen <- reg.NextTicket("ws", "g1")
		}()
	}
	wg.Wait()
	close(seen)
	got := map[uint64]struct{}{}
	for ticket := range seen {
		got[ticket] = struct{}{}
	}
	if len(got) != n {
		t.Fatalf("expected %d unique tickets, got %d", n, len(got))
	}
}
