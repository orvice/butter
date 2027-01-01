package postgres

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"butterfly.orx.me/core/log"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/ent"
	entresource "go.orx.me/apps/butter/internal/ent/configresource"
	"go.orx.me/apps/butter/internal/ent/predicate"
	"go.orx.me/apps/butter/internal/postgres"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/secretbox"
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
	// cut takes out of a message what must not be readable in the database, and
	// returns it as a message of its own; merging the two restores the whole. It is
	// nil for a kind without credentials.
	cut     func(M) M
	keyring *secretbox.Keyring
}

// encode returns what the columns of a row hold of m, which it takes apart.
func (r resource[T, M]) encode(ctx context.Context, m M) (spec []byte, credential, keyID string, err error) {
	if r.cut != nil {
		if secret := r.cut(m); proto.Size(secret) > 0 {
			plain, err := proto.Marshal(secret)
			if err != nil {
				return nil, "", "", err
			}
			if credential, keyID, err = r.keyring.Encrypt(ctx, plain); err != nil {
				return nil, "", "", fmt.Errorf("seal the credentials: %w", err)
			}
		}
	}
	spec, err = postgres.EncodeSpec(m)
	return spec, credential, keyID, err
}

// unsealed reports whether the spec m holds its credentials itself. A version that
// does not know the credential column wrote it, and left that column as it was.
func (r resource[T, M]) unsealed(m M) bool {
	return r.cut != nil && proto.Size(r.cut(proto.Clone(m).(M))) > 0
}

func (r resource[T, M]) mapError(workspaceID, key string, err error) error {
	return mapError(r.label, workspaceID, key, err)
}

func (r resource[T, M]) row(workspaceID, key string) []predicate.ConfigResource {
	return []predicate.ConfigResource{entresource.Kind(r.kind), entresource.WorkspaceID(workspaceID), entresource.Key(key)}
}

func (r resource[T, M]) decode(ctx context.Context, row *ent.ConfigResource) (M, error) {
	m := M(new(T))
	if err := postgres.DecodeSpec(row.Spec, m); err != nil {
		return nil, fmt.Errorf("unmarshal %s %q (workspace %q): %w", r.label, row.Key, row.WorkspaceID, err)
	}
	if row.Credential == "" || r.unsealed(m) {
		return m, nil
	}
	plain, err := r.keyring.Decrypt(ctx, row.Credential, row.CredentialKeyID)
	if errors.Is(err, secretbox.ErrUnreadable) {
		// One resource without its credentials must not keep the others from loading,
		// nor itself from being deleted or given new ones.
		log.FromContext(ctx).Error("credentials cannot be read and have to be entered again",
			"resource", r.label, "workspace_id", row.WorkspaceID, "id", row.Key, "err", err)
		return m, nil
	}
	secret := M(new(T))
	if err == nil {
		err = proto.Unmarshal(plain, secret)
	}
	if err != nil {
		return nil, fmt.Errorf("open the credentials of %s %q (workspace %q): %w", r.label, row.Key, row.WorkspaceID, err)
	}
	proto.Merge(m, secret)
	return m, nil
}

// seal seals the credentials of the resources that an earlier version stored, or
// one that still runs beside this one. One that fails does not keep the others
// from it.
func (r resource[T, M]) seal(ctx context.Context) error {
	rows, err := r.client.ConfigResource.Query().Where(entresource.Kind(r.kind)).Order(entresource.ByID()).All(ctx)
	if err != nil {
		return fmt.Errorf("list %ss: %w", r.label, err)
	}
	var errs []error
	for _, row := range rows {
		if err := r.sealRow(ctx, row); err != nil {
			errs = append(errs, fmt.Errorf("seal the credentials of %s %q (workspace %q): %w", r.label, row.Key, row.WorkspaceID, err))
		}
	}
	return errors.Join(errs...)
}

func (r resource[T, M]) sealRow(ctx context.Context, row *ent.ConfigResource) error {
	m := M(new(T))
	if err := postgres.DecodeSpec(row.Spec, m); err != nil || !r.unsealed(m) {
		return err
	}
	// Before the transaction, since it can take another connection to get the key.
	spec, credential, keyID, err := r.encode(ctx, m)
	if err != nil {
		return err
	}
	return postgres.WithTx(ctx, r.client, func(tx *ent.Tx) error {
		now, err := tx.ConfigResource.Query().Where(entresource.ID(row.ID)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) || err == nil && !bytes.Equal(now.Spec, row.Spec) {
			return nil // edited meanwhile, and so sealed, or something for the next pass
		}
		if err != nil {
			return err
		}
		return tx.ConfigResource.UpdateOne(now).SetSpec(spec).SetCredential(credential).SetCredentialKeyID(keyID).Exec(ctx)
	})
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
		m, err := r.decode(ctx, row)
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
	return r.decode(ctx, row)
}

func (r resource[T, M]) create(ctx context.Context, workspaceID string, m M) (M, error) {
	clone := proto.Clone(m).(M)
	r.own(clone, workspaceID)
	key := r.key(clone)
	spec, credential, keyID, err := r.encode(ctx, proto.Clone(clone).(M))
	if err != nil {
		return nil, r.mapError(workspaceID, key, err)
	}
	if err := r.client.ConfigResource.Create().
		SetKind(r.kind).SetWorkspaceID(workspaceID).SetKey(key).SetSpec(spec).
		SetCredential(credential).SetCredentialKeyID(keyID).
		Exec(ctx); err != nil {
		return nil, r.mapError(workspaceID, key, err)
	}
	return clone, nil
}

func (r resource[T, M]) update(ctx context.Context, workspaceID string, m M) (M, error) {
	clone := proto.Clone(m).(M)
	r.own(clone, workspaceID)
	key := r.key(clone)
	spec, credential, keyID, err := r.encode(ctx, proto.Clone(clone).(M))
	if err != nil {
		return nil, r.mapError(workspaceID, key, err)
	}
	n, err := r.client.ConfigResource.Update().Where(r.row(workspaceID, key)...).
		SetSpec(spec).SetCredential(credential).SetCredentialKeyID(keyID).Save(ctx)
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
