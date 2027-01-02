package memory

import (
	"context"
	"maps"
	"slices"

	ws "go.orx.me/apps/butter/internal/workstation"
)

func (s *Store) Accounts(_ context.Context, w, user string) ([]ws.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Values(s.accounts[key(w, user)])), nil
}

func (s *Store) SaveAccount(_ context.Context, w, user string, account ws.Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := key(w, user)
	if account.ExternalID == "" {
		delete(s.accounts[k], account.SourceID)
		return nil
	}
	if s.accounts[k] == nil {
		s.accounts[k] = map[string]ws.Account{}
	}
	s.accounts[k][account.SourceID] = account
	return nil
}
