package repotest

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/agentfile"
	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// files is a repository with the limits it keeps to, and a space "docs" in "ws".
type files struct {
	agentfile.Repository
	t      *testing.T
	limits quota.Repository
}

func (f files) write(path string, size int) error {
	_, err := f.WriteFile(f.t.Context(), "ws", "docs", path, strings.Repeat("x", size), "", nil)
	return err
}

func (f files) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f files) limit(workspaceID string, most int64) {
	f.t.Helper()
	_, err := f.limits.Change(f.t.Context(), workspaceID, quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: most}}, nil)
	f.must(err)
}

func (f files) refused(err error, used, most, needed int64) {
	f.t.Helper()
	want := quota.ExceededError{Resource: agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES, Used: used, Max: most, Requested: needed}
	var exceeded *quota.ExceededError
	if !errors.As(err, &exceeded) || *exceeded != want {
		f.t.Errorf("err = %v, want %v", err, &want)
	}
}

func (f files) used(want int64) {
	f.t.Helper()
	if got, err := f.limits.StorageUsed(f.t.Context(), "ws"); err != nil || got["ws"] != want {
		f.t.Errorf("there are %v bytes in use, %v, want %d", got, err, want)
	}
}

// RunStorage executes the suite on the versions that are kept and the limit on
// storage. factory returns an empty repository and the limits it keeps to.
func RunStorage(t *testing.T, factory func(t *testing.T) (agentfile.Repository, quota.Repository)) {
	start := func(t *testing.T) files {
		t.Helper()
		repo, limits := factory(t)
		f := files{Repository: repo, t: t, limits: limits}
		_, err := repo.CreateSpace(t.Context(), "ws", &agentsv1.AgentFileSpace{Id: "docs", Name: "Docs"})
		f.must(err)
		return f
	}

	t.Run("TheLast20VersionsAreKept", func(t *testing.T) {
		f := start(t)
		for i := 1; i <= 23; i++ {
			f.must(f.write("/a", i))
			f.must(f.write("/b", 1))
			if i == 20 {
				f.used(210 + 20) // all of them so far
			}
		}
		for version := int64(1); version <= 23; version++ {
			_, content, err := f.ReadFile(t.Context(), "ws", "docs", "/a", version)
			if version <= 3 {
				if !errors.Is(err, agentfile.ErrNotFound) {
					t.Errorf("version %d: %v, want that it is gone", version, err)
				}
			} else if err != nil || int64(len(content)) != version {
				t.Errorf("version %d = %q, %v", version, content, err)
			}
		}
		f.used(270 + 20) // 4 + 5 + … + 23
	})

	t.Run("AWriteBeyondTheLimitChangesNothing", func(t *testing.T) {
		f := start(t)
		f.limit("", 100)
		f.must(f.write("/a", 60))
		f.refused(f.write("/a", 41), 60, 100, 41)
		f.refused(f.write("/new", 41), 60, 100, 41)
		f.used(60)
		if file, err := f.GetFile(t.Context(), "ws", "docs", "/a"); err != nil || file.GetVersion() != 1 || file.GetSizeBytes() != 60 {
			t.Errorf("the file is %v, %v", file, err)
		}
		if _, err := f.GetFile(t.Context(), "ws", "docs", "/new"); !errors.Is(err, agentfile.ErrNotFound) {
			t.Errorf("the refused file: %v", err)
		}
		f.must(f.write("/new", 40)) // just fits
		f.must(f.write("/empty", 0))
		f.refused(f.write("/one", 1), 100, 100, 1)
	})

	t.Run("DeletingMakesRoom", func(t *testing.T) {
		f := start(t)
		f.limit("", 100)
		f.must(f.write("/a", 50))
		f.must(f.write("/a", 50))
		f.refused(f.write("/b", 10), 100, 100, 10)
		f.must(f.DeleteFile(t.Context(), "ws", "docs", "/a"))
		f.used(0)
		f.must(f.write("/b", 100))
		f.must(f.DeleteSpace(t.Context(), "ws", "docs"))
		f.used(0)
	})

	t.Run("AFileCanBeMadeSmallerWhenItIsFull", func(t *testing.T) {
		f := start(t)
		for range agentfile.VersionsKept {
			f.must(f.write("/a", 10))
		}
		f.must(f.write("/b", 10))
		f.limit("", 210)
		f.refused(f.write("/b", 5), 210, 210, 5) // nothing goes for that
		f.refused(f.write("/a", 12), 210, 210, 2)
		f.must(f.write("/a", 5))
		f.used(205)
		f.refused(f.write("/b", 6), 205, 210, 6)
		// The same with less than what is in use.
		f.limit("", 100)
		f.must(f.write("/a", 10))
		f.must(f.write("/a", 1))
		f.used(196)
	})

	t.Run("TheLimitIsPerWorkspace", func(t *testing.T) {
		f := start(t)
		f.limit("", 10)
		f.limit("rich", 100)
		_, err := f.CreateSpace(t.Context(), "rich", &agentsv1.AgentFileSpace{Id: "docs", Name: "Docs"})
		f.must(err)
		f.must(f.write("/a", 10))
		_, err = f.WriteFile(t.Context(), "rich", "docs", "/a", strings.Repeat("x", 100), "", nil)
		f.must(err)
		f.refused(f.write("/b", 1), 10, 10, 1)
		if got, err := f.limits.StorageUsed(t.Context(), ""); err != nil || got["ws"] != 10 || got["rich"] != 100 {
			t.Errorf("in all workspaces there are %v bytes in use, %v", got, err)
		}
	})

	t.Run("ManyAtOnceKeepToTheLimit", func(t *testing.T) {
		f := start(t)
		f.limit("", 1050)
		const writers = 24
		results := make(chan error)
		for i := range writers {
			go func() { results <- f.write(fmt.Sprint("/", i%12), 100) }() // two of each
		}
		saved := 0
		for range writers {
			if err := <-results; err == nil {
				saved++
			} else {
				f.refused(err, 1000, 1050, 100)
			}
		}
		if saved != 10 {
			t.Errorf("%d were saved, want 10", saved)
		}
		f.used(1000)
	})

	t.Run("WhatEachSpaceTakes", func(t *testing.T) {
		f := start(t)
		for id, name := range map[string]string{"big": "Big", "empty": "Empty", "zero": "Zero"} {
			_, err := f.CreateSpace(t.Context(), "ws", &agentsv1.AgentFileSpace{Id: id, Name: name})
			f.must(err)
		}
		_, err := f.CreateSpace(t.Context(), "other", &agentsv1.AgentFileSpace{Id: "docs", Name: "Other"})
		f.must(err)
		for _, w := range []struct {
			workspaceID, space, path string
			size                     int
		}{{"ws", "docs", "/a", 3}, {"ws", "docs", "/a", 4}, {"ws", "docs", "/b", 5}, {"ws", "big", "/a", 50}, {"ws", "zero", "/a", 0}, {"other", "docs", "/a", 9}} {
			_, err := f.WriteFile(t.Context(), w.workspaceID, w.space, w.path, strings.Repeat("x", w.size), "", nil)
			f.must(err)
		}
		got, err := f.StorageBySpace(t.Context(), "ws")
		f.must(err)
		want := []*agentsv1.FileSpaceStorage{{SpaceId: "big", Name: "Big", Bytes: 50}, {SpaceId: "docs", Name: "Docs", Bytes: 12, VersionBytes: 3}}
		if !proto.Equal(&agentsv1.GetWorkspaceStorageResponse{FileSpaces: got}, &agentsv1.GetWorkspaceStorageResponse{FileSpaces: want}) {
			t.Errorf("StorageBySpace = %v, want %v", got, want)
		}
	})
}
