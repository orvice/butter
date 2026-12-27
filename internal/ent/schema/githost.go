package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// GitHost is one entry of the platform-wide Git host allowlist.
type GitHost struct{ ent.Schema }

func (GitHost) Annotations() []schema.Annotation { return table("git_hosts") }

func (GitHost) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("name").Annotations(byteOrder),
		payload("spec"),
	}
}
