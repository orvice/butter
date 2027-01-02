package repotest

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	ws "go.orx.me/apps/butter/internal/workstation"
	v1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// MakeDue makes every scope of a workspace due.
func MakeDue(t *testing.T, repo ws.Repository, workspaceID string) {
	t.Helper()
	records, err := repo.List(t.Context(), workspaceID)
	must(t, err)
	for _, r := range records {
		next := r
		next.Scopes = ws.CloneScopes(r.Scopes)
		for i := range next.Scopes {
			next.Scopes[i].Due = time.Now().Add(-time.Second)
		}
		next.Version++
		ok, err := repo.CAS(t.Context(), r, &next, nil)
		if err != nil || !ok {
			t.Fatal("due injection", err)
		}
	}
}

func pick[T any](r *rand.Rand, values ...T) T { return values[r.IntN(len(values))] }

// RunReferenceQueries fills repo with random connections and observations, many
// of them of the same items, and compares what it answers to random queries with
// the reference implementation, workstation.Project.
func RunReferenceQueries(t *testing.T, repo ws.Repository) {
	ctx := context.Background()
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	now, err := repo.Now(ctx)
	must(t, err)
	now = now.Truncate(time.Millisecond) // the coarsest precision a backend keeps

	statuses := []string{"NOT_STARTED", "IN_PROGRESS", "DONE", "CANCELED"}
	people := []string{"ann", "Bob", "王伟", "o'neil", `a"b`, "1:ann", "1:Ann B", "2:ann", "12:x:y"}
	accounts := []string{"ann", "1", "2", "12", "12:x", "1:ann", "王伟", ""}
	sorts := []ws.Sort{"", ws.SortUpdatedDesc, ws.SortUpdatedAsc, ws.SortCreatedDesc, ws.SortCreatedAsc}
	words := []string{"fix", "Login", "ÉCLAIR", "登录", "100%", "a_b", `back\slash`, "[x]"}
	workspaces := []string{"A", "B"}
	records := map[string][]ws.Record{}
	observations := map[string][]ws.Observation{}
	for _, w := range workspaces {
		for c := range 5 {
			record := ws.Record{
				WorkspaceID: w, ID: fmt.Sprintf("%s-conn-%d", w, c), Version: 1, Paused: r.IntN(8) == 0,
				Credential: ws.Credential{Ciphertext: pick(r, "sealed", "sealed", "sealed", "sealed", "")}, Scopes: []ws.Scope{},
			}
			if c == 0 { // else chance can hide all of a workspace, and no query of it matches
				record.Paused, record.Credential.Ciphertext = false, "sealed"
			}
			for n := range 4 {
				scope := ws.Scope{ID: fmt.Sprint("scope-", n), Snapshot: pick(r, "current", "current", "current", ""), Hidden: r.IntN(8) == 0}
				if c == 0 && n == 0 {
					scope.Snapshot, scope.Hidden = "current", false
				}
				record.Scopes = append(record.Scopes, scope)
				for _, token := range []string{"current", "superseded"} {
					for item := range 30 {
						if r.IntN(3) == 0 {
							continue
						}
						observed := &v1.WorkStationItem{
							Id: fmt.Sprintf("%s-item-%02d", w, item), Kind: pick(r, "ISSUE", "ISSUE", "PULL_REQUEST", "MERGE_REQUEST"), Provider: pick(r, "github", "linear"),
							Title: pick(r, words...) + " " + pick(r, words...), Identifier: fmt.Sprint("#", item), Status: pick(r, statuses...),
							ScopeId: scope.ID, ScopeName: pick(r, "Name a", "Name b"), ProjectId: pick(r, "", "p-1", "p-2"), ProjectName: pick(r, "Eins", "eins", "Zwei"),
							SourceUpdatedAt: timestamppb.New(now.Add(-time.Duration(r.IntN(6)) * time.Hour)), ObservedAt: timestamppb.New(now.Add(-time.Duration(r.IntN(3)) * time.Minute)),
						}
						if r.IntN(5) > 0 {
							observed.SourceCreatedAt = timestamppb.New(now.Add(-time.Duration(r.IntN(6)) * time.Hour))
						}
						for _, name := range people {
							if r.IntN(6) == 0 {
								observed.Assignees = append(observed.Assignees, name)
							}
						}
						if r.IntN(3) == 0 {
							observed.Terminal = true
							if days := pick(r, -1, 10, 89, 91); days >= 0 {
								observed.EndedAt = timestamppb.New(now.Add(-time.Duration(days) * 24 * time.Hour))
							}
						}
						observations[w] = append(observations[w], ws.Observation{WorkspaceID: w, ConnectionID: record.ID, ScopeID: scope.ID, Snapshot: token, Item: observed})
					}
				}
			}
			records[w] = append(records[w], record)
			must(t, repo.Create(ctx, record))
		}
		must(t, repo.Stage(ctx, observations[w]))
	}

	// Most combinations of random filters match nothing, and two empty lists
	// compare equal whatever a store does. So every other query is aimed: it
	// leaves out each filter with which nothing would match any more, after a few
	// other values for it.
	const queries = 400
	nonempty := 0
	for n := range queries {
		w, aimed := pick(r, workspaces...), n%2 == 0
		q := ws.Query{Now: now}
		maybe := func(set func()) {
			if r.IntN(4) > 0 {
				return
			}
			if !aimed {
				set()
				return
			}
			before := q
			for range 5 {
				set()
				if len(ws.Project(records[w], slices.Clone(observations[w]), q)) > 0 {
					return
				}
				q = before
			}
		}
		maybe(func() { q.ConnectionID = records[w][r.IntN(5)].ID })
		maybe(func() { q.ScopeID = fmt.Sprint("scope-", r.IntN(4)) })
		maybe(func() {
			q.AllowedConnections = []string{}
			if r.IntN(4) == 0 {
				return // none at all, which is not the same as no restriction
			}
			for _, record := range records[w] {
				if r.IntN(3) > 0 {
					q.AllowedConnections = append(q.AllowedConnections, record.ID)
				}
			}
		})
		maybe(func() { q.Kind = pick(r, "ISSUE", "PULL_REQUEST", "MERGE_REQUEST", ws.KindChangeRequest, "OTHER") })
		maybe(func() { q.Provider = pick(r, "github", "linear", "other") })
		maybe(func() { q.ProjectID = pick(r, "p-1", "p-2") })
		maybe(func() { q.Status = pick(r, append(statuses, "open", "all")...) })
		maybe(func() { q.Assignee = pick(r, append(people, "an")...) })
		maybe(func() {
			q.Mine = []ws.Person{}
			for _, record := range records[w] {
				if r.IntN(2) == 0 {
					q.Mine = append(q.Mine, ws.Person{ConnectionID: record.ID, ExternalID: pick(r, accounts...)})
				}
			}
		})
		q.Sort = pick(r, sorts...)
		maybe(func() { q.Keyword = pick(r, "login", "éclair", "登", "100%", "A_B", `\`, "[X]", "#1", "%") })
		maybe(func() { q.ID = fmt.Sprintf("%s-item-%02d", w, r.IntN(30)) })
		maybe(func() {
			q.AfterID, q.AfterTime = fmt.Sprintf("%s-item-%02d", w, r.IntN(30)), now.Add(-time.Duration(r.IntN(6))*time.Hour)
		})
		all := ws.Project(records[w], slices.Clone(observations[w]), q)
		unpaged := q
		unpaged.AfterID = ""
		count, err := repo.Count(ctx, w, q)
		must(t, err)
		if want := len(ws.Project(records[w], slices.Clone(observations[w]), unpaged)); count != want {
			t.Fatalf("%+v: %d items counted, want %d", q, count, want)
		}
		maybe(func() { q.Limit = 1 + r.IntN(5) })
		want := all
		if q.Limit > 0 && len(want) > q.Limit {
			want = want[:q.Limit]
		}
		if len(want) > 0 {
			nonempty++
		}
		got, err := repo.Query(ctx, w, q)
		must(t, err)
		if len(got) != len(want) {
			t.Fatalf("%+v: %d items, want %d", q, len(got), len(want))
		}
		for i := range got {
			if !proto.Equal(got[i], want[i]) {
				t.Fatalf("%+v: item %d is\n%v, want\n%v", q, i, got[i], want[i])
			}
		}

		q.Limit = 0
		dimension := pick(r, "provider", "scope", "project", "status", "assignee")
		search, after, limit := pick(r, "", "", "e", "N", "王"), pick(r, "", "", "IN_PROGRESS", "p-1", "ann"), 1+r.IntN(4)
		options, err := repo.Facets(ctx, w, q, dimension, search, after, limit)
		must(t, err)
		wantOptions := ws.ProjectOptions(all, dimension, search, after, limit)
		if len(options) != len(wantOptions) {
			t.Fatalf("%+v: %s options %v, want %v", q, dimension, options, wantOptions)
		}
		for i := range options {
			if !proto.Equal(options[i], wantOptions[i]) {
				t.Fatalf("%+v: %s options %v, want %v", q, dimension, options, wantOptions)
			}
		}
	}
	if nonempty < queries/2 {
		t.Errorf("only %d of %d queries matched anything", nonempty, queries)
	}
	if _, err := repo.Facets(ctx, "A", ws.Query{Now: now}, "secret", "", "", 1); err == nil {
		t.Error("an unknown dimension was accepted")
	}
}
