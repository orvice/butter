// Package postgres implements linear.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entapp "go.orx.me/apps/butter/internal/ent/linearapp"
	entinst "go.orx.me/apps/butter/internal/ent/linearinstallation"
	"go.orx.me/apps/butter/internal/postgres"
	linearrepo "go.orx.me/apps/butter/internal/repo/linear"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements linear.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ linearrepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func appError(id string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		err = linearrepo.ErrClientIDExists
	} else if ent.IsNotFound(err) {
		err = linearrepo.ErrNotFound
	}
	return fmt.Errorf("linear app %q: %w", id, err)
}

func installationError(what string, err error) error {
	if ent.IsNotFound(err) {
		err = linearrepo.ErrNotFound
	}
	return fmt.Errorf("linear installation %s: %w", what, err)
}

// --- Apps ------------------------------------------------------------------

func credentials(row *ent.LinearApp) linearrepo.AppCredentials {
	return linearrepo.AppCredentials{
		ClientSecret:  linearrepo.Credential{Ciphertext: row.ClientSecret, KeyID: row.ClientSecretKeyID},
		WebhookSecret: linearrepo.Credential{Ciphertext: row.WebhookSecret, KeyID: row.WebhookSecretKeyID},
	}
}

func decodeApp(row *ent.LinearApp) (*agentsv1.LinearApp, error) {
	app := &agentsv1.LinearApp{}
	if err := postgres.DecodeSpec(row.Spec, app); err != nil {
		return nil, fmt.Errorf("unmarshal linear app %q: %w", row.ID, err)
	}
	app.Id = row.ID
	app.WorkspaceId = row.WorkspaceID
	app.ClientId = row.ClientID
	app.DisplayName = row.DisplayName
	app.Revision = row.Revision
	app.CreatedAt = timestamppb.New(row.CreatedAt)
	linearrepo.StampCredentialState(app, credentials(row))
	return app, nil
}

// encodeApp leaves out what has a column.
func encodeApp(app *agentsv1.LinearApp, now time.Time) ([]byte, error) {
	stored := proto.Clone(app).(*agentsv1.LinearApp)
	linearrepo.StripDerived(stored)
	stored.Id = ""
	stored.ClientId = ""
	stored.DisplayName = ""
	stored.Revision = 0
	stored.CreatedAt = nil
	stored.UpdatedAt = timestamppb.New(now)
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal linear app %q: %w", app.GetId(), err)
	}
	return spec, nil
}

func (s *Store) ListApps(ctx context.Context, workspaceID string) ([]*agentsv1.LinearApp, error) {
	rows, err := s.client.LinearApp.Query().Where(entapp.WorkspaceID(workspaceID)).Order(entapp.ByDisplayName(), entapp.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list linear apps: %w", err)
	}
	out := make([]*agentsv1.LinearApp, 0, len(rows))
	for _, row := range rows {
		app, err := decodeApp(row)
		if err != nil {
			return nil, err
		}
		out = append(out, app)
	}
	return out, nil
}

func (s *Store) app(ctx context.Context, workspaceID, id string) (*ent.LinearApp, error) {
	row, err := s.client.LinearApp.Query().Where(entapp.ID(id), entapp.WorkspaceID(workspaceID)).Only(ctx)
	if err != nil {
		return nil, appError(id, err)
	}
	return row, nil
}

func (s *Store) GetApp(ctx context.Context, workspaceID, id string) (*agentsv1.LinearApp, error) {
	row, err := s.app(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return decodeApp(row)
}

func (s *Store) FindApp(ctx context.Context, id string) (*agentsv1.LinearApp, error) {
	row, err := s.client.LinearApp.Get(ctx, id)
	if err != nil {
		return nil, appError(id, err)
	}
	return decodeApp(row)
}

func (s *Store) CreateApp(ctx context.Context, workspaceID string, app *agentsv1.LinearApp, creds linearrepo.AppCredentials) (*agentsv1.LinearApp, error) {
	now := postgres.Now()
	spec, err := encodeApp(app, now)
	if err != nil {
		return nil, err
	}
	row, err := s.client.LinearApp.Create().
		SetID(app.GetId()).SetWorkspaceID(workspaceID).SetClientID(app.GetClientId()).SetDisplayName(app.GetDisplayName()).
		SetRevision(1).SetSpec(spec).SetCreatedAt(now).
		SetClientSecret(creds.ClientSecret.Ciphertext).SetClientSecretKeyID(creds.ClientSecret.KeyID).
		SetWebhookSecret(creds.WebhookSecret.Ciphertext).SetWebhookSecretKeyID(creds.WebhookSecret.KeyID).
		Save(ctx)
	if err != nil {
		return nil, appError(app.GetId(), err)
	}
	return decodeApp(row)
}

func (s *Store) UpdateApp(ctx context.Context, workspaceID string, app *agentsv1.LinearApp, expectedRevision int64) (*agentsv1.LinearApp, error) {
	id := app.GetId()
	spec, err := encodeApp(app, postgres.Now())
	if err != nil {
		return nil, err
	}
	n, err := s.client.LinearApp.Update().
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
		return nil, appError(id, linearrepo.ErrRevisionConflict)
	}
	return stored, nil
}

func (s *Store) SetAppCredentials(ctx context.Context, workspaceID, id string, change linearrepo.CredentialChange) (*agentsv1.LinearApp, error) {
	update := s.client.LinearApp.Update().Where(entapp.ID(id), entapp.WorkspaceID(workspaceID))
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

func (s *Store) GetAppCredentials(ctx context.Context, workspaceID, id string) (linearrepo.AppCredentials, error) {
	row, err := s.app(ctx, workspaceID, id)
	if err != nil {
		return linearrepo.AppCredentials{}, err
	}
	return credentials(row), nil
}

// DeleteApp takes the installations along: the foreign key cascades.
func (s *Store) DeleteApp(ctx context.Context, workspaceID, id string) error {
	if err := s.client.LinearApp.DeleteOneID(id).Where(entapp.WorkspaceID(workspaceID)).Exec(ctx); err != nil {
		return appError(id, err)
	}
	return nil
}

// --- Installations ---------------------------------------------------------

func decodeInstallation(row *ent.LinearInstallation) (*agentsv1.LinearInstallation, error) {
	inst := &agentsv1.LinearInstallation{}
	if err := postgres.DecodeSpec(row.Spec, inst); err != nil {
		return nil, fmt.Errorf("unmarshal linear installation %q: %w", row.ID, err)
	}
	inst.Id = row.ID
	inst.WorkspaceId = row.WorkspaceID
	inst.AppId = row.AppID
	inst.OrganizationId = row.OrganizationID
	inst.OrganizationName = row.OrganizationName
	inst.CredentialState = agentsv1.LinearInstallationCredentialState(row.CredentialState)
	inst.LastCredentialError = row.LastCredentialError
	inst.InstalledAt = timestamppb.New(row.InstalledAt)
	inst.UpdatedAt = timestamppb.New(row.UpdatedAt)
	return inst, nil
}

// encodeInstallation leaves out what has a column.
func encodeInstallation(inst *agentsv1.LinearInstallation) ([]byte, error) {
	stored := proto.Clone(inst).(*agentsv1.LinearInstallation)
	stored.Id = ""
	stored.WorkspaceId = ""
	stored.AppId = ""
	stored.OrganizationId = ""
	stored.OrganizationName = ""
	stored.CredentialState = agentsv1.LinearInstallationCredentialState_LINEAR_INSTALLATION_CREDENTIAL_STATE_UNSPECIFIED
	stored.LastCredentialError = ""
	stored.InstalledAt = nil
	stored.UpdatedAt = nil
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal linear installation: %w", err)
	}
	return spec, nil
}

// expiry stores an unknown expiry, the zero time, as NULL.
func expiry(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (s *Store) UpsertInstallation(ctx context.Context, workspaceID string, inst *agentsv1.LinearInstallation, tokens linearrepo.InstallationTokens) (*agentsv1.LinearInstallation, error) {
	if _, err := s.app(ctx, workspaceID, inst.GetAppId()); err != nil {
		return nil, err
	}
	spec, err := encodeInstallation(inst)
	if err != nil {
		return nil, err
	}
	now := postgres.Now()
	id, err := s.client.LinearInstallation.Create().
		SetID(inst.GetId()).SetWorkspaceID(workspaceID).SetAppID(inst.GetAppId()).
		SetOrganizationID(inst.GetOrganizationId()).SetOrganizationName(inst.GetOrganizationName()).SetSpec(spec).
		SetCredentialState(int32(agentsv1.LinearInstallationCredentialState_LINEAR_INSTALLATION_CREDENTIAL_STATE_VALID)).SetLastCredentialError("").
		SetInstalledAt(now).SetUpdatedAt(now).
		SetAccessToken(tokens.AccessToken.Ciphertext).SetAccessTokenKeyID(tokens.AccessToken.KeyID).
		SetRefreshToken(tokens.RefreshToken.Ciphertext).SetRefreshTokenKeyID(tokens.RefreshToken.KeyID).
		SetNillableExpiresAt(expiry(tokens.ExpiresAt)).SetTokenRevision(1).
		OnConflictColumns(entinst.FieldAppID, entinst.FieldOrganizationID).
		Update(func(u *ent.LinearInstallationUpsert) {
			u.UpdateOrganizationName().UpdateSpec().UpdateCredentialState().UpdateLastCredentialError().UpdateUpdatedAt().
				UpdateAccessToken().UpdateAccessTokenKeyID().UpdateRefreshToken().UpdateRefreshTokenKeyID().
				UpdateExpiresAt().AddTokenRevision(1)
		}).
		ID(ctx)
	if postgres.ForeignKeyViolation(err) { // the app was deleted since the check above
		return nil, appError(inst.GetAppId(), linearrepo.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("upsert linear installation: %w", err)
	}
	return s.GetInstallation(ctx, workspaceID, id)
}

func (s *Store) ListInstallations(ctx context.Context, workspaceID, appID string) ([]*agentsv1.LinearInstallation, error) {
	rows, err := s.client.LinearInstallation.Query().
		Where(entinst.WorkspaceID(workspaceID), entinst.AppID(appID)).
		Order(entinst.ByOrganizationName(), entinst.ByID()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list linear installations: %w", err)
	}
	out := make([]*agentsv1.LinearInstallation, 0, len(rows))
	for _, row := range rows {
		inst, err := decodeInstallation(row)
		if err != nil {
			return nil, err
		}
		out = append(out, inst)
	}
	return out, nil
}

func (s *Store) installation(ctx context.Context, workspaceID, id string) (*ent.LinearInstallation, error) {
	row, err := s.client.LinearInstallation.Query().Where(entinst.ID(id), entinst.WorkspaceID(workspaceID)).Only(ctx)
	if err != nil {
		return nil, installationError(fmt.Sprintf("%q", id), err)
	}
	return row, nil
}

func (s *Store) GetInstallation(ctx context.Context, workspaceID, id string) (*agentsv1.LinearInstallation, error) {
	row, err := s.installation(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return decodeInstallation(row)
}

func (s *Store) FindInstallation(ctx context.Context, workspaceID, appID, organizationID string) (*agentsv1.LinearInstallation, error) {
	row, err := s.client.LinearInstallation.Query().
		Where(entinst.WorkspaceID(workspaceID), entinst.AppID(appID), entinst.OrganizationID(organizationID)).
		Only(ctx)
	if err != nil {
		return nil, installationError(fmt.Sprintf("for organization %q", organizationID), err)
	}
	return decodeInstallation(row)
}

func (s *Store) DeleteInstallation(ctx context.Context, workspaceID, id string) error {
	if err := s.client.LinearInstallation.DeleteOneID(id).Where(entinst.WorkspaceID(workspaceID)).Exec(ctx); err != nil {
		return installationError(fmt.Sprintf("%q", id), err)
	}
	return nil
}

func (s *Store) GetInstallationTokens(ctx context.Context, workspaceID, id string) (linearrepo.InstallationTokens, error) {
	row, err := s.installation(ctx, workspaceID, id)
	if err != nil {
		return linearrepo.InstallationTokens{}, err
	}
	tokens := linearrepo.InstallationTokens{
		AccessToken:  linearrepo.Credential{Ciphertext: row.AccessToken, KeyID: row.AccessTokenKeyID},
		RefreshToken: linearrepo.Credential{Ciphertext: row.RefreshToken, KeyID: row.RefreshTokenKeyID},
		Revision:     row.TokenRevision,
	}
	if row.ExpiresAt != nil {
		tokens.ExpiresAt = *row.ExpiresAt
	}
	return tokens, nil
}

func (s *Store) ReplaceInstallationTokens(ctx context.Context, workspaceID, id string, expectedRevision int64, tokens linearrepo.InstallationTokens) (int64, error) {
	update := s.client.LinearInstallation.Update().
		Where(entinst.ID(id), entinst.WorkspaceID(workspaceID), entinst.TokenRevision(expectedRevision)).
		SetAccessToken(tokens.AccessToken.Ciphertext).SetAccessTokenKeyID(tokens.AccessToken.KeyID).
		SetRefreshToken(tokens.RefreshToken.Ciphertext).SetRefreshTokenKeyID(tokens.RefreshToken.KeyID).
		SetTokenRevision(expectedRevision + 1)
	if tokens.ExpiresAt.IsZero() {
		update.ClearExpiresAt()
	} else {
		update.SetExpiresAt(tokens.ExpiresAt)
	}
	n, err := update.Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("replace linear installation %q tokens: %w", id, err)
	}
	if n == 0 {
		if _, err := s.installation(ctx, workspaceID, id); err != nil {
			return 0, err
		}
		return 0, installationError(fmt.Sprintf("%q tokens", id), linearrepo.ErrRevisionConflict)
	}
	return expectedRevision + 1, nil
}

func (s *Store) MarkInstallationNeedsReinstall(ctx context.Context, workspaceID, id, reason string) error {
	n, err := s.client.LinearInstallation.Update().
		Where(entinst.ID(id), entinst.WorkspaceID(workspaceID)).
		SetCredentialState(int32(agentsv1.LinearInstallationCredentialState_LINEAR_INSTALLATION_CREDENTIAL_STATE_NEEDS_REINSTALL)).
		SetLastCredentialError(reason).SetUpdatedAt(postgres.Now()).
		Save(ctx)
	if err == nil && n == 0 {
		err = linearrepo.ErrNotFound
	}
	if err != nil {
		return installationError(fmt.Sprintf("%q", id), err)
	}
	return nil
}
