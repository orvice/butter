package mongo

import (
	"reflect"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestStateKeyEscapingRoundTrips(t *testing.T) {
	for _, key := range []string{
		"plain",
		"tool_search:discovered:agent:docs.search",
		"a.b.c",
		".leading",
		"trailing.",
		"100%",
		"%2E",
		"%252E",
		"tool_search:discovered:a%2Fb:x.y",
		"",
	} {
		field := encodeStateKey(key)
		if strings.Contains(field, ".") {
			t.Errorf("encodeStateKey(%q) = %q still holds a dot", key, field)
		}
		if got := decodeStateKey(field); got != key {
			t.Errorf("decodeStateKey(encodeStateKey(%q)) = %q", key, got)
		}
	}
}

// A key without a dot or a percent sign is stored under itself, so documents
// written before the escaping read back the same.
func TestStateKeyWithoutSpecialCharactersIsUnchanged(t *testing.T) {
	for _, key := range []string{"title", "butter:a2ui:surface", "pibox:agent-1", "temp:x"} {
		if got := encodeStateKey(key); got != key {
			t.Errorf("encodeStateKey(%q) = %q", key, got)
		}
	}
}

// TestStateDocumentRoundTrip is the stored form of a state through BSON: flat
// fields, no nesting, and the original keys and integer type after decoding.
func TestStateDocumentRoundTrip(t *testing.T) {
	state := map[string]any{
		"tool_search:discovered:agent:docs.search": 0,
		"tool_search:discovered:agent:docs":        1,
		"note":                                     "x",
	}
	raw, err := bson.Marshal(sessionDoc{SessionID: "s", State: encodeState(state)})
	if err != nil {
		t.Fatal(err)
	}
	var doc sessionDoc
	if err := bson.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for field, v := range doc.State {
		if _, nested := v.(bson.D); nested {
			t.Errorf("state field %q came back nested: %v", field, v)
		}
	}
	got := decodeState(doc.State)
	if len(got) != len(state) {
		t.Fatalf("decoded %d keys, want %d: %v", len(got), len(state), got)
	}
	want := map[string]any{
		"tool_search:discovered:agent:docs.search": int64(0),
		"tool_search:discovered:agent:docs":        int64(1),
		"note":                                     "x",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("state[%q] = %#v (%T), want %#v", k, got[k], got[k], v)
		}
	}
}

// Readers of session state, such as the box session bindings, get plain maps
// and slices however deep a value is nested.
func TestNestedStateDecodesToPlainValues(t *testing.T) {
	state := map[string]any{"pibox:agent": map[string]any{
		"pi_session_id": "pi-1",
		"list":          []any{1, map[string]any{"a.b": "x"}},
	}}
	raw, err := bson.Marshal(sessionDoc{SessionID: "s", State: encodeState(state)})
	if err != nil {
		t.Fatal(err)
	}
	var doc sessionDoc
	if err := bson.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"pibox:agent": map[string]any{
		"pi_session_id": "pi-1",
		"list":          []any{int64(1), map[string]any{"a.b": "x"}},
	}}
	if got := decodeState(doc.State); !reflect.DeepEqual(got, want) {
		t.Fatalf("state = %#v\nwant    %#v", got, want)
	}
}

func TestStateHelpersKeepNil(t *testing.T) {
	if encodeState(nil) != nil || decodeState(nil) != nil {
		t.Error("a nil state must stay nil")
	}
}
