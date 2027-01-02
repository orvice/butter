package postgres

import (
	"context"
	"sync"
)

// savesAtOnce is how many saves of one workspace may have a database connection.
const savesAtOnce = 2

// Turns lets the saves of a workspace wait for each other before they take a
// connection. Otherwise they wait in the database, for the lock of their workspace or
// of a row, and many at once leave no connection for anybody else. The zero value is
// ready for use.
type Turns struct {
	mu sync.Mutex
	of map[string]*line
}

type line struct {
	places chan struct{}
	users  int // who have a place or wait for one
}

// Take waits for a place, as long as ctx lasts. It must not be called in a transaction.
func (t *Turns) Take(ctx context.Context, workspaceID string) (leave func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t.mu.Lock()
	l := t.of[workspaceID]
	if l == nil {
		if t.of == nil {
			t.of = map[string]*line{}
		}
		l = &line{places: make(chan struct{}, savesAtOnce)}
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
