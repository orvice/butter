// Package postgres implements the settings of the whole platform backed by
// PostgreSQL: telegramsetting.Repository, linearsetting.Repository,
// planesetting.Repository, authsetting.Repository and
// deploymentsetting.Repository. They differ only in their message.
package postgres

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entsetting "go.orx.me/apps/butter/internal/ent/platformsetting"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/authsetting"
	"go.orx.me/apps/butter/internal/repo/deploymentsetting"
	"go.orx.me/apps/butter/internal/repo/linearsetting"
	"go.orx.me/apps/butter/internal/repo/planesetting"
	"go.orx.me/apps/butter/internal/repo/telegramsetting"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store keeps one settings message, which has an updated_at field.
type Store[M proto.Message] struct {
	client *ent.Client
	id     string
}

var (
	_ telegramsetting.Repository   = (*Store[*agentsv1.TelegramSettings])(nil)
	_ linearsetting.Repository     = (*Store[*agentsv1.LinearSettings])(nil)
	_ planesetting.Repository      = (*Store[*agentsv1.PlaneSettings])(nil)
	_ authsetting.Repository       = (*Store[*agentsv1.AuthSettings])(nil)
	_ deploymentsetting.Repository = (*Store[*agentsv1.DeploymentSettings])(nil)
)

func NewTelegram(client *ent.Client) *Store[*agentsv1.TelegramSettings] {
	return &Store[*agentsv1.TelegramSettings]{client, "telegram"}
}

func NewLinear(client *ent.Client) *Store[*agentsv1.LinearSettings] {
	return &Store[*agentsv1.LinearSettings]{client, "linear"}
}

func NewPlane(client *ent.Client) *Store[*agentsv1.PlaneSettings] {
	return &Store[*agentsv1.PlaneSettings]{client, "plane"}
}

func NewAuth(client *ent.Client) *Store[*agentsv1.AuthSettings] {
	return &Store[*agentsv1.AuthSettings]{client, "auth"}
}

func NewDeployment(client *ent.Client) *Store[*agentsv1.DeploymentSettings] {
	return &Store[*agentsv1.DeploymentSettings]{client, "deployment"}
}

// Get returns the settings, or an empty message if there are none yet.
func (s *Store[M]) Get(ctx context.Context) (M, error) {
	var zero M
	settings := zero.ProtoReflect().New().Interface().(M)
	row, err := s.client.PlatformSetting.Get(ctx, s.id)
	if ent.IsNotFound(err) {
		return settings, nil
	}
	if err != nil {
		return zero, fmt.Errorf("read %s settings: %w", s.id, err)
	}
	if err := postgres.DecodeSpec(row.Spec, settings); err != nil {
		return zero, fmt.Errorf("unmarshal %s settings: %w", s.id, err)
	}
	return settings, nil
}

func (s *Store[M]) Put(ctx context.Context, settings M) (M, error) {
	var zero M
	stored := proto.Clone(settings).(M)
	m := stored.ProtoReflect()
	m.Set(m.Descriptor().Fields().ByName("updated_at"), protoreflect.ValueOfMessage(timestamppb.New(postgres.Now()).ProtoReflect()))
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return zero, fmt.Errorf("marshal %s settings: %w", s.id, err)
	}
	if err := s.client.PlatformSetting.Create().
		SetID(s.id).SetSpec(spec).
		OnConflictColumns(entsetting.FieldID).
		Update(func(u *ent.PlatformSettingUpsert) { u.UpdateSpec() }).
		Exec(ctx); err != nil {
		return zero, fmt.Errorf("write %s settings: %w", s.id, err)
	}
	return stored, nil
}
