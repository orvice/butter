// Package postgres implements auth.UserRepository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entuser "go.orx.me/apps/butter/internal/ent/user"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/auth"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements auth.UserRepository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ auth.UserRepository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func mapError(op string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		return auth.ErrUserAlreadyExists
	}
	if ent.IsNotFound(err) {
		return auth.ErrUserNotFound
	}
	return fmt.Errorf("%s: %w", op, err)
}

func toProto(row *ent.User) *agentsv1.User {
	return &agentsv1.User{
		Id:          row.ID,
		Username:    row.Username,
		DisplayName: row.DisplayName,
		AvatarUrl:   row.AvatarURL,
		Email:       row.Email,
		Provider:    row.Provider,
		ExternalId:  row.ExternalID,
		Role:        row.Role,
		Disabled:    row.Disabled,
		CreatedAt:   timestamppb.New(row.CreatedAt),
		UpdatedAt:   timestamppb.New(row.UpdatedAt),
	}
}

func (s *Store) CountUsers(ctx context.Context) (int64, error) {
	n, err := s.client.User.Query().Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return int64(n), nil
}

func (s *Store) ListUsers(ctx context.Context) ([]*agentsv1.User, error) {
	return list(ctx, s.client.User.Query())
}

func (s *Store) GetUsers(ctx context.Context, ids []string) ([]*agentsv1.User, error) {
	return list(ctx, s.client.User.Query().Where(entuser.IDIn(ids...)))
}

func list(ctx context.Context, query *ent.UserQuery) ([]*agentsv1.User, error) {
	rows, err := query.Order(entuser.ByCreatedAt(), entuser.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	out := make([]*agentsv1.User, 0, len(rows))
	for _, row := range rows {
		out = append(out, toProto(row))
	}
	return out, nil
}

func (s *Store) CreateUser(ctx context.Context, user *agentsv1.User, passwordHash string) error {
	if err := s.client.User.Create().
		SetID(user.GetId()).
		SetUsername(user.GetUsername()).
		SetDisplayName(user.GetDisplayName()).
		SetAvatarURL(user.GetAvatarUrl()).
		SetEmail(user.GetEmail()).
		SetProvider(user.GetProvider()).
		SetExternalID(user.GetExternalId()).
		SetPasswordHash(passwordHash).
		SetRole(user.GetRole()).
		SetDisabled(user.GetDisabled()).
		SetCreatedAt(user.GetCreatedAt().AsTime()).
		SetUpdatedAt(user.GetUpdatedAt().AsTime()).
		Exec(ctx); err != nil {
		return mapError("create user", err)
	}
	return nil
}

func (s *Store) UpdateUserPassword(ctx context.Context, id, passwordHash string, updatedAt time.Time) (*agentsv1.User, error) {
	return s.save(ctx, "update user password", s.client.User.UpdateOneID(id).SetPasswordHash(passwordHash).SetUpdatedAt(updatedAt))
}

func (s *Store) UpdateUserProfile(ctx context.Context, id, displayName string, avatarURL *string, updatedAt time.Time) (*agentsv1.User, error) {
	return s.save(ctx, "update user profile",
		s.client.User.UpdateOneID(id).SetDisplayName(displayName).SetNillableAvatarURL(avatarURL).SetUpdatedAt(updatedAt))
}

func (s *Store) SetUserDisabled(ctx context.Context, id string, disabled bool, updatedAt time.Time) (*agentsv1.User, error) {
	return s.save(ctx, "set user disabled", s.client.User.UpdateOneID(id).SetDisabled(disabled).SetUpdatedAt(updatedAt))
}

func (s *Store) save(ctx context.Context, op string, update *ent.UserUpdateOne) (*agentsv1.User, error) {
	row, err := update.Save(ctx)
	if err != nil {
		return nil, mapError(op, err)
	}
	return toProto(row), nil
}

func (s *Store) FindUserByUsername(ctx context.Context, username string) (*agentsv1.User, string, error) {
	row, err := s.client.User.Query().Where(entuser.Username(username)).Only(ctx)
	if err != nil {
		return nil, "", mapError("find user by username", err)
	}
	return toProto(row), row.PasswordHash, nil
}

func (s *Store) FindUserByID(ctx context.Context, id string) (*agentsv1.User, string, error) {
	row, err := s.client.User.Get(ctx, id)
	if err != nil {
		return nil, "", mapError("find user by id", err)
	}
	return toProto(row), row.PasswordHash, nil
}

func (s *Store) FindUserByExternalID(ctx context.Context, provider, externalID string) (*agentsv1.User, error) {
	if provider == "" || externalID == "" {
		return nil, auth.ErrUserNotFound
	}
	row, err := s.client.User.Query().Where(entuser.Provider(provider), entuser.ExternalID(externalID)).Only(ctx)
	if err != nil {
		return nil, mapError("find user by external id", err)
	}
	return toProto(row), nil
}

func (s *Store) GetUser(ctx context.Context, id string) (*agentsv1.User, error) {
	user, _, err := s.FindUserByID(ctx, id)
	return user, err
}
