package memory

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// resourceEntry pairs a resource's metadata with its raw content; the memory
// backend has no separate content store to delegate to.
type resourceEntry struct {
	meta    *agentsv1.SkillResource
	content []byte
}

// Store is an in-memory implementation of skill.Repository.
type Store struct {
	mu        sync.RWMutex
	skills    map[string]map[string]*agentsv1.Skill
	skillMDs  map[string]map[string]string
	resources map[string]map[string]map[string]resourceEntry // ws → skill → path
	limits    quota.Source                                   // nil: nothing is limited
	storage   *quotamemory.Store                             // nil, too
}

func New() *Store {
	return &Store{
		skills:    make(map[string]map[string]*agentsv1.Skill),
		skillMDs:  make(map[string]map[string]string),
		resources: make(map[string]map[string]map[string]resourceEntry),
	}
}

// SetLimits has the store keep to the limits on what it creates.
func (s *Store) SetLimits(limits quota.Source) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits = limits
}

// SetStorage has the store keep to the limit on storage that the stores have together.
func (s *Store) SetStorage(storage *quotamemory.Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.storage = storage
}

func cloneSkill(sk *agentsv1.Skill) *agentsv1.Skill {
	return proto.Clone(sk).(*agentsv1.Skill)
}

func notFound(ws, name string) error {
	return fmt.Errorf("skill %q (workspace %q): %w", name, ws, skillrepo.ErrNotFound)
}

func alreadyExists(ws, name string) error {
	return fmt.Errorf("skill %q (workspace %q): %w", name, ws, skillrepo.ErrAlreadyExists)
}

func (s *Store) List(_ context.Context, workspaceID string) ([]*agentsv1.Skill, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	bucket := s.skills[workspaceID]
	out := make([]*agentsv1.Skill, 0, len(bucket))
	for _, sk := range bucket {
		out = append(out, cloneSkill(sk))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].GetName() < out[j].GetName() })
	return out, nil
}

func (s *Store) Get(_ context.Context, workspaceID, name string) (*agentsv1.Skill, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sk, ok := s.skills[workspaceID][name]
	if !ok {
		return nil, notFound(workspaceID, name)
	}
	return cloneSkill(sk), nil
}

func (s *Store) GetSkillMD(_ context.Context, workspaceID, name string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	md, ok := s.skillMDs[workspaceID][name]
	if !ok {
		return "", notFound(workspaceID, name)
	}
	return md, nil
}

func (s *Store) Create(ctx context.Context, workspaceID string, sk *agentsv1.Skill, skillMD string) (*agentsv1.Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.skills[workspaceID][sk.GetName()]; ok {
		return nil, alreadyExists(workspaceID, sk.GetName())
	}
	if err := quota.Check(ctx, s.limits, workspaceID, agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS, len(s.skills[workspaceID])); err != nil {
		return nil, err
	}
	if err := s.storage.TakeStorage(workspaceID, int64(len(skillMD))); err != nil {
		return nil, err
	}
	if s.skills[workspaceID] == nil {
		s.skills[workspaceID] = make(map[string]*agentsv1.Skill)
		s.skillMDs[workspaceID] = make(map[string]string)
	}
	stored := cloneSkill(sk)
	now := timestamppb.New(time.Now().UTC())
	stored.WorkspaceId = workspaceID
	stored.SizeBytes = int64(len(skillMD))
	stored.CreatedAt = now
	stored.UpdatedAt = now
	s.skills[workspaceID][stored.GetName()] = stored
	s.skillMDs[workspaceID][stored.GetName()] = skillMD
	return cloneSkill(stored), nil
}

func (s *Store) Update(_ context.Context, workspaceID string, sk *agentsv1.Skill, skillMD string) (*agentsv1.Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.skills[workspaceID][sk.GetName()]
	if !ok {
		return nil, notFound(workspaceID, sk.GetName())
	}
	if err := s.storage.TakeStorage(workspaceID, int64(len(skillMD)-len(s.skillMDs[workspaceID][sk.GetName()]))); err != nil {
		return nil, err
	}
	stored := cloneSkill(sk)
	stored.WorkspaceId = workspaceID
	stored.SizeBytes = int64(len(skillMD))
	stored.CreatedAt = prev.GetCreatedAt()
	stored.UpdatedAt = timestamppb.New(time.Now().UTC())
	s.skills[workspaceID][stored.GetName()] = stored
	s.skillMDs[workspaceID][stored.GetName()] = skillMD
	return cloneSkill(stored), nil
}

func (s *Store) Delete(_ context.Context, workspaceID, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.skills[workspaceID][name]; !ok {
		return notFound(workspaceID, name)
	}
	s.storage.AddStorage(workspaceID, -s.size(workspaceID, name))
	delete(s.skills[workspaceID], name)
	delete(s.skillMDs[workspaceID], name)
	delete(s.resources[workspaceID], name)
	return nil
}

// size is what a skill takes, with its resources.
func (s *Store) size(workspaceID, name string) int64 {
	n := int64(len(s.skillMDs[workspaceID][name]))
	for _, resource := range s.resources[workspaceID][name] {
		n += int64(len(resource.content))
	}
	return n
}

func (s *Store) StorageBySkill(_ context.Context, workspaceID string) ([]*agentsv1.SkillStorage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*agentsv1.SkillStorage
	for name := range s.skills[workspaceID] {
		out = append(out, &agentsv1.SkillStorage{Name: name, Bytes: s.size(workspaceID, name)})
	}
	slices.SortFunc(out, func(a, b *agentsv1.SkillStorage) int {
		return cmp.Or(cmp.Compare(b.GetBytes(), a.GetBytes()), cmp.Compare(a.GetName(), b.GetName()))
	})
	return out, nil
}

func (s *Store) Count(_ context.Context, workspaceID string) (map[string]int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := map[string]int64{}
	for id, skills := range s.skills {
		if len(skills) > 0 && (workspaceID == "" || workspaceID == id) {
			out[id] = int64(len(skills))
		}
	}
	return out, nil
}

func cloneResource(res *agentsv1.SkillResource) *agentsv1.SkillResource {
	return proto.Clone(res).(*agentsv1.SkillResource)
}

func resourceNotFound(ws, skill, path string) error {
	return fmt.Errorf("skill %q resource %q (workspace %q): %w", skill, path, ws, skillrepo.ErrNotFound)
}

func (s *Store) ListResources(_ context.Context, workspaceID, skillName string) ([]*agentsv1.SkillResource, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.skills[workspaceID][skillName]; !ok {
		return nil, notFound(workspaceID, skillName)
	}
	bucket := s.resources[workspaceID][skillName]
	out := make([]*agentsv1.SkillResource, 0, len(bucket))
	for _, entry := range bucket {
		out = append(out, cloneResource(entry.meta))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].GetPath() < out[j].GetPath() })
	return out, nil
}

func (s *Store) GetResource(_ context.Context, workspaceID, skillName, path string) (*agentsv1.SkillResource, []byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.skills[workspaceID][skillName]; !ok {
		return nil, nil, notFound(workspaceID, skillName)
	}
	entry, ok := s.resources[workspaceID][skillName][path]
	if !ok {
		return nil, nil, resourceNotFound(workspaceID, skillName, path)
	}
	content := make([]byte, len(entry.content))
	copy(content, entry.content)
	return cloneResource(entry.meta), content, nil
}

func (s *Store) PutResource(_ context.Context, workspaceID, skillName string, resource *agentsv1.SkillResource, content []byte) (*agentsv1.SkillResource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.skills[workspaceID][skillName]; !ok {
		return nil, notFound(workspaceID, skillName)
	}
	if err := s.storage.TakeStorage(workspaceID, int64(len(content)-len(s.resources[workspaceID][skillName][resource.GetPath()].content))); err != nil {
		return nil, err
	}
	if s.resources[workspaceID] == nil {
		s.resources[workspaceID] = make(map[string]map[string]resourceEntry)
	}
	if s.resources[workspaceID][skillName] == nil {
		s.resources[workspaceID][skillName] = make(map[string]resourceEntry)
	}
	stored := cloneResource(resource)
	now := timestamppb.New(time.Now().UTC())
	stored.SizeBytes = int64(len(content))
	stored.UpdatedAt = now
	if prev, ok := s.resources[workspaceID][skillName][stored.GetPath()]; ok {
		stored.CreatedAt = prev.meta.GetCreatedAt()
	} else {
		stored.CreatedAt = now
	}
	kept := make([]byte, len(content))
	copy(kept, content)
	s.resources[workspaceID][skillName][stored.GetPath()] = resourceEntry{meta: stored, content: kept}
	return cloneResource(stored), nil
}

func (s *Store) DeleteResource(_ context.Context, workspaceID, skillName, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.skills[workspaceID][skillName]; !ok {
		return notFound(workspaceID, skillName)
	}
	resource, ok := s.resources[workspaceID][skillName][path]
	if !ok {
		return resourceNotFound(workspaceID, skillName, path)
	}
	s.storage.AddStorage(workspaceID, -int64(len(resource.content)))
	delete(s.resources[workspaceID][skillName], path)
	return nil
}

var _ skillrepo.Repository = (*Store)(nil)
