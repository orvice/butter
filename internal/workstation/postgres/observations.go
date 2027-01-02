package postgres

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/ent"
	entobs "go.orx.me/apps/butter/internal/ent/workstationobservation"
	entsnap "go.orx.me/apps/butter/internal/ent/workstationsnapshot"
	"go.orx.me/apps/butter/internal/postgres"
	ws "go.orx.me/apps/butter/internal/workstation"
	v1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	// stageBatch observations are inserted at a time.
	stageBatch = 500
	// collectBatch snapshots are looked at in one transaction.
	collectBatch = 20
)

// text is s as a text column can hold it: PostgreSQL refuses NUL.
func text(s string) string { return strings.ReplaceAll(s, "\x00", "\uFFFD") }

func search(item *v1.WorkStationItem) string {
	return text(strings.ToLower(item.GetTitle() + "\n" + item.GetIdentifier()))
}

// micros is t in the precision of a column, so that a cursor made from an item
// compares equal to the item's row.
func micros(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

type snapshotKey struct{ workspaceID, connectionID, scopeID, token string }

func (s *Store) Stage(ctx context.Context, observations []ws.Observation) error {
	groups := map[snapshotKey][]*v1.WorkStationItem{}
	var keys []snapshotKey
	for _, o := range observations {
		k := snapshotKey{o.WorkspaceID, o.ConnectionID, o.ScopeID, o.Snapshot}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], o.Item)
	}
	for _, k := range keys {
		if err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error { return stage(ctx, tx, k, groups[k]) }); err != nil {
			return fmt.Errorf("stage work station observations: %w", err)
		}
	}
	return nil
}

func stage(ctx context.Context, tx *ent.Tx, k snapshotKey, items []*v1.WorkStationItem) error {
	latest := time.Time{}
	for _, item := range items {
		if at := item.GetObservedAt().AsTime(); at.After(latest) {
			latest = at
		}
	}
	snapshot, err := tx.WorkStationSnapshot.Create().
		SetWorkspaceID(k.workspaceID).SetConnectionID(k.connectionID).SetScopeID(k.scopeID).SetToken(k.token).SetObservedAt(latest).
		OnConflictColumns(entsnap.FieldWorkspaceID, entsnap.FieldConnectionID, entsnap.FieldScopeID, entsnap.FieldToken).
		Update(func(u *ent.WorkStationSnapshotUpsert) {
			u.Set(entsnap.FieldObservedAt, sql.Expr("greatest(work_station_snapshots.observed_at, excluded.observed_at)"))
		}).
		ID(ctx)
	if err != nil {
		return err
	}
	for batch := range slices.Chunk(items, stageBatch) {
		rows := make([]*ent.WorkStationObservationCreate, 0, len(batch))
		for _, item := range batch {
			payload, err := proto.Marshal(item)
			if err != nil {
				return fmt.Errorf("marshal work station item %q: %w", item.GetId(), err)
			}
			assignees := make([]string, 0, len(item.GetAssignees()))
			for _, a := range item.GetAssignees() {
				assignees = append(assignees, text(a))
			}
			row := tx.WorkStationObservation.Create().
				SetSnapshotID(snapshot).SetWorkspaceID(k.workspaceID).SetItemID(item.GetId()).
				SetUpdated(micros(item.GetSourceUpdatedAt().AsTime())).SetCreated(micros(ws.CreatedAt(item))).SetObserved(item.GetObservedAt().AsTime()).
				SetTerminal(item.GetTerminal()).SetKind(text(item.GetKind())).SetStatus(text(item.GetStatus())).SetProvider(text(item.GetProvider())).
				SetProjectID(text(item.GetProjectId())).SetProjectName(text(item.GetProjectName())).SetScopeName(text(item.GetScopeName())).
				SetAssignees(assignees).SetSearch(search(item)).SetPayload(payload)
			if item.GetEndedAt() != nil {
				row.SetEnded(item.GetEndedAt().AsTime())
			}
			rows = append(rows, row)
		}
		if err := tx.WorkStationObservation.CreateBulk(rows...).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

func decodeItem(payload []byte) (*v1.WorkStationItem, error) {
	item := &v1.WorkStationItem{}
	if err := proto.Unmarshal(payload, item); err != nil {
		return nil, fmt.Errorf("unmarshal work station item: %w", err)
	}
	return item, nil
}

func (s *Store) Staged(ctx context.Context, workspaceID, connectionID, scopeID string, tokens []string) ([]*v1.WorkStationItem, error) {
	rows, err := s.client.WorkStationObservation.Query().
		Where(entobs.HasSnapshotWith(
			entsnap.WorkspaceID(workspaceID), entsnap.ConnectionID(connectionID), entsnap.ScopeID(scopeID), entsnap.TokenIn(tokens...),
		)).
		Select(entobs.FieldPayload).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("read staged work station observations: %w", err)
	}
	out := make([]*v1.WorkStationItem, 0, len(rows))
	for _, row := range rows {
		item, err := decodeItem(row.Payload)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

// --- Querying --------------------------------------------------------------

// statement builds a query with numbered arguments.
type statement struct {
	sql  strings.Builder
	args []any
}

// add appends SQL. Each ? stands for the next argument.
func (st *statement) add(fragment string, args ...any) {
	for _, arg := range args {
		before, after, _ := strings.Cut(fragment, "?")
		st.args = append(st.args, arg)
		fmt.Fprintf(&st.sql, "%s$%d", before, len(st.args))
		fragment = after
	}
	st.sql.WriteString(fragment)
}

// liveSnapshots are the snapshots readers may see, as parallel lists.
type liveSnapshots struct {
	ids                   []int64
	connections, scopeIDs []string
}

func readLive(ctx context.Context, tx *ent.Tx, workspaceID string, q ws.Query) (live liveSnapshots, err error) {
	st := &statement{}
	st.add(`
		SELECT n.id, n.connection_id, n.scope_id
		FROM work_station_connections c
		JOIN work_station_scopes s ON s.connection_row = c.id
		JOIN work_station_snapshots n ON n.workspace_id = c.workspace_id AND n.connection_id = c.connection_id AND n.scope_id = s.scope_id AND n.token = s.snapshot
		WHERE c.workspace_id = ? AND NOT c.paused AND c.credential <> '' AND NOT s.hidden AND s.snapshot <> ''`, workspaceID)
	if q.AllowedConnections != nil {
		st.add(` AND c.connection_id = ANY(?)`, q.AllowedConnections)
	}
	if q.ConnectionID != "" {
		st.add(` AND c.connection_id = ?`, q.ConnectionID)
	}
	if q.ScopeID != "" {
		st.add(` AND s.scope_id = ?`, q.ScopeID)
	}
	rows, err := tx.QueryContext(ctx, st.sql.String(), st.args...)
	if err != nil {
		return live, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var connection, scope string
		if err := rows.Scan(&id, &connection, &scope); err != nil {
			return live, err
		}
		live.ids, live.connections, live.scopeIDs = append(live.ids, id), append(live.connections, connection), append(live.scopeIDs, scope)
	}
	return live, rows.Err()
}

// choose runs a SELECT of columns over the observations a query matches, as o,
// and their snapshots, as l, and calls scan for every row. end follows the
// conditions.
//
// An item that several sources report counts as its latest observation. The
// filters apply to that one: an older observation must not bring back an item
// that has changed since.
//
// The live snapshots are read first and given to the main statement as values.
// In one statement PostgreSQL would take them for a single row, and sort a whole
// workspace to return one page. Both statements see the database as it is at one
// moment, so a source that is revoked is gone with the commit that revokes it.
func (s *Store) choose(ctx context.Context, workspaceID string, q ws.Query, columns string, end func(*statement), scan func(*stdsql.Rows) error) error {
	tx, err := s.client.BeginTx(ctx, &stdsql.TxOptions{Isolation: stdsql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // nothing to commit
	live, err := readLive(ctx, tx, workspaceID, q)
	if err != nil || len(live.ids) == 0 {
		return err
	}
	st := chosen(workspaceID, q, live, columns)
	end(st)
	rows, err := tx.QueryContext(ctx, st.sql.String(), st.args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func chosen(workspaceID string, q ws.Query, live liveSnapshots, columns string) *statement {
	st := &statement{}
	st.add(`WITH live AS MATERIALIZED (SELECT * FROM unnest(?::bigint[], ?::text[], ?::text[]) AS n (id, connection_id, scope_id))
		SELECT `, live.ids, live.connections, live.scopeIDs)
	st.add(columns+`
		FROM work_station_observations o JOIN live l ON l.id = o.snapshot_id
		WHERE o.workspace_id = ? AND NOT EXISTS (
			SELECT 1 FROM work_station_observations o2 JOIN live l2 ON l2.id = o2.snapshot_id
			WHERE o2.workspace_id = o.workspace_id AND o2.item_id = o.item_id
			AND (o2.updated, o2.observed, l2.connection_id COLLATE "C", l2.scope_id COLLATE "C") > (o.updated, o.observed, l.connection_id COLLATE "C", l.scope_id COLLATE "C")
		) AND (NOT o.terminal OR o.ended >= ?)`, workspaceID, q.Now.Add(-90*24*time.Hour))
	if q.ID != "" {
		st.add(` AND o.item_id = ?`, q.ID)
	}
	if kinds := q.Kinds(); kinds != nil {
		st.add(` AND o.kind = ANY(?)`, kinds)
	}
	if q.Provider != "" {
		st.add(` AND o.provider = ?`, q.Provider)
	}
	if q.ProjectID != "" {
		st.add(` AND o.project_id = ?`, q.ProjectID)
	}
	switch q.Status {
	case "", "all":
	case "open":
		st.add(` AND NOT o.terminal`)
	default:
		st.add(` AND o.status = ?`, q.Status)
	}
	if q.Assignee != "" {
		st.add(` AND o.assignees @> to_jsonb(?::text)`, q.Assignee)
	}
	if q.Keyword != "" {
		st.add(` AND strpos(o.search, ?) > 0`, strings.ToLower(q.Keyword))
	}
	if q.Mine != nil {
		connections, accounts := make([]string, 0, len(q.Mine)), make([]string, 0, len(q.Mine))
		for _, person := range q.Mine {
			connections, accounts = append(connections, person.ConnectionID), append(accounts, person.ExternalID)
		}
		st.add(` AND EXISTS (
			SELECT 1 FROM unnest(?::text[], ?::text[]) AS mine (connection_id, account_id), jsonb_array_elements_text(o.assignees) AS a (person)
			WHERE mine.connection_id = l.connection_id AND mine.account_id = split_part(a.person, ':', 1)
		)`, connections, accounts)
	}
	if q.AfterID != "" {
		after := ` AND (` + sortColumn(q.Sort) + `, o.item_id) < (?, ?)`
		if q.Sort.Ascending() {
			after = strings.Replace(after, "<", ">", 1)
		}
		st.add(after, micros(q.AfterTime), q.AfterID)
	}
	return st
}

func sortColumn(sort ws.Sort) string {
	if sort.ByCreated() {
		// Rows from before the column have none until the next scan.
		return "coalesce(o.created, o.updated)"
	}
	return "o.updated"
}

func (s *Store) Query(ctx context.Context, workspaceID string, q ws.Query) ([]*v1.WorkStationItem, error) {
	out := []*v1.WorkStationItem{}
	err := s.choose(ctx, workspaceID, q, `o.payload, (
		SELECT json_agg(json_build_array(l2.connection_id, l2.scope_id) ORDER BY o2.updated DESC, o2.observed DESC, l2.connection_id COLLATE "C" DESC, l2.scope_id COLLATE "C" DESC)
		FROM work_station_observations o2 JOIN live l2 ON l2.id = o2.snapshot_id
		WHERE o2.workspace_id = o.workspace_id AND o2.item_id = o.item_id
	)`, func(st *statement) {
		direction := " DESC"
		if q.Sort.Ascending() {
			direction = " ASC"
		}
		st.add(` ORDER BY ` + sortColumn(q.Sort) + direction + `, o.item_id` + direction)
		if q.Limit > 0 {
			st.add(` LIMIT ?`, q.Limit)
		}
	}, func(rows *stdsql.Rows) error {
		var payload, encoded []byte
		if err := rows.Scan(&payload, &encoded); err != nil {
			return err
		}
		item, err := decodeItem(payload)
		if err != nil {
			return err
		}
		var sources [][2]string
		if err := json.Unmarshal(encoded, &sources); err != nil {
			return fmt.Errorf("unmarshal the sources of item %q: %w", item.GetId(), err)
		}
		item.Sources = nil
		for _, source := range sources {
			item.Sources = append(item.Sources, &v1.WorkStationSource{ConnectionId: source[0], ScopeId: source[1]})
		}
		out = append(out, item)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query work station items: %w", err)
	}
	return out, nil
}

func (s *Store) Count(ctx context.Context, workspaceID string, q ws.Query) (n int, err error) {
	q.AfterID = ""
	err = s.choose(ctx, workspaceID, q, "count(*)", func(*statement) {}, func(rows *stdsql.Rows) error { return rows.Scan(&n) })
	if err != nil {
		return 0, fmt.Errorf("count work station items: %w", err)
	}
	return n, nil
}

// facets are the value and the name of every filter dimension.
var facets = map[string]string{
	"provider": `o.provider, o.provider`,
	"scope":    `l.scope_id, o.scope_name`,
	"project":  `o.project_id, o.project_name`,
	"status":   `o.status, o.status`,
	"assignee": `jsonb_array_elements_text(o.assignees), ''`,
}

// Facets reads the distinct values and leaves the rest to the shared reference
// implementation. There are few of them, and PostgreSQL's idea of upper and lower
// case depends on how the database was created.
func (s *Store) Facets(ctx context.Context, workspaceID string, q ws.Query, dimension, search, after string, limit int) ([]*v1.WorkStationFilterOption, error) {
	columns, ok := facets[dimension]
	if !ok {
		return nil, ws.ErrInvalid
	}
	var options []*v1.WorkStationFilterOption
	err := s.choose(ctx, workspaceID, q, "DISTINCT "+columns, func(*statement) {}, func(rows *stdsql.Rows) error {
		option := &v1.WorkStationFilterOption{}
		if err := rows.Scan(&option.Id, &option.Name); err != nil {
			return err
		}
		if dimension == "assignee" {
			option.Name = option.Id
		}
		options = append(options, option)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query work station %s options: %w", dimension, err)
	}
	return ws.SelectOptions(options, search, after, limit), nil
}

// --- Deleting --------------------------------------------------------------

func (s *Store) PruneSnapshot(ctx context.Context, workspaceID, connectionID, scopeID, token string) error {
	// Cascades to the observations.
	if _, err := s.client.WorkStationSnapshot.Delete().Where(
		entsnap.WorkspaceID(workspaceID), entsnap.ConnectionID(connectionID), entsnap.ScopeID(scopeID), entsnap.Token(token),
	).Exec(ctx); err != nil {
		return fmt.Errorf("delete work station snapshot: %w", err)
	}
	return nil
}

func (s *Store) Collect(ctx context.Context) error {
	for {
		res, err := s.client.ExecContext(ctx, `
			DELETE FROM work_station_snapshots WHERE id = ANY(ARRAY(
				SELECT n.id FROM work_station_snapshots n
				WHERE n.observed_at < now() - make_interval(secs => $1) AND NOT EXISTS (
					SELECT 1 FROM work_station_connections c JOIN work_station_scopes s ON s.connection_row = c.id
					WHERE c.workspace_id = n.workspace_id AND c.connection_id = n.connection_id AND s.scope_id = n.scope_id AND n.token <> ''
					AND (s.snapshot = n.token OR s.batches @> to_jsonb(n.token))
				)
				LIMIT $2 FOR UPDATE SKIP LOCKED
			))`, ws.OrphanGrace.Seconds(), collectBatch)
		if err != nil {
			return fmt.Errorf("delete orphaned work station snapshots: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("delete orphaned work station snapshots: %w", err)
		}
		if n == 0 {
			return nil
		}
	}
}
