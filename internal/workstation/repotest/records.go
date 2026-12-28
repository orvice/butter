package repotest

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	ws "go.orx.me/apps/butter/internal/workstation"
)

// inUTC puts the times of a record into one zone, so that records can be compared.
func inUTC(r ws.Record) ws.Record {
	r.Scopes = ws.CloneScopes(r.Scopes)
	r.RetryAfter, r.ManualAfter = r.RetryAfter.UTC(), r.ManualAfter.UTC()
	for i := range r.Scopes {
		sc := &r.Scopes[i]
		for _, at := range []*time.Time{&sc.LastSuccess, &sc.Due, &sc.LeaseUntil, &sc.Checkpoint, &sc.ScanStarted, &sc.LastFull} {
			*at = at.UTC()
		}
		if sc.Pending != nil {
			sc.Pending.Started = sc.Pending.Started.UTC()
		}
	}
	return r
}

// RunRecords checks how connections are stored.
func RunRecords(t *testing.T, newRepo func(*testing.T) ws.Repository) {
	stored := func(t *testing.T, repo ws.Repository, want ws.Record) {
		t.Helper()
		got, err := repo.Get(t.Context(), want.WorkspaceID, want.ID)
		must(t, err)
		if !reflect.DeepEqual(inUTC(got), inUTC(want)) {
			t.Fatalf("Get = %+v\nwant  %+v", inUTC(got), inUTC(want))
		}
	}
	change := func(t *testing.T, repo ws.Repository, before ws.Record, fn func(*ws.Record)) ws.Record {
		t.Helper()
		next := before
		next.Scopes = ws.CloneScopes(before.Scopes)
		next.Version++
		fn(&next)
		ok, err := repo.CAS(t.Context(), before, &next, nil)
		must(t, err)
		if !ok {
			t.Fatal("the change was refused")
		}
		return next
	}

	t.Run("records_round_trip_and_change", func(t *testing.T) {
		repo := newRepo(t)
		// Whole milliseconds, the coarsest precision a backend keeps.
		now := time.Now().UTC().Truncate(time.Millisecond)
		at := func(minutes int) time.Time { return now.Add(time.Duration(minutes) * time.Minute) }
		r := ws.Record{
			Source: ws.SourceIdentity{Provider: "plane", Origin: "https://plane.example", TenantID: "t"}, WorkspaceID: "A", ID: "c-1", Name: "名称",
			ExternalWorkspaceSlug: "slug", WebBaseURL: "https://web", HostID: "h", PrincipalID: "p", Revision: 3, Version: 7, Epoch: "e",
			Credential: ws.Credential{Ciphertext: "sealed", KeyID: "k"}, RetryAfter: at(1), ManualAfter: at(2),
			Scopes: []ws.Scope{
				{
					Scanned: 1, SyncPhase: "SCANNING", CheckpointLag: true, CheckpointError: "x", ID: "s-2", Name: "范围", Generation: "g", Snapshot: "snap",
					Health: "RUNNING", Coverage: "PARTIAL", Unresolved: 2, LastSuccess: at(3), Due: at(4), Claim: "claim", LeaseUntil: at(5), Hidden: true,
					Checkpoint: at(6), ScanStarted: at(7), LastFull: at(8), ScannedItems: 9,
					Pending: &ws.PendingScan{Complete: true, Started: at(9), Cursor: "cur", Batches: []string{"b-1", "b-2"}, Count: 10, Unresolved: 11},
				},
				{ID: "s-1"},
				{ID: "s-3", Pending: &ws.PendingScan{Started: at(1)}},
			},
		}
		must(t, repo.Create(t.Context(), r))
		stored(t, repo, r)
		if err := repo.Create(t.Context(), r); !errors.Is(err, ws.ErrConflict) {
			t.Errorf("creating it again: %v, want ErrConflict", err)
		}
		r = change(t, repo, r, func(r *ws.Record) {
			r.Name, r.Paused, r.HostID, r.Credential, r.RetryAfter = "new", true, "h-2", ws.Credential{}, time.Time{}
			r.Scopes[0].Pending.Batches = append(r.Scopes[0].Pending.Batches, "b-3")
		})
		stored(t, repo, r)
		r = change(t, repo, r, func(r *ws.Record) {
			// One is gone, one is new, and the others change places.
			r.Scopes = []ws.Scope{r.Scopes[2], {ID: "s-4", Snapshot: "x"}, r.Scopes[0]}
			r.Scopes[2].Pending = nil
		})
		stored(t, repo, r)
		r = change(t, repo, r, func(r *ws.Record) { r.Scopes = []ws.Scope{} })
		stored(t, repo, r)
		for host, want := range map[string]bool{"h": false, "h-2": true} {
			if used, err := repo.HostInUse(t.Context(), host); err != nil || used != want {
				t.Errorf("HostInUse %s = %v, %v, want %v", host, used, err, want)
			}
		}
		other := r
		other.WorkspaceID = "B"
		must(t, repo.Create(t.Context(), other))
		if ok, err := repo.CAS(t.Context(), r, nil, nil); err != nil || !ok {
			t.Fatalf("deleting it: %v, %v", ok, err)
		}
		if ok, err := repo.CAS(t.Context(), r, &r, nil); err != nil || ok {
			t.Errorf("changing a deleted record: %v, %v", ok, err)
		}
		if _, err := repo.Get(t.Context(), "A", "c-1"); !errors.Is(err, ws.ErrNotFound) {
			t.Errorf("Get after deleting it: %v, want ErrNotFound", err)
		}
		stored(t, repo, other)
	})

	t.Run("one_of_many_changes_wins", func(t *testing.T) {
		repo := newRepo(t)
		r := ws.Record{WorkspaceID: "A", ID: "c", Version: 1, Scopes: []ws.Scope{{ID: "s"}}}
		must(t, repo.Create(t.Context(), r))
		for round := range 8 {
			results := make([]bool, 6)
			var wg sync.WaitGroup
			for i := range results {
				wg.Go(func() {
					next := r
					next.Name, next.Version = fmt.Sprint(i), r.Version+1
					next.Scopes = []ws.Scope{{ID: "s", Name: fmt.Sprint(i)}}
					ok, err := repo.CAS(t.Context(), r, &next, nil)
					if err != nil {
						t.Errorf("CAS: %v", err)
					}
					results[i] = ok
				})
			}
			wg.Wait()
			got, err := repo.Get(t.Context(), "A", "c")
			must(t, err)
			winner := slices.Index(results, true)
			if winner < 0 || slices.Contains(results[winner+1:], true) || got.Name != fmt.Sprint(winner) || got.Scopes[0].Name != got.Name {
				t.Fatalf("round %d: successes %v, stored %q with scope %q", round, results, got.Name, got.Scopes[0].Name)
			}
			r = got
		}
	})

	t.Run("a_fence_needs_the_claim_and_its_time", func(t *testing.T) {
		repo := newRepo(t)
		now, err := repo.Now(t.Context())
		must(t, err)
		r := ws.Record{WorkspaceID: "A", ID: "c", Version: 1, Scopes: []ws.Scope{{ID: "free"}, {ID: "s", Claim: "token"}}}
		must(t, repo.Create(t.Context(), r))
		next := r
		next.Version++
		for name, fence := range map[string]ws.Fence{
			"another claim": {Token: "other", Until: now.Add(time.Minute)},
			"a late one":    {Token: "token", Until: now.Add(-time.Millisecond)},
		} {
			for _, after := range []*ws.Record{&next, nil} {
				if ok, err := repo.CAS(t.Context(), r, after, &fence); err != nil || ok {
					t.Errorf("%s: CAS = %v, %v, want it refused", name, ok, err)
				}
			}
		}
		fence := &ws.Fence{Token: "token", Until: now.Add(time.Minute)}
		if ok, err := repo.CAS(t.Context(), r, &next, fence); err != nil || !ok {
			t.Fatalf("CAS by the holder = %v, %v", ok, err)
		}
		if ok, err := repo.CAS(t.Context(), next, nil, fence); err != nil || !ok {
			t.Fatalf("deleting by the holder = %v, %v", ok, err)
		}
	})

	t.Run("due", func(t *testing.T) {
		repo := newRepo(t)
		now, err := repo.Now(t.Context())
		must(t, err)
		past, future := now.Add(-time.Minute), now.Add(time.Hour)
		due := ws.Scope{ID: "due", Due: past, LeaseUntil: past}
		var want []string
		for i, tc := range []struct {
			due    bool
			record ws.Record
		}{
			{true, ws.Record{Scopes: []ws.Scope{due}}},
			{true, ws.Record{Scopes: []ws.Scope{{ID: "later", Due: future}, due}}},
			{true, ws.Record{Scopes: []ws.Scope{{ID: "never scanned"}}}},
			{false, ws.Record{Paused: true, Scopes: []ws.Scope{due}}},
			{false, ws.Record{Scopes: nil}},
			{false, ws.Record{Scopes: []ws.Scope{{ID: "hidden", Hidden: true, Due: past}}}},
			{false, ws.Record{Scopes: []ws.Scope{{ID: "later", Due: future}}}},
			{false, ws.Record{Scopes: []ws.Scope{{ID: "leased", Due: past, LeaseUntil: future}}}},
			// Neither scope is both due and free.
			{false, ws.Record{Scopes: []ws.Scope{{ID: "leased", Due: past, LeaseUntil: future}, {ID: "later", Due: future}}}},
			{false, ws.Record{Credential: ws.Credential{Ciphertext: "-"}, Scopes: []ws.Scope{due}}},
		} {
			r := tc.record
			r.WorkspaceID, r.ID, r.Version = "A", fmt.Sprint(i), 1
			switch r.Credential.Ciphertext {
			case "":
				r.Credential.Ciphertext = "sealed"
			case "-":
				r.Credential.Ciphertext = ""
			}
			must(t, repo.Create(t.Context(), r))
			if tc.due {
				want = append(want, r.ID)
			}
		}
		records, err := repo.Due(t.Context())
		must(t, err)
		got := []string{}
		for _, r := range records {
			got = append(got, r.ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("Due = %q, want %q", got, want)
		}
	})

	t.Run("built_in_host", func(t *testing.T) {
		repo := newRepo(t)
		if err := repo.SaveHost(t.Context(), ws.CloudHost(), 0); !errors.Is(err, ws.ErrInvalid) {
			t.Errorf("SaveHost of the built-in host: %v, want ErrInvalid", err)
		}
		must(t, repo.SaveHost(t.Context(), ws.Host{ID: "h", Name: "N", APIBaseURL: "a", WebBaseURL: "w", Profile: "p", Revision: 1}, 0))
		hosts, err := repo.ListHosts(t.Context())
		must(t, err)
		if len(hosts) != 2 || hosts[0] != ws.CloudHost() || hosts[1] != (ws.Host{ID: "h", Name: "N", APIBaseURL: "a", WebBaseURL: "w", Profile: "p", Revision: 1}) {
			t.Errorf("ListHosts = %+v", hosts)
		}
		must(t, repo.DeleteHost(t.Context(), "h", 1))
		must(t, repo.DeleteHost(t.Context(), "h", 1)) // it is gone already
		if _, err := repo.GetHost(t.Context(), "h"); !errors.Is(err, ws.ErrNotFound) {
			t.Errorf("GetHost after DeleteHost: %v, want ErrNotFound", err)
		}
	})
}
