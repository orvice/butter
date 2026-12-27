package schema

import (
	"encoding/json"

	"entgo.io/ent"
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
		field.String("workspace_id").Immutable(),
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
		index.Fields("app_name", "user_id", "session_id").Unique(),
		index.Fields("app_name", "session_id"),
		index.Fields("app_name", "session_id").Unique().StorageKey("session_exclusive_holder").
			Annotations(entsql.IndexWhere("exclusive")),
		index.Fields("workspace_id", "last_update_time"),
	}
}

// SessionEvent is one event of a conversation. It belongs to the session ID,
// not to a session: everyone who holds the ID shares it.
type SessionEvent struct{ ent.Schema }

func (SessionEvent) Annotations() []schema.Annotation { return table("adk_events") }

func (SessionEvent) Fields() []ent.Field {
	return []ent.Field{
		field.String("app_name").Immutable(),
		field.String("session_id").Immutable(),
		field.Time("timestamp").Immutable(),
		payload("event"),
	}
}

func (SessionEvent) Indexes() []ent.Index {
	return []ent.Index{index.Fields("app_name", "session_id", "timestamp")}
}
