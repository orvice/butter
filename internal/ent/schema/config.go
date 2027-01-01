package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// secret is a value sealed by the secretbox keyring, kept beside its resource
// and never in the payload. An empty one means none is set.
func secret(name string) []ent.Field {
	return []ent.Field{
		field.String(name).Default("").Sensitive(),
		field.String(name + "_key_id").Default(""),
	}
}

// credential is a secret whose last change clients can see.
func credential() []ent.Field {
	return append(secret("credential"), field.Time("credential_updated_at").Optional().Nillable())
}

// Agent is one agent definition.
type Agent struct{ ent.Schema }

func (Agent) Annotations() []schema.Annotation { return table("agents") }

func (Agent) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("agent_id").Immutable(),
		field.String("name"),
		field.Int64("version"),
		// Set while the agent's lifecycle status is DELETED, and only then.
		field.Time("deleted_at").Optional().Nillable(),
		payload("spec"),
	}
}

func (Agent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "agent_id").Unique(),
		index.Fields("workspace_id", "name").Unique(),
	}
}

// PurgedAgentID is the ID of an agent that was deleted for good. Nothing else is
// kept of it. A new agent may take the ID, and its creator is told.
type PurgedAgentID struct{ ent.Schema }

func (PurgedAgentID) Annotations() []schema.Annotation { return table("purged_agent_ids") }

func (PurgedAgentID) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("agent_id").Immutable(),
	}
}

func (PurgedAgentID) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "agent_id").Unique()}
}

// ConfigResource is any other runtime configuration: MCP servers, model
// providers and the like. They differ only in their payload, so they share a
// table; one that needs a column of its own gets its own table. The credential is
// for all of them: it is the part of the payload that must not be readable, which
// only MCP servers have sealed so far.
type ConfigResource struct{ ent.Schema }

func (ConfigResource) Annotations() []schema.Annotation { return table("config_resources") }

func (ConfigResource) Fields() []ent.Field {
	return append([]ent.Field{
		field.String("kind").Immutable(),
		// Empty for a resource of the whole platform.
		field.String("workspace_id").Immutable(),
		field.String("key").Immutable(),
		payload("spec"),
	}, secret("credential")...)
}

func (ConfigResource) Indexes() []ent.Index {
	return []ent.Index{index.Fields("kind", "workspace_id", "key").Unique()}
}

// CryptoMasterKey is one version of the key that seals credentials.
type CryptoMasterKey struct{ ent.Schema }

func (CryptoMasterKey) Annotations() []schema.Annotation { return table("crypto_master_keys") }

func (CryptoMasterKey) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(),
		field.Bytes("material").Immutable().Sensitive(),
		field.Bool("active"),
		field.Time("created_at").Immutable(),
	}
}

func (CryptoMasterKey) Indexes() []ent.Index {
	return []ent.Index{
		// At most one active key, however many Pods start at once.
		index.Fields("active").Unique().Annotations(entsql.IndexWhere("active")),
	}
}

// ButterBox is one registered agent VM.
type ButterBox struct{ ent.Schema }

func (ButterBox) Annotations() []schema.Annotation { return table("butter_boxes") }

func (ButterBox) Fields() []ent.Field {
	return append([]ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("name").Annotations(byteOrder),
		payload("spec"),
	}, credential()...)
}

func (ButterBox) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "name").Unique()}
}

// BarkDestination is one Bark device.
type BarkDestination struct{ ent.Schema }

func (BarkDestination) Annotations() []schema.Annotation { return table("bark_destinations") }

func (BarkDestination) Fields() []ent.Field {
	return append([]ent.Field{
		field.String("id").Immutable(),
		field.String("workspace_id").Immutable(),
		field.String("key").Immutable().Annotations(byteOrder),
		payload("spec"),
	}, credential()...)
}

func (BarkDestination) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "key").Unique()}
}

// WorkspaceMemoryConfig is a workspace's connection to its mem0 server.
type WorkspaceMemoryConfig struct{ ent.Schema }

func (WorkspaceMemoryConfig) Annotations() []schema.Annotation {
	return table("workspace_memory_configs")
}

func (WorkspaceMemoryConfig) Fields() []ent.Field {
	return append([]ent.Field{
		field.String("id").StorageKey("workspace_id").Immutable(),
		field.String("base_url"),
		field.Bool("enabled"),
		field.Time("created_at").Immutable(),
		field.Time("updated_at"),
	}, credential()...)
}
