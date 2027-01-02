package postgres

import (
	"context"
	"fmt"

	entaccount "go.orx.me/apps/butter/internal/ent/workstationaccount"
	ws "go.orx.me/apps/butter/internal/workstation"
)

func (s *Store) Accounts(ctx context.Context, workspaceID, userID string) ([]ws.Account, error) {
	rows, err := s.client.WorkStationAccount.Query().
		Where(entaccount.WorkspaceID(workspaceID), entaccount.UserID(userID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("read work station accounts: %w", err)
	}
	out := make([]ws.Account, 0, len(rows))
	for _, row := range rows {
		out = append(out, ws.Account{SourceID: row.SourceID, ExternalID: row.ExternalID, Name: row.Name})
	}
	return out, nil
}

func (s *Store) SaveAccount(ctx context.Context, workspaceID, userID string, account ws.Account) error {
	if account.ExternalID == "" {
		if _, err := s.client.WorkStationAccount.Delete().
			Where(entaccount.WorkspaceID(workspaceID), entaccount.UserID(userID), entaccount.SourceID(account.SourceID)).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete work station account: %w", err)
		}
		return nil
	}
	if err := s.client.WorkStationAccount.Create().
		SetWorkspaceID(workspaceID).SetUserID(userID).SetSourceID(account.SourceID).
		SetExternalID(account.ExternalID).SetName(account.Name).
		OnConflictColumns(entaccount.FieldWorkspaceID, entaccount.FieldUserID, entaccount.FieldSourceID).
		UpdateNewValues().
		Exec(ctx); err != nil {
		return fmt.Errorf("save work station account: %w", err)
	}
	return nil
}
