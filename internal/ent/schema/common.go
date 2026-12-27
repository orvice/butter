// Package schema declares the PostgreSQL tables.
//
// Conventions (BUTTER-1):
//   - Ordinary ent tables cannot have a composite primary key. Use one id
//     column plus a unique index that starts with workspace_id.
//   - Every field a query filters, sorts or enforces uniqueness on is its own
//     column. The rest of the message is kept in a payload column.
//   - Strings that queries sort by use sortedString, so the order matches Go's.
package schema

import (
	"encoding/json"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
)

// payload is a JSON document that is stored and returned, never queried. It is
// a json column, not jsonb: jsonb refuses the \u0000 escape, which tool output
// and user text can contain.
func payload(name string) ent.Field {
	return field.JSON(name, json.RawMessage{}).
		SchemaType(map[string]string{dialect.Postgres: "json"})
}

// sortedString is a string column ordered by byte value, as Go compares
// strings, whatever the database's default collation is.
func sortedString(name string) ent.Field {
	return field.String(name).Annotations(entsql.Annotation{Collation: "C"})
}

func table(name string) []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: name}}
}
