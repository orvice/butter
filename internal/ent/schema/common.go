// Package schema declares the PostgreSQL tables.
//
// Conventions (BUTTER-1):
//   - Ordinary ent tables cannot have a composite primary key. Use one id
//     column plus a unique index that starts with workspace_id.
//   - Every field a query filters, sorts or enforces uniqueness on is its own
//     column. The rest of the message is kept in a payload column.
//   - Strings that queries sort by are annotated byteOrder, to match Go's order.
//   - In an index predicate, write OR rather than IN. PostgreSQL rewrites IN
//     differently each time it reads its own output back, so the migration
//     would never match the schema.
//   - A foreign key, with ON DELETE CASCADE, only from rows that mean nothing
//     without their parent, such as a workspace's members. Resources that refer
//     to each other are guarded in the services, which name what still refers.
//     Where a parent must not go before its rows, leave the cascade out.
//   - Query child rows by their foreign key, not through the parent's edge. For
//     an edge ent selects DISTINCT, which a json column does not support.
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

// byteOrder makes a string column sort by byte value, as Go compares strings,
// whatever the database's default collation is.
var byteOrder = entsql.Annotation{Collation: "C"}

func table(name string) []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: name}}
}
