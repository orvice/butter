package postgres_test

import (
	"database/sql"
	"errors"
	"testing"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	cryptomemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	planepostgres "go.orx.me/apps/butter/internal/repo/plane/postgres"
	repo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	"go.orx.me/apps/butter/internal/repo/planeinstallation/postgres"
	"go.orx.me/apps/butter/internal/repo/planeinstallation/repotest"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func setup(t *testing.T) (*postgres.Store, *ent.Client, *sql.DB) {
	t.Helper()
	client, db := pgtest.New(t)
	return postgres.New(client, secretbox.NewKeyring(cryptomemory.New())), client, db
}

func createApp(t *testing.T, client *ent.Client, workspaceID, id, clientID string) {
	t.Helper()
	if _, err := planepostgres.New(client).CreateApp(t.Context(), workspaceID, &agentsv1.PlaneApp{Id: id, ClientId: clientID}, planerepo.AppCredentials{}); err != nil {
		t.Fatalf("CreateApp %s: %v", id, err)
	}
}

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repo.Repository {
		store, client, _ := setup(t)
		for id, workspaceID := range repotest.Apps {
			createApp(t, client, workspaceID, id, id)
		}
		return store
	})
}

func TestTokensAreSealed(t *testing.T) {
	store, client, db := setup(t)
	createApp(t, client, "ws", "app", "client")
	in := &agentsv1.PlaneInstallation{AppId: "app", PlaneWorkspaceId: "pw", AppInstallationId: "ext"}
	if _, err := store.Upsert(t.Context(), "ws", "app", in, repo.Tokens{AccessToken: "private-token"}); err != nil {
		t.Fatal(err)
	}
	var row string
	if err := db.QueryRowContext(t.Context(), `SELECT p::text FROM plane_installations p WHERE access_token <> '' AND access_token_key_id <> '' AND p::text NOT LIKE '%private-token%'`).Scan(&row); err != nil {
		t.Errorf("no row with only a sealed token: %v", err)
	}
}

func TestDeletingTheAppFreesTheInstallation(t *testing.T) {
	store, client, _ := setup(t)
	for _, id := range []string{"app", "app-again"} {
		createApp(t, client, "ws", id, "client")
		in := &agentsv1.PlaneInstallation{AppId: id, PlaneWorkspaceId: "pw", AppInstallationId: "ext"}
		if _, err := store.Upsert(t.Context(), "ws", id, in, repo.Tokens{AccessToken: "x"}); err != nil {
			t.Fatalf("installing %s: %v", id, err)
		}
		if err := planepostgres.New(client).DeleteApp(t.Context(), "ws", id); err != nil {
			t.Fatalf("DeleteApp %s: %v", id, err)
		}
		if list, err := store.List(t.Context(), "ws", id); err != nil || len(list) != 0 {
			t.Errorf("installations of the deleted app = %v, %v", list, err)
		}
		if _, err := store.Upsert(t.Context(), "ws", id, in, repo.Tokens{AccessToken: "x"}); !errors.Is(err, repo.ErrNotFound) {
			t.Errorf("installing a deleted app: %v, want ErrNotFound", err)
		}
	}
}
