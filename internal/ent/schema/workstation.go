package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// WorkStationConnection is one account at an issue tracker or Git host. Its
// version guards every change to it and to its scopes.
type WorkStationConnection struct{ ent.Schema }

func (WorkStationConnection) Annotations() []schema.Annotation {
	return table("work_station_connections")
}

func (WorkStationConnection) Fields() []ent.Field {
	return append([]ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("connection_id").Immutable().Annotations(byteOrder),
		field.Int64("version"),
		field.Bool("paused"),
		field.String("host_id"),
		payload("spec"),
	}, secret("credential")...)
}

func (WorkStationConnection) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("scopes", WorkStationScope.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (WorkStationConnection) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "connection_id").Unique(),
		index.Fields("host_id"),
	}
}

// WorkStationScope is one repository, team or project a connection reads.
type WorkStationScope struct{ ent.Schema }

func (WorkStationScope) Annotations() []schema.Annotation { return table("work_station_scopes") }

func (WorkStationScope) Fields() []ent.Field {
	return []ent.Field{
		field.Int("connection_row").Immutable(),
		field.String("scope_id").Immutable().Annotations(byteOrder),
		field.Int("position"),
		field.Bool("hidden"),
		field.Time("due"),
		field.Time("lease_until"),
		field.String("claim"),
		// The token of the snapshot readers see. Empty before the first one.
		field.String("snapshot"),
		// The tokens of a scan that is not complete yet.
		field.Strings("batches").Optional(),
		payload("spec"),
	}
}

func (WorkStationScope) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("connection", WorkStationConnection.Type).Ref("scopes").
			Field("connection_row").Required().Unique().Immutable(),
	}
}

func (WorkStationScope) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("connection_row", "scope_id").Unique(),
		index.Fields("due").Annotations(entsql.IndexWhere("NOT hidden")),
	}
}

// WorkStationSnapshot names the observations one scan of a scope stored. A
// snapshot no scope refers to is garbage; no foreign key says so, because it is
// written before the scope refers to it and deleted in batches later.
type WorkStationSnapshot struct{ ent.Schema }

func (WorkStationSnapshot) Annotations() []schema.Annotation {
	return table("work_station_snapshots")
}

func (WorkStationSnapshot) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("connection_id").Immutable().Annotations(byteOrder),
		field.String("scope_id").Immutable().Annotations(byteOrder),
		field.String("token").Immutable(),
		field.Time("observed_at"),
	}
}

func (WorkStationSnapshot) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("observations", WorkStationObservation.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (WorkStationSnapshot) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "connection_id", "scope_id", "token").Unique()}
}

// WorkStationObservation is an item as one scan saw it.
type WorkStationObservation struct{ ent.Schema }

func (WorkStationObservation) Annotations() []schema.Annotation {
	return table("work_station_observations")
}

func (WorkStationObservation) Fields() []ent.Field {
	return []ent.Field{
		field.Int("snapshot_id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("item_id").Immutable().Annotations(byteOrder),
		field.Time("updated").Immutable(),
		// Empty in rows from before the column, until the next scan of their scope
		// replaces them. No index: the rows are written anew with every scan.
		field.Time("created").Optional().Nillable().Immutable(),
		field.Time("observed").Immutable(),
		field.Time("ended").Optional().Nillable().Immutable(),
		field.Bool("terminal").Immutable(),
		field.String("kind").Immutable(),
		field.String("status").Immutable(),
		field.String("provider").Immutable(),
		field.String("project_id").Immutable(),
		field.String("project_name").Immutable(),
		field.String("scope_name").Immutable(),
		field.Strings("assignees").Optional().Immutable(),
		// Title and identifier in lower case, for searching.
		field.String("search").Immutable(),
		// The item, as a protobuf message.
		field.Bytes("payload").Immutable(),
	}
}

func (WorkStationObservation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("snapshot", WorkStationSnapshot.Type).Ref("observations").
			Field("snapshot_id").Required().Unique().Immutable(),
	}
}

func (WorkStationObservation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("snapshot_id", "item_id").Unique(),
		index.Fields("workspace_id", "updated", "item_id"),
		index.Fields("workspace_id", "item_id"),
	}
}

// WorkStationAccount is who a user is at one source, by their own account.
type WorkStationAccount struct{ ent.Schema }

func (WorkStationAccount) Annotations() []schema.Annotation { return table("work_station_accounts") }

func (WorkStationAccount) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("user_id").Immutable(),
		field.String("source_id").Immutable().Annotations(byteOrder),
		field.String("external_id"),
		field.String("name"),
	}
}

func (WorkStationAccount) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "user_id", "source_id").Unique()}
}

// WorkStationHost is a self-hosted instance an administrator approved.
type WorkStationHost struct{ ent.Schema }

func (WorkStationHost) Annotations() []schema.Annotation { return table("work_station_hosts") }

func (WorkStationHost) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("name").Annotations(byteOrder),
		field.String("api_base_url"),
		field.String("web_base_url"),
		field.String("profile"),
		field.Int64("revision"),
	}
}

// WorkStationBudget is when the next request to an instance, or of an account,
// may be sent.
type WorkStationBudget struct{ ent.Schema }

func (WorkStationBudget) Annotations() []schema.Annotation { return table("work_station_budgets") }

func (WorkStationBudget) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.Time("next_at"),
	}
}
