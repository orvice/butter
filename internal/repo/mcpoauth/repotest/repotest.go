// Package repotest is a conformance suite for mcpoauth.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"reflect"
	"testing"
	"time"

	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	connected = agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_CONNECTED
	reauth    = agentsv1.MCPOAuthConnectionState_MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED
)

// Run executes the conformance suite; factory returns a fresh, empty repository.
func Run(t *testing.T, factory func(t *testing.T) repo.Repository) {
	// Whole milliseconds, the coarsest precision a backend keeps.
	now := time.Now().UTC().Truncate(time.Millisecond)
	save := func(t *testing.T, r repo.Repository, c *repo.Connection) {
		t.Helper()
		if err := r.Save(t.Context(), c); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}
	get := func(t *testing.T, r repo.Repository, ws, server string) *repo.Connection {
		t.Helper()
		c, err := r.Get(t.Context(), ws, server)
		if err != nil {
			t.Fatalf("Get %s/%s: %v", ws, server, err)
		}
		// Zones may differ between backends.
		for _, at := range []*time.Time{&c.ConnectedAt, &c.ExpiresAt, &c.LastCheckedAt, &c.CreatedAt, &c.UpdatedAt} {
			if !at.IsZero() {
				*at = at.UTC()
			}
		}
		return c
	}
	full := func() *repo.Connection {
		return &repo.Connection{
			WorkspaceID: "ws", ServerID: "srv", UserID: "user", State: connected,
			ClientID: "client", EncryptedClientSecret: "sealed-secret", AuthorizationURL: "https://auth", TokenURL: "https://token",
			Resource: "https://mcp", Scopes: []string{"read", "write"}, EncryptedToken: "sealed-token",
			ConnectedAt: now, ExpiresAt: now.Add(time.Hour), LastCheckedAt: now.Add(time.Minute), LastError: "过期",
			ReauthorizationRequired: true, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(time.Second),
		}
	}

	t.Run("EveryFieldRoundTrips", func(t *testing.T) {
		r := factory(t)
		save(t, r, full())
		if got := get(t, r, "ws", "srv"); !reflect.DeepEqual(got, full()) {
			t.Errorf("Get = %+v, want %+v", got, full())
		}
	})

	t.Run("UnsetTimesStayUnset", func(t *testing.T) {
		r := factory(t)
		save(t, r, &repo.Connection{WorkspaceID: "ws", ServerID: "srv"})
		got := get(t, r, "ws", "srv")
		if !got.ConnectedAt.IsZero() || !got.ExpiresAt.IsZero() || !got.LastCheckedAt.IsZero() {
			t.Errorf("times nobody set: %+v", got)
		}
		if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
			t.Errorf("created_at and updated_at must be stamped: %+v", got)
		}
		if len(got.Scopes) != 0 {
			t.Errorf("Scopes = %q", got.Scopes)
		}
	})

	t.Run("SaveReplacesAllButCreatedAt", func(t *testing.T) {
		r := factory(t)
		save(t, r, full())
		save(t, r, &repo.Connection{WorkspaceID: "ws", ServerID: "srv", ClientID: "other", UpdatedAt: now.Add(time.Minute)})
		want := &repo.Connection{WorkspaceID: "ws", ServerID: "srv", ClientID: "other", CreatedAt: full().CreatedAt, UpdatedAt: now.Add(time.Minute)}
		if got := get(t, r, "ws", "srv"); !reflect.DeepEqual(got, want) {
			t.Errorf("Get = %+v, want %+v", got, want)
		}
	})

	t.Run("MarkStateChangesOnlyTheState", func(t *testing.T) {
		r := factory(t)
		save(t, r, full())
		at := now.Add(2 * time.Hour)
		for _, state := range []agentsv1.MCPOAuthConnectionState{reauth, connected} {
			if err := r.MarkState(t.Context(), "ws", "srv", state, "detail", at); err != nil {
				t.Fatalf("MarkState: %v", err)
			}
			want := full()
			want.State, want.LastError, want.LastCheckedAt, want.UpdatedAt = state, "detail", at, at
			want.ReauthorizationRequired = state == reauth
			if got := get(t, r, "ws", "srv"); !reflect.DeepEqual(got, want) {
				t.Errorf("Get = %+v, want %+v", got, want)
			}
		}
	})

	t.Run("ConnectionsAreApart", func(t *testing.T) {
		r := factory(t)
		keys := [][2]string{{"ws", "srv"}, {"ws", "srv-2"}, {"ws-2", "srv"}}
		for _, k := range keys {
			save(t, r, &repo.Connection{WorkspaceID: k[0], ServerID: k[1], ClientID: k[0] + k[1]})
		}
		if err := r.MarkState(t.Context(), "ws", "srv", reauth, "x", now); err != nil {
			t.Fatalf("MarkState: %v", err)
		}
		if err := r.Delete(t.Context(), "ws", "srv-2"); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if got := get(t, r, "ws-2", "srv"); got.State == reauth || got.ClientID != "ws-2srv" {
			t.Errorf("the other workspace's connection changed: %+v", got)
		}
		if got := get(t, r, "ws", "srv"); got.ClientID != "wssrv" {
			t.Errorf("Get = %+v", got)
		}
		if _, err := r.Get(t.Context(), "ws", "srv-2"); !errors.Is(err, repo.ErrNotFound) {
			t.Errorf("Get after Delete: %v, want ErrNotFound", err)
		}
	})

	t.Run("MissingConnections", func(t *testing.T) {
		r := factory(t)
		if _, err := r.Get(t.Context(), "ws", "srv"); !errors.Is(err, repo.ErrNotFound) {
			t.Errorf("Get: %v, want ErrNotFound", err)
		}
		if err := r.MarkState(t.Context(), "ws", "srv", reauth, "", now); !errors.Is(err, repo.ErrNotFound) {
			t.Errorf("MarkState: %v, want ErrNotFound", err)
		}
		if err := r.Delete(t.Context(), "ws", "srv"); err != nil {
			t.Errorf("Delete: %v, want nil", err)
		}
	})

	t.Run("ResultsAreCopies", func(t *testing.T) {
		r := factory(t)
		c := full()
		save(t, r, c)
		c.Scopes[0] = "changed"
		get(t, r, "ws", "srv").Scopes[1] = "changed"
		if got := get(t, r, "ws", "srv"); !reflect.DeepEqual(got, full()) {
			t.Errorf("the stored connection changed: %+v", got)
		}
	})
}
