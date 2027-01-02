package postgres

import (
	"context"
	"sync"
)

// writesAtOnce is how many writes of one workspace may have a database connection.
const writesAtOnce = 2

// turns lets the writes of a workspace wait for each other before they take a
// connection. With a limit on storage they wait in the database, for the lock of their
// workspace, and many at once would leave no connection for anybody else.
type turns struct {
	mu sync.Mutex
	of map[string]*line
}

type line struct {
	places chan struct{}
	users  int // who have a place or wait for one
}

// take waits for a place, as long as ctx lasts.
func (t *turns) take(ctx context.Context, workspaceID string) (leave func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t.mu.Lock()
	l := t.of[workspaceID]
	if l == nil {
		if t.of == nil {
			t.of = map[string]*line{}
		}
		l = &line{places: make(chan struct{}, writesAtOnce)}
		t.of[workspaceID] = l
	}
	l.users++
	t.mu.Unlock()
	gone := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if l.users--; l.users == 0 {
			delete(t.of, workspaceID)
		}
	}
	select {
	case l.places <- struct{}{}:
		return func() {
			<-l.places
			gone()
		}, nil
	case <-ctx.Done():
		gone()
		return nil, ctx.Err()
	}
}
