// Package postgres implements workstation.Repository backed by PostgreSQL.
//
// A connection and its scopes are the boundary every change is made in: a change
// names the version it read. What a scan found is written before that, as a
// snapshot of its own, and becomes visible when a scope refers to the snapshot.
package postgres

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	entconn "go.orx.me/apps/butter/internal/ent/workstationconnection"
	entscope "go.orx.me/apps/butter/internal/ent/workstationscope"
	"go.orx.me/apps/butter/internal/postgres"
	ws "go.orx.me/apps/butter/internal/workstation"
)

// dueLimit is how many connections Due returns at most.
const dueLimit = 100

// Store implements workstation.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ ws.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

// one runs a query for one row of the given values.
func (s *Store) one(ctx context.Context, query string, args []any, dest ...any) (bool, error) {
	rows, err := s.client.QueryContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return false, rows.Err()
	}
	return true, rows.Scan(dest...)
}

func (s *Store) Now(ctx context.Context) (time.Time, error) {
	var now time.Time
	if _, err := s.one(ctx, `SELECT clock_timestamp()`, nil, &now); err != nil {
		return time.Time{}, fmt.Errorf("read database time: %w", err)
	}
	return now.UTC(), nil
}

// --- Encoding --------------------------------------------------------------

// encodeRecord returns what has no column of its own.
func encodeRecord(r ws.Record) ([]byte, error) {
	r.Scopes = nil // the credential is never in JSON
	spec, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("marshal work station connection %q: %w", r.ID, err)
	}
	return spec, nil
}

// encodeScope returns the scope without the tokens of a pending scan, which can
// be many, and those tokens.
func encodeScope(sc ws.Scope) (spec []byte, batches []string, err error) {
	if sc.Pending != nil {
		pending := *sc.Pending
		pending.Batches, batches = nil, pending.Batches
		sc.Pending = &pending
	}
	if spec, err = json.Marshal(sc); err != nil {
		return nil, nil, fmt.Errorf("marshal work station scope %q: %w", sc.ID, err)
	}
	return spec, batches, nil
}

func decode(row *ent.WorkStationConnection) (ws.Record, error) {
	var r ws.Record
	if err := json.Unmarshal(row.Spec, &r); err != nil {
		return ws.Record{}, fmt.Errorf("unmarshal work station connection %q: %w", row.ConnectionID, err)
	}
	r.Credential = ws.Credential{Ciphertext: row.Credential, KeyID: row.CredentialKeyID}
	r.Scopes = make([]ws.Scope, 0, len(row.Edges.Scopes))
	for _, scope := range row.Edges.Scopes {
		var sc ws.Scope
		if err := json.Unmarshal(scope.Spec, &sc); err != nil {
			return ws.Record{}, fmt.Errorf("unmarshal work station scope %q: %w", scope.ScopeID, err)
		}
		if sc.Pending != nil {
			sc.Pending.Batches = scope.Batches
		}
		r.Scopes = append(r.Scopes, sc)
	}
	return r, nil
}

// --- Reading ---------------------------------------------------------------

// read loads connections and their scopes as they are at one moment.
func (s *Store) read(ctx context.Context, where func(*ent.WorkStationConnectionQuery)) ([]ws.Record, error) {
	tx, err := s.client.BeginTx(ctx, &stdsql.TxOptions{Isolation: stdsql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // nothing to commit
	query := tx.WorkStationConnection.Query().
		WithScopes(func(q *ent.WorkStationScopeQuery) { q.Order(entscope.ByPosition()) }).
		Order(entconn.ByID())
	where(query)
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("read work station connections: %w", err)
	}
	out := make([]ws.Record, 0, len(rows))
	for _, row := range rows {
		r, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Store) List(ctx context.Context, workspaceID string) ([]ws.Record, error) {
	return s.read(ctx, func(q *ent.WorkStationConnectionQuery) { q.Where(entconn.WorkspaceID(workspaceID)) })
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (ws.Record, error) {
	records, err := s.read(ctx, func(q *ent.WorkStationConnectionQuery) {
		q.Where(entconn.WorkspaceID(workspaceID), entconn.ConnectionID(id))
	})
	if err != nil {
		return ws.Record{}, err
	}
	if len(records) == 0 {
		return ws.Record{}, ws.ErrNotFound
	}
	return records[0], nil
}

// Due returns the connections with a scope that is due and that nobody scans,
// the longest due first.
func (s *Store) Due(ctx context.Context) ([]ws.Record, error) {
	rows, err := s.client.QueryContext(ctx, `
		SELECT c.id FROM work_station_connections c JOIN work_station_scopes s ON s.connection_row = c.id
		WHERE NOT c.paused AND c.credential <> '' AND NOT s.hidden AND s.due <= now() AND s.lease_until <= now()
		GROUP BY c.id ORDER BY min(s.due), c.id LIMIT $1`, dueLimit)
	if err != nil {
		return nil, fmt.Errorf("list due work station connections: %w", err)
	}
	defer rows.Close()
	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("list due work station connections: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list due work station connections: %w", err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return s.read(ctx, func(q *ent.WorkStationConnectionQuery) { q.Where(entconn.IDIn(ids...)) })
}

func (s *Store) HostInUse(ctx context.Context, id string) (bool, error) {
	used, err := s.client.WorkStationConnection.Query().Where(entconn.HostID(id)).Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("find connections of work station host %q: %w", id, err)
	}
	return used, nil
}

// --- Writing ---------------------------------------------------------------

func (s *Store) Create(ctx context.Context, r ws.Record) error {
	spec, err := encodeRecord(r)
	if err != nil {
		return err
	}
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		row, err := tx.WorkStationConnection.Create().
			SetWorkspaceID(r.WorkspaceID).SetConnectionID(r.ID).SetVersion(r.Version).SetPaused(r.Paused).SetHostID(r.HostID).
			SetCredential(r.Credential.Ciphertext).SetCredentialKeyID(r.Credential.KeyID).SetSpec(spec).
			Save(ctx)
		if err != nil {
			return err
		}
		return syncScopes(ctx, tx, row.ID, r.Scopes)
	})
	if _, dup := postgres.UniqueViolation(err); dup {
		return ws.ErrConflict
	}
	if err != nil {
		return fmt.Errorf("create work station connection %q: %w", r.ID, err)
	}
	return nil
}

func (s *Store) CAS(ctx context.Context, before ws.Record, after *ws.Record, f *ws.Fence) (bool, error) {
	var spec []byte
	if after != nil {
		var err error
		if spec, err = encodeRecord(*after); err != nil {
			return false, err
		}
	}
	changed := false
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// Every change goes through this row, so its lock keeps the scopes as
		// they are until the commit.
		query := tx.WorkStationConnection.Query().
			Where(entconn.WorkspaceID(before.WorkspaceID), entconn.ConnectionID(before.ID)).
			ForUpdate()
		row, err := query.Only(ctx)
		if ent.IsNotFound(err) || err == nil && row.Version != before.Version {
			return nil
		}
		if err != nil {
			return err
		}
		if f != nil {
			live, err := tx.WorkStationScope.Query().
				Where(entscope.ConnectionRow(row.ID), entscope.Claim(f.Token), func(q *sql.Selector) {
					q.Where(sql.P(func(b *sql.Builder) { b.WriteString("clock_timestamp() < ").Arg(f.Until) }))
				}).
				Exist(ctx)
			if err != nil || !live {
				return err
			}
		}
		changed = true
		if after == nil {
			return tx.WorkStationConnection.DeleteOne(row).Exec(ctx) // cascades to the scopes
		}
		if err := row.Update().
			SetVersion(after.Version).SetPaused(after.Paused).SetHostID(after.HostID).
			SetCredential(after.Credential.Ciphertext).SetCredentialKeyID(after.Credential.KeyID).SetSpec(spec).
			Exec(ctx); err != nil {
			return err
		}
		return syncScopes(ctx, tx, row.ID, after.Scopes)
	})
	if err != nil {
		return false, fmt.Errorf("change work station connection %q: %w", before.ID, err)
	}
	return changed, nil
}

// syncScopes makes the stored scopes of a connection those given. It writes only
// what differs: a change is usually about one of up to a hundred scopes.
func syncScopes(ctx context.Context, tx *ent.Tx, connection int, scopes []ws.Scope) error {
	stored, err := tx.WorkStationScope.Query().Where(entscope.ConnectionRow(connection)).All(ctx)
	if err != nil {
		return err
	}
	left := make(map[string]*ent.WorkStationScope, len(stored))
	for _, row := range stored {
		left[row.ScopeID] = row
	}
	var added []*ent.WorkStationScopeCreate
	for i, sc := range scopes {
		spec, batches, err := encodeScope(sc)
		if err != nil {
			return err
		}
		row := left[sc.ID]
		delete(left, sc.ID)
		switch {
		case row == nil:
			added = append(added, tx.WorkStationScope.Create().
				SetConnectionRow(connection).SetScopeID(sc.ID).SetPosition(i).
				SetHidden(sc.Hidden).SetDue(sc.Due).SetLeaseUntil(sc.LeaseUntil).SetClaim(sc.Claim).
				SetSnapshot(sc.Snapshot).SetBatches(batches).SetSpec(spec))
		case row.Position != i || string(row.Spec) != string(spec) || !slices.Equal(row.Batches, batches):
			if err := row.Update().
				SetPosition(i).
				SetHidden(sc.Hidden).SetDue(sc.Due).SetLeaseUntil(sc.LeaseUntil).SetClaim(sc.Claim).
				SetSnapshot(sc.Snapshot).SetBatches(batches).SetSpec(spec).
				Exec(ctx); err != nil {
				return err
			}
		}
	}
	if len(added) > 0 {
		if err := tx.WorkStationScope.CreateBulk(added...).Exec(ctx); err != nil {
			return err
		}
	}
	if len(left) == 0 {
		return nil
	}
	removed := make([]int, 0, len(left))
	for _, row := range left {
		removed = append(removed, row.ID)
	}
	_, err = tx.WorkStationScope.Delete().Where(entscope.IDIn(removed...)).Exec(ctx)
	return err
}
