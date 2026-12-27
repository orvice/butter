package postgres_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"go.orx.me/apps/butter/internal/postgres"
)

func TestJSONBReplacesOnlyNULCharacters(t *testing.T) {
	doc := map[string]any{
		"plain":            "x",
		"nul":              "a\x00b\x00",
		"key\x00":          "k",
		`text \u0000`:      `a literal \u0000, not the character`,
		`slash \` + "\x00": `\\` + "\x00",
		"other":            "tab\t quote\" é 😀 \x01",
	}
	want := map[string]any{
		"plain":              "x",
		"nul":                "a\ufffdb\ufffd",
		"key\ufffd":          "k",
		`text \u0000`:        `a literal \u0000, not the character`,
		`slash \` + "\ufffd": `\\` + "\ufffd",
		"other":              "tab\t quote\" é 😀 \x01",
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(postgres.JSONB(raw), &got); err != nil {
		t.Fatalf("no longer JSON: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
