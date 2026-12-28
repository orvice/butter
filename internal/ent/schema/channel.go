package schema

import (
	"slices"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PlatformSetting is one group of settings of the whole platform.
type PlatformSetting struct{ ent.Schema }

func (PlatformSetting) Annotations() []schema.Annotation { return table("platform_settings") }

func (PlatformSetting) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		payload("spec"),
	}
}

// TelegramChannel is one Telegram bot.
type TelegramChannel struct{ ent.Schema }

func (TelegramChannel) Annotations() []schema.Annotation { return table("telegram_channels") }

func (TelegramChannel) Fields() []ent.Field {
	return slices.Concat([]ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("key").Immutable().Annotations(byteOrder),
		// Unique in the platform: two channels would share one bot's updates.
		field.String("bot_id").Immutable().Unique(),
		field.Int64("revision"),
		payload("spec"),
		field.Time("created_at").Immutable(),
	}, credential(), secret("webhook_secret"))
}

func (TelegramChannel) Edges() []ent.Edge {
	return []ent.Edge{
		// No cascade: a channel that destinations refer to cannot be deleted.
		edge.To("destinations", TelegramDestination.Type),
	}
}

func (TelegramChannel) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "key").Unique()}
}

// TelegramDestination is one chat, or one topic of a chat, on a channel.
type TelegramDestination struct{ ent.Schema }

func (TelegramDestination) Annotations() []schema.Annotation { return table("telegram_destinations") }

func (TelegramDestination) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("key").Immutable().Annotations(byteOrder),
		field.String("channel_id").Immutable(),
		field.String("chat_id").Immutable(),
		// Empty for a chat rather than a topic.
		field.String("message_thread_id").Immutable(),
		field.Int64("revision"),
		payload("spec"),
		field.Time("created_at").Immutable(),
	}
}

func (TelegramDestination) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("channel", TelegramChannel.Type).Ref("destinations").
			Field("channel_id").Required().Unique().Immutable(),
	}
}

func (TelegramDestination) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "key").Unique(),
		index.Fields("channel_id", "chat_id", "message_thread_id").Unique(),
	}
}

// LinearApp is one Linear OAuth app.
type LinearApp struct{ ent.Schema }

func (LinearApp) Annotations() []schema.Annotation { return table("linear_apps") }

func (LinearApp) Fields() []ent.Field {
	return slices.Concat([]ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("client_id").Immutable().Unique(),
		field.String("display_name").Annotations(byteOrder),
		field.Int64("revision"),
		payload("spec"),
		field.Time("created_at").Immutable(),
	}, secret("client_secret"), secret("webhook_secret"))
}

func (LinearApp) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("installations", LinearInstallation.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (LinearApp) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "display_name")}
}

// LinearInstallation is a Linear app's installation in one organization.
type LinearInstallation struct{ ent.Schema }

func (LinearInstallation) Annotations() []schema.Annotation { return table("linear_installations") }

func (LinearInstallation) Fields() []ent.Field {
	return slices.Concat([]ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("app_id").Immutable(),
		field.String("organization_id").Immutable(),
		field.String("organization_name").Annotations(byteOrder),
		payload("spec"),
		field.Int32("credential_state"),
		field.String("last_credential_error"),
		field.Time("installed_at").Immutable(),
		field.Time("updated_at"),
	}, secret("access_token"), secret("refresh_token"), []ent.Field{
		field.Time("expires_at").Optional().Nillable(),
		field.Int64("token_revision"),
	})
}

func (LinearInstallation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("app", LinearApp.Type).Ref("installations").
			Field("app_id").Required().Unique().Immutable(),
	}
}

func (LinearInstallation) Indexes() []ent.Index {
	return []ent.Index{index.Fields("app_id", "organization_id").Unique()}
}

// PlaneApp is one Plane OAuth app.
type PlaneApp struct{ ent.Schema }

func (PlaneApp) Annotations() []schema.Annotation { return table("plane_apps") }

func (PlaneApp) Fields() []ent.Field {
	return slices.Concat([]ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("provider_profile").Immutable(),
		field.String("client_id").Immutable(),
		field.String("display_name").Annotations(byteOrder),
		field.Int64("revision"),
		payload("spec"),
		field.Time("created_at").Immutable(),
	}, secret("client_secret"), secret("webhook_secret"))
}

func (PlaneApp) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("installations", PlaneInstallation.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (PlaneApp) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("provider_profile", "client_id").Unique(),
		index.Fields("workspace_id", "display_name"),
	}
}

// PlaneInstallation is a Plane app's installation in one Plane workspace.
type PlaneInstallation struct{ ent.Schema }

func (PlaneInstallation) Annotations() []schema.Annotation { return table("plane_installations") }

func (PlaneInstallation) Fields() []ent.Field {
	return slices.Concat([]ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("app_id").Immutable(),
		field.String("plane_workspace_id").Immutable(),
		// Plane's own ID. Unique in the platform, so no other app can take the
		// installation over.
		field.String("app_installation_id").Unique(),
		payload("spec"),
		field.Time("installed_at").Immutable(),
		field.Time("updated_at"),
	}, secret("access_token"), []ent.Field{
		field.Time("expires_at").Optional().Nillable(),
		field.Int64("token_revision"),
	})
}

func (PlaneInstallation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("app", PlaneApp.Type).Ref("installations").
			Field("app_id").Required().Unique().Immutable(),
	}
}

func (PlaneInstallation) Indexes() []ent.Index {
	return []ent.Index{index.Fields("app_id", "plane_workspace_id").Unique()}
}
