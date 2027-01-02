// Package postgres implements quota.Repository backed by PostgreSQL, and the
// check that the other stores make in their transactions.
package postgres

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"go.orx.me/apps/butter/internal/ent"
	entlimit "go.orx.me/apps/butter/internal/ent/quotalimit"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type Store struct {
	client *ent.Client
}

var _ quota.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// Check is to be called in a transaction that has just created something. If that
// was one too many, it returns an *quota.ExceededError, and the transaction has to
// be rolled back. Creating first has a name that is taken refused as such, whatever
// the limit. It also keeps the lock short: nothing is left to do but to commit.
//
// scope is whose things are counted, a workspace or a user. count counts them, the
// new one included; it runs when all who came before have committed, and sees what
// they did, as every statement of a transaction does in READ COMMITTED.
func Check(ctx context.Context, tx *ent.Tx, workspaceID string, resource agentsv1.QuotaResource, scope string, count func(context.Context) (int, error)) error {
	return check(ctx, tx, workspaceID, resource, count, func() error { return Lock(ctx, tx, resource, scope) })
}

// Precheck is Check without the lock, for before something slow. It refuses what
// is too much already, and misses what others are about to add.
func Precheck(ctx context.Context, tx *ent.Tx, workspaceID string, resource agentsv1.QuotaResource, count func(context.Context) (int, error)) error {
	return check(ctx, tx, workspaceID, resource, count, func() error { return nil })
}

func check(ctx context.Context, tx *ent.Tx, workspaceID string, resource agentsv1.QuotaResource, count func(context.Context) (int, error), lock func() error) error {
	limit, err := limitOf(ctx, tx.QuotaLimit, workspaceID, resource)
	if err != nil || limit.Unlimited {
		return err
	}
	if err := lock(); err != nil {
		return err
	}
	n, err := count(ctx)
	if err != nil {
		return fmt.Errorf("count what is limited: %w", err)
	}
	return limit.Check(resource, int64(n)-1)
}

// Lock has those who change how many there are of scope's things take turns until
// their transactions end.
func Lock(ctx context.Context, tx *ent.Tx, resource agentsv1.QuotaResource, scope string) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "quota "+resource.String()+" "+scope); err != nil {
		return fmt.Errorf("lock what is limited: %w", err)
	}
	return nil
}

func limitOf(ctx context.Context, limits *ent.QuotaLimitClient, workspaceID string, resource agentsv1.QuotaResource) (quota.Limit, error) {
	rows, err := limits.Query().Where(entlimit.Resource(resource.String()), entlimit.WorkspaceIDIn("", workspaceID)).All(ctx)
	if err != nil {
		return quota.Limit{}, fmt.Errorf("read limit: %w", err)
	}
	limit := quota.Limit{Unlimited: true}
	for _, row := range rows {
		if row.WorkspaceID == workspaceID {
			return decode(row), nil
		}
		limit = decode(row)
	}
	return limit, nil
}

func decode(row *ent.QuotaLimit) quota.Limit {
	if row.Max == nil {
		return quota.Limit{Unlimited: true}
	}
	return quota.Limit{Max: *row.Max}
}

func (s *Store) Limit(ctx context.Context, workspaceID string, resource agentsv1.QuotaResource) (quota.Limit, error) {
	return limitOf(ctx, s.client.QuotaLimit, workspaceID, resource)
}

func (s *Store) Get(ctx context.Context, workspaceID string) (quota.Limits, error) {
	all, err := list(ctx, s.client.QuotaLimit.Query().Where(entlimit.WorkspaceID(workspaceID)))
	if err != nil {
		return nil, err
	}
	if limits, ok := all[workspaceID]; ok {
		return limits, nil
	}
	return quota.Limits{}, nil
}

func (s *Store) List(ctx context.Context) (map[string]quota.Limits, error) {
	return list(ctx, s.client.QuotaLimit.Query())
}

func list(ctx context.Context, query *ent.QuotaLimitQuery) (map[string]quota.Limits, error) {
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("read limits: %w", err)
	}
	out := map[string]quota.Limits{}
	for _, row := range rows {
		resource, ok := agentsv1.QuotaResource_value[row.Resource]
		if !ok {
			continue // of a newer version
		}
		if out[row.WorkspaceID] == nil {
			out[row.WorkspaceID] = quota.Limits{}
		}
		out[row.WorkspaceID][agentsv1.QuotaResource(resource)] = decode(row)
	}
	return out, nil
}

func (s *Store) Change(ctx context.Context, workspaceID string, set quota.Limits, remove []agentsv1.QuotaResource) (quota.Limits, error) {
	for _, limit := range set {
		if !limit.Unlimited && limit.Max < 0 {
			return nil, quota.ErrNegative
		}
	}
	before := quota.Limits{}
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// One change at a time, so that what each finds is what it replaces.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "quota limits "+workspaceID); err != nil {
			return err
		}
		all, err := list(ctx, tx.QuotaLimit.Query().Where(entlimit.WorkspaceID(workspaceID)))
		if err != nil {
			return err
		}
		if limits, ok := all[workspaceID]; ok {
			before = limits
		}
		var names []string
		for _, resource := range slices.AppendSeq(slices.Clone(remove), maps.Keys(set)) {
			names = append(names, resource.String())
		}
		if _, err := tx.QuotaLimit.Delete().Where(entlimit.WorkspaceID(workspaceID), entlimit.ResourceIn(names...)).Exec(ctx); err != nil {
			return err
		}
		for resource, limit := range set {
			create := tx.QuotaLimit.Create().SetWorkspaceID(workspaceID).SetResource(resource.String())
			if !limit.Unlimited {
				create.SetMax(limit.Max)
			}
			if err := create.Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("change limits: %w", err)
	}
	return before, nil
}
