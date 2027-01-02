package a2ui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// event is the value of a CUSTOM butter.a2ui event.
func event(id string, revision, seq int, envelope string, more ...string) json.RawMessage {
	kind := "card"
	if strings.HasPrefix(id, "form") {
		kind = "form"
	}
	return json.RawMessage(fmt.Sprintf(`{"version":"v0.9.1","surfaceId":%q,"kind":%q,"revision":%d,"seq":%d,"messageId":"live","envelope":{"version":"v0.9.1",%s}%s}`,
		id, kind, revision, seq, envelope, strings.Join(more, "")))
}

const create = `"createSurface":{"catalogId":"butter-basic-v1"}`

func text(value string) string {
	return fmt.Sprintf(`"updateComponents":{"components":[{"id":"root","component":"Text","text":%s}]}`, value)
}

func data(path, value string) string {
	return fmt.Sprintf(`"updateDataModel":{"path":%q,"value":%s}`, path, value)
}

// shown is the text of each surface.
func shown(s *Store) string {
	var out []string
	for _, sf := range s.Surfaces() {
		if sf.Err != nil {
			out = append(out, sf.ID+" broken "+sf.Fallback)
			continue
		}
		out = append(out, sf.ID+" "+sf.Root.Text)
	}
	return strings.Join(out, ", ")
}

func TestARunChangesTheSurfaces(t *testing.T) {
	s, err := ParseSnapshot([]byte(`{"surfaces":[` + surface("old", `[{"id":"root","component":"Text","text":{"path":"/n"}}]`, `{"n":"one"}`) + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	before := s.Clone()
	for _, step := range []struct {
		event   json.RawMessage
		created string
		want    string
	}{
		{event("new", 1, 0, create, `,"fallback":"F"`), "new", "old one"},
		{event("new", 1, 1, text(`{"path":"/a"}`)), "", "old one, new "},
		{event("new", 1, 2, data("/", `{"a":"A"}`)), "", "old one, new A"},
		{event("new", 1, 2, data("/", `{"a":"again"}`)), "", "old one, new A"},
		{event("old", 3, 0, data("/", `{"n":"same revision as the snapshot"}`)), "", "old one, new A"},
		{event("old", 5, 0, data("/n", `"two"`)), "", "old two, new A"}, // a revision can be skipped
		{event("old", 4, 1, data("/n", `"late"`)), "", "old two, new A"},
		{event("unknown", 2, 0, data("/status", `"answered"`)), "", "old two, new A"},
		{event("new", 2, 0, `"updateComponents":{"components":[{"id":"root","component":"Script"}]}`), "", "old two, new broken F"},
		{event("new", 3, 0, text(`"fine again"`)), "", "old two, new broken F"},
		{event("old", 6, 0, `"deleteSurface":{}`), "", "new broken F"},
		{event("old", 7, 0, create), "", "new broken F"},
		{json.RawMessage(`7`), "", "new broken F"},
	} {
		if got := s.Apply(step.event); got != step.created || shown(s) != step.want {
			t.Errorf("after %s: %q, created %q; want %q, %q", step.event, shown(s), got, step.want, step.created)
		}
	}
	// A replay starts over from what there was before the run.
	if shown(before) != "old one" {
		t.Errorf("the clone changed: %q", shown(before))
	}
}

func TestAnAnsweredFormIsGone(t *testing.T) {
	form := `,"fallback":"Which?","form":{"interruptId":"i","token":"t","revision":1,"title":"Deploy","fields":[{"name":"env","label":"Env","type":"text"}]}`
	s := NewStore()
	s.Apply(event("form", 1, 0, create, form))
	s.Apply(event("form", 1, 1, text(`"x"`), form))
	s.Apply(event("form", 1, 2, data("/", `{"values":{},"status":"pending"}`), form))
	got := s.Surfaces()
	if len(got) != 1 || got[0].Err != nil || got[0].Form == nil || got[0].Form.Token != "t" {
		t.Fatalf("got %+v", got)
	}
	s.Apply(event("form", 2, 0, data("/status", `"answered"`)))
	if got := s.Surfaces(); len(got) != 0 {
		t.Errorf("still there: %+v", got)
	}
	// Only a form is answered.
	s.Apply(event("card", 1, 0, create))
	s.Apply(event("card", 1, 1, text(`"c"`)))
	s.Apply(event("card", 2, 0, data("/status", `"answered"`)))
	if shown(s) != "card c" {
		t.Errorf("got %q", shown(s))
	}
}

// put must leave the data of an earlier state alone, in lists as well.
func TestPutChangesACopy(t *testing.T) {
	var data, same any
	raw := []byte(`{"list":[{"a":1},2],"b":{"c":3}}`)
	_, _ = json.Unmarshal(raw, &data), json.Unmarshal(raw, &same)
	got, err := put(data, []string{"list", "0", "a"}, "new")
	if err != nil || !reflect.DeepEqual(data, same) {
		t.Fatalf("the data is now %v, %v", data, err)
	}
	if out, _ := json.Marshal(got); string(out) != `{"b":{"c":3},"list":[{"a":"new"},2]}` {
		t.Errorf("got %s", out)
	}
}

func TestCheckAndReadable(t *testing.T) {
	f := Form{Title: "Deploy", Fields: []Field{
		{Name: "env", Label: "Environment", Type: FieldChoice, Required: true, Options: []Option{{"p", "Production"}}},
		{Name: "why", Label: "Reason", Type: FieldText, Required: true, MaxLength: 3},
		{Name: "note", Label: "Note", Type: FieldText, MaxLength: 3},
	}}
	for _, tt := range []struct {
		field int
		value string
		want  Problem
	}{{0, "", Missing}, {0, "x", NotAnOption}, {0, "p", 0}, {1, "  ", Missing}, {1, " 中文😀 ", 0}, {1, "中文字吧", TooLong}, {2, " ", 0}} {
		if got := f.Fields[tt.field].Check(tt.value); got != tt.want {
			t.Errorf("%s = %q: %d, want %d", f.Fields[tt.field].Name, tt.value, got, tt.want)
		}
	}
	if got := f.Readable(map[string]string{"env": "p", "why": " ok "}); got != "Deploy\nEnvironment: Production\nReason: ok\nNote: —" {
		t.Errorf("got %q", got)
	}
}
