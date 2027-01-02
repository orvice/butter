package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Invocation is the record of one agent run.
type Invocation struct{ ent.Schema }

func (Invocation) Annotations() []schema.Annotation { return table("invocations") }

func (Invocation) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id"),
		field.String("agent_name"),
		field.String("agent_id"),
		field.String("session_id"),
		field.String("user_id"),
		field.String("app_name"),
		field.String("status"),
		field.String("request_id"),
		// The zero time for a run that has not started: older than any other,
		// where NULL would sort as newer.
		field.Time("started_at"),
		// The instance ID of the process that runs it, set when the record is
		// created. It is not part of the message.
		field.String("owner").Immutable().Annotations(byteOrder),
		// Refuses the late saves of a holder that lost its lease.
		field.Bool("plane_recovered").Default(false),
		field.Time("updated_at"), // retention
		payload("spec"),
	}
}

func (Invocation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "started_at"),
		index.Fields("workspace_id", "agent_name", "started_at"),
		index.Fields("workspace_id", "agent_id", "started_at"),
		index.Fields("workspace_id", "session_id", "started_at"),
		index.Fields("workspace_id", "user_id", "started_at"),
		index.Fields("started_at"),
		index.Fields("workspace_id", "request_id").Unique().
			Annotations(entsql.IndexWhere("request_id <> ''")),
		// Every Pod's sweep for lost runs reads the few that are active.
		index.Fields("owner").
			Annotations(entsql.IndexWhere("status = 'INVOCATION_STATUS_QUEUED' OR status = 'INVOCATION_STATUS_RUNNING'")),
	}
}

// PlaneDiagnostic is one failure report of a Plane App.
type PlaneDiagnostic struct{ ent.Schema }

func (PlaneDiagnostic) Annotations() []schema.Annotation { return table("plane_diagnostics") }

func (PlaneDiagnostic) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("key").Immutable().Annotations(byteOrder),
		field.String("app_id"),
		field.String("installation_id"),
		field.String("run_id"),
		field.String("activity_id"),
		field.String("workflow_id"),
		field.String("class"),
		field.String("summary"),
		field.Bool("recoverable"),
		field.Time("created_at"),
		field.Time("expires_at").Optional().Nillable(),
	}
}

func (PlaneDiagnostic) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "key").Unique(),
		index.Fields("workspace_id", "app_id", "created_at"),
		index.Fields("expires_at").Annotations(entsql.IndexWhere("expires_at IS NOT NULL")),
	}
}
