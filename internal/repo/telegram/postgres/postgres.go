// Package postgres implements telegram.Repository backed by PostgreSQL. The
// database enforces the rules between rows: unique keys, bots and addresses,
// and no channel deleted while a destination refers to it.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entchannel "go.orx.me/apps/butter/internal/ent/telegramchannel"
	entdest "go.orx.me/apps/butter/internal/ent/telegramdestination"
	"go.orx.me/apps/butter/internal/postgres"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// The unique constraints that are not on (workspace_id, key).
const (
	uniqueBot     = "telegram_channels_bot_id_key"
	uniqueAddress = "telegramdestination_channel_id_chat_id_message_thread_id"
)

// Store implements telegram.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ telegramrepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func channelError(id string, err error) error {
	if constraint, dup := postgres.UniqueViolation(err); dup {
		err = telegramrepo.ErrKeyExists
		if constraint == uniqueBot {
			err = telegramrepo.ErrBotExists
		}
	} else if ent.IsNotFound(err) {
		err = telegramrepo.ErrNotFound
	}
	return fmt.Errorf("telegram channel %q: %w", id, err)
}

func destinationError(id string, err error) error {
	if constraint, dup := postgres.UniqueViolation(err); dup {
		err = telegramrepo.ErrKeyExists
		if constraint == uniqueAddress {
			err = telegramrepo.ErrAddressExists
		}
	} else if ent.IsNotFound(err) {
		err = telegramrepo.ErrNotFound
	}
	return fmt.Errorf("telegram destination %q: %w", id, err)
}

// --- Channels --------------------------------------------------------------

func decodeChannel(row *ent.TelegramChannel) (*agentsv1.TelegramChannel, error) {
	ch := &agentsv1.TelegramChannel{}
	if err := postgres.DecodeSpec(row.Spec, ch); err != nil {
		return nil, fmt.Errorf("unmarshal telegram channel %q: %w", row.ID, err)
	}
	ch.Id = row.ID
	ch.WorkspaceId = row.WorkspaceID
	ch.Key = row.Key
	ch.BotId = row.BotID
	ch.Revision = row.Revision
	ch.CreatedAt = timestamppb.New(row.CreatedAt)
	if row.Credential == "" {
		ch.CredentialState = agentsv1.TelegramCredentialState_TELEGRAM_CREDENTIAL_STATE_MISSING
	}
	if row.CredentialUpdatedAt != nil {
		ch.CredentialUpdatedAt = timestamppb.New(*row.CredentialUpdatedAt)
	}
	ch.WebhookSecretSet = row.WebhookSecret != ""
	return ch, nil
}

// encodeChannel leaves out what has a column.
func encodeChannel(ch *agentsv1.TelegramChannel, now time.Time) ([]byte, error) {
	stored := proto.Clone(ch).(*agentsv1.TelegramChannel)
	stored.Id = ""
	stored.WorkspaceId = ""
	stored.Key = ""
	stored.BotId = ""
	stored.Revision = 0
	stored.CreatedAt = nil
	stored.CredentialUpdatedAt = nil
	stored.WebhookSecretSet = false
	stored.UpdatedAt = timestamppb.New(now)
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal telegram channel %q: %w", ch.GetId(), err)
	}
	return spec, nil
}

func (s *Store) listChannels(ctx context.Context, query *ent.TelegramChannelQuery) ([]*agentsv1.TelegramChannel, error) {
	rows, err := query.Order(entchannel.ByKey(), entchannel.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list telegram channels: %w", err)
	}
	out := make([]*agentsv1.TelegramChannel, 0, len(rows))
	for _, row := range rows {
		ch, err := decodeChannel(row)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, nil
}

func (s *Store) ListChannels(ctx context.Context, workspaceID string) ([]*agentsv1.TelegramChannel, error) {
	return s.listChannels(ctx, s.client.TelegramChannel.Query().Where(entchannel.WorkspaceID(workspaceID)))
}

func (s *Store) ListChannelsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.TelegramChannel, error) {
	return s.listChannels(ctx, s.client.TelegramChannel.Query())
}

func (s *Store) channel(ctx context.Context, workspaceID, id string) (*ent.TelegramChannel, error) {
	row, err := s.client.TelegramChannel.Query().Where(entchannel.ID(id), entchannel.WorkspaceID(workspaceID)).Only(ctx)
	if err != nil {
		return nil, channelError(id, err)
	}
	return row, nil
}

func (s *Store) GetChannel(ctx context.Context, workspaceID, id string) (*agentsv1.TelegramChannel, error) {
	row, err := s.channel(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return decodeChannel(row)
}

func (s *Store) FindChannel(ctx context.Context, id string) (*agentsv1.TelegramChannel, error) {
	row, err := s.client.TelegramChannel.Get(ctx, id)
	if err != nil {
		return nil, channelError(id, err)
	}
	return decodeChannel(row)
}

func (s *Store) CreateChannel(ctx context.Context, workspaceID string, channel *agentsv1.TelegramChannel, credentials telegramrepo.ChannelCredentials) (*agentsv1.TelegramChannel, error) {
	now := postgres.Now()
	spec, err := encodeChannel(channel, now)
	if err != nil {
		return nil, err
	}
	create := s.client.TelegramChannel.Create().
		SetID(channel.GetId()).SetWorkspaceID(workspaceID).SetKey(channel.GetKey()).SetBotID(channel.GetBotId()).
		SetRevision(1).SetSpec(spec).SetCreatedAt(now).
		SetCredential(credentials.BotToken.Ciphertext).SetCredentialKeyID(credentials.BotToken.KeyID).
		SetWebhookSecret(credentials.WebhookSecret.Ciphertext).SetWebhookSecretKeyID(credentials.WebhookSecret.KeyID)
	if credentials.BotToken.Set() {
		create.SetCredentialUpdatedAt(now)
	}
	row, err := create.Save(ctx)
	if err != nil {
		return nil, channelError(channel.GetId(), err)
	}
	return decodeChannel(row)
}

func (s *Store) UpdateChannel(ctx context.Context, workspaceID string, channel *agentsv1.TelegramChannel, expectedRevision int64) (*agentsv1.TelegramChannel, error) {
	return s.updateChannel(ctx, workspaceID, channel, nil, expectedRevision)
}

func (s *Store) RotateChannelCredential(ctx context.Context, workspaceID string, channel *agentsv1.TelegramChannel, cred telegramrepo.Credential, expectedRevision int64) (*agentsv1.TelegramChannel, error) {
	return s.updateChannel(ctx, workspaceID, channel, &cred, expectedRevision)
}

func setCredential(update *ent.TelegramChannelUpdate, cred telegramrepo.Credential) {
	update.SetCredential(cred.Ciphertext).SetCredentialKeyID(cred.KeyID)
	if cred.Set() {
		update.SetCredentialUpdatedAt(postgres.Now())
	} else {
		update.ClearCredentialUpdatedAt()
	}
}

func (s *Store) updateChannel(ctx context.Context, workspaceID string, channel *agentsv1.TelegramChannel, cred *telegramrepo.Credential, expectedRevision int64) (*agentsv1.TelegramChannel, error) {
	id := channel.GetId()
	spec, err := encodeChannel(channel, postgres.Now())
	if err != nil {
		return nil, err
	}
	update := s.client.TelegramChannel.Update().
		Where(entchannel.ID(id), entchannel.WorkspaceID(workspaceID), entchannel.Revision(expectedRevision)).
		SetSpec(spec).SetRevision(expectedRevision + 1)
	if cred != nil {
		setCredential(update, *cred)
	}
	n, err := update.Save(ctx)
	if err != nil {
		return nil, channelError(id, err)
	}
	row, err := s.channel(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("telegram channel %q (stored revision %d, expected %d): %w", id, row.Revision, expectedRevision, telegramrepo.ErrRevisionConflict)
	}
	return decodeChannel(row)
}

func (s *Store) DeleteChannel(ctx context.Context, workspaceID, id string) error {
	n, err := s.client.TelegramChannel.Delete().Where(entchannel.ID(id), entchannel.WorkspaceID(workspaceID)).Exec(ctx)
	if postgres.ForeignKeyViolation(err) {
		err = telegramrepo.ErrChannelInUse
	} else if err == nil && n == 0 {
		err = telegramrepo.ErrNotFound
	}
	if err != nil {
		return channelError(id, err)
	}
	return nil
}

// updateSecret runs an update of one channel, by ID and workspace.
func (s *Store) updateSecret(ctx context.Context, workspaceID, id string, change func(*ent.TelegramChannelUpdate)) error {
	update := s.client.TelegramChannel.Update().Where(entchannel.ID(id), entchannel.WorkspaceID(workspaceID))
	change(update)
	n, err := update.Save(ctx)
	if err == nil && n == 0 {
		err = telegramrepo.ErrNotFound
	}
	if err != nil {
		return channelError(id, err)
	}
	return nil
}

func (s *Store) SetChannelCredential(ctx context.Context, workspaceID, id string, cred telegramrepo.Credential) error {
	return s.updateSecret(ctx, workspaceID, id, func(update *ent.TelegramChannelUpdate) { setCredential(update, cred) })
}

func (s *Store) GetChannelCredential(ctx context.Context, workspaceID, id string) (telegramrepo.Credential, error) {
	row, err := s.channel(ctx, workspaceID, id)
	if err != nil {
		return telegramrepo.Credential{}, err
	}
	if row.Credential == "" {
		return telegramrepo.Credential{}, channelError(id, telegramrepo.ErrNoCredential)
	}
	return telegramrepo.Credential{Ciphertext: row.Credential, KeyID: row.CredentialKeyID}, nil
}

func (s *Store) SetWebhookSecret(ctx context.Context, workspaceID, id string, cred telegramrepo.Credential) error {
	return s.updateSecret(ctx, workspaceID, id, func(update *ent.TelegramChannelUpdate) {
		update.SetWebhookSecret(cred.Ciphertext).SetWebhookSecretKeyID(cred.KeyID)
	})
}

func (s *Store) SetWebhookSecretIfAbsent(ctx context.Context, workspaceID, id string, cred telegramrepo.Credential) (bool, error) {
	n, err := s.client.TelegramChannel.Update().
		Where(entchannel.ID(id), entchannel.WorkspaceID(workspaceID), entchannel.WebhookSecret("")).
		SetWebhookSecret(cred.Ciphertext).SetWebhookSecretKeyID(cred.KeyID).
		Save(ctx)
	if err != nil {
		return false, channelError(id, err)
	}
	if n == 0 {
		_, err := s.channel(ctx, workspaceID, id)
		return false, err
	}
	return true, nil
}

func (s *Store) GetWebhookSecret(ctx context.Context, workspaceID, id string) (telegramrepo.Credential, error) {
	row, err := s.channel(ctx, workspaceID, id)
	if err != nil {
		return telegramrepo.Credential{}, err
	}
	if row.WebhookSecret == "" {
		return telegramrepo.Credential{}, channelError(id, telegramrepo.ErrNoCredential)
	}
	return telegramrepo.Credential{Ciphertext: row.WebhookSecret, KeyID: row.WebhookSecretKeyID}, nil
}

// --- Destinations ----------------------------------------------------------

func decodeDestination(row *ent.TelegramDestination) (*agentsv1.TelegramDestination, error) {
	d := &agentsv1.TelegramDestination{}
	if err := postgres.DecodeSpec(row.Spec, d); err != nil {
		return nil, fmt.Errorf("unmarshal telegram destination %q: %w", row.ID, err)
	}
	d.Id = row.ID
	d.WorkspaceId = row.WorkspaceID
	d.Key = row.Key
	d.ChannelId = row.ChannelID
	d.ChatId = row.ChatID
	d.MessageThreadId = row.MessageThreadID
	d.Revision = row.Revision
	d.CreatedAt = timestamppb.New(row.CreatedAt)
	return d, nil
}

// encodeDestination leaves out what has a column.
func encodeDestination(d *agentsv1.TelegramDestination, now time.Time) ([]byte, error) {
	stored := proto.Clone(d).(*agentsv1.TelegramDestination)
	stored.Id = ""
	stored.WorkspaceId = ""
	stored.Key = ""
	stored.ChannelId = ""
	stored.ChatId = ""
	stored.MessageThreadId = ""
	stored.Revision = 0
	stored.CreatedAt = nil
	stored.UpdatedAt = timestamppb.New(now)
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal telegram destination %q: %w", d.GetId(), err)
	}
	return spec, nil
}

func (s *Store) listDestinations(ctx context.Context, query *ent.TelegramDestinationQuery) ([]*agentsv1.TelegramDestination, error) {
	rows, err := query.Order(entdest.ByKey(), entdest.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list telegram destinations: %w", err)
	}
	out := make([]*agentsv1.TelegramDestination, 0, len(rows))
	for _, row := range rows {
		d, err := decodeDestination(row)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Store) ListDestinations(ctx context.Context, workspaceID, channelID string) ([]*agentsv1.TelegramDestination, error) {
	query := s.client.TelegramDestination.Query().Where(entdest.WorkspaceID(workspaceID))
	if channelID != "" {
		query.Where(entdest.ChannelID(channelID))
	}
	return s.listDestinations(ctx, query)
}

func (s *Store) ListDestinationsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.TelegramDestination, error) {
	return s.listDestinations(ctx, s.client.TelegramDestination.Query())
}

func (s *Store) GetDestination(ctx context.Context, workspaceID, id string) (*agentsv1.TelegramDestination, error) {
	row, err := s.client.TelegramDestination.Query().Where(entdest.ID(id), entdest.WorkspaceID(workspaceID)).Only(ctx)
	if err != nil {
		return nil, destinationError(id, err)
	}
	return decodeDestination(row)
}

func (s *Store) CreateDestination(ctx context.Context, workspaceID string, dest *agentsv1.TelegramDestination) (*agentsv1.TelegramDestination, error) {
	if _, err := s.channel(ctx, workspaceID, dest.GetChannelId()); err != nil {
		return nil, err
	}
	now := postgres.Now()
	spec, err := encodeDestination(dest, now)
	if err != nil {
		return nil, err
	}
	row, err := s.client.TelegramDestination.Create().
		SetID(dest.GetId()).SetWorkspaceID(workspaceID).SetKey(dest.GetKey()).
		SetChannelID(dest.GetChannelId()).SetChatID(dest.GetChatId()).SetMessageThreadID(dest.GetMessageThreadId()).
		SetRevision(1).SetSpec(spec).SetCreatedAt(now).
		Save(ctx)
	if postgres.ForeignKeyViolation(err) { // deleted since the check above
		return nil, channelError(dest.GetChannelId(), telegramrepo.ErrNotFound)
	}
	if err != nil {
		return nil, destinationError(dest.GetId(), err)
	}
	return decodeDestination(row)
}

func (s *Store) UpdateDestination(ctx context.Context, workspaceID string, dest *agentsv1.TelegramDestination, expectedRevision int64) (*agentsv1.TelegramDestination, error) {
	id := dest.GetId()
	spec, err := encodeDestination(dest, postgres.Now())
	if err != nil {
		return nil, err
	}
	n, err := s.client.TelegramDestination.Update().
		Where(entdest.ID(id), entdest.WorkspaceID(workspaceID), entdest.Revision(expectedRevision)).
		SetSpec(spec).SetRevision(expectedRevision + 1).
		Save(ctx)
	if err != nil {
		return nil, destinationError(id, err)
	}
	stored, err := s.GetDestination(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("telegram destination %q (stored revision %d, expected %d): %w", id, stored.GetRevision(), expectedRevision, telegramrepo.ErrRevisionConflict)
	}
	return stored, nil
}

func (s *Store) DeleteDestination(ctx context.Context, workspaceID, id string) error {
	if err := s.client.TelegramDestination.DeleteOneID(id).Where(entdest.WorkspaceID(workspaceID)).Exec(ctx); err != nil {
		return destinationError(id, err)
	}
	return nil
}

func (s *Store) FindDestinationByAddress(ctx context.Context, channelID, chatID, threadID string) (*agentsv1.TelegramDestination, error) {
	row, err := s.client.TelegramDestination.Query().
		Where(entdest.ChannelID(channelID), entdest.ChatID(chatID), entdest.MessageThreadID(threadID)).
		Only(ctx)
	if err != nil {
		return nil, destinationError(channelID+"/"+chatID+"/"+threadID, err)
	}
	return decodeDestination(row)
}
