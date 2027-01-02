package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// QuotaLimit is the limit on one resource, for the whole platform or for one
// workspace.
type QuotaLimit struct{ ent.Schema }

func (QuotaLimit) Annotations() []schema.Annotation { return table("quota_limits") }

func (QuotaLimit) Fields() []ent.Field {
	return []ent.Field{
		// Empty for the global limit.
		field.String("workspace_id").Immutable(),
		// The name of the QuotaResource.
		field.String("resource").Immutable(),
		// NULL for no limit. In a workspace that is not the same as no row, which
		// leaves it to the global limit.
		field.Int64("max").Optional().Nillable(),
	}
}

func (QuotaLimit) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "resource").Unique()}
}
