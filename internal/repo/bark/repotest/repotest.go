// Package repotest is a conformance suite every bark.Repository implementation
// must pass.
package repotest

import (
	"errors"
	"testing"

	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Factory builds a fresh, empty repository per test.
type Factory func(t *testing.T) barkrepo.Repository

func dest(id, key string) *agentsv1.BarkDestination {
	return &agentsv1.BarkDestination{
		Id:              id,
		Key:             key,
		Name:            key,
		ServerUrl:       "https://bark.example.com",
		OutboundEnabled: true,
		Level:           "active",
		Metadata:        map[string]string{"owner": "ops"},
	}
}

// Run exercises the conformance suite against the factory's repository.
func Run(t *testing.T, factory Factory) {
	t.Run("CRUDAndWorkspaceIsolation", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()

		created, err := repo.Create(ctx, "ws1", dest("d1", "phone"), barkrepo.Credential{Ciphertext: "ct", KeyID: "k1"})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil {
			t.Fatal("timestamps not stamped")
		}
		if created.GetWorkspaceId() != "ws1" {
			t.Fatalf("workspace_id = %q", created.GetWorkspaceId())
		}
		if created.GetMetadata()["owner"] != "ops" {
			t.Fatalf("metadata = %v", created.GetMetadata())
		}

		if _, err := repo.Get(ctx, "ws2", "d1"); !errors.Is(err, barkrepo.ErrNotFound) {
			t.Fatalf("cross-workspace Get = %v, want ErrNotFound", err)
		}
		if err := repo.Delete(ctx, "ws2", "d1"); !errors.Is(err, barkrepo.ErrNotFound) {
			t.Fatalf("cross-workspace Delete = %v, want ErrNotFound", err)
		}

		changed := dest("d1", "ignored-key-change")
		changed.Name = "My phone"
		changed.Level = "critical"
		changed.OutboundEnabled = false
		got, err := repo.Update(ctx, "ws1", changed)
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if got.GetName() != "My phone" || got.GetLevel() != "critical" || got.GetOutboundEnabled() {
			t.Fatalf("Update did not apply: %+v", got)
		}
		if got.GetKey() != "phone" {
			t.Fatalf("key = %q, want immutable phone", got.GetKey())
		}
		if got.GetCreatedAt().AsTime() != created.GetCreatedAt().AsTime() {
			t.Fatal("Update changed created_at")
		}
		if _, err := repo.Update(ctx, "ws2", changed); !errors.Is(err, barkrepo.ErrNotFound) {
			t.Fatalf("cross-workspace Update = %v, want ErrNotFound", err)
		}

		list, err := repo.List(ctx, "ws1")
		if err != nil || len(list) != 1 {
			t.Fatalf("List = %v, %v", list, err)
		}
		other, err := repo.List(ctx, "ws2")
		if err != nil || len(other) != 0 {
			t.Fatalf("List other workspace = %v, %v", other, err)
		}

		if err := repo.Delete(ctx, "ws1", "d1"); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if _, err := repo.Get(ctx, "ws1", "d1"); !errors.Is(err, barkrepo.ErrNotFound) {
			t.Fatalf("Get after delete = %v, want ErrNotFound", err)
		}
	})

	t.Run("KeyUniquePerWorkspace", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()

		if _, err := repo.Create(ctx, "ws1", dest("d1", "phone"), barkrepo.Credential{}); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if _, err := repo.Create(ctx, "ws1", dest("d2", "phone"), barkrepo.Credential{}); !errors.Is(err, barkrepo.ErrKeyExists) {
			t.Fatalf("duplicate key = %v, want ErrKeyExists", err)
		}
		if _, err := repo.Create(ctx, "ws2", dest("d3", "phone"), barkrepo.Credential{}); err != nil {
			t.Fatalf("same key other workspace: %v", err)
		}
	})

	t.Run("CredentialLifecycle", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()

		created, err := repo.Create(ctx, "ws1", dest("d1", "phone"), barkrepo.Credential{Ciphertext: "ct1", KeyID: "k1"})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if created.GetCredentialState() != agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_SET || created.GetCredentialUpdatedAt() == nil {
			t.Fatalf("derived credential fields not set: %+v", created)
		}
		cred, err := repo.GetCredential(ctx, "ws1", "d1")
		if err != nil || cred.Ciphertext != "ct1" || cred.KeyID != "k1" {
			t.Fatalf("GetCredential = %+v, %v", cred, err)
		}

		// Update must not touch the credential.
		if _, err := repo.Update(ctx, "ws1", dest("d1", "phone")); err != nil {
			t.Fatalf("Update: %v", err)
		}
		if cred, err = repo.GetCredential(ctx, "ws1", "d1"); err != nil || cred.Ciphertext != "ct1" {
			t.Fatalf("credential after Update = %+v, %v", cred, err)
		}

		rotated, err := repo.SetCredential(ctx, "ws1", "d1", barkrepo.Credential{Ciphertext: "ct2", KeyID: "k2"})
		if err != nil || rotated.GetCredentialState() != agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_SET {
			t.Fatalf("SetCredential = %+v, %v", rotated, err)
		}
		if cred, err = repo.GetCredential(ctx, "ws1", "d1"); err != nil || cred.Ciphertext != "ct2" || cred.KeyID != "k2" {
			t.Fatalf("credential after rotate = %+v, %v", cred, err)
		}

		cleared, err := repo.SetCredential(ctx, "ws1", "d1", barkrepo.Credential{})
		if err != nil {
			t.Fatalf("clear credential: %v", err)
		}
		if cleared.GetCredentialState() != agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_MISSING || cleared.GetCredentialUpdatedAt() != nil {
			t.Fatalf("derived fields after clear: %+v", cleared)
		}
		if _, err := repo.GetCredential(ctx, "ws1", "d1"); !errors.Is(err, barkrepo.ErrNoCredential) {
			t.Fatalf("GetCredential after clear = %v, want ErrNoCredential", err)
		}

		if _, err := repo.GetCredential(ctx, "ws2", "d1"); !errors.Is(err, barkrepo.ErrNotFound) {
			t.Fatalf("cross-workspace GetCredential = %v, want ErrNotFound", err)
		}
		if _, err := repo.SetCredential(ctx, "ws2", "d1", barkrepo.Credential{Ciphertext: "x", KeyID: "k"}); !errors.Is(err, barkrepo.ErrNotFound) {
			t.Fatalf("cross-workspace SetCredential = %v, want ErrNotFound", err)
		}
	})

	t.Run("DerivedFieldsIgnoredOnWrite", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()

		lying := dest("d1", "phone")
		lying.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_SET
		lying.WorkspaceId = "ws-spoofed"
		created, err := repo.Create(ctx, "ws1", lying, barkrepo.Credential{})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if created.GetCredentialState() != agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_MISSING {
			t.Fatal("client-supplied credential_state leaked through Create")
		}
		if created.GetWorkspaceId() != "ws1" {
			t.Fatalf("workspace_id = %q, want stamped ws1", created.GetWorkspaceId())
		}
	})
}
