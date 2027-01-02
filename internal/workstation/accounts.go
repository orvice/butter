package workstation

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"unicode"

	v1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Account is who a user is at one source. They state it themselves. That is
// enough, because it opens nothing: every member sees every item anyway.
type Account struct {
	SourceID   string
	ExternalID string
	Name       string
}

type AccountRepository interface {
	Accounts(ctx context.Context, workspaceID, userID string) ([]Account, error)
	// SaveAccount replaces the user's account at its source. Without an
	// ExternalID it forgets it.
	SaveAccount(ctx context.Context, workspaceID, userID string, account Account) error
}

// Viewer is the user who asks.
type Viewer struct {
	ID string
	// GitHubID is the ID of the GitHub.com account they sign in to Butter with.
	GitHubID string
}

// Person is an account as the observations of one connection name it.
type Person struct {
	ConnectionID string
	ExternalID   string
}

// SplitAssignee returns the account ID and the name in an assignee. Only the ID
// says who it is: names change, and two people can have the same one.
func SplitAssignee(assignee string) (externalID, name string) {
	externalID, name, _ = strings.Cut(assignee, ":")
	return externalID, name
}

// ID names the source: connections with the same one share the IDs of accounts.
func (s SourceIdentity) ID() string {
	sum := sha256.Sum256([]byte(s.Provider + "\x00" + s.Origin + "\x00" + s.TenantID))
	return hex.EncodeToString(sum[:])
}

// Accounts returns the viewer's account at every source the workspace reads
// something from, whether they have one there or not.
func (s *Service) Accounts(ctx context.Context, w string, viewer Viewer) ([]*v1.WorkStationAccount, error) {
	if viewer.ID == "" {
		return nil, ErrInvalid
	}
	records, err := s.Repo.List(ctx, w)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(records, func(a, b Record) int { return strings.Compare(a.ID, b.ID) })
	chosen, err := s.Repo.Accounts(ctx, w, viewer.ID)
	if err != nil {
		return nil, err
	}
	bySource := map[string]*v1.WorkStationAccount{}
	out := []*v1.WorkStationAccount{}
	for _, r := range records {
		if len(r.Scopes) == 0 {
			continue
		}
		source := r.SourceIdentity()
		account := bySource[source.ID()]
		if account == nil {
			account = &v1.WorkStationAccount{SourceId: source.ID(), Provider: source.Provider, InstanceUrl: source.Origin, ExternalTenantId: source.TenantID}
			if i := slices.IndexFunc(chosen, func(a Account) bool { return a.SourceID == account.SourceId }); i >= 0 {
				account.ExternalId, account.Name = chosen[i].ExternalID, chosen[i].Name
			} else if source == GitHubSource() && viewer.GitHubID != "" {
				account.ExternalId, account.Automatic = viewer.GitHubID, true
			}
			bySource[account.SourceId] = account
			out = append(out, account)
		}
		account.ConnectionIds = append(account.ConnectionIds, r.ID)
	}
	slices.SortFunc(out, func(a, b *v1.WorkStationAccount) int {
		return cmp.Or(strings.Compare(a.Provider, b.Provider), strings.Compare(a.InstanceUrl, b.InstanceUrl), strings.Compare(a.ExternalTenantId, b.ExternalTenantId))
	})
	return out, nil
}

// SetAccount states who the viewer is at a source of the workspace, and returns
// what counts from now on.
func (s *Service) SetAccount(ctx context.Context, w string, viewer Viewer, account Account) (*v1.WorkStationAccount, error) {
	valid := func(text string) bool { return len(text) <= 256 && !strings.ContainsFunc(text, unicode.IsControl) }
	if !valid(account.ExternalID) || !valid(account.Name) || strings.Contains(account.ExternalID, ":") {
		return nil, ErrInvalid
	}
	find := func() (*v1.WorkStationAccount, error) {
		accounts, err := s.Accounts(ctx, w, viewer)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(accounts, func(a *v1.WorkStationAccount) bool { return a.SourceId == account.SourceID })
		if i < 0 {
			return nil, ErrNotFound
		}
		return accounts[i], nil
	}
	if _, err := find(); err != nil {
		return nil, err
	}
	if err := s.Repo.SaveAccount(ctx, w, viewer.ID, account); err != nil {
		return nil, err
	}
	return find()
}

// Mine is the viewer at every connection, for Query.Mine. It is never nil, so
// that nobody's items are not everybody's.
func (s *Service) Mine(ctx context.Context, w string, viewer Viewer) ([]Person, error) {
	accounts, err := s.Accounts(ctx, w, viewer)
	if err != nil {
		return nil, err
	}
	mine := []Person{}
	for _, account := range accounts {
		if account.ExternalId == "" {
			continue
		}
		for _, id := range account.ConnectionIds {
			mine = append(mine, Person{ConnectionID: id, ExternalID: account.ExternalId})
		}
	}
	return mine, nil
}
