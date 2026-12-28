package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// TelegramProcessingRecord is the auditable state of one accepted Telegram
// update (ADR-0009). The unique (channel, update) pair is what makes a
// duplicate delivery converge on one record instead of running the Agent
// twice; the lease columns are compared in the database, never in Go.
type TelegramProcessingRecord struct{ ent.Schema }

func (TelegramProcessingRecord) Annotations() []schema.Annotation {
	return table("telegram_processing_records")
}

func (TelegramProcessingRecord) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("channel_id").Immutable(),
		field.String("destination_id").Default(""),
		field.Int64("update_id").Immutable(),
		field.Int32("status"),
		field.Time("created_at"),
		// The retention window of the record and its persisted output. Reads
		// filter on it, and the janitor deletes what passed.
		field.Time("expires_at"),
		field.String("lease_token").Default(""),
		field.Time("lease_expires_at").Optional().Nillable(),
		payload("spec"),
	}
}

func (TelegramProcessingRecord) Indexes() []ent.Index {
	return []ent.Index{
		// The dedupe guarantee: one record per accepted update.
		index.Fields("channel_id", "update_id").Unique(),
		index.Fields("workspace_id", "created_at"),
		index.Fields("expires_at"),
	}
}

// LinearProcessingRecord is the auditable state of one accepted Linear
// delivery (ADR-0015 §8). One record per (app, delivery) makes a redelivery
// converge instead of running the Agent twice.
type LinearProcessingRecord struct{ ent.Schema }

func (LinearProcessingRecord) Annotations() []schema.Annotation {
	return table("linear_processing_records")
}

func (LinearProcessingRecord) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("app_id").Immutable(),
		field.String("delivery_id").Immutable(),
		field.String("agent_session_id").Default(""),
		field.Int32("status"),
		field.Time("created_at"),
		field.Time("expires_at"),
		field.String("lease_token").Default(""),
		field.Time("lease_expires_at").Optional().Nillable(),
		payload("spec"),
	}
}

func (LinearProcessingRecord) Indexes() []ent.Index {
	return []ent.Index{
		// The dedupe guarantee: one record per accepted delivery.
		index.Fields("app_id", "delivery_id").Unique(),
		index.Fields("workspace_id", "created_at"),
		index.Fields("app_id", "agent_session_id", "status"),
		index.Fields("expires_at"),
	}
}

// PlaneProgress is how far one Plane run has come (RunState per event key).
// The sequence guard lives in the write: an out-of-order report never moves a
// run backwards.
type PlaneProgress struct{ ent.Schema }

func (PlaneProgress) Annotations() []schema.Annotation { return table("plane_progress") }

func (PlaneProgress) Fields() []ent.Field {
	return []ent.Field{
		// The processor's progress key: workspace, App, installation, run,
		// Activity.
		field.String("key").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("app_id").Immutable(),
		field.String("installation_id").Immutable(),
		field.String("run_id").Immutable(),
		field.String("activity_id").Immutable(),
		field.String("workflow_id").Default(""),
		field.String("delivery_id").Default(""),
		field.Int64("sequence"),
		field.String("state"),
		field.String("error").Default(""),
		field.Time("updated_at"),
	}
}

func (PlaneProgress) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("key").Unique(),
		index.Fields("workspace_id", "app_id", "updated_at"),
		index.Fields("workspace_id", "installation_id", "updated_at"),
		index.Fields("workspace_id", "run_id"),
		index.Fields("updated_at"), // retention
	}
}

// PlaneReplyDelivery is one persisted Plane reply and its delivery state.
// Staging the reply before the outbound call is what lets a retry deliver it
// without running the Agent again.
type PlaneReplyDelivery struct{ ent.Schema }

func (PlaneReplyDelivery) Annotations() []schema.Annotation {
	return table("plane_reply_deliveries")
}

func (PlaneReplyDelivery) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Default(""),
		field.String("app_id").Default(""),
		field.String("installation_id").Default(""),
		field.String("status"),
		field.Int("attempts").Default(0),
		field.String("claim_token").Default(""),
		field.Time("lease_until").Optional().Nillable(),
		field.Time("claimed_at").Optional().Nillable(),
		field.Bool("owner_confirmed").Default(false),
		field.String("last_error").Default(""),
		field.String("reply").Default(""),
		field.Time("updated_at"),
		// The frozen event the reply answers, encoded as the queue encodes it.
		payload("event"),
	}
}

func (PlaneReplyDelivery) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("status", "updated_at"),
		// Retention: finished deliveries age out; a PENDING or RETRYABLE one
		// is never deleted, because it is the only copy of an unsent reply.
		index.Fields("updated_at"),
		index.Fields("workspace_id", "app_id"),
	}
}

// PlaneProcessingRecord is the auditable state of one accepted Plane Activity.
// Its business key is the dedupe guarantee, and the projection revision is the
// compare-and-swap token that keeps a late observer from overwriting a newer
// projection.
type PlaneProcessingRecord struct{ ent.Schema }

func (PlaneProcessingRecord) Annotations() []schema.Annotation {
	return table("plane_processing_records")
}

func (PlaneProcessingRecord) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("app_id").Immutable(),
		field.String("installation_id").Default(""),
		field.String("run_id").Default(""),
		field.String("activity_id").Default(""),
		field.String("event_action").Default(""),
		// The dedupe key: workspace, App, installation, run, Activity and
		// action.
		field.String("key").Immutable().Annotations(byteOrder),
		field.String("status"),
		field.String("failure_reason").Default(""),
		field.Time("received_at"),
		field.Time("updated_at"),
		field.Int64("projection_revision").Default(0),
		payload("spec"),
	}
}

func (PlaneProcessingRecord) Indexes() []ent.Index {
	return []ent.Index{
		// The dedupe guarantee: one record per Activity and action.
		index.Fields("key").Unique(),
		index.Fields("workspace_id", "received_at"),
		index.Fields("workspace_id", "app_id", "status"),
	}
}

// PlaneRunClaim is the execution lease of one Plane run. It is its own table
// rather than a flag on the processing record because a run outlives any one
// Activity of it, and the lease must be claimable before a record exists.
type PlaneRunClaim struct{ ent.Schema }

func (PlaneRunClaim) Annotations() []schema.Annotation { return table("plane_run_claims") }

func (PlaneRunClaim) Fields() []ent.Field {
	return []ent.Field{
		// The run key: workspace, App, installation, run.
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("app_id").Immutable(),
		field.String("owner").Default(""),
		// Both count every successful claim, so a holder can tell its lease
		// from a later one.
		field.Int64("revision").Default(0),
		field.Uint64("fence").Default(0),
		field.Time("expires_at").Optional().Nillable(),
	}
}

func (PlaneRunClaim) Indexes() []ent.Index {
	return []ent.Index{
		// Reclaiming a lapsed lease is the only way a run is taken over, so
		// the sweep reads just the expired rows.
		index.Fields("expires_at").Annotations(entsql.IndexWhere("expires_at IS NOT NULL")),
	}
}
