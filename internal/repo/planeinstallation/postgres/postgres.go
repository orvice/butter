// Package postgres implements planeinstallation.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entinst "go.orx.me/apps/butter/internal/ent/planeinstallation"
	"go.orx.me/apps/butter/internal/ent/predicate"
	"go.orx.me/apps/butter/internal/postgres"
	repo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements planeinstallation.Repository backed by PostgreSQL.
type Store struct {
	client  *ent.Client
	keyring *secretbox.Keyring
}

var _ repo.Repository = (*Store)(nil)

// New returns a store that seals tokens with keyring.
func New(client *ent.Client, keyring *secretbox.Keyring) *Store {
	return &Store{client: client, keyring: keyring}
}

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func value(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func decode(row *ent.PlaneInstallation) (*agentsv1.PlaneInstallation, error) {
	inst := &agentsv1.PlaneInstallation{}
	if err := postgres.DecodeSpec(row.Spec, inst); err != nil {
		return nil, fmt.Errorf("unmarshal plane installation %q: %w", row.ID, err)
	}
	inst.Id = row.ID
	inst.AppId = row.AppID
	inst.PlaneWorkspaceId = row.PlaneWorkspaceID
	inst.AppInstallationId = row.AppInstallationID
	inst.TokenExpiresAt = repo.Timestamp(value(row.ExpiresAt))
	inst.InstalledAt = timestamppb.New(row.InstalledAt)
	inst.UpdatedAt = timestamppb.New(row.UpdatedAt)
	return inst, nil
}

// encode leaves out what has a column.
func encode(inst *agentsv1.PlaneInstallation) ([]byte, error) {
	stored := proto.Clone(inst).(*agentsv1.PlaneInstallation)
	stored.Id = ""
	stored.AppId = ""
	stored.PlaneWorkspaceId = ""
	stored.AppInstallationId = ""
	stored.TokenExpiresAt = nil
	stored.InstalledAt = nil
	stored.UpdatedAt = nil
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal plane installation: %w", err)
	}
	return spec, nil
}

func (s *Store) Upsert(ctx context.Context, workspaceID, appID string, in *agentsv1.PlaneInstallation, tokens repo.Tokens) (*agentsv1.PlaneInstallation, error) {
	if in.GetAppInstallationId() == "" || in.GetPlaneWorkspaceId() == "" || in.GetAppId() != appID {
		return nil, repo.ErrConflict
	}
	spec, err := encode(in)
	if err != nil {
		return nil, err
	}
	ciphertext, keyID, err := s.keyring.Encrypt(ctx, []byte(tokens.AccessToken))
	if err != nil {
		return nil, err
	}
	id := in.GetId()
	if id == "" {
		id = uuid.NewString()
	}
	now := postgres.Now()
	create := s.client.PlaneInstallation.Create().
		SetID(id).SetWorkspaceID(workspaceID).SetAppID(appID).
		SetPlaneWorkspaceID(in.GetPlaneWorkspaceId()).SetAppInstallationID(in.GetAppInstallationId()).SetSpec(spec).
		SetInstalledAt(now).SetUpdatedAt(now).
		SetAccessToken(ciphertext).SetAccessTokenKeyID(keyID).SetTokenRevision(1)
	if !tokens.ExpiresAt.IsZero() {
		create.SetExpiresAt(tokens.ExpiresAt)
	}
	id, err = create.
		OnConflictColumns(entinst.FieldAppID, entinst.FieldPlaneWorkspaceID).
		Update(func(u *ent.PlaneInstallationUpsert) {
			u.UpdateAppInstallationID().UpdateSpec().UpdateUpdatedAt().
				UpdateAccessToken().UpdateAccessTokenKeyID().UpdateExpiresAt().AddTokenRevision(1)
		}).
		ID(ctx)
	if _, dup := postgres.UniqueViolation(err); dup {
		return nil, repo.ErrConflict
	}
	if postgres.ForeignKeyViolation(err) {
		return nil, fmt.Errorf("plane app %q: %w", appID, repo.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("upsert plane installation: %w", err)
	}
	return s.Get(ctx, workspaceID, id)
}

func (s *Store) List(ctx context.Context, workspaceID, appID string) ([]*agentsv1.PlaneInstallation, error) {
	rows, err := s.client.PlaneInstallation.Query().Where(entinst.WorkspaceID(workspaceID), entinst.AppID(appID)).Order(entinst.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plane installations: %w", err)
	}
	out := make([]*agentsv1.PlaneInstallation, 0, len(rows))
	for _, row := range rows {
		inst, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, inst)
	}
	return out, nil
}

func (s *Store) find(ctx context.Context, where ...predicate.PlaneInstallation) (*ent.PlaneInstallation, error) {
	row, err := s.client.PlaneInstallation.Query().Where(where...).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, repo.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get plane installation: %w", err)
	}
	return row, nil
}

func scope(workspaceID, appID, installationID string) []predicate.PlaneInstallation {
	return []predicate.PlaneInstallation{entinst.WorkspaceID(workspaceID), entinst.AppID(appID), entinst.AppInstallationID(installationID)}
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.PlaneInstallation, error) {
	row, err := s.find(ctx, entinst.ID(id), entinst.WorkspaceID(workspaceID))
	if err != nil {
		return nil, err
	}
	return decode(row)
}

func (s *Store) GetScoped(ctx context.Context, workspaceID, appID, installationID string) (*agentsv1.PlaneInstallation, error) {
	row, err := s.find(ctx, scope(workspaceID, appID, installationID)...)
	if err != nil {
		return nil, err
	}
	return decode(row)
}

func (s *Store) GetRuntimeToken(ctx context.Context, workspaceID, appID, installationID string) (repo.TokenMaterial, error) {
	row, err := s.find(ctx, scope(workspaceID, appID, installationID)...)
	if err != nil {
		return repo.TokenMaterial{}, err
	}
	token, err := s.keyring.Decrypt(ctx, row.AccessToken, row.AccessTokenKeyID)
	if err != nil {
		return repo.TokenMaterial{}, errors.New("plane installation token cannot be decrypted; reinstall the App")
	}
	defer clear(token)
	return repo.TokenMaterial{
		WorkspaceID: workspaceID, AppID: appID, InstallationID: installationID,
		AccessToken: string(token), ExpiresAt: value(row.ExpiresAt), Revision: row.TokenRevision,
	}, nil
}

func (s *Store) CASRuntimeToken(ctx context.Context, workspaceID, appID, installationID string, expected int64, tokens repo.Tokens) (repo.TokenMaterial, error) {
	ciphertext, keyID, err := s.keyring.Encrypt(ctx, []byte(tokens.AccessToken))
	if err != nil {
		return repo.TokenMaterial{}, err
	}
	update := s.client.PlaneInstallation.Update().
		Where(append(scope(workspaceID, appID, installationID), entinst.TokenRevision(expected))...).
		SetAccessToken(ciphertext).SetAccessTokenKeyID(keyID).SetTokenRevision(expected + 1).SetUpdatedAt(postgres.Now())
	if tokens.ExpiresAt.IsZero() {
		update.ClearExpiresAt()
	} else {
		update.SetExpiresAt(tokens.ExpiresAt)
	}
	n, err := update.Save(ctx)
	if err != nil {
		return repo.TokenMaterial{}, fmt.Errorf("replace plane installation token: %w", err)
	}
	if n == 0 {
		if _, err := s.find(ctx, scope(workspaceID, appID, installationID)...); err != nil {
			return repo.TokenMaterial{}, err
		}
		return repo.TokenMaterial{}, repo.ErrTokenCAS
	}
	return repo.TokenMaterial{
		WorkspaceID: workspaceID, AppID: appID, InstallationID: installationID,
		AccessToken: tokens.AccessToken, ExpiresAt: tokens.ExpiresAt, Revision: expected + 1,
	}, nil
}
