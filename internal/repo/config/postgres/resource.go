package postgres

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/ent"
	entresource "go.orx.me/apps/butter/internal/ent/configresource"
	"go.orx.me/apps/butter/internal/ent/predicate"
	"go.orx.me/apps/butter/internal/postgres"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
)

// resource stores one kind of configuration in config_resources.
type resource[T any, M interface {
	*T
	proto.Message
}] struct {
	client *ent.Client
	kind   string // the kind column; never change one that is in use
	label  string // for errors
	key    func(M) string
	// own stamps the workspace a message belongs to.
	own func(M, string)
}

func (r resource[T, M]) mapError(workspaceID, key string, err error) error {
	return mapError(r.label, workspaceID, key, err)
}

func (r resource[T, M]) row(workspaceID, key string) []predicate.ConfigResource {
	return []predicate.ConfigResource{entresource.Kind(r.kind), entresource.WorkspaceID(workspaceID), entresource.Key(key)}
}

func (r resource[T, M]) decode(row *ent.ConfigResource) (M, error) {
	m := M(new(T))
	if err := postgres.DecodeSpec(row.Spec, m); err != nil {
		return nil, fmt.Errorf("unmarshal %s %q (workspace %q): %w", r.label, row.Key, row.WorkspaceID, err)
	}
	return m, nil
}

// find returns the matching resources in the order they were created.
func (r resource[T, M]) find(ctx context.Context, where ...predicate.ConfigResource) ([]M, error) {
	rows, err := r.client.ConfigResource.Query().
		Where(entresource.Kind(r.kind)).Where(where...).
		Order(entresource.ByID()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list %ss: %w", r.label, err)
	}
	out := make([]M, 0, len(rows))
	for _, row := range rows {
		m, err := r.decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (r resource[T, M]) list(ctx context.Context, workspaceID string) ([]M, error) {
	return r.find(ctx, entresource.WorkspaceID(workspaceID))
}

func (r resource[T, M]) all(ctx context.Context) ([]M, error) { return r.find(ctx) }

func (r resource[T, M]) get(ctx context.Context, workspaceID, key string) (M, error) {
	row, err := r.client.ConfigResource.Query().Where(r.row(workspaceID, key)...).Only(ctx)
	if err != nil {
		return nil, r.mapError(workspaceID, key, err)
	}
	return r.decode(row)
}

func (r resource[T, M]) create(ctx context.Context, workspaceID string, m M) (M, error) {
	clone := proto.Clone(m).(M)
	r.own(clone, workspaceID)
	key := r.key(clone)
	spec, err := postgres.EncodeSpec(clone)
	if err != nil {
		return nil, r.mapError(workspaceID, key, err)
	}
	if err := r.client.ConfigResource.Create().
		SetKind(r.kind).SetWorkspaceID(workspaceID).SetKey(key).SetSpec(spec).
		Exec(ctx); err != nil {
		return nil, r.mapError(workspaceID, key, err)
	}
	return clone, nil
}

func (r resource[T, M]) update(ctx context.Context, workspaceID string, m M) (M, error) {
	clone := proto.Clone(m).(M)
	r.own(clone, workspaceID)
	key := r.key(clone)
	spec, err := postgres.EncodeSpec(clone)
	if err != nil {
		return nil, r.mapError(workspaceID, key, err)
	}
	n, err := r.client.ConfigResource.Update().Where(r.row(workspaceID, key)...).SetSpec(spec).Save(ctx)
	if err == nil && n == 0 {
		err = configrepo.ErrNotFound
	}
	if err != nil {
		return nil, r.mapError(workspaceID, key, err)
	}
	return clone, nil
}

func (r resource[T, M]) delete(ctx context.Context, workspaceID, key string) error {
	n, err := r.client.ConfigResource.Delete().Where(r.row(workspaceID, key)...).Exec(ctx)
	if err == nil && n == 0 {
		err = configrepo.ErrNotFound
	}
	if err != nil {
		return r.mapError(workspaceID, key, err)
	}
	return nil
}
