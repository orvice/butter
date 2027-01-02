package a2ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// surface is a snapshot's card with these components and data.
func surface(id, components, data string) string {
	env := fmt.Sprintf(`{"version":"v0.9.1","createSurface":{"surfaceId":%q,"catalogId":"butter-basic-v1"}},
		{"version":"v0.9.1","updateComponents":{"surfaceId":%q,"components":%s}}`, id, id, components)
	if data != "" {
		env += fmt.Sprintf(`,{"version":"v0.9.1","updateDataModel":{"surfaceId":%q,"path":"/","value":%s}}`, id, data)
	}
	return fmt.Sprintf(`{"surfaceId":%q,"kind":"card","revision":3,"messageId":"m1","fallback":"as text","envelopes":[%s]}`, id, env)
}

func parse(t *testing.T, surfaces ...string) []Surface {
	t.Helper()
	got, err := ParseSnapshot([]byte(`{"version":"v0.9.1","surfaces":[` + strings.Join(surfaces, ",") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	return got.Surfaces()
}

func TestEveryComponentAndBoundValues(t *testing.T) {
	got := parse(t, surface("s1", `[
		{"id":"root","component":"Card","child":"col"},
		{"id":"col","component":"Column","align":"stretch","children":["t","r","d","c","h","a","f"]},
		{"id":"t","component":"Text","variant":"h2","text":{"path":"/title"}},
		{"id":"r","component":"Row","justify":"spaceBetween","children":["k","s"]},
		{"id":"k","component":"KeyValue","label":"Count","value":{"path":"/items/1/n~1a"}},
		{"id":"s","component":"Status","tone":"success","text":"ok"},
		{"id":"d","component":"Divider","axis":"vertical"},
		{"id":"c","component":"CodeBlock","language":"go","title":"main.go","code":"package main"},
		{"id":"h","component":"HaloProgress","value":{"path":"/done"},"max":8,"label":"Done"},
		{"id":"a","component":"AnalyticsChart","title":"Trend","data":[{"label":"Mon","value":1.5},{"label":"","value":2},{"label":"Tue"}]},
		{"id":"f","component":"FluidAIWorkloads"}
	]`, `{"title":"你好","items":[{},{"n/a":42}],"done":2}`))
	if len(got) != 1 || got[0].Err != nil {
		t.Fatalf("got %+v", got)
	}
	s := got[0]
	if s.ID != "s1" || s.Kind != KindCard || s.Revision != 3 || s.MessageID != "m1" || s.Fallback != "as text" {
		t.Errorf("surface %+v", s)
	}
	raw, _ := json.Marshal(s.Root.Children[0].Children)
	for _, want := range []string{
		`"Text":"你好","Label":"","Title":"","Variant":"h2"`, `"Text":"42","Label":"Count"`, `"Text":"ok"`, `"Tone":"success"`,
		`"Vertical":true`, `"Title":"main.go"`, `"Language":"go"`, `"Percent":25`, `"Points":[{"Label":"Mon","Value":1.5}]`, `"Justify":"spaceBetween"`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s is missing in %s", want, raw)
		}
	}
}

func TestUpdatesReplaceWhatWasThere(t *testing.T) {
	got := parse(t, `{"surfaceId":"s","kind":"card","envelopes":[
		{"version":"v0.9.1","updateComponents":{"components":[{"id":"root","component":"Text","text":"old"}]}},
		{"version":"v0.9.1","updateDataModel":{"path":"/a/b","value":"deep"}},
		{"version":"v0.9.1","updateComponents":{"components":[{"id":"root","component":"Text","text":{"path":"/a/b"}}]}}]}`)
	if got[0].Err != nil || got[0].Root.Text != "deep" {
		t.Errorf("got %+v", got[0])
	}
	if got := parse(t, `{"surfaceId":"s","kind":"card","envelopes":[
		{"version":"v0.9.1","updateComponents":{"components":[{"id":"root","component":"Text","text":"x"}]}},
		{"version":"v0.9.1","deleteSurface":{"surfaceId":"s"}}]}`); len(got) != 0 {
		t.Errorf("a deleted surface is there: %+v", got)
	}
}

// What is wrong with one surface leaves it its fallback, and the others
// alone.
func TestABrokenSurfaceStaysAlone(t *testing.T) {
	deep := `[{"id":"root","component":"Card","child":"c0"}`
	wide := `[{"id":"root","component":"Column","children":["c0","c0","c0","c0"]}`
	for i := range 40 {
		deep += fmt.Sprintf(`,{"id":"c%d","component":"Card","child":"c%d"}`, i, i+1)
		if i < 12 {
			wide += fmt.Sprintf(`,{"id":"c%d","component":"Column","children":["c%d","c%d","c%d","c%d"]}`, i, i+1, i+1, i+1, i+1)
		}
	}
	broken := map[string]string{
		"unknown component": surface("x", `[{"id":"root","component":"Script","code":"1"}]`, ""),
		"no root":           surface("x", `[{"id":"a","component":"Text","text":"a"}]`, ""),
		"missing child":     surface("x", `[{"id":"root","component":"Card","child":"nope"}]`, ""),
		"a child not named": surface("x", `[{"id":"root","component":"Column","children":[{"path":"/x"}]}]`, ""),
		"contains itself":   surface("x", `[{"id":"root","component":"Card","child":"root"}]`, ""),
		"too deep":          surface("x", deep+`]`, ""),
		"too many":          surface("x", wide+`,{"id":"c12","component":"Text","text":"x"}]`, ""),
		"too much text": surface("x", `[{"id":"root","component":"Column","children":[`+strings.Repeat(`"t",`, 99)+`"t"]},{"id":"t","component":"Text","text":{"path":"/"}}]`,
			`{"a":"`+strings.Repeat("x", 20000)+`"}`),
		"another version": strings.ReplaceAll(surface("x", `[{"id":"root","component":"Text","text":"a"}]`, ""), "v0.9.1", "v2"),
		"bad envelopes":   `{"surfaceId":"x","fallback":"as text","envelopes":[1]}`,
		"bad shape":       `{"surfaceId":"x","fallback":"as text","envelopes":{}}`,
		"nothing at all":  `{"surfaceId":"x","fallback":"as text"}`,
	}
	good := surface("good", `[{"id":"root","component":"Text","text":"fine"}]`, "")
	for name, bad := range broken {
		t.Run(name, func(t *testing.T) {
			got := parse(t, bad, `7`, `{"kind":"card"}`, good)
			if len(got) != 2 {
				t.Fatalf("%d surfaces", len(got))
			}
			if got[0].Err == nil || got[0].Root != nil || got[0].Fallback != "as text" {
				t.Errorf("broken: %+v", got[0])
			}
			if got[1].Err != nil || got[1].Root.Text != "fine" {
				t.Errorf("good: %+v", got[1])
			}
		})
	}
	if _, err := ParseSnapshot([]byte("<html>")); err == nil {
		t.Error("a page was accepted as a snapshot")
	}
}

func TestForm(t *testing.T) {
	got := parse(t, `{"surfaceId":"f","kind":"form","revision":1,"fallback":"Which?","form":{"interruptId":"i1","token":"t","revision":1,
		"title":"Deploy","question":"Which?","fields":[{"name":"env","label":"Environment","type":"single_choice","required":true,"options":[{"value":"p","label":"Production"}]}]},
		"envelopes":[{"version":"v0.9.1","updateComponents":{"components":[{"id":"root","component":"Card","child":"b"},{"id":"b","component":"Button","child":"t"}]}}]}`)
	f := got[0].Form
	if got[0].Err != nil || f == nil || f.InterruptID != "i1" || f.Token != "t" || f.Revision != 1 || !f.CanFill() || f.Question != "Which?" || len(f.Fields) != 1 || f.Fields[0].Options[0].Label != "Production" {
		t.Errorf("got %+v, form %+v", got[0], f)
	}
}

func TestPercentIsClamped(t *testing.T) {
	for _, tt := range []struct {
		value, limit any
		want         int
	}{{50.0, nil, 50}, {1.0, 3.0, 33}, {-5.0, 10.0, 0}, {20.0, 10.0, 100}, {5.0, -1.0, 5}, {"x", nil, 0}, {nil, nil, 0}} {
		if got := percent(tt.value, tt.limit); got != tt.want {
			t.Errorf("%v of %v: %d", tt.value, tt.limit, got)
		}
	}
}
