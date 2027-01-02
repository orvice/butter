// Package transcript lays a conversation out as the rows of a list.
//
// A list makes only the rows in view, so a long reply is cut into its
// blocks, each a row of its own: as one row it would be built whole
// (egoist/mygo#1471). Making the rows parses Markdown, so it belongs on a
// background goroutine.
package transcript

import (
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/markdown/parser"
	"golang.org/x/net/html"

	"go.orx.me/apps/butter/desktop/internal/a2ui"
	"go.orx.me/apps/butter/desktop/internal/chat"
)

// Kind is what a row shows.
type Kind int

const (
	// Author names who the rows after it are from.
	Author Kind = iota
	// UserText is text as the user typed it.
	UserText
	// Markdown is one block of a reply.
	Markdown
	// Picture is a picture that the user sent.
	Picture
	// Tool is a tool call.
	Tool
	// Surface is a card or a form.
	Surface
	// Earlier is the title of the surfaces that belong to no message.
	Earlier
	// Question is an open question of the agent.
	Question
	// CardsFailed says that the cards could not be read.
	CardsFailed
	// LastRun says how the last run ended.
	LastRun
	// Running says that a run is going on.
	Running
)

// Row is one row. Which fields are set depends on its Kind.
type Row struct {
	// Key is unique in a conversation, and the same when it is read again.
	Key  string
	Kind Kind
	// User is whether an Author is the user.
	User bool
	Text string
	// Definitions are those of the links in a Markdown block, as Markdown.
	// They go before its Text, since one can be cut off in the middle.
	Definitions string
	// Images are the pictures a Markdown block links to. They are not
	// loaded: their addresses can carry what the agent knows to somebody
	// else.
	Images  []Link
	Picture chat.Image
	Tool    *chat.ToolCall
	Surface *a2ui.Surface
	LastRun *chat.LastRun
}

// Link is a picture on the web.
type Link struct{ Alt, URL string }

// Equal reports whether both rows show the same.
func (r Row) Equal(o Row) bool { return reflect.DeepEqual(r, o) }

// maxUserText is about how much of a user's text one row holds.
const maxUserText = 4000

// Rows lays c out.
func Rows(c *chat.Conversation) []Row {
	var rows []Row
	add := func(key string, r Row) {
		r.Key = key
		rows = append(rows, r)
	}
	surface := func(s a2ui.Surface) { add("surface "+s.ID, Row{Kind: Surface, Surface: &s}) }

	seen := map[string]int{}
	for _, m := range c.Messages {
		user := m.Role == chat.RoleUser
		// Not its position, which changes when a message before it that has
		// only cards is missing, because they could not be read.
		id := m.ID
		if n := seen[m.ID]; n > 0 {
			id = fmt.Sprintf("%s#%d", m.ID, n)
		}
		seen[m.ID]++
		add("message "+id, Row{Kind: Author, User: user})
		var text []Row
		for j, p := range m.Parts {
			key := fmt.Sprintf("message %s.%d", id, j)
			switch p := p.(type) {
			case chat.Text:
				if user {
					for k, piece := range pieces(string(p), maxUserText) {
						add(fmt.Sprintf("%s.%d", key, k), Row{Kind: UserText, Text: piece})
					}
					continue
				}
				for k, b := range blocks(string(p)) {
					b.Kind, b.Key = Markdown, fmt.Sprintf("%s.%d", key, k)
					text = append(text, b)
				}
			case chat.Image:
				add(key, Row{Kind: Picture, Picture: p})
			case *chat.ToolCall:
				add(key, Row{Kind: Tool, Tool: p})
			}
		}
		// The history does not tell where in a reply its tools and cards
		// were. Most often the text is the answer that comes after them, and
		// a form comes last, since the run waits for it.
		for _, s := range m.Surfaces {
			if s.Form == nil {
				surface(s)
			}
		}
		rows = append(rows, text...)
		for _, s := range m.Surfaces {
			if s.Form != nil {
				surface(s)
			}
		}
	}
	if len(c.Loose) > 0 {
		add("earlier", Row{Kind: Earlier})
		for _, s := range c.Loose {
			surface(s)
		}
	}
	for _, q := range c.Questions {
		add("question "+q.ID, Row{Kind: Question, Text: q.Text})
	}
	if c.SurfacesErr != nil {
		add("cards failed", Row{Kind: CardsFailed})
	}
	if c.LastRun != nil {
		add("last run", Row{Kind: LastRun, LastRun: c.LastRun})
	}
	if c.Running != nil {
		add("running", Row{Kind: Running})
	}
	return rows
}

// pieces cuts text after about limit bytes, at the end of a line if there
// is one. The line break at a cut is left out.
func pieces(text string, limit int) []string {
	var out []string
	for len(text) > limit {
		at := strings.LastIndexByte(text[:limit], '\n')
		next := at + 1
		if at < limit/2 {
			at = limit
			for !utf8.RuneStart(text[at]) {
				at--
			}
			next = at
		}
		out = append(out, text[:at])
		text = text[next:]
	}
	return append(out, text)
}

// blocks cuts Markdown into its blocks. Where one would not show as it does
// in the whole, as with footnotes, src stays in one piece.
func blocks(src string) []Row {
	d := parser.Parse(src)
	var out []Row
	var tops []int // the block of each row in d
	var definitions strings.Builder
	at := 0
	for i := range d.Children(0) {
		b := d.Block(i)
		// Whole lines: a block starts after its indentation, and the end of
		// a table can lie before its last "|".
		start := max(at, strings.LastIndexByte(src[:b.Start], '\n')+1)
		end := len(src)
		if n := strings.IndexByte(src[b.End:], '\n'); n >= 0 {
			end = b.End + n
		}
		// What no block holds is blank lines, definitions, and lines that
		// belong to the block before, as the one under a heading.
		rest, between := ownLines(src[at:start])
		if len(out) > 0 {
			out[len(out)-1].Text += rest
		} else if rest != "" {
			start = at
		}
		definitions.WriteString(between)
		out, tops = append(out, Row{Text: src[start:end], Images: images(d, i)}), append(tops, i)
		at = end
	}
	if len(out) == 0 {
		return []Row{{Text: src}}
	}
	rest, between := ownLines(src[at:])
	out[len(out)-1].Text += rest
	definitions.WriteString(between)

	defs := strings.TrimSpace(definitions.String())
	for i := range out {
		if defs != "" && strings.Contains(out[i].Text, "[") {
			out[i].Definitions = defs
		}
		alone := parser.Parse(out[i].Source())
		if shape(alone, 0) != "root/"+shape(d, tops[i]) {
			return []Row{{Text: src, Images: images(d, 0)}}
		}
	}
	return out
}

// Source is the Markdown to show for the row.
func (r Row) Source() string {
	if r.Definitions == "" {
		return r.Text
	}
	return r.Definitions + "\n\n" + r.Text
}

// ownLines splits what follows a block into the lines that still belong to
// it and the rest: blank lines, and definitions, which begin with "[".
func ownLines(text string) (own, rest string) {
	at := 0
	for {
		begin := at
		if begin < len(text) && text[begin] == '\n' {
			begin++ // the end of the line before
		}
		end := len(text)
		if n := strings.IndexByte(text[begin:], '\n'); n >= 0 {
			end = begin + n
		}
		if line := strings.TrimSpace(text[begin:end]); line == "" || line[0] == '[' {
			return text[:at], text[at:]
		}
		at = end
	}
}

// shape names block i of d, what it contains, and its inlines, to compare how the same text is read in two documents.
func shape(d *parser.Document, i int) string {
	var b strings.Builder
	for end := d.Block(i).Next; i < end; i++ {
		b.WriteString(d.Block(i).Kind.String())
		for _, in := range d.Inlines(i) {
			fmt.Fprintf(&b, " %d%s", in.Kind, in.Dest)
		}
		if i+1 < end {
			b.WriteByte('/')
		}
	}
	return b.String()
}

// images returns the pictures in block i of d, each address once: those of
// Markdown, and those of HTML within a text, which shows only their name.
func images(d *parser.Document, i int) []Link {
	var out []Link
	seen := map[string]bool{}
	add := func(alt, address string) {
		if address != "" && !seen[address] {
			seen[address] = true
			out = append(out, Link{Alt: alt, URL: address})
		}
	}
	for end := d.Block(i).Next; i < end; i++ {
		in := d.Inlines(i)
		for k := range in {
			switch in[k].Kind {
			case parser.Image:
				add(parser.PlainText(in[k+1:in[k].Next]), in[k].Dest)
			case parser.HTML:
				add(imageTag(in[k].Text))
			}
		}
	}
	return out
}

func imageTag(tag string) (alt, src string) {
	z := html.NewTokenizer(strings.NewReader(tag))
	if kind := z.Next(); kind != html.StartTagToken && kind != html.SelfClosingTagToken {
		return "", ""
	}
	token := z.Token()
	if token.Data != "img" {
		return "", ""
	}
	for _, a := range token.Attr {
		switch a.Key {
		case "alt":
			alt = a.Val
		case "src":
			src = a.Val
		}
	}
	return alt, src
}

// Plain is a conversation as text to copy, the replies as Markdown. It is
// made of what was said and not of the rows, which are cut for showing. The
// list cannot give it: what was never in view is not there to be selected.
func Plain(c *chat.Conversation, agent string) string {
	var b strings.Builder
	add := func(text string) {
		if text = strings.Trim(text, "\r\n"); text != "" {
			b.WriteString(text + "\n\n")
		}
	}
	for _, m := range c.Messages {
		author := agent
		if m.Role == chat.RoleUser {
			author = "我"
		}
		add("## " + author)
		for _, p := range m.Parts {
			switch p := p.(type) {
			case chat.Text:
				add(string(p))
			case chat.Image:
				add("［图片］")
			case *chat.ToolCall:
				add("［工具：" + p.Name + "］")
			}
		}
		for _, s := range m.Surfaces {
			add(s.Fallback)
		}
	}
	for _, s := range c.Loose {
		add(s.Fallback)
	}
	for _, q := range c.Questions {
		add("等待回答：" + q.Text)
	}
	return strings.TrimSpace(b.String()) + "\n"
}
