package mongo

import (
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Session state lives in the document's `state` sub-document and a state delta
// is applied with `$set: {"state.<key>": value}`. MongoDB reads every dot in
// that path as a level of nesting, so a key such as
// `tool_search:discovered:agent:github.search` used to be stored as
// state["tool_search:discovered:agent:github"]["search"] and came back from a
// reload under a different key than the one that was set.
//
// Keys are therefore stored percent-escaped for the two characters that matter
// (`%` first, so the escape stays reversible, then `.`) and unescaped when a
// document is read. In memory, in ADK and in events a key is always the
// original one; only the stored field name differs. A key without `.` or `%`
// is stored exactly as before, and a document written before this change
// reads back unchanged.
var (
	stateKeyEncoder = strings.NewReplacer("%", "%25", ".", "%2E")
	stateKeyDecoder = strings.NewReplacer("%25", "%", "%2E", ".")
)

// encodeStateKey returns the field name key is stored under.
func encodeStateKey(key string) string { return stateKeyEncoder.Replace(key) }

// decodeStateKey is the inverse of encodeStateKey.
func decodeStateKey(field string) string { return stateKeyDecoder.Replace(field) }

// encodeState returns a copy of state keyed by stored field name.
func encodeState(state map[string]any) map[string]any {
	if state == nil {
		return nil
	}
	out := make(map[string]any, len(state))
	for k, v := range state {
		out[encodeStateKey(k)] = v
	}
	return out
}

// decodeState returns the state a stored document represents, keyed by the
// original keys and holding the types a JSON document decodes to, so no reader
// of session state meets a BSON type.
func decodeState(stored map[string]any) map[string]any {
	if stored == nil {
		return nil
	}
	out := make(map[string]any, len(stored))
	for field, v := range stored {
		out[decodeStateKey(field)] = plainValue(v)
	}
	return out
}

// plainValue replaces the driver's document and array types with maps and
// slices. BSON hands a small integer back as int32, which ADK's tool-search
// discovery order does not recognize, so it is widened to int64, the type ADK
// itself accepts from a database session service. Escaping covers only a
// state's own keys; keys nested inside a value are stored as they are.
func plainValue(v any) any {
	switch v := v.(type) {
	case int32:
		return int64(v)
	case bson.D:
		m := make(map[string]any, len(v))
		for _, e := range v {
			m[e.Key] = plainValue(e.Value)
		}
		return m
	case bson.M:
		m := make(map[string]any, len(v))
		for k, e := range v {
			m[k] = plainValue(e)
		}
		return m
	case bson.A:
		a := make([]any, len(v))
		for i, e := range v {
			a[i] = plainValue(e)
		}
		return a
	default:
		return v
	}
}
