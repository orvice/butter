package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PlaneProcessingRecord is what became of one Plane activity.
type PlaneProcessingRecord struct{ ent.Schema }

func (PlaneProcessingRecord) Annotations() []schema.Annotation {
	return table("plane_processing_records")
}

func (PlaneProcessingRecord) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("app_id").Immutable(),
		// Names the activity. Plane may deliver it more than once.
		field.String("key").Immutable().Unique(),
		field.Int32("status"),
		field.Time("received_at").Immutable(),
		field.Time("updated_at"),
		payload("spec"),
	}
}

func (PlaneProcessingRecord) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "received_at")}
}

// PlaneRunClaim is the lease a process holds while it executes a Plane run.
type PlaneRunClaim struct{ ent.Schema }

func (PlaneRunClaim) Annotations() []schema.Annotation { return table("plane_run_claims") }

func (PlaneRunClaim) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("owner"),
		// Grows with every claim, so it tells a former holder from the present one.
		field.Int64("fence"),
		// Null when nobody holds it.
		field.Time("expires_at").Optional().Nillable(),
		field.Time("updated_at"),
	}
}

// PlaneProgress is how far one Plane run has come.
type PlaneProgress struct{ ent.Schema }

func (PlaneProgress) Annotations() []schema.Annotation { return table("plane_progress") }

func (PlaneProgress) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("key").Immutable(),
		field.String("app_id"),
		field.String("installation_id"),
		field.String("run_id"),
		field.String("activity_id"),
		field.String("workflow_id"),
		field.String("delivery_id"),
		field.Int64("sequence"),
		field.String("state"),
		field.String("error"),
		field.Time("updated_at"),
	}
}

func (PlaneProgress) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "key").Unique(),
		index.Fields("workspace_id", "updated_at"),
	}
}

// PlaneDelivery is one reply on its way to Plane.
type PlaneDelivery struct{ ent.Schema }

func (PlaneDelivery) Annotations() []schema.Annotation { return table("plane_deliveries") }

func (PlaneDelivery) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("status"),
		field.Time("updated_at"),
		payload("spec"),
	}
}

func (PlaneDelivery) Indexes() []ent.Index {
	return []ent.Index{
		// Every Pod looks for unfinished deliveries every few seconds.
		index.Fields("updated_at").StorageKey("planedelivery_unfinished").
			Annotations(entsql.IndexWhere("status = 'pending' OR status = 'retryable'")),
		index.Fields("workspace_id", "updated_at"),
	}
}
