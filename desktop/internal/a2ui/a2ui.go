// Package a2ui reads the surfaces of a conversation: the result cards an
// agent showed and the forms it waits for (ADR-0014). It turns the messages
// that build a surface into a tree with every value filled in, which the
// window only has to draw.
//
// A surface this client cannot read has an Err and its fallback text, and
// harms no other one.
package a2ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Version is the version of A2UI that Butter speaks.
const Version = "v0.9.1"

// Limits on one surface. The server holds models to less; these protect the
// window from a server that does not.
const (
	maxNodes  = 2000
	maxDepth  = 32
	maxPoints = 24
)

// Kind is what a surface is for.
type Kind string

const (
	// KindCard is a read-only card an agent showed.
	KindCard Kind = "card"
	// KindForm is a form that waits for an answer.
	KindForm Kind = "form"
)

// Surface is one card or form.
type Surface struct {
	ID       string
	Kind     Kind
	Revision int
	// MessageID is the message that made it, as the run named it.
	MessageID string
	// Fallback is its text for a client that cannot show it.
	Fallback string
	// Form is set for a form.
	Form *Form
	// Root is the surface itself, nil when Err is set.
	Root *Node
	// Err says why it cannot be shown.
	Err error
}

// Form is the question a form answers.
type Form struct {
	InterruptID string  `json:"interruptId"`
	Title       string  `json:"title"`
	Question    string  `json:"question"`
	Fields      []Field `json:"fields"`
}

// Field is one input of a form.
type Field struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Hint     string `json:"hint"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Options  []struct {
		Value string `json:"value"`
		Label string `json:"label"`
	} `json:"options"`
}

// Node is one component of the catalog butter-basic-v1 with its values. Only
// the fields of its component are set.
type Node struct {
	// Component is the component's name, such as "Text".
	Component string
	// Text is the text of a Text or Status, the code of a CodeBlock and the
	// value of a KeyValue.
	Text string
	// Label is the label of a KeyValue, a HaloProgress or an input.
	Label string
	// Title is the title of a CodeBlock or an AnalyticsChart.
	Title    string
	Variant  string
	Tone     string
	Language string
	// Justify and Align place the children of a Row or Column.
	Justify, Align string
	// Vertical is the axis of a Divider.
	Vertical bool
	// Percent is how far a HaloProgress is, from 0 to 100.
	Percent  int
	Points   []Point
	Children []*Node
}

// Point is one value of an AnalyticsChart.
type Point struct {
	Label string
	Value float64
}

type snapshot struct {
	Surfaces []json.RawMessage `json:"surfaces"`
}

type surfaceJSON struct {
	SurfaceID string            `json:"surfaceId"`
	Kind      Kind              `json:"kind"`
	Revision  int               `json:"revision"`
	MessageID string            `json:"messageId"`
	Fallback  string            `json:"fallback"`
	Form      json.RawMessage   `json:"form"`
	Envelopes []json.RawMessage `json:"envelopes"`
}

type envelope struct {
	Version          string `json:"version"`
	UpdateComponents *struct {
		Components []map[string]any `json:"components"`
	} `json:"updateComponents"`
	UpdateDataModel *struct {
		Path  string `json:"path"`
		Value any    `json:"value"`
	} `json:"updateDataModel"`
	DeleteSurface *struct{} `json:"deleteSurface"`
}

// ParseSnapshot reads the surfaces of a UI snapshot, in its order.
func ParseSnapshot(raw []byte) ([]Surface, error) {
	var snap snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("a2ui: read the snapshot: %w", err)
	}
	var out []Surface
	for _, item := range snap.Surfaces {
		var sj surfaceJSON
		err := json.Unmarshal(item, &sj)
		if sj.SurfaceID == "" {
			continue // not even a name to show it under
		}
		s := Surface{ID: sj.SurfaceID, Kind: sj.Kind, Revision: sj.Revision, MessageID: sj.MessageID, Fallback: sj.Fallback}
		if err == nil && len(sj.Form) > 0 {
			err = json.Unmarshal(sj.Form, &s.Form)
		}
		if err == nil {
			var deleted bool
			if s.Root, deleted, err = build(sj.Envelopes); deleted {
				continue
			}
		}
		if err != nil {
			s.Root, s.Err = nil, fmt.Errorf("a2ui: surface %s: %w", sj.SurfaceID, err)
		}
		out = append(out, s)
	}
	return out, nil
}

// build plays a surface's messages and resolves what they leave.
func build(envelopes []json.RawMessage) (root *Node, deleted bool, err error) {
	b := builder{components: map[string]map[string]any{}, nodes: maxNodes}
	for _, raw := range envelopes {
		var env envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, false, err
		}
		if env.Version != Version {
			return nil, false, fmt.Errorf("version %q is not supported", env.Version)
		}
		switch {
		case env.UpdateComponents != nil:
			deleted = false
			for _, c := range env.UpdateComponents.Components {
				if id, _ := c["id"].(string); id != "" {
					b.components[id] = c
				}
			}
		case env.UpdateDataModel != nil:
			if b.data, err = put(b.data, pointer(env.UpdateDataModel.Path), env.UpdateDataModel.Value); err != nil {
				return nil, false, err
			}
		case env.DeleteSurface != nil:
			deleted = true
			b.components, b.data = map[string]map[string]any{}, nil
		}
	}
	if deleted {
		return nil, true, nil
	}
	root, err = b.node("root", nil)
	return root, false, err
}

type builder struct {
	components map[string]map[string]any
	data       any
	// nodes is how many may still be made: a component can be the child of
	// several, so a small surface can unfold into a large tree.
	nodes int
}

// node resolves component id. path holds its ancestors.
func (b *builder) node(id string, path []string) (*Node, error) {
	c, ok := b.components[id]
	if !ok {
		return nil, fmt.Errorf("component %q is missing", id)
	}
	if slices.Contains(path, id) {
		return nil, fmt.Errorf("component %q contains itself", id)
	}
	if b.nodes--; b.nodes < 0 || len(path) >= maxDepth {
		return nil, errors.New("too large")
	}
	path = append(path, id)
	n := &Node{}
	n.Component, _ = c["component"].(string)
	var children []string
	switch n.Component {
	case "Row", "Column":
		n.Justify, _ = c["justify"].(string)
		n.Align, _ = c["align"].(string)
		list, _ := c["children"].([]any)
		for _, item := range list {
			child, _ := item.(string)
			children = append(children, child)
		}
	case "Card":
		child, _ := c["child"].(string)
		children = []string{child}
	case "Text":
		n.Text = b.text(c["text"])
		n.Variant, _ = c["variant"].(string)
	case "Divider":
		n.Vertical = c["axis"] == "vertical"
	case "KeyValue":
		n.Label, n.Text = b.text(c["label"]), b.text(c["value"])
	case "Status":
		n.Text = b.text(c["text"])
		n.Tone, _ = c["tone"].(string)
	case "CodeBlock":
		n.Text, n.Title = b.text(c["code"]), b.text(c["title"])
		n.Language, _ = c["language"].(string)
	case "HaloProgress":
		n.Label = b.text(c["label"])
		n.Tone, _ = c["tone"].(string)
		n.Percent = percent(b.value(c["value"]), b.value(c["max"]))
	case "AnalyticsChart":
		n.Title, n.Points = b.text(c["title"]), points(b.value(c["data"]))
	case "FluidAIWorkloads": // a fixed picture
	case "TextField", "ChoicePicker", "Button": // the inputs of a form
		n.Label = b.text(c["label"])
	default:
		return nil, fmt.Errorf("component %q is not supported", n.Component)
	}
	for _, child := range children {
		cn, err := b.node(child, path)
		if err != nil {
			return nil, err
		}
		n.Children = append(n.Children, cn)
	}
	return n, nil
}

// value is a property's value: the literal, or what {"path": …} names in
// the data model.
func (b *builder) value(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	path, ok := m["path"].(string)
	if !ok {
		return nil
	}
	cur := b.data
	for _, key := range pointer(path) {
		switch at := cur.(type) {
		case map[string]any:
			cur = at[key]
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(at) {
				return nil
			}
			cur = at[i]
		default:
			return nil
		}
	}
	return cur
}

func (b *builder) text(v any) string {
	switch v := b.value(v).(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		raw, _ := json.Marshal(v)
		return string(raw)
	}
}

func percent(value, limit any) int {
	top, _ := limit.(float64)
	if top <= 0 {
		top = 100
	}
	v, _ := value.(float64)
	return int(math.Round(min(max(v, 0), top) / top * 100))
}

func points(v any) []Point {
	list, _ := v.([]any)
	var out []Point
	for _, item := range list {
		p, _ := item.(map[string]any)
		label, _ := p["label"].(string)
		value, ok := p["value"].(float64)
		if label == "" || !ok {
			continue
		}
		if out = append(out, Point{Label: label, Value: value}); len(out) == maxPoints {
			break
		}
	}
	return out
}

// pointer splits a JSON Pointer; "" and "/" name the whole model.
func pointer(path string) []string {
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		return nil
	}
	keys := strings.Split(path, "/")
	for i, k := range keys {
		keys[i] = strings.ReplaceAll(strings.ReplaceAll(k, "~1", "/"), "~0", "~")
	}
	return keys
}

// put returns data with value at keys, making the objects on the way.
func put(data any, keys []string, value any) (any, error) {
	if len(keys) == 0 {
		return value, nil
	}
	switch at := data.(type) {
	case []any:
		i, err := strconv.Atoi(keys[0])
		if err != nil || i < 0 || i >= len(at) {
			return nil, fmt.Errorf("the data has no item %q", keys[0])
		}
		if at[i], err = put(at[i], keys[1:], value); err != nil {
			return nil, err
		}
		return at, nil
	case map[string]any:
		v, err := put(at[keys[0]], keys[1:], value)
		if err != nil {
			return nil, err
		}
		at[keys[0]] = v
		return at, nil
	case nil:
		return put(map[string]any{}, keys, value)
	default:
		return nil, fmt.Errorf("the data at %q is not an object", keys[0])
	}
}
