// Package postgres implements plane.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entapp "go.orx.me/apps/butter/internal/ent/planeapp"
	"go.orx.me/apps/butter/internal/postgres"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements plane.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ planerepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func appError(id string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		err = planerepo.ErrClientIDExists
	} else if ent.IsNotFound(err) {
		err = planerepo.ErrNotFound
	}
	return fmt.Errorf("plane app %q: %w", id, err)
}

func credentials(row *ent.PlaneApp) planerepo.AppCredentials {
	return planerepo.AppCredentials{
		ClientSecret:  planerepo.Credential{Ciphertext: row.ClientSecret, KeyID: row.ClientSecretKeyID},
		WebhookSecret: planerepo.Credential{Ciphertext: row.WebhookSecret, KeyID: row.WebhookSecretKeyID},
	}
}

func decodeApp(row *ent.PlaneApp) (*agentsv1.PlaneApp, error) {
	app := &agentsv1.PlaneApp{}
	if err := postgres.DecodeSpec(row.Spec, app); err != nil {
		return nil, fmt.Errorf("unmarshal plane app %q: %w", row.ID, err)
	}
	app.Id = row.ID
	app.WorkspaceId = row.WorkspaceID
	app.ProviderProfile = row.ProviderProfile
	app.ClientId = row.ClientID
	app.DisplayName = row.DisplayName
	app.Revision = row.Revision
	app.CreatedAt = timestamppb.New(row.CreatedAt)
	planerepo.StampCredentialState(app, credentials(row))
	return app, nil
}

// encodeApp leaves out what has a column.
func encodeApp(app *agentsv1.PlaneApp, now time.Time) ([]byte, error) {
	stored := proto.Clone(app).(*agentsv1.PlaneApp)
	planerepo.StripDerived(stored)
	stored.Id = ""
	stored.ProviderProfile = ""
	stored.ClientId = ""
	stored.DisplayName = ""
	stored.Revision = 0
	stored.CreatedAt = nil
	stored.UpdatedAt = timestamppb.New(now)
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal plane app %q: %w", app.GetId(), err)
	}
	return spec, nil
}

func (s *Store) ListApps(ctx context.Context, workspaceID string) ([]*agentsv1.PlaneApp, error) {
	rows, err := s.client.PlaneApp.Query().Where(entapp.WorkspaceID(workspaceID)).Order(entapp.ByDisplayName(), entapp.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plane apps: %w", err)
	}
	out := make([]*agentsv1.PlaneApp, 0, len(rows))
	for _, row := range rows {
		app, err := decodeApp(row)
		if err != nil {
			return nil, err
		}
		out = append(out, app)
	}
	return out, nil
}

func (s *Store) app(ctx context.Context, workspaceID, id string) (*ent.PlaneApp, error) {
	row, err := s.client.PlaneApp.Query().Where(entapp.ID(id), entapp.WorkspaceID(workspaceID)).Only(ctx)
	if err != nil {
		return nil, appError(id, err)
	}
	return row, nil
}

func (s *Store) GetApp(ctx context.Context, workspaceID, id string) (*agentsv1.PlaneApp, error) {
	row, err := s.app(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return decodeApp(row)
}

func (s *Store) FindAppByID(ctx context.Context, id string) (*agentsv1.PlaneApp, error) {
	row, err := s.client.PlaneApp.Get(ctx, id)
	if err != nil {
		return nil, appError(id, err)
	}
	return decodeApp(row)
}

func (s *Store) CreateApp(ctx context.Context, workspaceID string, app *agentsv1.PlaneApp, creds planerepo.AppCredentials) (*agentsv1.PlaneApp, error) {
	now := postgres.Now()
	spec, err := encodeApp(app, now)
	if err != nil {
		return nil, err
	}
	row, err := s.client.PlaneApp.Create().
		SetID(app.GetId()).SetWorkspaceID(workspaceID).SetProviderProfile(app.GetProviderProfile()).SetClientID(app.GetClientId()).SetDisplayName(app.GetDisplayName()).
		SetRevision(1).SetSpec(spec).SetCreatedAt(now).
		SetClientSecret(creds.ClientSecret.Ciphertext).SetClientSecretKeyID(creds.ClientSecret.KeyID).
		SetWebhookSecret(creds.WebhookSecret.Ciphertext).SetWebhookSecretKeyID(creds.WebhookSecret.KeyID).
		Save(ctx)
	if err != nil {
		return nil, appError(app.GetId(), err)
	}
	return decodeApp(row)
}

func (s *Store) UpdateApp(ctx context.Context, workspaceID string, app *agentsv1.PlaneApp, expectedRevision int64) (*agentsv1.PlaneApp, error) {
	id := app.GetId()
	spec, err := encodeApp(app, postgres.Now())
	if err != nil {
		return nil, err
	}
	n, err := s.client.PlaneApp.Update().
		Where(entapp.ID(id), entapp.WorkspaceID(workspaceID), entapp.Revision(expectedRevision)).
		SetDisplayName(app.GetDisplayName()).SetSpec(spec).SetRevision(expectedRevision + 1).
		Save(ctx)
	if err != nil {
		return nil, appError(id, err)
	}
	stored, err := s.GetApp(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, appError(id, planerepo.ErrRevisionConflict)
	}
	return stored, nil
}

func (s *Store) SetAppCredentials(ctx context.Context, workspaceID, id string, change planerepo.CredentialChange) (*agentsv1.PlaneApp, error) {
	update := s.client.PlaneApp.Update().Where(entapp.ID(id), entapp.WorkspaceID(workspaceID))
	if c := change.ClientSecret; c != nil {
		update.SetClientSecret(c.Ciphertext).SetClientSecretKeyID(c.KeyID)
	}
	if c := change.WebhookSecret; c != nil {
		update.SetWebhookSecret(c.Ciphertext).SetWebhookSecretKeyID(c.KeyID)
	}
	if _, err := update.Save(ctx); err != nil {
		return nil, appError(id, err)
	}
	return s.GetApp(ctx, workspaceID, id)
}

func (s *Store) GetAppCredentials(ctx context.Context, workspaceID, id string) (planerepo.AppCredentials, error) {
	row, err := s.app(ctx, workspaceID, id)
	if err != nil {
		return planerepo.AppCredentials{}, err
	}
	return credentials(row), nil
}

// DeleteApp takes the installations along: the foreign key cascades.
func (s *Store) DeleteApp(ctx context.Context, workspaceID, id string) error {
	if err := s.client.PlaneApp.DeleteOneID(id).Where(entapp.WorkspaceID(workspaceID)).Exec(ctx); err != nil {
		return appError(id, err)
	}
	return nil
}
