package transcript

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/markdown/parser"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
	"go.orx.me/apps/butter/desktop/internal/chat"
)

func TestRows(t *testing.T) {
	rows := new(Layout).Rows(&chat.Conversation{
		Messages: []chat.Message{
			{ID: "a", Role: chat.RoleUser, Parts: []chat.Part{chat.Text("# not a title\n- a"), chat.Image{}}},
			{ID: "b", Role: chat.RoleAssistant, Parts: []chat.Part{chat.Text("# Title\n\ntext"), &chat.ToolCall{Name: "search"}}, Surfaces: []a2ui.Surface{{ID: "f", Form: &a2ui.Form{}}, {ID: "s1"}}},
		},
		Loose:       []a2ui.Surface{{ID: "s2"}},
		Questions:   []chat.Question{{ID: "q", Text: "Which?"}},
		SurfacesErr: errors.New("x"),
		LastRun:     &chat.LastRun{},
	}, "now")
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
	if !rows[0].User || rows[3].User || rows[1].Text != "# not a title\n- a" || rows[6].Text != "# Title" || rows[11].Text != "Which?" || rows[11].ID != "q" || rows[14].Text != "now" {
		t.Errorf("rows %+v", rows)
	}
	if rows[5].Surface.ID != "s1" || rows[8].Surface.ID != "f" || rows[10].Surface.ID != "s2" {
		t.Error("the cards are mixed up")
	}
}

// A live reply is shown in the order in which it came, and its blocks keep
// their keys when the server has it with its text in one piece.
func TestALiveReply(t *testing.T) {
	line := func(rows []Row) string {
		var out []string
		for _, r := range rows {
			at := r.Key
			if r.Kind == Markdown {
				at += "=" + r.Text
			}
			out = append(out, at)
		}
		return strings.Join(out, "; ")
	}
	tool := &chat.ToolCall{ID: "c"}
	cards := []a2ui.Surface{{ID: "f", Form: &a2ui.Form{}}, {ID: "s"}, {ID: "old"}}
	live := chat.Message{ID: "h", Key: "r", Role: chat.RoleAssistant, Live: true, Surfaces: cards,
		Parts: []chat.Part{chat.Text("# A\n\nb"), tool, chat.Place("s"), chat.Text("c"), tool, chat.Place("f"), chat.Place("gone")}}
	rows := Rows(&chat.Conversation{Messages: []chat.Message{live}})
	if got, want := line(rows), "message r; surface old; message r.text.0=# A; message r.text.1=b; message r.tool.c.0; surface s; message r.text.2=c; message r.tool.c.1; surface f"; got != want {
		t.Errorf("live\n got %s\nwant %s", got, want)
	}
	stored := live
	stored.Live, stored.Parts = false, []chat.Part{chat.Text("# A\n\nb\n\nc"), tool, tool}
	if got, want := line(Rows(&chat.Conversation{Messages: []chat.Message{stored}})), "message r; message r.tool.c.0; message r.tool.c.1; surface s; surface old; message r.text.0=# A; message r.text.1=b; message r.text.2=c; surface f"; got != want {
		t.Errorf("stored\n got %s\nwant %s", got, want)
	}

	// The list keeps the row of a text that grows, and no other.
	a, b := rows[2], rows[2]
	b.Text, b.Definitions = "# A longer", "[x]: y"
	if !a.Equal(b) {
		t.Error("a growing block is made anew")
	}
	if b.Live = false; a.Equal(b) {
		t.Error("a block that grows no more is not made anew")
	}
	if b.Live, b.Images = true, []Link{{URL: "u"}}; a.Equal(b) {
		t.Error("a new picture is not shown")
	}
	if rows := Rows(&chat.Conversation{Messages: []chat.Message{{ID: "u", Unsaved: true, Live: true, Parts: []chat.Part{chat.Text("x")}}}}); rows[0].Kind != Unsaved {
		t.Errorf("rows %+v", rows)
	}
}

// sample has every kind of block, and is about as dense as a reply can be.
func sample(size int) string {
	const one = "## Title %d\n\nSome **bold** text with `code`, a [link](https://example.com) and 中文。\n\n- one\n- two\n  - deeper\n\n```go\nfunc main() {\n\n\tprintln(\"x\")\n}\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n> a quote\n> of two lines\n\n1. first\n\n   more\n2. second\n\n"
	var b strings.Builder
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, one, i)
	}
	return b.String()
}

// While a reply grows, what came before its last blocks must not move.
func TestAGrowingReplyStaysInPlace(t *testing.T) {
	src := sample(1500)
	l := new(Layout)
	var before []Row
	for end := 1; end <= len(src); end++ {
		rows := l.Rows(&chat.Conversation{Messages: []chat.Message{{ID: "m", Live: true, Parts: []chat.Part{chat.Text(src[:end])}}}}, "")
		if len(rows) < len(before)-2 {
			t.Fatalf("after %q: %d rows were %d", src[max(0, end-20):end], len(rows), len(before))
		}
		for i := range min(len(rows), len(before)) - 3 {
			if rows[i].Key != before[i].Key || rows[i].Source() != before[i].Source() {
				t.Fatalf("after %q: row %d of %d changed from %q to %q", src[max(0, end-20):end], i, len(rows), before[i].Source(), rows[i].Source())
			}
		}
		before = rows
	}
	if len(before) < 20 {
		t.Errorf("only %d rows", len(before))
	}
}

func BenchmarkAGrowingReply(b *testing.B) {
	for _, size := range []int{2 << 10, 25 << 10, 250 << 10} {
		src := sample(size)
		b.Run(fmt.Sprint(size>>10, "KB"), func(b *testing.B) {
			l := new(Layout)
			for i := 0; b.Loop(); i++ {
				l.Rows(&chat.Conversation{Messages: []chat.Message{{ID: "m", Live: true, Parts: []chat.Part{chat.Text(src[:size-i%100])}}}}, "")
			}
		})
	}
}

func texts(rows []Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Source())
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
		"links defined":   {"see [x][1]\n\nmore\n\n[1]: https://a.example", []string{"[1]: https://a.example\n\nsee [x][1]", "more"}},
		"defined first":   {"[1]: https://a.example\nsee [x][1]\n\n```\n[cut off", []string{"[1]: https://a.example\n\nsee [x][1]", "[1]: https://a.example\n\n```\n[cut off"}},
		"defined in list": {"- [x]: https://a.example\n\nsee [x]", []string{"- [x]: https://a.example\n\nsee [x]"}},
		"underlined":      {"Title\n===\n\na\n\nb\n---\nc", []string{"Title\n===", "a", "b\n---", "c"}},
		"quote":           {"> a\n>\n\nb", []string{"> a\n>", "b"}},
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
	html := blocks("a <img alt='four &amp; more' src=\"https://e.example/4.png\"> b <b>x</b> <img>")
	if g := fmt.Sprint(html[0].Images); g != "[{four & more https://e.example/4.png}]" {
		t.Errorf("HTML: %s", g)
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

// The rows of a message keep their keys when one before it is missing, and
// messages without an ID do not share one.
func TestKeysBelongToTheirMessage(t *testing.T) {
	msg := func(id string) chat.Message {
		return chat.Message{ID: id, Role: chat.RoleUser, Parts: []chat.Part{chat.Image{}}}
	}
	all := Rows(&chat.Conversation{Messages: []chat.Message{msg("a"), msg("b"), msg(""), msg("")}})
	less := Rows(&chat.Conversation{Messages: []chat.Message{msg("b")}})
	if all[3].Key != less[1].Key {
		t.Errorf("%q became %q", all[3].Key, less[1].Key)
	}
	seen := map[string]bool{}
	for _, r := range all {
		if seen[r.Key] {
			t.Errorf("%q is there twice", r.Key)
		}
		seen[r.Key] = true
	}
}

// Whatever is cut shows as it does in the whole.
func FuzzBlocks(f *testing.F) {
	for _, src := range []string{
		"---\na: 1\n---\n\ntext", "a\n---\nb", "> a\n>\n> b\n\n- x\n\n  y\n\n1. z", "[a]: x\n[b]: y 'z'\n\n[a] [b]",
		"<!-- a\n\nb", "$$\na\n\nb\n$$\nc", "\t\tcode\n\n\tmore\n\nend", "| a |\n|---|\n| [x] |\n\n[x]: y", "a[^1]\n\n[^1]: b", "a\r\n===\r\n\r\nb",
	} {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		rows := blocks(src)
		if len(rows) == 1 {
			return
		}
		got, want := "", shape(parser.Parse(src), 0)
		for _, r := range rows {
			got += strings.TrimPrefix(shape(parser.Parse(r.Source()), 0), "root")
		}
		if "root"+got != want {
			t.Errorf("%q shows\n%s\nnot\n%s", src, got, want)
		}
	})
}

// Many definitions in many blocks would be parsed over and over.
func TestManyDefinitions(t *testing.T) {
	var b strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&b, "[r%d] text\n\n[r%d]: https://example.com/%d\n\n", i, i, i)
	}
	begin := time.Now()
	if got := blocks(b.String()); len(got) != 1 || got[0].Text != b.String() {
		t.Errorf("%d rows", len(got))
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestPlainHasCardsWhereTheyCame(t *testing.T) {
	got := Plain(&chat.Conversation{Messages: []chat.Message{{Role: chat.RoleAssistant, Live: true,
		Parts:    []chat.Part{chat.Text("Here it is:"), chat.Place("s"), chat.Text("Done."), chat.Place("gone")},
		Surfaces: []a2ui.Surface{{ID: "t", Fallback: "other"}, {ID: "s", Fallback: "CARD"}}}}}, "Helper")
	if got != "## Helper\n\nHere it is:\n\nCARD\n\nDone.\n\nother\n" {
		t.Errorf("got %q", got)
	}
}

func TestPlainIsWhatWasSaid(t *testing.T) {
	long := strings.Repeat("好", 3000) + "\n" + strings.Repeat("line\n", 2000) + "end"
	reply := "See [docs][1].\n\nSecond.\n\n[1]: https://a.example"
	got := Plain(&chat.Conversation{Messages: []chat.Message{
		{Role: chat.RoleUser, Parts: []chat.Part{chat.Text(long), chat.Image{}}},
		{Role: chat.RoleAssistant, Parts: []chat.Part{chat.Text(reply), &chat.ToolCall{Name: "search"}}, Surfaces: []a2ui.Surface{{Fallback: "A card"}}},
	}}, "Helper")
	if want := "## 我\n\n" + long + "\n\n［图片］\n\n## Helper\n\n" + reply + "\n\n［工具：search］\n\nA card\n"; got != want {
		t.Errorf("got %q", got)
	}
}
