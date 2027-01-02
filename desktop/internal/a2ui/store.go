package a2ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
)

// Store is the surfaces of one conversation. It begins with a snapshot, and
// the events of a run change it. It is not safe for concurrent use, but what
// Surfaces returned stays as it is.
type Store struct {
	order    []string
	surfaces map[string]*state
}

// state is one surface. It is replaced and never changed, so that clones
// can share it.
type state struct {
	// shown is what Surfaces returns.
	shown      Surface
	components map[string]map[string]any
	data       any
	// seq is the position of the last message within shown.Revision.
	seq int
	// gone is a surface that was deleted, or a form that was answered. It
	// never comes back.
	gone bool
}

// message is a surface with one of its messages, as a run sends it, or with
// all of them, as the snapshot has it.
type message struct {
	Version   string            `json:"version"`
	SurfaceID string            `json:"surfaceId"`
	Kind      Kind              `json:"kind"`
	Revision  int               `json:"revision"`
	Seq       int               `json:"seq"`
	MessageID string            `json:"messageId"`
	Fallback  string            `json:"fallback"`
	Form      json.RawMessage   `json:"form"`
	Envelope  json.RawMessage   `json:"envelope"`
	Envelopes []json.RawMessage `json:"envelopes"`
}

type envelope struct {
	Version          string    `json:"version"`
	CreateSurface    *struct{} `json:"createSurface"`
	UpdateComponents *struct {
		Components []map[string]any `json:"components"`
	} `json:"updateComponents"`
	UpdateDataModel *struct {
		Path  string `json:"path"`
		Value any    `json:"value"`
	} `json:"updateDataModel"`
	DeleteSurface *struct{} `json:"deleteSurface"`
}

// NewStore returns a store without surfaces.
func NewStore() *Store { return &Store{surfaces: map[string]*state{}} }

// ParseSnapshot reads a UI snapshot.
func ParseSnapshot(raw []byte) (*Store, error) {
	var snap struct {
		Surfaces []json.RawMessage `json:"surfaces"`
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("a2ui: read the snapshot: %w", err)
	}
	s := NewStore()
	for _, item := range snap.Surfaces {
		var m message
		err := json.Unmarshal(item, &m)
		if m.SurfaceID == "" {
			continue // not even a name to show it under
		}
		st := &state{shown: Surface{ID: m.SurfaceID, Kind: m.Kind, Revision: m.Revision, MessageID: m.MessageID, Fallback: m.Fallback}}
		if err == nil {
			err = st.setForm(m.Form)
		}
		for _, e := range m.Envelopes {
			if err == nil {
				err = st.play(e)
			}
		}
		// Nothing of this revision can be new.
		st.seq = math.MaxInt
		st.finish(err)
		if st.shown.Err == nil && !st.gone && st.shown.Root == nil {
			st.finish(errors.New("it has no root"))
		}
		s.set(m.SurfaceID, st)
	}
	return s, nil
}

// Clone returns a copy, from which a run can be played anew.
func (s *Store) Clone() *Store {
	return &Store{order: slices.Clone(s.order), surfaces: maps.Clone(s.surfaces)}
}

// Surfaces are the cards there are and the forms that are open, in the
// order in which they came.
func (s *Store) Surfaces() []Surface {
	var out []Surface
	for _, id := range s.order {
		// One without either was created only just now.
		if st := s.surfaces[id]; !st.gone && (st.shown.Root != nil || st.shown.Err != nil) {
			out = append(out, st.shown)
		}
	}
	return out
}

// Apply plays raw, the value of a CUSTOM butter.a2ui event. created names
// the surface that it makes, if it makes one.
//
// What the store has already is left out, as is a message for a surface
// that it does not have: a replay can close a form that was answered before
// the snapshot was read.
func (s *Store) Apply(raw json.RawMessage) (created string) {
	var m message
	if json.Unmarshal(raw, &m) != nil || m.SurfaceID == "" {
		return ""
	}
	var env envelope
	err := json.Unmarshal(m.Envelope, &env)
	old, known := s.surfaces[m.SurfaceID]
	switch {
	case !known && (err != nil || env.CreateSurface == nil):
		return ""
	case known && (old.gone || m.Revision < old.shown.Revision || m.Revision == old.shown.Revision && m.Seq <= old.seq):
		return ""
	}
	st := &state{shown: Surface{ID: m.SurfaceID, Kind: m.Kind, MessageID: m.MessageID}}
	if known {
		*st = *old
		st.components = maps.Clone(old.components)
	}
	st.shown.Revision, st.seq = m.Revision, m.Seq
	if m.Fallback != "" {
		st.shown.Fallback = m.Fallback
	}
	if err == nil && m.Version != Version {
		err = fmt.Errorf("version %q is not supported", m.Version)
	}
	if err == nil {
		err = st.setForm(m.Form)
	}
	if err == nil {
		err = st.play(m.Envelope)
	}
	if st.shown.Err == nil { // else what was missed stays missing
		st.finish(err)
	}
	s.set(m.SurfaceID, st)
	if known {
		return ""
	}
	return m.SurfaceID
}

// Answer closes the form of question interruptID.
func (s *Store) Answer(interruptID string) {
	for id, st := range s.surfaces {
		if f := st.shown.Form; f != nil && f.InterruptID == interruptID && !st.gone {
			answered := *st
			answered.gone = true
			s.surfaces[id] = &answered
		}
	}
}

func (s *Store) set(id string, st *state) {
	if _, ok := s.surfaces[id]; !ok {
		s.order = append(s.order, id)
	}
	s.surfaces[id] = st
}

func (st *state) setForm(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var f *Form
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("its form: %w", err)
	}
	st.shown.Form = f
	return nil
}

// play takes one message in, without building what it leaves.
func (st *state) play(raw json.RawMessage) error {
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	if env.Version != Version {
		return fmt.Errorf("version %q is not supported", env.Version)
	}
	switch {
	case env.UpdateComponents != nil:
		if st.components == nil {
			st.components = map[string]map[string]any{}
		}
		for _, c := range env.UpdateComponents.Components {
			if id, _ := c["id"].(string); id != "" {
				st.components[id] = c
			}
		}
	case env.UpdateDataModel != nil:
		if st.shown.Kind == KindForm && env.UpdateDataModel.Path == "/status" && env.UpdateDataModel.Value == "answered" {
			st.gone = true
			return nil
		}
		data, err := put(st.data, pointer(env.UpdateDataModel.Path), env.UpdateDataModel.Value)
		if err != nil {
			return err
		}
		st.data = data
	case env.DeleteSurface != nil:
		st.gone = true
	}
	return nil
}

// finish builds what Surfaces returns.
func (st *state) finish(err error) {
	st.shown.Root = nil
	if err == nil && !st.gone && len(st.components) > 0 {
		b := builder{components: st.components, data: st.data, nodes: maxNodes}
		st.shown.Root, err = b.node("root", nil)
	}
	if err != nil {
		st.shown.Root, st.shown.Err = nil, fmt.Errorf("a2ui: surface %s: %w", st.shown.ID, err)
	}
}
