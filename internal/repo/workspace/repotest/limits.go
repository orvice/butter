package repotest

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/quota"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Limited is a repository with the limits it keeps to.
type Limited struct {
	Repo   workspacerepo.Repository
	Limits quota.Repository
	// Age makes the recorded deletions older.
	Age func(t *testing.T, by time.Duration)
}

// RunLimits executes the suite on how workspaces count for their creators.
func RunLimits(t *testing.T, factory func(t *testing.T) Limited) {
	const resource = agentsv1.QuotaResource_QUOTA_RESOURCE_WORKSPACES_PER_USER
	start := func(t *testing.T, most int64) Limited {
		t.Helper()
		l := factory(t)
		if _, err := l.Limits.Change(t.Context(), "", quota.Limits{resource: {Max: most}}, nil); err != nil {
			t.Fatal(err)
		}
		return l
	}
	create := func(t *testing.T, l Limited, id, owner string, unlimited bool) error {
		_, err := l.Repo.CreateWorkspaceFor(t.Context(), &agentsv1.Workspace{Id: id, Name: id, Slug: id, CreatedAt: timestamppb.Now(), UpdatedAt: timestamppb.Now()}, owner, unlimited)
		return err
	}
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	counts := func(t *testing.T, l Limited, user string, want int64) {
		t.Helper()
		if got, err := l.Repo.CountCreated(t.Context(), user); err != nil || got != want {
			t.Errorf("CountCreated(%s) = %d, %v, want %d", user, got, err, want)
		}
	}
	refused := func(t *testing.T, err error, used int64) {
		t.Helper()
		var exceeded *quota.ExceededError
		if !errors.As(err, &exceeded) || exceeded.Resource != resource || exceeded.Used != used {
			t.Errorf("err = %v, want that %d are in use", err, used)
		}
	}

	t.Run("ACreatorIsTheFirstOwner", func(t *testing.T) {
		l := start(t, 1)
		must(t, create(t, l, "a", "ann", false))
		member, err := l.Repo.GetMember(t.Context(), "a", "ann")
		if err != nil || member.GetRole() != "owner" {
			t.Errorf("GetMember = %v, %v", member, err)
		}
		counts(t, l, "ann", 1)
		refused(t, create(t, l, "b", "ann", false), 1)
		if _, err := l.Repo.GetWorkspaceBySlug(t.Context(), "b"); !errors.Is(err, workspacerepo.ErrNotFound) {
			t.Errorf("the refused workspace is there: %v", err)
		}
		if members, err := l.Repo.ListMembershipsForUser(t.Context(), "ann"); err != nil || len(members) != 1 {
			t.Errorf("ann is in %v, %v", members, err)
		}
		// A slug that is taken is the better answer.
		if err := create(t, l, "a", "ann", false); !errors.Is(err, workspacerepo.ErrAlreadyExists) {
			t.Errorf("creating it again: %v", err)
		}
		must(t, create(t, l, "b", "bob", false))
		must(t, create(t, l, "c", "ann", true))
		counts(t, l, "ann", 2)
	})

	t.Run("WhoElseIsInItDoesNotCount", func(t *testing.T) {
		l := start(t, 1)
		_, err := l.Repo.CreateWorkspace(t.Context(), &agentsv1.Workspace{Id: "default", Slug: "default"})
		must(t, err)
		must(t, create(t, l, "a", "ann", false))
		for _, id := range []string{"default", "a"} {
			_, err := l.Repo.AddMember(t.Context(), &agentsv1.WorkspaceMember{WorkspaceId: id, UserId: "bob", Role: "owner"})
			must(t, err)
		}
		counts(t, l, "bob", 0)
		// An owner who edits the workspace does not become its creator.
		_, err = l.Repo.UpdateWorkspace(t.Context(), &agentsv1.Workspace{Id: "a", Slug: "renamed"})
		must(t, err)
		counts(t, l, "ann", 1)
	})

	t.Run("UntilSomebodyElseTakesItOver", func(t *testing.T) {
		role := func(t *testing.T, l Limited, id, role string, takeover bool) {
			t.Helper()
			_, err := l.Repo.UpdateMember(t.Context(), &agentsv1.WorkspaceMember{WorkspaceId: id, UserId: "ann", Role: role}, takeover)
			must(t, err)
		}
		l := start(t, 3)
		for _, id := range []string{"a", "b", "c"} {
			must(t, create(t, l, id, "ann", false))
			_, err := l.Repo.AddMember(t.Context(), &agentsv1.WorkspaceMember{WorkspaceId: id, UserId: "bob", Role: "owner"})
			must(t, err)
		}
		// Ann cannot make room by herself, whoever she makes an owner.
		role(t, l, "a", "admin", false)
		must(t, l.Repo.RemoveMember(t.Context(), "a", "ann", false))
		counts(t, l, "ann", 3)
		// Nor is it a takeover when nothing is taken from her.
		role(t, l, "b", "owner", true)
		counts(t, l, "ann", 3)

		role(t, l, "b", "admin", true)
		counts(t, l, "ann", 2)
		must(t, l.Repo.RemoveMember(t.Context(), "c", "bob", true)) // who did not create it
		counts(t, l, "ann", 2)
		must(t, l.Repo.RemoveMember(t.Context(), "c", "ann", true))
		counts(t, l, "ann", 1)
		counts(t, l, "bob", 0)

		// It stays that way when she is an owner again, and when it is deleted.
		role(t, l, "b", "owner", true)
		must(t, l.Repo.DeleteWorkspace(t.Context(), "b"))
		must(t, l.Repo.DeleteWorkspace(t.Context(), "c"))
		counts(t, l, "ann", 1)
		must(t, l.Repo.DeleteWorkspace(t.Context(), "a"))
		counts(t, l, "ann", 1)
	})

	t.Run("ADeletedOneCountsForADay", func(t *testing.T) {
		l := start(t, 1)
		must(t, create(t, l, "a", "ann", false))
		must(t, l.Repo.DeleteWorkspace(t.Context(), "a"))
		refused(t, create(t, l, "b", "ann", false), 1)
		l.Age(t, workspacerepo.DeletedCountsFor-time.Minute)
		counts(t, l, "ann", 1)
		l.Age(t, 2*time.Minute)
		must(t, create(t, l, "b", "ann", false))
	})

	t.Run("ManyAtOnceKeepToTheLimit", func(t *testing.T) {
		l := start(t, 3)
		results := make(chan error)
		for i := range 8 {
			go func() { results <- create(t, l, fmt.Sprint("w", i), "ann", false) }()
		}
		created := 0
		for range 8 {
			if err := <-results; err == nil {
				created++
			} else {
				refused(t, err, 3)
			}
		}
		if created != 3 {
			t.Errorf("%d workspaces were created, want 3", created)
		}
		counts(t, l, "ann", 3)
	})
}
