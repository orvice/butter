package schema

import (
	"encoding/json"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Session is one user's hold on a conversation, with that user's state.
type Session struct{ ent.Schema }

func (Session) Annotations() []schema.Annotation { return table("adk_sessions") }

func (Session) Fields() []ent.Field {
	return []ent.Field{
		field.String("app_name").Immutable(),
		field.String("user_id").Immutable(),
		field.String("session_id").Immutable(),
		// Empty for a session created outside any workspace.
		field.String("workspace_id").Immutable().Annotations(byteOrder),
		field.String("title").Default(""),
		// jsonb, unlike payloads: a turn merges its delta into it in place.
		field.JSON("state", json.RawMessage{}),
		// Nobody else may join the session ID.
		field.Bool("exclusive").Immutable(),
		field.Time("last_read_at").Optional().Nillable(),
		field.Time("last_update_time"),
	}
}

func (Session) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("workspace_id", "app_name", "session_id", "user_id").Unique(),
		index.Fields("workspace_id", "app_name", "session_id").Unique().StorageKey("session_exclusive_holder").
			Annotations(entsql.IndexWhere("exclusive")),
		index.Fields("app_name", "user_id", "session_id"), // in any workspace
		index.Fields("workspace_id", "last_update_time"),
		index.Fields("last_update_time"), // retention
	}
}

// SessionEvent is one event of a conversation. It belongs to the session ID in
// its workspace, not to a session: everyone who holds the ID shares it.
type SessionEvent struct{ ent.Schema }

func (SessionEvent) Annotations() []schema.Annotation { return table("adk_events") }

func (SessionEvent) Fields() []ent.Field {
	return []ent.Field{
		field.String("workspace_id").Immutable(),
		field.String("app_name").Immutable(),
		field.String("session_id").Immutable(),
		field.Time("timestamp").Immutable(),
		payload("event"),
		// Where the binary parts left out of event belong; null without any.
		field.JSON("blobs", []BlobRef{}).Optional().SchemaType(map[string]string{dialect.Postgres: "json"}),
	}
}

func (SessionEvent) Indexes() []ent.Index {
	return []ent.Index{index.Fields("workspace_id", "app_name", "session_id", "timestamp")}
}

// BlobRef names the SessionBlob holding the data of one part of an event.
type BlobRef struct {
	ID string `json:"id"`
	// Part is the index of the content part.
	Part int `json:"part"`
	// ResponsePart is the index within that part's function response, or nil
	// for the data of the part itself.
	ResponsePart *int `json:"response_part,omitempty"`
}

// SessionBlob is an object in S3 that holds binary data of a conversation. The
// row is written before the object and removed after it, so no object is ever
// unknown to the database.
type SessionBlob struct{ ent.Schema }

func (SessionBlob) Annotations() []schema.Annotation { return table("adk_blobs") }

func (SessionBlob) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").Immutable(), // the object's key
		field.String("workspace_id").Immutable(),
		field.String("app_name").Immutable(),
		field.String("session_id").Immutable(),
		field.Int("size").Immutable(),
		// When the object is to be deleted; null while an event refers to it.
		field.Time("delete_after").Optional().Nillable(),
	}
}

func (SessionBlob) Indexes() []ent.Index {
	return []ent.Index{
		// What the usage of storage adds up.
		index.Fields("workspace_id", "app_name", "session_id").
			Annotations(entsql.IndexWhere("delete_after IS NULL"), entsql.IncludeColumns("size")),
		index.Fields("delete_after").Annotations(entsql.IndexWhere("delete_after IS NOT NULL")),
	}
}
