package repotest

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/quota"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Skills is a repository with the limits it keeps to. Its methods take sizes instead of
// contents, all in the workspace "ws".
type Skills struct {
	skillrepo.Repository
	T      *testing.T
	Limits quota.Repository
}

func content(size int) string { return strings.Repeat("x", size) }

func (s Skills) Must(err error) {
	s.T.Helper()
	if err != nil {
		s.T.Fatal(err)
	}
}

func (s Skills) Add(name string, size int) error {
	_, err := s.Create(s.T.Context(), "ws", &agentsv1.Skill{Name: name, Description: fmt.Sprint(size)}, content(size))
	return err
}

func (s Skills) Change(name string, size int) error {
	_, err := s.Update(s.T.Context(), "ws", &agentsv1.Skill{Name: name, Description: fmt.Sprint(size)}, content(size))
	return err
}

func (s Skills) Put(name, path string, size int) error {
	_, err := s.PutResource(s.T.Context(), "ws", name, &agentsv1.SkillResource{Path: path, ContentType: fmt.Sprint(size)}, []byte(content(size)))
	return err
}

// Limit sets the limit on storage.
func (s Skills) Limit(most int64) {
	s.T.Helper()
	_, err := s.Limits.Change(s.T.Context(), "ws", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: most}}, nil)
	s.Must(err)
}

// Refused checks that err says that there is no room.
func (s Skills) Refused(err error, used, most, needed int64) {
	s.T.Helper()
	want := quota.ExceededError{Resource: agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES, Used: used, Max: most, Requested: needed}
	var exceeded *quota.ExceededError
	if !errors.As(err, &exceeded) || *exceeded != want {
		s.T.Errorf("err = %v, want %v", err, &want)
	}
}

func (s Skills) Used(want int64) {
	s.T.Helper()
	if got, err := s.Limits.StorageUsed(s.T.Context(), "ws"); err != nil || got["ws"] != want {
		s.T.Errorf("there are %v bytes in use, %v, want %d", got, err, want)
	}
}

// Sizes checks that SKILL.md and a resource have these sizes, and metadata of the
// same change. A negative size stands for none.
func (s Skills) Sizes(name string, skillMD int, path string, resource int) {
	s.T.Helper()
	if sk, err := s.Get(s.T.Context(), "ws", name); skillMD < 0 {
		if !errors.Is(err, skillrepo.ErrNotFound) {
			s.T.Errorf("the skill %s: %v, %v, want none", name, sk, err)
		}
	} else if md, mdErr := s.GetSkillMD(s.T.Context(), "ws", name); errors.Join(err, mdErr) != nil || len(md) != skillMD || sk.GetSizeBytes() != int64(skillMD) || sk.GetDescription() != fmt.Sprint(skillMD) {
		s.T.Errorf("the skill %s is %v with %d bytes, %v, want %d", name, sk, len(md), errors.Join(err, mdErr), skillMD)
	}
	if path == "" {
		return
	}
	res, got, err := s.GetResource(s.T.Context(), "ws", name, path)
	if resource < 0 {
		if !errors.Is(err, skillrepo.ErrNotFound) {
			s.T.Errorf("the resource %s: %v, %v, want none", path, res, err)
		}
	} else if err != nil || len(got) != resource || res.GetSizeBytes() != int64(resource) || res.GetContentType() != fmt.Sprint(resource) {
		s.T.Errorf("the resource %s is %v with %d bytes, %v, want %d", path, res, len(got), err, resource)
	}
}

// RunStorage executes the suite on the limit on storage. factory returns an empty
// repository and the limits it keeps to.
func RunStorage(t *testing.T, factory func(t *testing.T) (skillrepo.Repository, quota.Repository)) {
	start := func(t *testing.T, most int64) Skills {
		t.Helper()
		repo, limits := factory(t)
		s := Skills{Repository: repo, T: t, Limits: limits}
		s.Limit(most)
		return s
	}

	t.Run("WhatIsBeyondTheLimitChangesNothing", func(t *testing.T) {
		s := start(t, 100)
		s.Refused(s.Add("large", 101), 0, 100, 101)
		s.Sizes("large", -1, "", 0)
		s.Must(s.Add("a", 30))
		s.Must(s.Put("a", "assets/x", 50))
		s.Used(80)
		s.Refused(s.Add("b", 21), 80, 100, 21)
		s.Refused(s.Change("a", 51), 80, 100, 21)
		s.Refused(s.Put("a", "assets/x", 71), 80, 100, 21)
		s.Refused(s.Put("a", "assets/y", 21), 80, 100, 21)
		s.Sizes("b", -1, "", 0)
		s.Sizes("a", 30, "assets/x", 50)
		s.Sizes("a", 30, "assets/y", -1)
		s.Used(80)
		s.Must(s.Change("a", 50)) // just fits
		s.Sizes("a", 50, "assets/x", 50)
		s.Used(100)
	})

	t.Run("WhatGetsNoLargerIsAlwaysSaved", func(t *testing.T) {
		s := start(t, 100)
		s.Must(s.Add("a", 50))
		s.Must(s.Put("a", "assets/x", 50))
		s.Limit(10)
		s.Must(s.Change("a", 50))
		s.Must(s.Put("a", "assets/x", 50))
		s.Must(s.Change("a", 40))
		s.Must(s.Put("a", "assets/x", 20))
		s.Must(s.Put("a", "assets/empty", 0))
		s.Sizes("a", 40, "assets/x", 20)
		s.Used(60)
		s.Refused(s.Change("a", 41), 60, 10, 1)
	})

	t.Run("DeletingMakesRoom", func(t *testing.T) {
		s := start(t, 100)
		s.Must(s.Add("a", 50))
		s.Must(s.Put("a", "assets/x", 50))
		s.Refused(s.Add("b", 1), 100, 100, 1)
		s.Must(s.DeleteResource(t.Context(), "ws", "a", "assets/x"))
		s.Used(50)
		s.Must(s.Put("a", "assets/y", 50))
		s.Must(s.Delete(t.Context(), "ws", "a"))
		s.Used(0)
		s.Must(s.Add("b", 100))
	})

	t.Run("WhatEachSkillTakes", func(t *testing.T) {
		s := start(t, 1000)
		for _, name := range []string{"b", "a", "big"} {
			s.Must(s.Add(name, 10))
		}
		s.Must(s.Put("big", "assets/x", 20))
		s.Must(s.Put("big", "assets/y", 30))
		_, err := s.Create(t.Context(), "other", &agentsv1.Skill{Name: "other"}, content(99))
		s.Must(err)
		got, err := s.StorageBySkill(t.Context(), "ws")
		want := []*agentsv1.SkillStorage{{Name: "big", Bytes: 60}, {Name: "a", Bytes: 10}, {Name: "b", Bytes: 10}}
		if err != nil || !proto.Equal(&agentsv1.GetWorkspaceStorageResponse{Skills: got}, &agentsv1.GetWorkspaceStorageResponse{Skills: want}) {
			t.Errorf("StorageBySkill = %v, %v, want %v", got, err, want)
		}
	})

	// Each of them alone would fit, and only some of them together.
	for name, tc := range map[string]struct {
		before func(s Skills, i int) error
		save   func(s Skills, i int) error
	}{
		"Skills":           {nil, func(s Skills, i int) error { return s.Add(fmt.Sprint("new", i), 100) }},
		"Resources":        {nil, func(s Skills, i int) error { return s.Put("a", fmt.Sprint("assets/", i), 100) }},
		"GrowingSkills":    {func(s Skills, i int) error { return s.Add(fmt.Sprint("s", i), 0) }, func(s Skills, i int) error { return s.Change(fmt.Sprint("s", i), 100) }},
		"GrowingResources": {func(s Skills, i int) error { return s.Put("a", fmt.Sprint("assets/", i), 0) }, func(s Skills, i int) error { return s.Put("a", fmt.Sprint("assets/", i), 100) }},
	} {
		t.Run("ManyAtOnceKeepToTheLimit/"+name, func(t *testing.T) {
			s := start(t, 350)
			s.Must(s.Add("a", 0))
			const writers = 8
			for i := range writers {
				if tc.before != nil {
					s.Must(tc.before(s, i))
				}
			}
			results := make(chan error)
			for i := range writers {
				go func() { results <- tc.save(s, i) }()
			}
			saved := 0
			for range writers {
				if err := <-results; err == nil {
					saved++
				} else if !quota.Exceeded(err, agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES) {
					t.Errorf("a save failed: %v", err)
				}
			}
			if saved != 3 {
				t.Errorf("%d were saved, want 3", saved)
			}
			s.Used(300)
		})
	}
}
