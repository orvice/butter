package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// AgentContentSnapshot is the text a workspace's agents take from one commit of
// its repository. It is read and written whole, so it is one row.
type AgentContentSnapshot struct{ ent.Schema }

func (AgentContentSnapshot) Annotations() []schema.Annotation {
	return table("agent_content_snapshots")
}

// AgentContent is one agent's part of a snapshot.
type AgentContent struct {
	Description       string `json:"description,omitempty"`
	Instruction       string `json:"instruction,omitempty"`
	GlobalInstruction string `json:"global_instruction,omitempty"`
}

func (AgentContentSnapshot) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable().NotEmpty(),
		field.String("commit_sha").Immutable().NotEmpty(),
		// By agent ID.
		field.JSON("entries", map[string]AgentContent{}).SchemaType(map[string]string{dialect.Postgres: "json"}),
	}
}

func (AgentContentSnapshot) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "commit_sha").Unique()}
}

// storedBytes is how much of the storage a file of a skill takes. Before a file grows
// this does, which takes the room before the old content is overwritten.
func storedBytes() ent.Field { return field.Int64("size_bytes").Default(0) }

// Skill is one skill's metadata. SKILL.md is in the object store.
type Skill struct{ ent.Schema }

func (Skill) Annotations() []schema.Annotation { return table("skills") }

func (Skill) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("name").Immutable().Annotations(byteOrder),
		payload("spec"),
		storedBytes(), // of SKILL.md
		field.Time("created_at").Immutable(),
	}
}

func (Skill) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("resources", SkillResource.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (Skill) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "name").Unique()}
}

// SkillResource is the metadata of one file of a skill. The file is in the
// object store.
type SkillResource struct{ ent.Schema }

func (SkillResource) Annotations() []schema.Annotation { return table("skill_resources") }

func (SkillResource) Fields() []ent.Field {
	return []ent.Field{
		field.Int("skill_id").Immutable(),
		field.String("path").Immutable().Annotations(byteOrder),
		payload("spec"),
		storedBytes(),
		field.Time("created_at").Immutable(),
	}
}

func (SkillResource) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("skill", Skill.Type).Ref("resources").
			Field("skill_id").Required().Unique().Immutable(),
	}
}

func (SkillResource) Indexes() []ent.Index {
	return []ent.Index{index.Fields("skill_id", "path").Unique()}
}

// AgentFileSpace is a set of text files that agents can mount.
type AgentFileSpace struct{ ent.Schema }

func (AgentFileSpace) Annotations() []schema.Annotation { return table("agent_file_spaces") }

func (AgentFileSpace) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		// The ID clients know. They may choose it, so it is only unique in its
		// workspace.
		field.String("public_id").Immutable(),
		field.String("name").Annotations(byteOrder),
		payload("spec"),
		field.Time("created_at").Immutable(),
	}
}

func (AgentFileSpace) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("files", AgentFile.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (AgentFileSpace) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "public_id").Unique()}
}

// fileContent describes one version of a file. The text is in the object store
// under content_key, which no other version shares.
func fileContent() []ent.Field {
	return []ent.Field{
		field.Int64("version"),
		field.String("content_key"),
		field.String("content_type"),
		field.Int64("size_bytes"),
	}
}

// AgentFile is one file, with its latest version.
type AgentFile struct{ ent.Schema }

func (AgentFile) Annotations() []schema.Annotation { return table("agent_files") }

func (AgentFile) Fields() []ent.Field {
	return append([]ent.Field{
		field.String("id").Immutable(),
		field.Int("space_id").Immutable(),
		field.String("path").Immutable().Annotations(byteOrder),
		field.JSON("metadata", map[string]string{}).Optional().SchemaType(map[string]string{dialect.Postgres: "json"}),
		field.Time("created_at").Immutable(),
		field.Time("updated_at"),
	}, fileContent()...)
}

func (AgentFile) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("space", AgentFileSpace.Type).Ref("files").
			Field("space_id").Required().Unique().Immutable(),
		edge.To("versions", AgentFileVersion.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

func (AgentFile) Indexes() []ent.Index {
	return []ent.Index{index.Fields("space_id", "path").Unique()}
}

// AgentFileVersion is one version of a file, the latest included.
type AgentFileVersion struct{ ent.Schema }

func (AgentFileVersion) Annotations() []schema.Annotation { return table("agent_file_versions") }

func (AgentFileVersion) Fields() []ent.Field {
	return append([]ent.Field{
		field.String("file_id").Immutable(),
		field.Time("created_at").Immutable(),
		// Too old to be kept. The row stays until the janitor has deleted the text,
		// so that no text is ever unknown to the database.
		field.Bool("dropped").Default(false),
	}, fileContent()...)
}

func (AgentFileVersion) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("file", AgentFile.Type).Ref("versions").
			Field("file_id").Required().Unique().Immutable(),
	}
}

func (AgentFileVersion) Indexes() []ent.Index {
	return []ent.Index{
		// With what the usage of storage adds up.
		index.Fields("file_id", "version").Unique().Annotations(entsql.IncludeColumns("size_bytes", "dropped")),
		index.Fields("dropped").Annotations(entsql.IndexWhere("dropped")),
	}
}
