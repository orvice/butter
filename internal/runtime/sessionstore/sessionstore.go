// Package sessionstore is the contract Butter's session backends share: ADK's
// session.Service plus what Butter stores beside it (titles, the owning
// workspace, read state). storetest holds every backend to it.
package sessionstore

import (
	"context"
	"errors"
	"iter"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/adk/v2/session"

	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// ErrSessionNotFound is wrapped into errors returned when a session addressed
// by app_name/user_id/session_id does not exist; callers match with errors.Is.
// It is ADK's own error, which ADK asks of every session service.
var ErrSessionNotFound = session.ErrNotFound

// ErrSeveralWorkspaces reports that a session ID names a session in more than
// one workspace, and the context says none of them.
var ErrSeveralWorkspaces = errors.New("session id is in use in several workspaces")

// Store persists sessions. Events are kept per (app_name, session_id), not per
// user, so Create refuses a session ID another user holds unless the context
// allows sharing (see sessionshare).
//
// Each workspace has session IDs of its own, and so do sessions outside of any.
// A method that takes a session's ID means the one in the context's workspace,
// or outside of any if the context has none. AppendEvent takes the session
// itself, which knows its workspace (see WorkspaceOf).
//
// An event whose images the storage of the workspace has no room for is stored with a
// note in their place, if they are from a model or a tool (see Generated). The caller's
// event and session keep them. Appending it is no error, so the run goes on.
//
// State comes back as plain maps and slices, with whole numbers as int: Context
// Guard and ADK read a number only as an int or a float64.
type Store interface {
	session.Service

	// DeleteConversation removes a session ID for everyone: its events and
	// every holder's session. Delete removes the events and one holder's.
	DeleteConversation(ctx context.Context, appName, sessionID string) error
	// CountSessions returns the number of stored sessions.
	CountSessions(ctx context.Context) (int64, error)
	// SetSessionTitle sets the title without touching LastUpdateTime, so a
	// rename does not reorder the conversation history.
	SetSessionTitle(ctx context.Context, appName, userID, sessionID, title string) (Record, error)
	// SetSessionTitleIfEmpty atomically sets the title only when it is empty
	// and state["title"], where titles used to live, is absent, null or the
	// empty string. It reports whether the title was written; otherwise the
	// record is the session as it stands.
	SetSessionTitleIfEmpty(ctx context.Context, appName, userID, sessionID, title string) (Record, bool, error)
	// MarkRead records when the owner last read the session. The caller
	// validates ownership.
	MarkRead(ctx context.Context, appName, userID, sessionID string, readAt time.Time) (Record, error)
	// ListByWorkspace returns the workspace's sessions, newest first, narrowed
	// to one user and one app when userID or appName is set.
	ListByWorkspace(ctx context.Context, workspaceID, userID, appName string) ([]session.Session, error)
	// GetWorkspaceID returns the session's workspace, empty for a session
	// created without one. For a context without a workspace it looks in all of
	// them: it prefers the session outside of any, and fails with
	// ErrSeveralWorkspaces if there are only several others.
	GetWorkspaceID(ctx context.Context, appName, userID, sessionID string) (string, error)
	// ImageStorage returns how many bytes of large images, and other binary parts,
	// the workspace's sessions hold, and the sessions within reach that hold the
	// most, limit of them at most. Those who share a session ID share its images:
	// it is listed once, for whoever within reach used it last.
	ImageStorage(ctx context.Context, workspaceID string, reach Reach, limit int) (total int64, most []*agentsv1.SessionStorage, err error)
}

// Reach narrows sessions to those one caller may read: UserID's, and those of apps
// with one of AppPrefixes. The zero value is all of them.
type Reach struct {
	UserID      string
	AppPrefixes []string
}

// All reports whether r narrows nothing.
func (r Reach) All() bool { return r.UserID == "" && len(r.AppPrefixes) == 0 }

// Has reports whether r has a session of userID in appName.
func (r Reach) Has(appName, userID string) bool {
	return r.All() || r.UserID != "" && r.UserID == userID ||
		slices.ContainsFunc(r.AppPrefixes, func(prefix string) bool { return strings.HasPrefix(appName, prefix) })
}

// Record is a stored session without its events.
type Record struct {
	SessionID      string
	AppName        string
	UserID         string
	State          map[string]any
	LastUpdateTime time.Time
	Title          string
	WorkspaceID    string
	// LastReadAt is nil for a session never marked read.
	LastReadAt *time.Time
}

// Session is the session.Session a backend hands out: a loaded copy of a
// record and its events.
type Session struct {
	record Record
	state  *state
	events *events

	mu             sync.RWMutex
	lastUpdateTime time.Time
}

var _ session.Session = (*Session)(nil)

// NewSession wraps a loaded record. It takes ownership of r.State and evts.
func NewSession(r Record, evts []*session.Event) *Session {
	if r.State == nil {
		r.State = make(map[string]any)
	}
	return &Session{
		record:         r,
		state:          &state{data: r.State},
		events:         &events{events: evts},
		lastUpdateTime: r.LastUpdateTime,
	}
}

func (s *Session) ID() string             { return s.record.SessionID }
func (s *Session) AppName() string        { return s.record.AppName }
func (s *Session) UserID() string         { return s.record.UserID }
func (s *Session) State() session.State   { return s.state }
func (s *Session) Events() session.Events { return s.events }

func (s *Session) LastUpdateTime() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastUpdateTime
}

// Title returns the Butter-owned title. Empty means unset.
func (s *Session) Title() string { return s.record.Title }

// WorkspaceID returns the owning workspace. Empty for legacy sessions.
func (s *Session) WorkspaceID() string { return s.record.WorkspaceID }

// WorkspaceOf returns the workspace that has sess: its own, whatever the
// context says, or the context's for a session that no backend handed out.
func WorkspaceOf(ctx context.Context, sess session.Session) string {
	if own, ok := sess.(*Session); ok {
		return own.WorkspaceID()
	}
	workspaceID, _ := workspace.FromContext(ctx)
	return workspaceID
}

// LastReadAt returns when the session owner last marked the session read.
// Nil means never read.
func (s *Session) LastReadAt() *time.Time { return s.record.LastReadAt }

// ApplyEvent brings the copy a caller holds up to date after a backend stored
// evt on it: the event's state delta, and for a *Session the event itself.
func ApplyEvent(sess session.Session, evt *session.Event, at time.Time) {
	for k, v := range evt.Actions.StateDelta {
		_ = sess.State().Set(k, v)
	}
	s, ok := sess.(*Session)
	if !ok {
		return
	}
	s.events.append(evt)
	s.mu.Lock()
	s.lastUpdateTime = at
	s.mu.Unlock()
}

type state struct {
	mu   sync.RWMutex
	data map[string]any
}

func (s *state) Get(key string) (any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	if !ok {
		return nil, session.ErrStateKeyNotExist
	}
	return v, nil
}

func (s *state) Set(key string, value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = value
	return nil
}

func (s *state) All() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		s.mu.RLock()
		defer s.mu.RUnlock()
		for k, v := range s.data {
			if !yield(k, v) {
				return
			}
		}
	}
}

type events struct {
	mu     sync.RWMutex
	events []*session.Event
}

func (e *events) append(evt *session.Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, evt)
}

func (e *events) All() iter.Seq[*session.Event] {
	return func(yield func(*session.Event) bool) {
		e.mu.RLock()
		snapshot := make([]*session.Event, len(e.events))
		copy(snapshot, e.events)
		e.mu.RUnlock()
		for _, evt := range snapshot {
			if !yield(evt) {
				return
			}
		}
	}
}

func (e *events) Len() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.events)
}

func (e *events) At(i int) *session.Event {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.events[i]
}
