package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// MCPOAuthConnection is a workspace's OAuth connection to one MCP server. The
// token and the client secret are sealed before they get here.
type MCPOAuthConnection struct{ ent.Schema }

func (MCPOAuthConnection) Annotations() []schema.Annotation { return table("mcp_oauth_connections") }

func (MCPOAuthConnection) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("server_id").Immutable(),
		// A version that does not know the column leaves it empty, or as it was if the
		// user authorizes again. Either way they have to do it once more.
		field.String("server_address").Default(""),
		field.String("user_id"),
		field.Int32("state"),
		field.String("client_id"),
		field.String("encrypted_client_secret").Sensitive(),
		field.String("authorization_url"),
		field.String("token_url"),
		// Only filled by earlier versions. Nothing reads it, and it can have a key.
		field.String("resource"),
		field.JSON("scopes", []string{}).Optional().SchemaType(map[string]string{dialect.Postgres: "json"}),
		field.String("encrypted_token").Sensitive(),
		field.Time("connected_at").Optional().Nillable(),
		field.Time("expires_at").Optional().Nillable(),
		field.Time("last_checked_at").Optional().Nillable(),
		field.String("last_error"),
		field.Bool("reauthorization_required"),
		field.Time("created_at").Immutable(),
		field.Time("updated_at"),
	}
}

func (MCPOAuthConnection) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "server_id").Unique()}
}

// WorkspaceRepoBinding is the repository a workspace is bound to. The access
// token and the webhook secret are sealed before they get here, with the key
// from the configuration rather than one of crypto_master_keys.
type WorkspaceRepoBinding struct{ ent.Schema }

func (WorkspaceRepoBinding) Annotations() []schema.Annotation {
	return table("workspace_repo_bindings")
}

func (WorkspaceRepoBinding) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").StorageKey("workspace_id").Immutable().Annotations(byteOrder),
		payload("spec"),
		field.String("credential").Default("").Sensitive(),
		field.Time("credential_updated_at").Optional().Nillable(),
		field.String("webhook_secret").Default("").Sensitive(),
		field.Time("created_at").Immutable(),
	}
}
