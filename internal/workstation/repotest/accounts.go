package repotest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	ws "go.orx.me/apps/butter/internal/workstation"
	v1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// RunAccounts checks who a user is at the sources, and what "assigned to me"
// makes of it.
func RunAccounts(t *testing.T, newRepo func(*testing.T) ws.Repository) {
	t.Run("accounts_are_kept_per_workspace_user_and_source", func(t *testing.T) {
		repo, ctx := newRepo(t), t.Context()
		save := func(w, user, source, id, name string) {
			t.Helper()
			must(t, repo.SaveAccount(ctx, w, user, ws.Account{SourceID: source, ExternalID: id, Name: name}))
		}
		want := func(w, user string, accounts ...ws.Account) {
			t.Helper()
			got, err := repo.Accounts(ctx, w, user)
			must(t, err)
			slices.SortFunc(got, func(a, b ws.Account) int { return cmp.Compare(a.SourceID, b.SourceID) })
			if !slices.Equal(got, accounts) {
				t.Fatalf("accounts of %s in %s: %v, want %v", user, w, got, accounts)
			}
		}
		save("A", "ann", "s1", "1", "ann")
		save("A", "ann", "s2", "2", "Ann")
		save("A", "bob", "s1", "3", "bob")
		save("B", "ann", "s1", "4", "ann")
		save("A", "ann", "s1", "5", "ann-new")
		want("A", "ann", ws.Account{SourceID: "s1", ExternalID: "5", Name: "ann-new"}, ws.Account{SourceID: "s2", ExternalID: "2", Name: "Ann"})
		want("A", "bob", ws.Account{SourceID: "s1", ExternalID: "3", Name: "bob"})
		want("B", "ann", ws.Account{SourceID: "s1", ExternalID: "4", Name: "ann"})
		save("A", "ann", "s1", "", "")
		save("A", "ann", "unknown", "", "")
		want("A", "ann", ws.Account{SourceID: "s2", ExternalID: "2", Name: "Ann"})
		want("B", "ann", ws.Account{SourceID: "s1", ExternalID: "4", Name: "ann"})
		want("B", "bob")
	})
	t.Run("assigned_to_me_goes_by_source_and_account", func(t *testing.T) { runMine(t, newRepo(t)) })
}

// gitlabRecord is a connection to another source, with one scope to publish to.
func gitlabRecord(t *testing.T, repo ws.Repository, now time.Time) ws.Record {
	t.Helper()
	r := ws.Record{
		WorkspaceID: "A", ID: "gitlab", Name: "GitLab", Source: ws.SourceIdentity{Provider: "gitlab", Origin: "https://git.example.com/api/v4"},
		Revision: 1, Version: 1, Epoch: "e", Credential: ws.Credential{Ciphertext: "sealed", KeyID: "k"},
		Scopes: []ws.Scope{{ID: "42", Name: "team/app", Generation: "g", Due: now}},
	}
	must(t, repo.Create(t.Context(), r))
	return r
}

func runMine(t *testing.T, repo ws.Repository) {
	ctx := t.Context()
	s := NewService(repo, &Provider{})
	now, err := repo.Now(ctx)
	must(t, err)
	github := selectScope(t, s, create(t, s, "A", "github"))
	gitlab := gitlabRecord(t, repo, now)
	assigned := func(number, title string, people ...string) *v1.WorkStationItem {
		item := Item(number, title, now)
		item.Assignees = people
		return item
	}
	publish(t, s, claim(t, s, github),
		assigned("1", "github, me", "5:ann"), assigned("2", "github, me under another name", "7:bob", "5:Ann B."),
		assigned("3", "github, my namesake", "6:ann"), assigned("4", "github, nobody"), assigned("5", "github, a longer ID", "55:ann"))
	publish(t, s, claim(t, s, gitlab), assigned("1", "gitlab, somebody with my GitHub ID", "5:eve"), assigned("2", "gitlab, me", "9:ann"))

	ann := ws.Viewer{ID: "ann"}
	titles := func(viewer ws.Viewer) []string {
		t.Helper()
		mine, err := s.Mine(ctx, "A", viewer)
		must(t, err)
		q := ws.Query{Mine: mine}
		items := list(t, s, "A", q)
		n, err := s.Count(ctx, "A", q)
		must(t, err)
		if n != len(items) {
			t.Fatalf("%d counted, %d listed", n, len(items))
		}
		out := []string{}
		for _, item := range items {
			out = append(out, item.Title)
		}
		slices.Sort(out)
		return out
	}
	want := func(viewer ws.Viewer, expected ...string) {
		t.Helper()
		if got := titles(viewer); !slices.Equal(got, append([]string{}, expected...)) {
			t.Fatalf("assigned to %+v: %q, want %q", viewer, got, expected)
		}
	}
	ofGitHub := []string{"github, me", "github, me under another name"}

	// Nobody in particular has nothing, not everything.
	want(ann)
	set := func(r ws.Record, id, name string) *v1.WorkStationAccount {
		t.Helper()
		account, err := s.SetAccount(ctx, "A", ann, ws.Account{SourceID: r.SourceIdentity().ID(), ExternalID: id, Name: name})
		must(t, err)
		return account
	}
	if account := set(github, "5", "ann"); account.ExternalId != "5" || account.Name != "ann" || account.Automatic || !slices.Equal(account.ConnectionIds, []string{github.ID}) {
		t.Fatalf("account: %v", account)
	}
	want(ann, ofGitHub...)
	want(ws.Viewer{ID: "bob"})
	set(gitlab, "9", "ann")
	want(ann, append(slices.Clone(ofGitHub), "gitlab, me")...)
	set(gitlab, "", "")
	want(ann, ofGitHub...)

	// The GitHub account of the sign-in counts until another one is chosen, and
	// only at GitHub.
	signedIn := ws.Viewer{ID: "carol", GitHubID: "5"}
	accounts, err := s.Accounts(ctx, "A", signedIn)
	must(t, err)
	if len(accounts) != 2 || !accounts[0].Automatic || accounts[0].ExternalId != "5" || accounts[1].Automatic || accounts[1].ExternalId != "" {
		t.Fatalf("accounts after a GitHub sign-in: %v", accounts)
	}
	want(signedIn, ofGitHub...)
	_, err = s.SetAccount(ctx, "A", signedIn, ws.Account{SourceID: ws.GitHubSource().ID(), ExternalID: "6", Name: "ann"})
	must(t, err)
	want(signedIn, "github, my namesake")

	for name, account := range map[string]ws.Account{
		"a source of no connection": {SourceID: ws.SourceIdentity{Provider: "linear", Origin: "https://api.linear.app/graphql", TenantID: "t"}.ID(), ExternalID: "1"},
		"no source":                 {ExternalID: "1"},
		"an assignee, not an ID":    {SourceID: ws.GitHubSource().ID(), ExternalID: "5:ann"},
		"a control character":       {SourceID: ws.GitHubSource().ID(), ExternalID: "5\x00"},
		"a long name":               {SourceID: ws.GitHubSource().ID(), ExternalID: "5", Name: strings.Repeat("x", 257)},
	} {
		if _, err := s.SetAccount(ctx, "A", ann, account); !errors.Is(err, ws.ErrInvalid) && !errors.Is(err, ws.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.SetAccount(ctx, "B", ann, ws.Account{SourceID: ws.GitHubSource().ID(), ExternalID: "5"}); !errors.Is(err, ws.ErrNotFound) {
		t.Errorf("a source of another workspace: %v", err)
	}

	// The people to choose from are those of one source, of any kind of item.
	options, _, err := s.FilterPage(ctx, "A", ws.Query{Kind: "ALL", SourceID: gitlab.SourceIdentity().ID()}, "assignee", "", "", 0)
	must(t, err)
	ids := []string{}
	for _, option := range options {
		ids = append(ids, option.Id)
	}
	if !slices.Equal(ids, []string{"5:eve", "9:ann"}) {
		t.Errorf("people of one source: %q", ids)
	}
}

// RunSorts reads a list page by page in every order.
func RunSorts(t *testing.T, repo ws.Repository) {
	ctx := context.Background()
	s := NewService(repo, &Provider{})
	r := selectScope(t, s, create(t, s, "A", "one"))
	now, err := repo.Now(ctx)
	must(t, err)
	now = now.Truncate(time.Millisecond)
	items := []*v1.WorkStationItem{}
	for i := range 23 {
		// Many items share a time, so that pages end between two of them. The
		// order by creation is not the one by update.
		item := Item(fmt.Sprint(i), fmt.Sprint("item ", i), now.Add(-time.Duration(i/4)*time.Hour))
		item.SourceCreatedAt = timestamppb.New(now.Add(-time.Duration(i%5+10) * time.Hour))
		items = append(items, item)
	}
	publish(t, s, claim(t, s, r), items...)
	for _, sort := range []ws.Sort{"", ws.SortUpdatedDesc, ws.SortUpdatedAsc, ws.SortCreatedDesc, ws.SortCreatedAsc} {
		q := ws.Query{Limit: 3, Sort: sort}
		var got []*v1.WorkStationItem
		for page := ""; ; {
			rows, next, err := s.List(ctx, "A", q, page)
			must(t, err)
			got = append(got, rows...)
			if next == "" {
				break
			}
			if _, _, err := s.List(ctx, "A", ws.Query{Limit: 3, Sort: pickOther(sort)}, next); !errors.Is(err, ws.ErrInvalid) {
				t.Fatalf("a page of %q went on in another order: %v", sort, err)
			}
			page = next
		}
		seen := map[string]bool{}
		for i, item := range got {
			if seen[item.Id] {
				t.Fatalf("%q returned %s twice", sort, item.Title)
			}
			seen[item.Id] = true
			if i == 0 {
				continue
			}
			c := cmp.Or(sort.SortTime(got[i-1]).Compare(sort.SortTime(item)), cmp.Compare(got[i-1].Id, item.Id))
			if sort.Ascending() != (c < 0) {
				t.Fatalf("%q: %s comes before %s", sort, got[i-1].Title, item.Title)
			}
		}
		if len(got) != len(items) {
			t.Fatalf("%q returned %d of %d items", sort, len(got), len(items))
		}
		if n, err := s.Count(ctx, "A", q); err != nil || n != len(items) {
			t.Fatalf("%q: %d counted, %v", sort, n, err)
		}
	}
	if _, _, err := s.List(ctx, "A", ws.Query{Sort: "TITLE"}, ""); !errors.Is(err, ws.ErrInvalid) {
		t.Fatalf("unknown sort: %v", err)
	}
}

func pickOther(sort ws.Sort) ws.Sort {
	if sort == ws.SortCreatedAsc {
		return ws.SortUpdatedAsc
	}
	return ws.SortCreatedAsc
}
