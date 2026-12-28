package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.orx.me/apps/butter/internal/ent"
	entconn "go.orx.me/apps/butter/internal/ent/workstationconnection"
	enthost "go.orx.me/apps/butter/internal/ent/workstationhost"
	"go.orx.me/apps/butter/internal/postgres"
	ws "go.orx.me/apps/butter/internal/workstation"
)

// --- Hosts -----------------------------------------------------------------

func toHost(row *ent.WorkStationHost) ws.Host {
	return ws.Host{ID: row.ID, Name: row.Name, APIBaseURL: row.APIBaseURL, WebBaseURL: row.WebBaseURL, Profile: row.Profile, Revision: row.Revision}
}

func (s *Store) ListHosts(ctx context.Context) ([]ws.Host, error) {
	rows, err := s.client.WorkStationHost.Query().Order(enthost.ByName(), enthost.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list work station hosts: %w", err)
	}
	out := []ws.Host{ws.CloudHost()}
	for _, row := range rows {
		out = append(out, toHost(row))
	}
	return out, nil
}

func (s *Store) GetHost(ctx context.Context, id string) (ws.Host, error) {
	if id == ws.PlaneCloudHost {
		return ws.CloudHost(), nil
	}
	row, err := s.client.WorkStationHost.Get(ctx, id)
	if ent.IsNotFound(err) {
		return ws.Host{}, ws.ErrNotFound
	}
	if err != nil {
		return ws.Host{}, fmt.Errorf("get work station host %q: %w", id, err)
	}
	return toHost(row), nil
}

func (s *Store) SaveHost(ctx context.Context, h ws.Host, revision int64) error {
	if h.ID == ws.PlaneCloudHost {
		return ws.ErrInvalid
	}
	if revision == 0 {
		err := s.client.WorkStationHost.Create().
			SetID(h.ID).SetName(h.Name).SetAPIBaseURL(h.APIBaseURL).SetWebBaseURL(h.WebBaseURL).SetProfile(h.Profile).SetRevision(h.Revision).
			Exec(ctx)
		if _, dup := postgres.UniqueViolation(err); dup {
			return ws.ErrConflict
		}
		if err != nil {
			return fmt.Errorf("create work station host %q: %w", h.ID, err)
		}
		return nil
	}
	n, err := s.client.WorkStationHost.Update().
		Where(enthost.ID(h.ID), enthost.Revision(revision)).
		SetName(h.Name).SetAPIBaseURL(h.APIBaseURL).SetWebBaseURL(h.WebBaseURL).SetProfile(h.Profile).SetRevision(h.Revision).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("update work station host %q: %w", h.ID, err)
	}
	if n == 0 {
		return ws.ErrConflict
	}
	return nil
}

func (s *Store) DeleteHost(ctx context.Context, id string, revision int64) error {
	if id == ws.PlaneCloudHost {
		return ws.ErrInvalid
	}
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		used, err := tx.WorkStationConnection.Query().Where(entconn.HostID(id)).Exist(ctx)
		if err != nil {
			return fmt.Errorf("find connections of work station host %q: %w", id, err)
		}
		if used {
			return ws.ErrConflict
		}
		n, err := tx.WorkStationHost.Delete().Where(enthost.ID(id), enthost.Revision(revision)).Exec(ctx)
		if err != nil {
			return fmt.Errorf("delete work station host %q: %w", id, err)
		}
		if n > 0 {
			return nil
		}
		if _, err := tx.WorkStationHost.Get(ctx, id); ent.IsNotFound(err) {
			return nil
		} else if err != nil {
			return fmt.Errorf("get work station host %q: %w", id, err)
		}
		return ws.ErrConflict
	})
}

// --- Budgets ---------------------------------------------------------------

func (s *Store) ReserveBudget(ctx context.Context, key string, spacing time.Duration) (time.Duration, error) {
	var reserved bool
	granted, err := s.one(ctx, `
		INSERT INTO work_station_budgets AS b (id, next_at) VALUES ($1, clock_timestamp() + make_interval(secs => $2))
		ON CONFLICT (id) DO UPDATE SET next_at = excluded.next_at WHERE b.next_at <= clock_timestamp()
		RETURNING true`, []any{key, spacing.Seconds()}, &reserved)
	if err != nil {
		return 0, fmt.Errorf("reserve work station budget: %w", err)
	}
	if granted {
		return 0, nil
	}
	var seconds float64
	if ok, err := s.one(ctx, `SELECT extract(epoch FROM next_at - clock_timestamp())::float8 FROM work_station_budgets WHERE id = $1`, []any{key}, &seconds); err != nil {
		return 0, fmt.Errorf("read work station budget: %w", err)
	} else if !ok {
		return 0, errors.New("work station budget is gone")
	}
	return max(time.Duration(seconds*float64(time.Second)), time.Millisecond), nil
}

func (s *Store) DeferBudget(ctx context.Context, key string, delay time.Duration) error {
	if _, err := s.client.ExecContext(ctx, `
		INSERT INTO work_station_budgets AS b (id, next_at) VALUES ($1, clock_timestamp() + make_interval(secs => $2))
		ON CONFLICT (id) DO UPDATE SET next_at = greatest(b.next_at, excluded.next_at)`,
		key, max(delay, 0).Seconds()); err != nil {
		return fmt.Errorf("defer work station budget: %w", err)
	}
	return nil
}
