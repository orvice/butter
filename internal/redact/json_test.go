package redact

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestJSON(t *testing.T) {
	for _, tt := range []struct{ name, in, want string }{
		{"plain values stay", `{ "query": "select 1", "n": 12345678901234567890, "ok": true, "none": null, "list": [1, "a"] }`, `{"query":"select 1","n":12345678901234567890,"ok":true,"none":null,"list":[1,"a"]}`},
		{"a password", `{"user":"bob","password":"hunter2"}`, `{"user":"bob","password":"[REDACTED]"}`},
		{"however it is spelled", `{"apiKey":"a","X-Api-Key":"b","access_token":"c","clientSecret":"d","Authorization":"e"}`, `{"apiKey":"[REDACTED]","X-Api-Key":"[REDACTED]","access_token":"[REDACTED]","clientSecret":"[REDACTED]","Authorization":"[REDACTED]"}`},
		{"whatever it holds", `{"credentials":{"a":["b"]},"password":1234,"z":1}`, `{"credentials":"[REDACTED]","password":"[REDACTED]","z":1}`},
		{"deep down", `{"a":[{"b":{"token":"x"}}]}`, `{"a":[{"b":{"token":"[REDACTED]"}}]}`},
		{"a count of tokens stays", `{"max_tokens":100}`, `{"max_tokens":100}`},
		{"a known shape anywhere", `{"text":"use ghp_abcdefghijklmnopqrstuvwxyz0123456789 please"}`, `{"text":"use [REDACTED] please"}`},
		{"JSON in a string", `{"body":"{\"password\":\"hunter2\",\"a\":1}"}`, `{"body":"{\"password\":\"[REDACTED]\",\"a\":1}"}`},
		{"a field called pass", `{"pass":"hunter2","passage":"x"}`, `{"pass":"[REDACTED]","passage":"x"}`},
		{"JSON in a command", `{"cmd":"curl -d '{\"password\":\"hunter2\"}' x"}`, `{"cmd":"curl -d '{\"password\":[REDACTED]}' x"}`},
		{"lines of JSON", `{"body":"{\"password\":\"hunter2\"}\n{\"password\":\"hunter3\"}"}`, `{"body":"{\"password\":[REDACTED]}\n{\"password\":[REDACTED]}"}`},
		{"JSON in a string with a repeated name", `{"body":"{\"a\":{\"password\":\"hunter2\"},\"b\":1,\"b\":2}"}`, `{"body":"{\"a\":{\"password\":\"[REDACTED]\"},\"b\":1,\"b\":2}"}`},
		{"a repeated name", `{"password":"a","password":"b"}`, `{"password":"[REDACTED]","password":"[REDACTED]"}`},
		{"not JSON", `password=hunter2`, `[NOT JSON]`},
		{"unfinished JSON", `{"password":"hunter2"`, `[NOT JSON]`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, cut := JSON([]byte(tt.in), 4096); got != tt.want || cut {
				t.Errorf("JSON = %s, %v\nwant   %s", got, cut, tt.want)
			}
		})
	}
}

func TestJSONIsCut(t *testing.T) {
	long := `{"text":"` + strings.Repeat("字", 5000) + `","password":"hunter2"}`
	got, cut := JSON([]byte(long), 4096)
	if !cut || len(got) > 4096 || len(got) < 4090 || !utf8.ValidString(got) {
		t.Errorf("cut = %v, %d bytes, valid = %v", cut, len(got), utf8.ValidString(got))
	}
	// A secret at the edge goes before the text is cut.
	edge := `{"a":"` + strings.Repeat("x", 4070) + `","password":"hunter2hunter2hunter2"}`
	if got, _ := JSON([]byte(edge), 4096); strings.Contains(got, "hunter") {
		t.Errorf("a cut secret is left: %s", got[4060:])
	}
}

// Searching megabytes for secrets takes seconds, so only what may be kept is.
func TestLongStringsAreCutBeforeTheyAreSearched(t *testing.T) {
	key := "-----BEGIN PRIVATE KEY-----" + strings.Repeat("hunter2", 20_000) + "-----END PRIVATE KEY-----"
	for name, text := range map[string]string{"words": strings.Repeat("a b ", 1<<20), "one word": strings.Repeat("x", 4<<20), "a key": key} {
		if got := (&writer{limit: 4096}).clean(text, 0); len(got) > 4096+slack || strings.Contains(got, "hunter2") {
			t.Errorf("%s: %d bytes of %d are left", name, len(got), len(text))
		}
		if got, _ := JSON([]byte(`{"text":"`+text+`"}`), 4096); len(got) > 4096 || strings.Contains(got, "hunter2") {
			t.Errorf("%s: %d bytes", name, len(got))
		}
	}
}
