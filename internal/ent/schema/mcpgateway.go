package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// MCPGatewayKey is a key with which MCP clients reach a workspace's MCP servers.
// It is not an api_tokens row, so neither can be taken for the other.
type MCPGatewayKey struct{ ent.Schema }

func (MCPGatewayKey) Annotations() []schema.Annotation { return table("mcp_gateway_keys") }

func (MCPGatewayKey) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		field.String("name").Immutable(),
		field.String("prefix").Immutable(),
		field.String("secret_hash").Immutable().Unique().Sensitive(),
		// The MCPGatewayGrant messages, as a JSON array.
		payload("grants"),
		field.String("created_by").Immutable(),
		field.Time("created_at").Immutable(),
		field.Time("expires_at").Immutable().Optional().Nillable(),
		field.Time("last_used_at").Optional().Nillable(),
		field.Bool("revoked").Default(false),
	}
}

func (MCPGatewayKey) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "created_at")}
}

// MCPGatewayCall is the record of one tools/call or tools/list through the
// gateway. It names the key and the server, and outlives both.
type MCPGatewayCall struct{ ent.Schema }

func (MCPGatewayCall) Annotations() []schema.Annotation { return table("mcp_gateway_calls") }

func (MCPGatewayCall) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable().Annotations(byteOrder),
		field.String("workspace_id").Immutable(),
		// In whole milliseconds, like the page token that points at it.
		field.Time("started_at").Immutable(),
		field.Int64("duration_ms").Immutable(),
		field.String("key_id").Immutable(),
		field.String("key_name").Immutable(),
		field.String("server_id").Immutable(),
		field.String("method").Immutable(),
		field.String("tool").Immutable(),
		field.Int32("result").Immutable(),
		field.String("error_code").Immutable(),
		// Text, not JSON: it may have been cut.
		field.Text("arguments").Immutable(),
		field.Int64("arguments_size").Immutable(),
		field.Bool("arguments_truncated").Immutable(),
		// Set when the record is written, from the server's retention then.
		field.Time("expires_at").Immutable(),
	}
}

func (MCPGatewayCall) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "started_at", "id"),
		index.Fields("workspace_id", "key_id", "started_at", "id"),
		index.Fields("workspace_id", "server_id", "started_at", "id"),
		index.Fields("expires_at"),
	}
}
