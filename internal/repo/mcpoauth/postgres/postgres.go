// Package postgres implements mcpoauth.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"go.orx.me/apps/butter/internal/ent"
	entconn "go.orx.me/apps/butter/internal/ent/mcpoauthconnection"
	"go.orx.me/apps/butter/internal/postgres"
	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements mcpoauth.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ repo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// optional and value translate between a zero time and NULL.
func optional(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func value(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func (s *Store) Get(ctx context.Context, workspaceID, serverID string) (*repo.Connection, error) {
	row, err := s.client.MCPOAuthConnection.Query().Where(entconn.WorkspaceID(workspaceID), entconn.ServerID(serverID)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, repo.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get mcp oauth connection: %w", err)
	}
	return &repo.Connection{
		WorkspaceID:             row.WorkspaceID,
		ServerID:                row.ServerID,
		ServerAddress:           row.ServerAddress,
		UserID:                  row.UserID,
		State:                   agentsv1.MCPOAuthConnectionState(row.State),
		ClientID:                row.ClientID,
		EncryptedClientSecret:   row.EncryptedClientSecret,
		AuthorizationURL:        row.AuthorizationURL,
		TokenURL:                row.TokenURL,
		Scopes:                  row.Scopes,
		EncryptedToken:          row.EncryptedToken,
		ConnectedAt:             value(row.ConnectedAt),
		ExpiresAt:               value(row.ExpiresAt),
		LastCheckedAt:           value(row.LastCheckedAt),
		LastError:               row.LastError,
		ReauthorizationRequired: row.ReauthorizationRequired,
		CreatedAt:               row.CreatedAt,
		UpdatedAt:               row.UpdatedAt,
	}, nil
}

func (s *Store) Save(ctx context.Context, conn *repo.Connection) error {
	now := postgres.Now()
	created, updated := conn.CreatedAt, conn.UpdatedAt
	if created.IsZero() {
		created = now
	}
	if updated.IsZero() {
		updated = now
	}
	err := s.client.MCPOAuthConnection.Create().
		SetWorkspaceID(conn.WorkspaceID).
		SetServerID(conn.ServerID).
		SetServerAddress(conn.ServerAddress).
		SetUserID(conn.UserID).
		SetState(int32(conn.State)).
		SetClientID(conn.ClientID).
		SetEncryptedClientSecret(conn.EncryptedClientSecret).
		SetAuthorizationURL(conn.AuthorizationURL).
		SetTokenURL(conn.TokenURL).
		SetResource("").
		SetScopes(conn.Scopes).
		SetEncryptedToken(conn.EncryptedToken).
		SetNillableConnectedAt(optional(conn.ConnectedAt)).
		SetNillableExpiresAt(optional(conn.ExpiresAt)).
		SetNillableLastCheckedAt(optional(conn.LastCheckedAt)).
		SetLastError(conn.LastError).
		SetReauthorizationRequired(conn.ReauthorizationRequired).
		SetCreatedAt(created).
		SetUpdatedAt(updated).
		OnConflictColumns(entconn.FieldWorkspaceID, entconn.FieldServerID).
		Update(func(u *ent.MCPOAuthConnectionUpsert) {
			// Everything but created_at. A time left out above is set to NULL.
			u.UpdateServerAddress().UpdateUserID().UpdateState().UpdateClientID().UpdateEncryptedClientSecret().
				UpdateAuthorizationURL().UpdateTokenURL().UpdateResource().UpdateScopes().UpdateEncryptedToken().
				UpdateConnectedAt().UpdateExpiresAt().UpdateLastCheckedAt().UpdateLastError().
				UpdateReauthorizationRequired().UpdateUpdatedAt()
		}).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("save mcp oauth connection: %w", err)
	}
	return nil
}

func (s *Store) Delete(ctx context.Context, workspaceID, serverID string) error {
	if _, err := s.client.MCPOAuthConnection.Delete().Where(entconn.WorkspaceID(workspaceID), entconn.ServerID(serverID)).Exec(ctx); err != nil {
		return fmt.Errorf("delete mcp oauth connection: %w", err)
	}
	return nil
}

func (s *Store) Replace(ctx context.Context, conn *repo.Connection, encryptedToken string) error {
	update := s.client.MCPOAuthConnection.Update().
		Where(entconn.WorkspaceID(conn.WorkspaceID), entconn.ServerID(conn.ServerID), entconn.EncryptedToken(encryptedToken)).
		SetServerAddress(conn.ServerAddress).
		SetUserID(conn.UserID).
		SetState(int32(conn.State)).
		SetClientID(conn.ClientID).
		SetEncryptedClientSecret(conn.EncryptedClientSecret).
		SetAuthorizationURL(conn.AuthorizationURL).
		SetTokenURL(conn.TokenURL).
		SetResource("").
		SetScopes(conn.Scopes).
		SetEncryptedToken(conn.EncryptedToken).
		SetLastError(conn.LastError).
		SetReauthorizationRequired(conn.ReauthorizationRequired).
		SetUpdatedAt(conn.UpdatedAt).
		SetNillableConnectedAt(optional(conn.ConnectedAt)).
		SetNillableExpiresAt(optional(conn.ExpiresAt)).
		SetNillableLastCheckedAt(optional(conn.LastCheckedAt))
	// SetNillable leaves a column alone when there is no value.
	if conn.ConnectedAt.IsZero() {
		update.ClearConnectedAt()
	}
	if conn.ExpiresAt.IsZero() {
		update.ClearExpiresAt()
	}
	if conn.LastCheckedAt.IsZero() {
		update.ClearLastCheckedAt()
	}
	n, err := update.Save(ctx)
	if err != nil {
		return fmt.Errorf("replace mcp oauth connection: %w", err)
	}
	if n == 0 {
		return repo.ErrChanged
	}
	return nil
}

// CleanupTasks empty a column that only earlier versions fill, as their Pods still
// do during an upgrade: it has the URL of the server, and so perhaps a key.
func CleanupTasks() []postgres.CleanupTask {
	return []postgres.CleanupTask{{Name: "resources of mcp connections", Run: func(ctx context.Context, conn *sql.Conn) (int64, error) {
		_, err := conn.ExecContext(ctx, `UPDATE mcp_oauth_connections SET resource = '' WHERE resource <> ''`)
		return 0, err
	}}}
}
