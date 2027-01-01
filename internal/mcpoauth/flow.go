package mcpoauth

import (
	"context"
	"sync"
	"time"
)

// Flow is an authorization between its start and the server's callback.
type Flow struct {
	ID            string
	State         string
	CodeVerifier  string
	WorkspaceID   string
	UserID        string
	ServerID      string
	ServerAddress string
	ReturnURL     string
	RedirectURI   string
	ClientID      string
	ClientSecret  string
	AuthURL       string
	TokenURL      string
	Resource      string
	Scopes        []string
	CreatedAt     time.Time
	ExpiresAt     time.Time
}

// FlowStore keeps flows, encrypted, by their state. The callback can reach any
// Pod, so the Pods must share the store. redisonce.Store[string] is one.
type FlowStore interface {
	Put(ctx context.Context, state, sealed string, expiresAt time.Time) error
	// Take returns the flow and deletes it. ok is false when there is none.
	Take(ctx context.Context, state string) (sealed string, ok bool, err error)
}

// MemoryFlowStore is a FlowStore for a single process.
type MemoryFlowStore struct {
	mu    sync.Mutex
	flows map[string]string
}

func NewMemoryFlowStore() *MemoryFlowStore { return &MemoryFlowStore{flows: map[string]string{}} }

func (s *MemoryFlowStore) Put(_ context.Context, state, sealed string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flows[state] = sealed
	return nil
}

func (s *MemoryFlowStore) Take(_ context.Context, state string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sealed, ok := s.flows[state]
	delete(s.flows, state)
	return sealed, ok, nil
}
