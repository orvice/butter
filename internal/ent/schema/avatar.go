package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Avatar is an object in S3 with the picture of a user or the icon of an agent. As
// with SessionBlob, the row is written before the object and removed after it. Which
// pictures are in use is not recorded here: users and agents have their addresses.
type Avatar struct{ ent.Schema }

func (Avatar) Annotations() []schema.Annotation { return table("avatars") }

func (Avatar) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(), // the object's key
		// Of the icons of agents; empty for the picture of a user.
		field.String("workspace_id").Immutable(),
		// Of the pictures of users; empty for the icon of an agent.
		field.String("user_id").Immutable(),
		field.Int64("size").Immutable(),
		field.Time("created_at").Immutable(),
		// When the object is to be deleted; null while it is kept.
		field.Time("delete_after").Optional().Nillable(),
	}
}

func (Avatar) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "user_id").Annotations(entsql.IndexWhere("delete_after IS NULL")),
		index.Fields("delete_after").Annotations(entsql.IndexWhere("delete_after IS NOT NULL")),
	}
}
