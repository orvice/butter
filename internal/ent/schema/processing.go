package schema

import (
	"slices"

	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// lease is a time-limited claim on a row. An empty token means nobody has one.
func lease() []ent.Field {
	return []ent.Field{
		field.String("lease_token").Default(""),
		field.Time("lease_expires_at").Optional().Nillable(),
	}
}

// AgentOperation is one change to an agent that spans several systems.
type AgentOperation struct{ ent.Schema }

func (AgentOperation) Annotations() []schema.Annotation { return table("agent_operations") }

func (AgentOperation) Fields() []ent.Field {
	return append([]ent.Field{
		field.String("workspace_id").Immutable(),
		// Chosen by the client, which repeats it to retry.
		field.String("operation_id").Immutable().Annotations(byteOrder),
		field.String("agent_id").Default("").Immutable(),
		field.Int32("status"),
		field.Time("created_at"),
		payload("spec"),
	}, lease()...)
}

func (AgentOperation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "operation_id").Unique(),
		index.Fields("workspace_id", "created_at", "operation_id"),
		index.Fields("workspace_id", "agent_id"),
	}
}

// TelegramProcessingRecord is what became of one accepted Telegram update.
type TelegramProcessingRecord struct{ ent.Schema }

func (TelegramProcessingRecord) Annotations() []schema.Annotation {
	return table("telegram_processing_records")
}

func (TelegramProcessingRecord) Fields() []ent.Field {
	return slices.Concat([]ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("channel_id").Immutable(),
		field.Int64("update_id").Immutable(),
		field.String("destination_id").Immutable(),
		field.Int32("status"),
		field.Time("created_at").Immutable(),
		field.Time("expires_at").Immutable(),
		payload("spec"),
	}, lease())
}

func (TelegramProcessingRecord) Indexes() []ent.Index {
	return []ent.Index{
		// Telegram may deliver an update more than once.
		index.Fields("channel_id", "update_id").Unique(),
		index.Fields("workspace_id", "created_at"),
		index.Fields("expires_at"),
	}
}

// LinearProcessingRecord is what became of one accepted Linear delivery.
type LinearProcessingRecord struct{ ent.Schema }

func (LinearProcessingRecord) Annotations() []schema.Annotation {
	return table("linear_processing_records")
}

func (LinearProcessingRecord) Fields() []ent.Field {
	return slices.Concat([]ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("app_id").Immutable(),
		field.String("delivery_id").Immutable(),
		field.String("agent_session_id").Immutable(),
		field.Int32("status"),
		field.Time("created_at").Immutable(),
		field.Time("expires_at").Immutable(),
		payload("spec"),
	}, lease())
}

func (LinearProcessingRecord) Indexes() []ent.Index {
	return []ent.Index{
		// Linear may deliver an event more than once.
		index.Fields("app_id", "delivery_id").Unique(),
		index.Fields("app_id", "agent_session_id"),
		index.Fields("workspace_id", "created_at"),
		index.Fields("expires_at"),
	}
}
