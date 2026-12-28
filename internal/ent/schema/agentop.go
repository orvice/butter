package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// AgentOperation is one Agent lifecycle Saga record (ADR-0006). The lease
// columns sit outside the payload because claiming compares and renews them in
// the database, never in Go: two Pods retrying one operation must converge on
// one executor.
type AgentOperation struct{ ent.Schema }

func (AgentOperation) Annotations() []schema.Annotation { return table("agent_operations") }

func (AgentOperation) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("operation_id").Immutable().Annotations(byteOrder),
		field.String("agent_id"),
		field.String("type"),
		field.String("status"),
		field.Time("created_at"),
		// Empty while no executor holds the operation.
		field.String("lease_token").Default(""),
		// Null while no executor holds it; a live lease is refused.
		field.Time("lease_expires_at").Optional().Nillable(),
		// Bumped by every write, so a claim can fence on the exact row state it
		// read without comparing the payload.
		field.Int64("revision").Default(0),
		payload("spec"),
	}
}

func (AgentOperation) Indexes() []ent.Index {
	return []ent.Index{
		// The operation ID is the idempotency key of one workspace.
		index.Fields("workspace_id", "operation_id").Unique(),
		index.Fields("workspace_id", "created_at", "operation_id"),
		index.Fields("workspace_id", "status"),
		index.Fields("workspace_id", "agent_id"),
		// A lapsed lease is the only way a RUNNING record may be claimed
		// again, so the claim path reads only these.
		index.Fields("lease_expires_at").
			Annotations(entsql.IndexWhere("lease_expires_at IS NOT NULL")),
	}
}
