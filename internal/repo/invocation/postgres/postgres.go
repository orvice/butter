// Package postgres implements invocation.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	stdsql "database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"time"

	"entgo.io/ent/dialect/sql"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entinvocation "go.orx.me/apps/butter/internal/ent/invocation"
	"go.orx.me/apps/butter/internal/ent/predicate"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/invocation"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	queued  = "INVOCATION_STATUS_QUEUED"
	running = "INVOCATION_STATUS_RUNNING"
	failed  = "INVOCATION_STATUS_FAILED"
	// activeSQL is written out in queries, not passed as arguments: only then
	// can the planner use the partial index on active records.
	activeSQL = "(status = '" + queued + "' OR status = '" + running + "')"
	// staleBatch is how many lost records one transaction fails.
	staleBatch = 200
)

// Store implements invocation.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
	// owner is the instance ID stamped on the records this store creates.
	owner string
}

var _ invocation.Repository = (*Store)(nil)

// New returns a store whose records carry no owner stamp.
func New(client *ent.Client) *Store { return &Store{client: client} }

// WithOwner returns a store over the same table that stamps each record it
// creates with owner: the instance ID of the process that runs it.
func (s *Store) WithOwner(owner string) *Store { return &Store{client: s.client, owner: owner} }

// CleanupTasks are the janitor's work on invocations: those that ended, or were
// last changed, longer than retention ago are deleted. Active ones never are.
// Zero retention keeps all.
func CleanupTasks(retention time.Duration) []postgres.CleanupTask {
	if retention <= 0 {
		return nil
	}
	return []postgres.CleanupTask{postgres.DeleteWhere("expired invocations", "invocations",
		`started_at < now() - make_interval(secs => $1) AND updated_at < now() - make_interval(secs => $1) AND NOT `+activeSQL,
		retention.Seconds())}
}

func active() predicate.Invocation {
	return func(s *sql.Selector) { s.Where(sql.ExprP(activeSQL)) }
}

func isActive(status agentsv1.InvocationStatus) bool {
	return status == agentsv1.InvocationStatus_INVOCATION_STATUS_QUEUED || status == agentsv1.InvocationStatus_INVOCATION_STATUS_RUNNING
}

func decode(spec []byte) (*agentsv1.Invocation, error) {
	inv := &agentsv1.Invocation{}
	if err := postgres.DecodeSpec(spec, inv); err != nil {
		return nil, fmt.Errorf("unmarshal invocation: %w", err)
	}
	return inv, nil
}

func decodeAll(rows []*ent.Invocation) ([]*agentsv1.Invocation, error) {
	out := make([]*agentsv1.Invocation, 0, len(rows))
	for _, row := range rows {
		inv, err := decode(row.Spec)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, nil
}

func newestFirst(q *ent.InvocationQuery) *ent.InvocationQuery {
	return q.Order(entinvocation.ByStartedAt(sql.OrderDesc()), entinvocation.ByID(sql.OrderDesc()))
}

func (s *Store) Save(ctx context.Context, inv *agentsv1.Invocation) error {
	spec, err := postgres.EncodeSpec(inv)
	if err != nil {
		return fmt.Errorf("marshal invocation: %w", err)
	}
	var started time.Time
	if inv.GetStartedAt() != nil {
		started = inv.GetStartedAt().AsTime()
	}
	err = s.client.Invocation.Create().
		SetID(inv.GetId()).
		SetWorkspaceID(inv.GetWorkspaceId()).
		SetAgentName(inv.GetAgentName()).
		SetAgentID(inv.GetAgentId()).
		SetSessionID(inv.GetSessionId()).
		SetUserID(inv.GetUserId()).
		SetAppName(inv.GetAppName()).
		SetStatus(inv.GetStatus().String()).
		SetRequestID(inv.GetRequestId()).
		SetStartedAt(started).
		SetOwner(s.owner).
		SetUpdatedAt(time.Now()).
		SetSpec(spec).
		OnConflict(
			sql.ConflictColumns(entinvocation.FieldID),
			sql.UpdateWhere(sql.ExprP("NOT invocations.plane_recovered")),
		).
		Update(func(u *ent.InvocationUpsert) {
			// Everything but the owner and the fence.
			u.UpdateWorkspaceID().UpdateAgentName().UpdateAgentID().UpdateSessionID().UpdateUserID().UpdateAppName().
				UpdateStatus().UpdateRequestID().UpdateStartedAt().UpdateUpdatedAt().UpdateSpec()
		}).
		Exec(ctx)
	if errors.Is(err, stdsql.ErrNoRows) {
		return nil // a late save of a former holder: the recovery stands
	}
	if err != nil {
		return fmt.Errorf("save invocation: %w", err)
	}
	return nil
}

func (s *Store) one(ctx context.Context, op string, q *ent.InvocationQuery) (*agentsv1.Invocation, error) {
	row, err := q.First(ctx)
	if ent.IsNotFound(err) {
		return nil, invocation.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return decode(row.Spec)
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.Invocation, error) {
	return s.one(ctx, "get invocation", s.client.Invocation.Query().Where(entinvocation.ID(id), entinvocation.WorkspaceID(workspaceID)))
}

func (s *Store) GetAcrossWorkspaces(ctx context.Context, id string) (*agentsv1.Invocation, error) {
	return s.one(ctx, "get invocation", s.client.Invocation.Query().Where(entinvocation.ID(id)))
}

func (s *Store) FindByRequestID(ctx context.Context, workspaceID, requestID string) (*agentsv1.Invocation, error) {
	if requestID == "" {
		return nil, invocation.ErrNotFound
	}
	return s.one(ctx, "find invocation by request_id", s.client.Invocation.Query().
		Where(entinvocation.WorkspaceID(workspaceID), entinvocation.RequestID(requestID)))
}

func (s *Store) bySession(workspaceID, sessionID string) *ent.InvocationQuery {
	return newestFirst(s.client.Invocation.Query().
		Where(entinvocation.WorkspaceID(workspaceID), entinvocation.SessionID(sessionID)))
}

func (s *Store) FindActiveBySession(ctx context.Context, workspaceID, sessionID string) (*agentsv1.Invocation, error) {
	return s.one(ctx, "find active invocation by session", s.bySession(workspaceID, sessionID).Where(active()))
}

func (s *Store) FindLatestBySession(ctx context.Context, workspaceID, sessionID string) (*agentsv1.Invocation, error) {
	return s.one(ctx, "find latest invocation by session", s.bySession(workspaceID, sessionID))
}

func (s *Store) ListBySession(ctx context.Context, workspaceID, sessionID string) ([]*agentsv1.Invocation, error) {
	rows, err := s.bySession(workspaceID, sessionID).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list invocations by session: %w", err)
	}
	return decodeAll(rows)
}

func (s *Store) List(ctx context.Context, filter invocation.ListFilter, pageSize int32, pageToken string) ([]*agentsv1.Invocation, string, int32, error) {
	var where []predicate.Invocation
	for _, f := range []struct {
		value string
		match func(string) predicate.Invocation
	}{
		{filter.WorkspaceID, entinvocation.WorkspaceID},
		{filter.AgentID, entinvocation.AgentID},
		{filter.AgentName, entinvocation.AgentName},
		{filter.SessionID, entinvocation.SessionID},
	} {
		if f.value != "" {
			where = append(where, f.match(f.value))
		}
	}
	// Either side of the narrowing matches.
	var reachable []predicate.Invocation
	if filter.UserID != "" {
		reachable = append(reachable, entinvocation.UserID(filter.UserID))
	}
	for _, prefix := range filter.OrAppPrefixes {
		reachable = append(reachable, entinvocation.AppNameHasPrefix(prefix))
	}
	if len(reachable) > 0 {
		where = append(where, entinvocation.Or(reachable...))
	}

	total, err := s.client.Invocation.Query().Where(where...).Count(ctx)
	if err != nil {
		return nil, "", 0, fmt.Errorf("count invocations: %w", err)
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	offset := decodeToken(pageToken)
	out, err := s.page(ctx, where, offset, int(pageSize))
	if err != nil {
		return nil, "", 0, err
	}
	next := ""
	if offset+len(out) < total {
		next = encodeToken(offset + len(out))
	}
	return out, next, int32(total), nil
}

func (s *Store) ListRecent(ctx context.Context, limit int32, pageToken string) ([]*agentsv1.Invocation, string, error) {
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, 200)
	offset := decodeToken(pageToken)
	// One more than asked for tells whether there is a next page.
	out, err := s.page(ctx, nil, offset, int(limit)+1)
	if err != nil {
		return nil, "", err
	}
	if len(out) <= int(limit) {
		return out, "", nil
	}
	return out[:limit], encodeToken(offset + int(limit)), nil
}

func (s *Store) page(ctx context.Context, where []predicate.Invocation, offset, limit int) ([]*agentsv1.Invocation, error) {
	rows, err := newestFirst(s.client.Invocation.Query().Where(where...)).Offset(offset).Limit(limit).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list invocations: %w", err)
	}
	return decodeAll(rows)
}

// StatusSummaries looks each agent up on its own, so it reads one record per
// agent and the running ones, not the agents' whole history.
func (s *Store) StatusSummaries(ctx context.Context, workspaceID string, agentNames []string) (map[string]invocation.StatusSummary, error) {
	out := make(map[string]invocation.StatusSummary, len(agentNames))
	if len(agentNames) == 0 {
		return out, nil
	}
	rows, err := s.client.QueryContext(ctx, `
		SELECT agent.name, latest.spec,
			(SELECT count(*) FROM invocations WHERE workspace_id = $1 AND agent_name = agent.name AND `+activeSQL+` AND status = '`+running+`')
		FROM unnest($2::text[]) AS agent(name)
		CROSS JOIN LATERAL (
			SELECT spec FROM invocations WHERE workspace_id = $1 AND agent_name = agent.name
			ORDER BY started_at DESC, id DESC LIMIT 1
		) AS latest`, workspaceID, agentNames)
	if err != nil {
		return nil, fmt.Errorf("summarize invocations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			name  string
			spec  []byte
			count int32
		)
		if err := rows.Scan(&name, &spec, &count); err != nil {
			return nil, fmt.Errorf("summarize invocations: %w", err)
		}
		inv, err := decode(spec)
		if err != nil {
			return nil, err
		}
		out[name] = invocation.StatusSummary{Latest: inv, Running: count}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("summarize invocations: %w", err)
	}
	return out, nil
}

func (s *Store) CountByTimeRange(ctx context.Context, start, end time.Time) (total, failures int64, err error) {
	rows, err := s.client.QueryContext(ctx,
		`SELECT count(*), count(*) FILTER (WHERE status = '`+failed+`') FROM invocations WHERE started_at >= $1 AND started_at < $2`, start, end)
	if err != nil {
		return 0, 0, fmt.Errorf("count invocations: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		err = rows.Scan(&total, &failures)
	}
	if err = errors.Join(err, rows.Err()); err != nil {
		return 0, 0, fmt.Errorf("count invocations: %w", err)
	}
	return total, failures, nil
}

func (s *Store) CountStartedSince(ctx context.Context, workspaceID string, since time.Time) (map[string]int64, error) {
	return postgres.CountByWorkspace(ctx, s.client, "invocations", "started_at > $2", workspaceID, since)
}

func (s *Store) ActiveOwners(ctx context.Context) ([]string, error) {
	owners, err := s.client.Invocation.Query().
		Where(active(), entinvocation.OwnerNEQ("")).
		Order(entinvocation.ByOwner()).
		Unique(true).
		Select(entinvocation.FieldOwner).
		Strings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list owners of active invocations: %w", err)
	}
	return owners, nil
}

// store writes inv over the row it was read from, which the transaction holds.
func store(ctx context.Context, row *ent.Invocation, inv *agentsv1.Invocation, more func(*ent.InvocationUpdateOne)) error {
	spec, err := postgres.EncodeSpec(inv)
	if err != nil {
		return fmt.Errorf("marshal invocation: %w", err)
	}
	update := row.Update().SetStatus(inv.GetStatus().String()).SetSpec(spec).SetUpdatedAt(time.Now())
	if more != nil {
		more(update)
	}
	return update.Exec(ctx)
}

// MarkStaleRunning holds the records it fails, so a save by their owner either
// comes first, and they are judged as saved, or stands over the failure.
func (s *Store) MarkStaleRunning(ctx context.Context, sel invocation.StaleSelection) (int64, error) {
	var stale []predicate.Invocation
	if len(sel.LostOwners) > 0 {
		stale = append(stale, entinvocation.OwnerIn(sel.LostOwners...))
	}
	if !sel.LegacyBefore.IsZero() {
		stale = append(stale, entinvocation.And(entinvocation.Owner(""), entinvocation.StartedAtLT(sel.LegacyBefore)))
	}
	if len(stale) == 0 {
		return 0, nil
	}
	var total int64
	for {
		var n int
		err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
			rows, err := tx.Invocation.Query().
				Where(active(), entinvocation.Or(stale...)).
				Limit(staleBatch).
				ForUpdate(sql.WithLockAction(sql.SkipLocked)).
				All(ctx)
			if err != nil {
				return err
			}
			for _, row := range rows {
				inv, err := decode(row.Spec)
				if err != nil {
					return err
				}
				inv.Status = agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED
				inv.Error = ""
				if sel.Reason != nil {
					inv.Error = sel.Reason(row.Owner)
				}
				inv.FinishedAt = timestamppb.Now()
				if err := store(ctx, row, inv, nil); err != nil {
					return fmt.Errorf("%s: %w", row.ID, err)
				}
			}
			n = len(rows)
			return nil
		})
		if err != nil {
			return total, fmt.Errorf("fail stale invocations: %w", err)
		}
		total += int64(n)
		if n < staleBatch {
			return total, nil
		}
	}
}

func (s *Store) RedactContent(ctx context.Context, workspaceID, id string) error {
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		row, err := tx.Invocation.Query().Where(entinvocation.ID(id), entinvocation.WorkspaceID(workspaceID)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		inv, err := decode(row.Spec)
		if err != nil {
			return err
		}
		inv.Input, inv.Output, inv.Error = "", "", ""
		return store(ctx, row, inv, nil)
	})
	if ent.IsNotFound(err) {
		return invocation.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("redact invocation %s: %w", id, err)
	}
	return nil
}

func (s *Store) FailActive(ctx context.Context, workspaceID, id, appName, reason string) error {
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// The holder may not have saved its record yet. A failed placeholder
		// fences that save too; over an existing record it changes nothing.
		placeholder := &agentsv1.Invocation{Id: id, WorkspaceId: workspaceID, AppName: appName,
			Status: agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED, Error: reason, FinishedAt: timestamppb.Now()}
		spec, err := postgres.EncodeSpec(placeholder)
		if err != nil {
			return err
		}
		err = tx.Invocation.Create().
			SetID(id).SetWorkspaceID(workspaceID).SetAppName(appName).SetStatus(failed).SetPlaneRecovered(true).
			SetAgentName("").SetAgentID("").SetSessionID("").SetUserID("").SetRequestID("").SetOwner("").
			SetStartedAt(time.Time{}).SetUpdatedAt(time.Now()).SetSpec(spec).
			OnConflict(sql.ConflictColumns(entinvocation.FieldID), sql.DoNothing()).
			Exec(ctx)
		if !errors.Is(err, stdsql.ErrNoRows) {
			return err
		}
		row, err := tx.Invocation.Query().Where(entinvocation.ID(id)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		if row.WorkspaceID != workspaceID || row.AppName != appName {
			return nil
		}
		inv, err := decode(row.Spec)
		if err != nil {
			return err
		}
		if !isActive(inv.GetStatus()) {
			// Keep the known outcome, but fence any delayed write.
			return row.Update().SetPlaneRecovered(true).Exec(ctx)
		}
		inv.Status = agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED
		inv.Error = reason
		inv.FinishedAt = timestamppb.Now()
		if inv.GetStartedAt() != nil {
			inv.LatencyMs = inv.GetFinishedAt().AsTime().Sub(inv.GetStartedAt().AsTime()).Milliseconds()
		}
		return store(ctx, row, inv, func(u *ent.InvocationUpdateOne) { u.SetPlaneRecovered(true) })
	})
	if err != nil {
		return fmt.Errorf("fail invocation %s: %w", id, err)
	}
	return nil
}

func decodeToken(token string) int {
	raw, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func encodeToken(offset int) string {
	return base64.StdEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
}
