package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// User is one dashboard user.
type User struct{ ent.Schema }

func (User) Annotations() []schema.Annotation { return table("users") }

func (User) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("username").Unique(),
		field.String("display_name"),
		field.String("avatar_url"),
		field.String("email"),
		field.String("provider"),
		field.String("external_id"),
		field.String("password_hash").Sensitive(),
		field.String("role"),
		field.Bool("disabled"),
		field.Time("created_at").Immutable(),
		field.Time("updated_at"),
	}
}

func (User) Indexes() []ent.Index {
	return []ent.Index{
		// Users who sign in with a password have no external ID.
		index.Fields("provider", "external_id").Unique().
			Annotations(entsql.IndexWhere("external_id <> ''")),
	}
}

// Workspace is one tenant.
type Workspace struct{ ent.Schema }

func (Workspace) Annotations() []schema.Annotation { return table("workspaces") }

func (Workspace) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("name"),
		field.String("slug").Unique().Annotations(byteOrder),
		field.String("description"),
		// The user whose limit it counts for, until another owner takes it over. It
		// is not in the Workspace message, which owners can write.
		field.String("created_by").Default(""),
		field.Time("created_at").Immutable(),
		field.Time("updated_at"),
	}
}

func (Workspace) Indexes() []ent.Index {
	return []ent.Index{index.Fields("created_by")}
}

func (Workspace) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("members", WorkspaceMember.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

// WorkspaceDeletion remembers a workspace that was deleted until all its data is
// gone, too: some of it is in S3, and what still ran may write more.
type WorkspaceDeletion struct{ ent.Schema }

func (WorkspaceDeletion) Annotations() []schema.Annotation { return table("workspace_deletions") }

func (WorkspaceDeletion) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(), // of the workspace
		field.Time("deleted_at").Immutable(),
		// The user whose limit it still counts for, if any.
		field.String("created_by").Default("").Immutable(),
	}
}

// WorkspaceMember is one user's role in a workspace.
type WorkspaceMember struct{ ent.Schema }

func (WorkspaceMember) Annotations() []schema.Annotation { return table("workspace_members") }

func (WorkspaceMember) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable().Annotations(byteOrder),
		field.String("user_id").Immutable().Annotations(byteOrder),
		field.String("role"),
		field.Time("created_at").Immutable(),
	}
}

func (WorkspaceMember) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("workspace", Workspace.Type).Ref("members").
			Field("workspace_id").Required().Unique().Immutable(),
	}
}

func (WorkspaceMember) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "user_id").Unique(),
		index.Fields("user_id", "workspace_id"),
	}
}

// APIToken is one API or daemon token. Only the hash of its secret is kept.
type APIToken struct{ ent.Schema }

func (APIToken) Annotations() []schema.Annotation { return table("api_tokens") }

func (APIToken) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("name").Immutable(),
		field.String("prefix").Immutable(),
		field.String("secret_hash").Immutable().Unique().Sensitive(),
		field.Int32("kind").Immutable(),
		field.Strings("scopes").Immutable(),
		field.String("daemon_runtime_id").Immutable(),
		field.Bool("revoked").Default(false),
		field.Time("created_at").Immutable(),
		field.Time("expires_at").Immutable().Optional().Nillable(),
		field.Time("last_used_at").Optional().Nillable(),
	}
}

func (APIToken) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "created_at")}
}

// LoginProvider is an OAuth provider that a global admin set up for signing in.
// Those of the configuration file are not in here.
type LoginProvider struct{ ent.Schema }

func (LoginProvider) Annotations() []schema.Annotation { return table("login_providers") }

func (LoginProvider) Fields() []ent.Field {
	return append([]ent.Field{
		field.String("id").StorageKey("name").Immutable().Annotations(byteOrder),
		payload("spec"),
		field.Time("updated_at"),
	}, secret("client_secret")...)
}
