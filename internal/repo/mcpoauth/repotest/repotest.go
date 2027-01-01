// Package repotest is a conformance suite for mcpoauth.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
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
			WorkspaceID: "ws", ServerID: "srv", ServerAddress: "https://mcp.example.com", UserID: "user", State: connected,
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

	t.Run("ReplaceNeedsTheTokenItWasReadWith", func(t *testing.T) {
		r := factory(t)
		save(t, r, full())
		next := get(t, r, "ws", "srv")
		next.ServerAddress = "https://mcp-2.example.com"
		next.UserID, next.State, next.ClientID, next.EncryptedClientSecret, next.AuthorizationURL = "user-2", reauth, "client-2", "sealed-2", "https://auth-2"
		next.TokenURL, next.Resource, next.Scopes, next.EncryptedToken = "https://token-2", "https://mcp-2", []string{"all"}, "sealed-token-2"
		next.LastError, next.ReauthorizationRequired, next.UpdatedAt = "", false, now.Add(time.Hour)
		next.ConnectedAt, next.ExpiresAt, next.LastCheckedAt = time.Time{}, now.Add(2*time.Hour), time.Time{}
		if err := r.Replace(t.Context(), next, "another token"); !errors.Is(err, repo.ErrChanged) {
			t.Errorf("Replace with another token: %v, want ErrChanged", err)
		}
		if got := get(t, r, "ws", "srv"); !reflect.DeepEqual(got, full()) {
			t.Errorf("a refused Replace changed it: %+v", got)
		}
		if err := r.Replace(t.Context(), next, "sealed-token"); err != nil {
			t.Fatalf("Replace: %v", err)
		}
		if got := get(t, r, "ws", "srv"); !reflect.DeepEqual(got, next) {
			t.Errorf("Get = %+v, want %+v", got, next)
		}
		if err := r.Replace(t.Context(), next, "sealed-token"); !errors.Is(err, repo.ErrChanged) {
			t.Errorf("Replace with the token before: %v, want ErrChanged", err)
		}
		// Without a token, too.
		next.EncryptedToken = ""
		if err := r.Replace(t.Context(), next, "sealed-token-2"); err != nil {
			t.Fatalf("Replace: %v", err)
		}
		if err := r.Replace(t.Context(), next, "sealed-token-2"); !errors.Is(err, repo.ErrChanged) {
			t.Errorf("Replace after the token was removed: %v, want ErrChanged", err)
		}
		next.EncryptedToken = "sealed-token-3"
		if err := r.Replace(t.Context(), next, ""); err != nil {
			t.Errorf("Replace of a connection without a token: %v", err)
		}
	})

	t.Run("ReplaceDoesNotBringAConnectionBack", func(t *testing.T) {
		r := factory(t)
		save(t, r, full())
		if err := r.Delete(t.Context(), "ws", "srv"); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		for _, token := range []string{"sealed-token", ""} {
			if err := r.Replace(t.Context(), full(), token); !errors.Is(err, repo.ErrChanged) {
				t.Errorf("Replace of a deleted connection: %v, want ErrChanged", err)
			}
		}
		if _, err := r.Get(t.Context(), "ws", "srv"); !errors.Is(err, repo.ErrNotFound) {
			t.Errorf("Get: %v, want ErrNotFound", err)
		}
	})

	t.Run("OneOfManyReplacesWins", func(t *testing.T) {
		r := factory(t)
		save(t, r, full())
		token := full().EncryptedToken
		for round := range 10 {
			results := make([]error, 6)
			var wg sync.WaitGroup
			for i := range results {
				wg.Go(func() {
					next := full()
					next.EncryptedToken = fmt.Sprint(round, "-", i)
					results[i] = r.Replace(t.Context(), next, token)
				})
			}
			wg.Wait()
			winner := -1
			for i, err := range results {
				switch {
				case err == nil && winner < 0:
					winner = i
				case !errors.Is(err, repo.ErrChanged):
					t.Fatalf("round %d: %v", round, results)
				}
			}
			token = get(t, r, "ws", "srv").EncryptedToken
			if token != fmt.Sprint(round, "-", winner) {
				t.Fatalf("round %d: stored %q, winner %d", round, token, winner)
			}
		}
	})

	t.Run("ConnectionsAreApart", func(t *testing.T) {
		r := factory(t)
		keys := [][2]string{{"ws", "srv"}, {"ws", "srv-2"}, {"ws-2", "srv"}}
		for _, k := range keys {
			save(t, r, &repo.Connection{WorkspaceID: k[0], ServerID: k[1], ClientID: k[0] + k[1]})
		}
		if err := r.Replace(t.Context(), &repo.Connection{WorkspaceID: "ws", ServerID: "srv", ClientID: "wssrv", State: reauth}, ""); err != nil {
			t.Fatalf("Replace: %v", err)
		}
		if got := get(t, r, "ws", "srv-2"); got.State == reauth || got.ClientID != "wssrv-2" {
			t.Errorf("the other server's connection changed: %+v", got)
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
		if err := r.Replace(t.Context(), full(), ""); !errors.Is(err, repo.ErrChanged) {
			t.Errorf("Replace: %v, want ErrChanged", err)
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
