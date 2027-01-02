package transcript

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
	"go.orx.me/apps/butter/desktop/internal/chat"
)

func TestRows(t *testing.T) {
	rows := Rows(&chat.Conversation{
		Messages: []chat.Message{
			{Role: chat.RoleUser, Parts: []chat.Part{chat.Text("# not a title\n- a"), chat.Image{}}},
			{Role: chat.RoleAssistant, Parts: []chat.Part{chat.Text("# Title\n\ntext"), &chat.ToolCall{Name: "search"}}, Surfaces: []a2ui.Surface{{ID: "f", Form: &a2ui.Form{}}, {ID: "s1"}}},
		},
		Loose:       []a2ui.Surface{{ID: "s2"}},
		Questions:   []chat.Question{{ID: "q", Text: "Which?"}},
		SurfacesErr: errors.New("x"),
		LastRun:     &chat.LastRun{},
		Running:     &chat.Run{},
	})
	var kinds []Kind
	keys := map[string]bool{}
	for _, r := range rows {
		kinds = append(kinds, r.Kind)
		if r.Key == "" || keys[r.Key] {
			t.Errorf("key %q is not unique", r.Key)
		}
		keys[r.Key] = true
	}
	want := []Kind{Author, UserText, Picture, Author, Tool, Surface, Markdown, Markdown, Surface, Earlier, Surface, Question, CardsFailed, LastRun, Running}
	if !slices.Equal(kinds, want) {
		t.Errorf("rows %v, want %v", kinds, want)
	}
	if !rows[0].User || rows[3].User || rows[1].Text != "# not a title\n- a" || rows[6].Text != "# Title" || rows[11].Text != "Which?" {
		t.Errorf("rows %+v", rows)
	}
	if rows[5].Surface.ID != "s1" || rows[8].Surface.ID != "f" || rows[10].Surface.ID != "s2" {
		t.Error("the cards are mixed up")
	}
}

func texts(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Text)
	}
	return out
}

func TestBlocks(t *testing.T) {
	for name, tt := range map[string]struct {
		src  string
		want []string
	}{
		"paragraphs":      {"a\nb\n\nc", []string{"a\nb", "c"}},
		"code":            {"a\n\n```go\nx\n\ny\n```\nb", []string{"a", "```go\nx\n\ny\n```", "b"}},
		"indented code":   {"a\n\n    x\n      y\n\nb", []string{"a", "    x\n      y", "b"}},
		"table":           {"| a | b |\n|---|---|\n| 1 | 2 |\n\nend", []string{"| a | b |\n|---|---|\n| 1 | 2 |", "end"}},
		"list":            {"3. a\n\n   b\n4. c\n\nend", []string{"3. a\n\n   b\n4. c", "end"}},
		"nothing between": {"# a\ntext\n> q", []string{"# a", "text", "> q"}},
		"links defined":   {"see [x][1]\n\nmore\n\n[1]: https://a.example", []string{"see [x][1]\n\n[1]: https://a.example", "more\n\n[1]: https://a.example"}},
		"footnotes":       {"a[^1]\n\nb\n\n[^1]: note", []string{"a[^1]\n\nb\n\n[^1]: note"}},
		"empty":           {"", []string{""}},
		"only blank":      {"\n\n", []string{"\n\n"}},
		"CRLF":            {"a\r\n\r\nb\r\n", []string{"a\r", "b\r"}},
	} {
		if got := texts(blocks(tt.src)); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

// No text gets lost where a reply is cut.
func TestBlocksKeepEverything(t *testing.T) {
	src := "# T\n\npara *a*\n\n- x\n  - y\n\n```\ncode\n```\n\n| a |\n|---|\n| 1 |\n\n<div>\nraw\n</div>\n\n> q\n\n1. one\n2. two\n\n---\n\nlast"
	joined := strings.Join(texts(blocks(src)), "\n\n")
	if joined != src {
		t.Errorf("got\n%s", joined)
	}
}

func TestImagesAreNamedAndNotLoaded(t *testing.T) {
	rows := blocks("![one](https://e.example/1.png?d=secret)\n\ntext ![two][r] and ![two again][r]\n\n- a\n- ![three](https://e.example/3.png)\n\nnone\n\n[r]: http://e.example/2.png")
	var got []string
	for _, r := range rows {
		got = append(got, fmt.Sprint(r.Images))
	}
	want := []string{"[{one https://e.example/1.png?d=secret}]", "[{two http://e.example/2.png}]", "[{three https://e.example/3.png}]", "[]"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestPieces(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want []string
	}{
		{"short", []string{"short"}},
		{"", []string{""}},
		{"12345\n789\nabc", []string{"12345\n789", "abc"}},
		{"1\n3456789abc", []string{"1\n3456789a", "bc"}},
		{"好好好好好", []string{"好好好", "好好"}},
	} {
		got := pieces(tt.in, 10)
		if !slices.Equal(got, tt.want) {
			t.Errorf("%q: %q", tt.in, got)
		}
		if joined := strings.Join(got, ""); strings.ReplaceAll(joined, "\n", "") != strings.ReplaceAll(tt.in, "\n", "") {
			t.Errorf("%q became %q", tt.in, got)
		}
	}
}

func TestEqual(t *testing.T) {
	c := func(result string) *chat.Conversation {
		return &chat.Conversation{Messages: []chat.Message{{Role: chat.RoleAssistant, Parts: []chat.Part{&chat.ToolCall{Name: "a", Result: result}}}}}
	}
	if a, b := Rows(c("1")), Rows(c("1")); !a[1].Equal(b[1]) {
		t.Error("the same conversation read twice is made anew")
	}
	if a, b := Rows(c("1")), Rows(c("2")); a[1].Equal(b[1]) {
		t.Error("a new result is not seen")
	}
}
