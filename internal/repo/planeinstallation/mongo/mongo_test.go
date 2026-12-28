package mongo

import (
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"go.orx.me/apps/butter/internal/mongotest"
	cryptomemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	planemongo "go.orx.me/apps/butter/internal/repo/plane/mongo"
	repo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	"go.orx.me/apps/butter/internal/repo/planeinstallation/repotest"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repo.Repository {
		store := New(mongotest.New(t), secretbox.NewKeyring(cryptomemory.New()))
		if err := store.EnsureIndexes(t.Context()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
		return store
	})
}

func TestTokensAreSealed(t *testing.T) {
	store := New(mongotest.New(t), secretbox.NewKeyring(cryptomemory.New()))
	if _, err := store.Upsert(t.Context(), "ws", "app", &agentsv1.PlaneInstallation{AppId: "app", PlaneWorkspaceId: "pw", AppInstallationId: "ext"}, repo.Tokens{AccessToken: "private-token"}); err != nil {
		t.Fatal(err)
	}
	var stored doc
	if err := store.c.FindOne(t.Context(), bson.M{}).Decode(&stored); err != nil {
		t.Fatal(err)
	}
	if stored.Token == "private-token" || stored.Token == "" || stored.TokenKey == "" {
		t.Fatal("the token was not encrypted")
	}
}

func TestDeletingTheAppFreesTheInstallation(t *testing.T) {
	db := mongotest.New(t)
	apps, store := planemongo.New(db), New(db, secretbox.NewKeyring(cryptomemory.New()))
	if err := errors.Join(apps.EnsureIndexes(t.Context()), store.EnsureIndexes(t.Context())); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"app", "app-again"} {
		in := &agentsv1.PlaneInstallation{AppId: id, PlaneWorkspaceId: "pw", AppInstallationId: "ext"}
		if _, err := apps.CreateApp(t.Context(), "ws", &agentsv1.PlaneApp{Id: id, ClientId: "client"}, planerepo.AppCredentials{}); err != nil {
			t.Fatalf("CreateApp %s: %v", id, err)
		}
		if _, err := store.Upsert(t.Context(), "ws", id, in, repo.Tokens{AccessToken: "x"}); err != nil {
			t.Fatalf("installing %s: %v", id, err)
		}
		if err := apps.DeleteApp(t.Context(), "ws", id); err != nil {
			t.Fatalf("DeleteApp %s: %v", id, err)
		}
		if list, err := store.List(t.Context(), "ws", id); err != nil || len(list) != 0 {
			t.Errorf("installations of the deleted app = %v, %v", list, err)
		}
	}
}
