// Package memory implements sessionstore.Store in process memory, for the
// memory storage backend and tests. Everything is stored encoded, so a caller
// never shares a map or an event with the store, and values come back as they
// would from a JSON column.
package memory

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/session"

	"go.orx.me/apps/butter/internal/runtime/sessionshare"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/workspace"
)

// conversation keys events, which every holder of a session ID shares.
type conversation struct{ appName, sessionID string }

type sessionKey struct {
	conversation
	userID string
}

type sessionRow struct {
	record    sessionstore.Record // State is unset; state holds it encoded
	state     map[string]json.RawMessage
	exclusive bool
}

type eventRow struct {
	encoded   json.RawMessage
	timestamp time.Time
}

// Store implements sessionstore.Store.
type Store struct {
	mu       sync.RWMutex
	sessions map[sessionKey]*sessionRow
	events   map[conversation][]eventRow // oldest first
}

var _ sessionstore.Store = (*Store)(nil)

func New() *Store {
	return &Store{sessions: map[sessionKey]*sessionRow{}, events: map[conversation][]eventRow{}}
}

func keyOf(appName, userID, sessionID string) sessionKey {
	return sessionKey{conversation{appName, sessionID}, userID}
}

func (k sessionKey) notFound() error {
	return fmt.Errorf("%w: %s/%s/%s", sessionstore.ErrSessionNotFound, k.appName, k.userID, k.sessionID)
}

func (s *Store) Create(ctx context.Context, req *session.CreateRequest) (*session.CreateResponse, error) {
	id := req.SessionID
	if id == "" {
		id = uuid.NewString()
	}
	state, err := encodeState(req.State)
	if err != nil {
		return nil, err
	}
	wsID, _ := workspace.FromContext(ctx)
	shared := sessionshare.Allowed(ctx)
	key := keyOf(req.AppName, req.UserID, id)
	row := &sessionRow{
		record: sessionstore.Record{
			SessionID:      id,
			AppName:        req.AppName,
			UserID:         req.UserID,
			LastUpdateTime: time.Now(),
			WorkspaceID:    wsID,
		},
		state:     state,
		exclusive: !shared,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[key]; ok {
		return nil, fmt.Errorf("session already exists: %s/%s/%s", req.AppName, req.UserID, id)
	}
	for other, held := range s.sessions {
		if other.conversation == key.conversation && (!shared || held.exclusive) {
			return nil, fmt.Errorf("%w: %s/%s", sessionshare.ErrIDTaken, req.AppName, id)
		}
	}
	s.sessions[key] = row
	sess, err := row.load(nil)
	if err != nil {
		return nil, err
	}
	return &session.CreateResponse{Session: sess}, nil
}

func (s *Store) Get(_ context.Context, req *session.GetRequest) (*session.GetResponse, error) {
	key := keyOf(req.AppName, req.UserID, req.SessionID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	row, ok := s.sessions[key]
	if !ok {
		return nil, key.notFound()
	}
	rows := s.events[key.conversation]
	if !req.After.IsZero() {
		first := slices.IndexFunc(rows, func(e eventRow) bool { return !e.timestamp.Before(req.After) })
		if first < 0 {
			first = len(rows)
		}
		rows = rows[first:]
	}
	if n := req.NumRecentEvents; n > 0 && len(rows) > n {
		rows = rows[len(rows)-n:]
	}
	events := make([]*session.Event, 0, len(rows))
	for _, e := range rows {
		evt := &session.Event{}
		if err := json.Unmarshal(e.encoded, evt); err != nil {
			return nil, fmt.Errorf("decoding event: %w", err)
		}
		// The JSON form carries a coarser or differently zoned time.
		evt.Timestamp = e.timestamp
		events = append(events, evt)
	}
	sess, err := row.load(events)
	if err != nil {
		return nil, err
	}
	return &session.GetResponse{Session: sess}, nil
}

func (s *Store) List(_ context.Context, req *session.ListRequest) (*session.ListResponse, error) {
	sessions, err := s.list(func(r *sessionstore.Record) bool {
		return (req.AppName == "" || r.AppName == req.AppName) && (req.UserID == "" || r.UserID == req.UserID)
	})
	if err != nil {
		return nil, err
	}
	return &session.ListResponse{Sessions: sessions}, nil
}

func (s *Store) ListByWorkspace(_ context.Context, workspaceID, userID, appName string) ([]session.Session, error) {
	return s.list(func(r *sessionstore.Record) bool {
		return r.WorkspaceID == workspaceID && (userID == "" || r.UserID == userID) && (appName == "" || r.AppName == appName)
	})
}

// list returns the matching sessions without events, newest first.
func (s *Store) list(match func(*sessionstore.Record) bool) ([]session.Session, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []session.Session{}
	for _, row := range s.sessions {
		if !match(&row.record) {
			continue
		}
		sess, err := row.load(nil)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	slices.SortFunc(out, func(a, b session.Session) int {
		return cmp.Or(b.LastUpdateTime().Compare(a.LastUpdateTime()), strings.Compare(a.ID(), b.ID()), strings.Compare(a.UserID(), b.UserID()))
	})
	return out, nil
}

func (s *Store) Delete(_ context.Context, req *session.DeleteRequest) error {
	key := keyOf(req.AppName, req.UserID, req.SessionID)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, key)
	delete(s.events, key.conversation)
	return nil
}

func (s *Store) DeleteConversation(_ context.Context, appName, sessionID string) error {
	conv := conversation{appName, sessionID}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.sessions {
		if key.conversation == conv {
			delete(s.sessions, key)
		}
	}
	delete(s.events, conv)
	return nil
}

func (s *Store) AppendEvent(_ context.Context, sess session.Session, evt *session.Event) error {
	now := time.Now()
	if evt.Timestamp.IsZero() {
		evt.Timestamp = now
	}
	if evt.ID == "" {
		evt.ID = uuid.NewString()
	}
	encoded, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("encoding event: %w", err)
	}
	delta, err := encodeState(evt.Actions.StateDelta)
	if err != nil {
		return err
	}
	key := keyOf(sess.AppName(), sess.UserID(), sess.ID())

	s.mu.Lock()
	rows := s.events[key.conversation]
	at := len(rows)
	for at > 0 && rows[at-1].timestamp.After(evt.Timestamp) {
		at--
	}
	s.events[key.conversation] = slices.Insert(slices.Clone(rows), at, eventRow{encoded: encoded, timestamp: evt.Timestamp})
	if row, ok := s.sessions[key]; ok {
		for k, v := range delta {
			row.state[k] = v
		}
		row.record.LastUpdateTime = now
	}
	s.mu.Unlock()

	sessionstore.ApplyEvent(sess, evt, now)
	return nil
}

func (s *Store) CountSessions(context.Context) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return int64(len(s.sessions)), nil
}

func (s *Store) SetSessionTitle(_ context.Context, appName, userID, sessionID, title string) (sessionstore.Record, error) {
	record, _, err := s.update(appName, userID, sessionID, func(row *sessionRow) bool {
		row.record.Title = title
		return true
	})
	return record, err
}

func (s *Store) SetSessionTitleIfEmpty(_ context.Context, appName, userID, sessionID, title string) (sessionstore.Record, bool, error) {
	return s.update(appName, userID, sessionID, func(row *sessionRow) bool {
		legacy, ok := row.state["title"]
		if row.record.Title != "" || (ok && string(legacy) != "null" && string(legacy) != `""`) {
			return false
		}
		row.record.Title = title
		return true
	})
}

func (s *Store) MarkRead(_ context.Context, appName, userID, sessionID string, readAt time.Time) (sessionstore.Record, error) {
	record, _, err := s.update(appName, userID, sessionID, func(row *sessionRow) bool {
		row.record.LastReadAt = &readAt
		return true
	})
	return record, err
}

func (s *Store) GetWorkspaceID(_ context.Context, appName, userID, sessionID string) (string, error) {
	key := keyOf(appName, userID, sessionID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	row, ok := s.sessions[key]
	if !ok {
		return "", key.notFound()
	}
	return row.record.WorkspaceID, nil
}

// update runs change on a session under the write lock and returns the record
// as it is afterwards, with what change reported.
func (s *Store) update(appName, userID, sessionID string, change func(*sessionRow) bool) (sessionstore.Record, bool, error) {
	key := keyOf(appName, userID, sessionID)
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.sessions[key]
	if !ok {
		return sessionstore.Record{}, false, key.notFound()
	}
	changed := change(row)
	record, err := row.decoded()
	return record, changed, err
}

func (r *sessionRow) decoded() (sessionstore.Record, error) {
	record := r.record
	record.State = make(map[string]any, len(r.state))
	for k, raw := range r.state {
		v, err := decodeValue(raw)
		if err != nil {
			return sessionstore.Record{}, fmt.Errorf("decoding state %q: %w", k, err)
		}
		record.State[k] = v
	}
	if r.record.LastReadAt != nil {
		at := *r.record.LastReadAt
		record.LastReadAt = &at
	}
	return record, nil
}

func (r *sessionRow) load(events []*session.Event) (*sessionstore.Session, error) {
	record, err := r.decoded()
	if err != nil {
		return nil, err
	}
	return sessionstore.NewSession(record, events), nil
}

func encodeState(state map[string]any) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(state))
	for k, v := range state {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("encoding state %q: %w", k, err)
		}
		out[k] = raw
	}
	return out, nil
}

// decodeValue decodes a JSON value, keeping whole numbers as int64 like the
// MongoDB store does.
func decodeValue(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return plainNumbers(v), nil
}

func plainNumbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		f, _ := v.Float64()
		return f
	case map[string]any:
		for k, e := range v {
			v[k] = plainNumbers(e)
		}
	case []any:
		for i, e := range v {
			v[i] = plainNumbers(e)
		}
	}
	return v
}
