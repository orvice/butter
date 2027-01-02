// Package postgres implements sessionstore.Store backed by PostgreSQL, with
// images and other binary parts of messages in an object store.
//
// An event for a session that was deleted meanwhile is refused with
// ErrSessionNotFound: the next holder of the session ID would read it.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"butterfly.orx.me/core/log"
	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/session"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/ent/predicate"
	"go.orx.me/apps/butter/internal/ent/schema"
	entsession "go.orx.me/apps/butter/internal/ent/session"
	entblob "go.orx.me/apps/butter/internal/ent/sessionblob"
	entevent "go.orx.me/apps/butter/internal/ent/sessionevent"
	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	"go.orx.me/apps/butter/internal/runtime/sessionshare"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/storagequota"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements sessionstore.Store backed by PostgreSQL.
type Store struct {
	client  *ent.Client
	objects objectstore.Store
	cache   *blobCache
	room    *storagequota.Checker
}

var _ sessionstore.Store = (*Store)(nil)

// New returns a Store that keeps binary parts in objects. Nothing else may use
// the same bucket and prefix.
func New(client *ent.Client, objects objectstore.Store) *Store {
	return &Store{client: client, objects: objects, cache: newBlobCache(cacheBytes), room: storagequota.New(quotapostgres.New(client))}
}

// lockConversation takes turns, until the end of the transaction, with others
// that create or expire sessions of the conversation conversationLock names.
const lockConversation = `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`

// conversation is what the holders of a session ID share.
type conversation struct{ workspaceID, appName, sessionID string }

func conversationOf(ctx context.Context, appName, sessionID string) conversation {
	workspaceID, _ := workspace.FromContext(ctx)
	return conversation{workspaceID, appName, sessionID}
}

func (c conversation) lock() string {
	return "session " + c.workspaceID + "/" + c.appName + "/" + c.sessionID
}

func (c conversation) sessions() predicate.Session {
	return entsession.And(entsession.WorkspaceID(c.workspaceID), entsession.AppName(c.appName), entsession.SessionID(c.sessionID))
}

func (c conversation) events() predicate.SessionEvent {
	return entevent.And(entevent.WorkspaceID(c.workspaceID), entevent.AppName(c.appName), entevent.SessionID(c.sessionID))
}

// key addresses one user's session.
type key struct {
	conversation
	userID string
}

func keyOf(ctx context.Context, appName, userID, sessionID string) key {
	return key{conversationOf(ctx, appName, sessionID), userID}
}

func (k key) match() predicate.Session {
	return entsession.And(k.sessions(), entsession.UserID(k.userID))
}

func (k key) error(op string, err error) error {
	if ent.IsNotFound(err) {
		err = sessionstore.ErrSessionNotFound
	}
	return fmt.Errorf("%s session %s/%s/%s: %w", op, k.appName, k.userID, k.sessionID, err)
}

func toRecord(row *ent.Session) (sessionstore.Record, error) {
	state, err := sessionstore.DecodeState(row.State)
	if err != nil {
		return sessionstore.Record{}, fmt.Errorf("decoding state of session %s/%s/%s: %w", row.AppName, row.UserID, row.SessionID, err)
	}
	return sessionstore.Record{
		SessionID:      row.SessionID,
		AppName:        row.AppName,
		UserID:         row.UserID,
		State:          state,
		LastUpdateTime: row.LastUpdateTime,
		Title:          row.Title,
		WorkspaceID:    row.WorkspaceID,
		LastReadAt:     row.LastReadAt,
	}, nil
}

func encodeState(state map[string]any) (json.RawMessage, error) {
	if state == nil {
		state = map[string]any{}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("encoding session state: %w", err)
	}
	return postgres.JSONB(raw), nil
}

func (s *Store) Create(ctx context.Context, req *session.CreateRequest) (*session.CreateResponse, error) {
	id := req.SessionID
	if id == "" {
		id = uuid.NewString()
	}
	k := keyOf(ctx, req.AppName, req.UserID, id)
	state, err := encodeState(req.State)
	if err != nil {
		return nil, err
	}
	shared := sessionshare.Allowed(ctx)

	var row *ent.Session
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// Two users creating one session ID each see only what is committed,
		// so without taking turns both could find it free.
		if _, err := tx.ExecContext(ctx, lockConversation, k.lock()); err != nil {
			return err
		}
		others := []predicate.Session{k.sessions(), entsession.UserIDNEQ(k.userID)}
		if shared {
			others = append(others, entsession.Exclusive(true))
		}
		taken, err := tx.Session.Query().Where(others...).Exist(ctx)
		if err != nil {
			return err
		}
		if taken {
			return sessionshare.ErrIDTaken
		}
		row, err = tx.Session.Create().
			SetAppName(k.appName).SetUserID(k.userID).SetSessionID(id).
			SetWorkspaceID(k.workspaceID).
			SetState(state).
			SetExclusive(!shared).
			SetLastUpdateTime(time.Now()).
			Save(ctx)
		return err
	})
	if err != nil {
		return nil, k.error("creating", err)
	}
	record, err := toRecord(row)
	if err != nil {
		return nil, err
	}
	return &session.CreateResponse{Session: sessionstore.NewSession(record, nil)}, nil
}

func (s *Store) find(ctx context.Context, op string, k key) (*ent.Session, error) {
	row, err := s.client.Session.Query().Where(k.match()).Only(ctx)
	if err != nil {
		return nil, k.error(op, err)
	}
	return row, nil
}

func (s *Store) Get(ctx context.Context, req *session.GetRequest) (*session.GetResponse, error) {
	k := keyOf(ctx, req.AppName, req.UserID, req.SessionID)
	row, err := s.find(ctx, "loading", k)
	if err != nil {
		return nil, err
	}
	record, err := toRecord(row)
	if err != nil {
		return nil, err
	}
	var events []*session.Event
	if !req.ExcludeEvents {
		if events, err = s.events(ctx, k.conversation, req); err != nil {
			return nil, err
		}
	}
	return &session.GetResponse{Session: sessionstore.NewSession(record, events)}, nil
}

// events returns the conversation in time order. Events of the same
// microsecond keep the order they were appended in.
func (s *Store) events(ctx context.Context, c conversation, req *session.GetRequest) ([]*session.Event, error) {
	query := s.client.SessionEvent.Query().Where(c.events())
	if !req.After.IsZero() {
		query.Where(entevent.TimestampGTE(req.After))
	}
	newestFirst := req.NumRecentEvents > 0
	if newestFirst {
		query.Order(entevent.ByTimestamp(sql.OrderDesc()), entevent.ByID(sql.OrderDesc())).Limit(req.NumRecentEvents)
	} else {
		query.Order(entevent.ByTimestamp(), entevent.ByID())
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading events of session %s/%s: %w", req.AppName, req.SessionID, err)
	}
	if newestFirst {
		slices.Reverse(rows)
	}
	var refs []schema.BlobRef
	for _, row := range rows {
		refs = append(refs, row.Blobs...)
	}
	data, err := s.download(ctx, refs)
	if err != nil {
		return nil, fmt.Errorf("session %s/%s: %w", req.AppName, req.SessionID, err)
	}
	events := make([]*session.Event, 0, len(rows))
	for _, row := range rows {
		evt := &session.Event{}
		if err := json.Unmarshal(row.Event, evt); err != nil {
			return nil, fmt.Errorf("decoding event %d of session %s/%s: %w", row.ID, req.AppName, req.SessionID, err)
		}
		if err := attachBlobs(evt, row.Blobs, data); err != nil {
			return nil, fmt.Errorf("event %d of session %s/%s: %w", row.ID, req.AppName, req.SessionID, err)
		}
		events = append(events, evt)
	}
	return events, nil
}

func (s *Store) List(ctx context.Context, req *session.ListRequest) (*session.ListResponse, error) {
	var where []predicate.Session
	if req.AppName != "" {
		where = append(where, entsession.AppName(req.AppName))
	}
	if req.UserID != "" {
		where = append(where, entsession.UserID(req.UserID))
	}
	sessions, err := s.list(ctx, where...)
	if err != nil {
		return nil, err
	}
	return &session.ListResponse{Sessions: sessions}, nil
}

func (s *Store) ListByWorkspace(ctx context.Context, workspaceID, userID, appName string) ([]session.Session, error) {
	where := []predicate.Session{entsession.WorkspaceID(workspaceID)}
	if userID != "" {
		where = append(where, entsession.UserID(userID))
	}
	if appName != "" {
		where = append(where, entsession.AppName(appName))
	}
	return s.list(ctx, where...)
}

// list returns the matching sessions without events, newest first.
func (s *Store) list(ctx context.Context, where ...predicate.Session) ([]session.Session, error) {
	rows, err := s.client.Session.Query().Where(where...).
		Order(entsession.ByLastUpdateTime(sql.OrderDesc()), entsession.ByID(sql.OrderDesc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}
	out := make([]session.Session, 0, len(rows))
	for _, row := range rows {
		record, err := toRecord(row)
		if err != nil {
			return nil, err
		}
		out = append(out, sessionstore.NewSession(record, nil))
	}
	return out, nil
}

// Delete removes the sessions before the events: an append holds its session's
// row, so its event is either committed by then and deleted, or refused.
func (s *Store) Delete(ctx context.Context, req *session.DeleteRequest) error {
	k := keyOf(ctx, req.AppName, req.UserID, req.SessionID)
	if err := s.delete(ctx, k.conversation, k.match()); err != nil {
		return k.error("deleting", err)
	}
	return nil
}

func (s *Store) DeleteConversation(ctx context.Context, appName, sessionID string) error {
	c := conversationOf(ctx, appName, sessionID)
	if err := s.delete(ctx, c, c.sessions()); err != nil {
		return fmt.Errorf("deleting conversation %s/%s: %w", appName, sessionID, err)
	}
	return nil
}

func (s *Store) delete(ctx context.Context, c conversation, holders predicate.Session) error {
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		if _, err := tx.Session.Delete().Where(holders).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.SessionEvent.Delete().Where(c.events()).Exec(ctx); err != nil {
			return err
		}
		// Those of an upload in progress expire on their own.
		return tx.SessionBlob.Update().
			Where(entblob.WorkspaceID(c.workspaceID), entblob.AppName(c.appName), entblob.SessionID(c.sessionID), entblob.DeleteAfterIsNil()).
			SetDeleteAfter(time.Now()).
			Exec(ctx)
	})
}

func (s *Store) AppendEvent(ctx context.Context, sess session.Session, evt *session.Event) error {
	now := time.Now()
	if evt.Timestamp.IsZero() {
		evt.Timestamp = now
	}
	if evt.ID == "" {
		evt.ID = uuid.NewString()
	}
	k := keyOf(ctx, sess.AppName(), sess.UserID(), sess.ID())
	k.workspaceID = sessionstore.WorkspaceOf(ctx, sess)
	stored, large := sessionstore.Detach(evt)
	err := s.append(ctx, k, stored, newBlobs(large), now)
	if quota.Exceeded(err, agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES) {
		log.FromContext(ctx).Info("generated images are not saved", "workspace_id", k.workspaceID, "app_name", k.appName, "session_id", k.sessionID, "err", err)
		sessionstore.NotSaved(stored, large)
		err = s.append(ctx, k, stored, nil, now)
	}
	if err != nil {
		return k.error("appending an event to", err)
	}
	sessionstore.ApplyEvent(sess, evt, now)
	return nil
}

// append stores an event, with its large parts apart. If those are generated and the
// workspace has no room for them it returns an *quota.ExceededError.
func (s *Store) append(ctx context.Context, k key, evt *session.Event, blobs []blob, now time.Time) error {
	encoded, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("encoding event: %w", err)
	}
	delta, err := encodeState(evt.Actions.StateDelta)
	if err != nil {
		return err
	}
	var limited int64 // bytes that there has to be room for
	if sessionstore.Generated(evt) {
		for _, b := range blobs {
			limited += int64(len(b.data))
		}
	}
	if limited > 0 {
		// Without the lock, to upload nothing in vain.
		if err := s.room.CheckSizes(ctx, k.workspaceID, limited); err != nil {
			return err
		}
	}
	if len(blobs) > 0 {
		if err := s.upload(ctx, k, blobs); err != nil {
			return err
		}
	}
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		update := tx.Session.Update().Where(k.match()).SetLastUpdateTime(now)
		if len(evt.Actions.StateDelta) > 0 {
			update.Modify(func(u *sql.UpdateBuilder) {
				u.Set(entsession.FieldState, sql.ExprFunc(func(b *sql.Builder) {
					b.Ident(entsession.FieldState).WriteString(" || ").Arg(string(delta)).WriteString("::jsonb")
				}))
			})
		}
		n, err := update.Save(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return sessionstore.ErrSessionNotFound
		}
		create := tx.SessionEvent.Create().
			SetWorkspaceID(k.workspaceID).SetAppName(k.appName).SetSessionID(k.sessionID).
			SetTimestamp(evt.Timestamp).SetEvent(encoded)
		if len(blobs) > 0 {
			if err := claim(ctx, tx, blobs); err != nil {
				return err
			}
			refs := make([]schema.BlobRef, 0, len(blobs))
			for _, b := range blobs {
				refs = append(refs, b.ref)
			}
			create.SetBlobs(refs)
		}
		if err := create.Exec(ctx); err != nil {
			return err
		}
		return quotapostgres.CheckStorage(ctx, tx, k.workspaceID, limited)
	})
}

func (s *Store) CountSessions(ctx context.Context) (int64, error) {
	n, err := s.client.Session.Query().Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("counting sessions: %w", err)
	}
	return int64(n), nil
}

// update changes the session k names and returns it as it is afterwards.
func (s *Store) update(ctx context.Context, op string, k key, change func(*ent.SessionUpdateOne)) (sessionstore.Record, error) {
	row, err := s.find(ctx, op, k)
	if err != nil {
		return sessionstore.Record{}, err
	}
	update := s.client.Session.UpdateOne(row)
	change(update)
	if row, err = update.Save(ctx); err != nil {
		return sessionstore.Record{}, k.error(op, err)
	}
	return toRecord(row)
}

func (s *Store) SetSessionTitle(ctx context.Context, appName, userID, sessionID, title string) (sessionstore.Record, error) {
	return s.update(ctx, "titling", keyOf(ctx, appName, userID, sessionID), func(u *ent.SessionUpdateOne) { u.SetTitle(title) })
}

func (s *Store) SetSessionTitleIfEmpty(ctx context.Context, appName, userID, sessionID, title string) (sessionstore.Record, bool, error) {
	k := keyOf(ctx, appName, userID, sessionID)
	record, err := s.update(ctx, "titling", k, func(u *ent.SessionUpdateOne) {
		u.SetTitle(title).Where(entsession.Title(""), func(sel *sql.Selector) {
			sel.Where(sql.ExprP(`COALESCE(state->>'title', '') = ''`))
		})
	})
	if !errors.Is(err, sessionstore.ErrSessionNotFound) {
		return record, err == nil, err
	}
	// Either there is no such session, or it has a title.
	row, err := s.find(ctx, "titling", k)
	if err != nil {
		return sessionstore.Record{}, false, err
	}
	record, err = toRecord(row)
	return record, false, err
}

func (s *Store) MarkRead(ctx context.Context, appName, userID, sessionID string, readAt time.Time) (sessionstore.Record, error) {
	return s.update(ctx, "marking read", keyOf(ctx, appName, userID, sessionID), func(u *ent.SessionUpdateOne) { u.SetLastReadAt(readAt) })
}

func (s *Store) GetWorkspaceID(ctx context.Context, appName, userID, sessionID string) (string, error) {
	k := keyOf(ctx, appName, userID, sessionID)
	query := s.client.Session.Query().Where(entsession.AppName(appName), entsession.UserID(userID), entsession.SessionID(sessionID))
	if k.workspaceID != "" {
		query.Where(entsession.WorkspaceID(k.workspaceID))
	}
	// The empty one comes first.
	ids, err := query.Order(entsession.ByWorkspaceID()).Limit(2).Select(entsession.FieldWorkspaceID).Strings(ctx)
	switch {
	case err != nil:
	case len(ids) == 0:
		err = sessionstore.ErrSessionNotFound
	case len(ids) > 1 && ids[0] != "":
		err = sessionstore.ErrSeveralWorkspaces
	default:
		return ids[0], nil
	}
	return "", k.error("looking up the workspace of", err)
}
