package repotest

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	ws "go.orx.me/apps/butter/internal/workstation"
	v1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// RunChangeRequests reads the pull requests of one source and the merge requests
// of another as one list.
func RunChangeRequests(t *testing.T, repo ws.Repository) {
	ctx := t.Context()
	s := NewService(repo, &Provider{})
	now, err := repo.Now(ctx)
	must(t, err)
	now = now.Truncate(time.Millisecond)
	change := func(provider, kind, number string, age int) *v1.WorkStationItem {
		item := Item(number, provider+" "+number, now.Add(-time.Duration(age)*time.Hour))
		item.Provider, item.Kind, item.Status, item.Assignees = provider, kind, "OPEN", []string{"5:ann"}
		return item
	}
	var pulls, merges []*v1.WorkStationItem
	for i := range 6 {
		pulls = append(pulls, change("github", "PULL_REQUEST", fmt.Sprint(i), 2*i))
		merges = append(merges, change("gitlab", "MERGE_REQUEST", fmt.Sprint(i), 2*i+1))
	}
	issue := Item("99", "an issue", now)
	github, gitlab := selectScope(t, s, create(t, s, "A", "github")), gitlabRecord(t, repo, now)
	publish(t, s, claim(t, s, github), append(pulls, issue)...)
	publish(t, s, claim(t, s, gitlab), merges...)

	// Newest first, they take turns.
	q := ws.Query{Kind: ws.KindChangeRequest, Limit: 5}
	var got []string
	for page := ""; ; {
		items, next, err := s.List(ctx, "A", q, page)
		must(t, err)
		for _, item := range items {
			got = append(got, item.Kind+" "+item.Title)
		}
		if next == "" {
			break
		}
		page = next
	}
	want := []string{}
	for i := range 6 {
		want = append(want, fmt.Sprint("PULL_REQUEST github ", i), fmt.Sprint("MERGE_REQUEST gitlab ", i))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("change requests:\n%q, want\n%q", got, want)
	}
	for kind, want := range map[string]int{ws.KindChangeRequest: 12, "PULL_REQUEST": 6, "MERGE_REQUEST": 6, "ISSUE": 1, "": 1} {
		if n, err := s.Count(ctx, "A", ws.Query{Kind: kind}); err != nil || n != want {
			t.Errorf("%q: %d counted, %v, want %d", kind, n, err, want)
		}
	}

	// A filter for a source leaves one of the two.
	if items := list(t, s, "A", ws.Query{Kind: ws.KindChangeRequest, Provider: "gitlab"}); len(items) != 6 || items[0].Kind != "MERGE_REQUEST" {
		t.Errorf("change requests of GitLab: %d", len(items))
	}
	options, _, err := s.FilterPage(ctx, "A", ws.Query{Kind: ws.KindChangeRequest}, "provider", "", "", 0)
	must(t, err)
	if len(options) != 2 {
		t.Errorf("providers of change requests: %v", options)
	}
	for _, kind := range []string{"CHANGE", "ALL", "issue"} {
		if _, _, err := s.List(ctx, "A", ws.Query{Kind: kind}, ""); !errors.Is(err, ws.ErrInvalid) {
			t.Errorf("kind %q: %v", kind, err)
		}
	}
}
