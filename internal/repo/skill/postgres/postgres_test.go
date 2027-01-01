package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	"go.orx.me/apps/butter/internal/repo/skill/postgres"
	"go.orx.me/apps/butter/internal/repo/skill/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) skillrepo.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client, skillrepo.NewMemoryContentStore())
	})
}

// contents is a content store that counts reads, knows its keys and can fail.
type contents struct {
	skillrepo.ContentStore
	mu   sync.Mutex
	keys map[string]bool
	gets int
	err  error
}

func newContents() *contents {
	return &contents{ContentStore: skillrepo.NewMemoryContentStore(), keys: map[string]bool{}}
}

func (c *contents) Put(ctx context.Context, key, content string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	c.keys[key] = true
	return c.ContentStore.Put(ctx, key, content)
}

func (c *contents) Get(ctx context.Context, key string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gets++
	return c.ContentStore.Get(ctx, key)
}

func (c *contents) Delete(ctx context.Context, keys []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	for _, key := range keys {
		delete(c.keys, key)
	}
	return c.ContentStore.Delete(ctx, keys)
}

func setup(t *testing.T) (*postgres.Store, *contents) {
	t.Helper()
	client, _ := pgtest.New(t)
	c := newContents()
	return postgres.New(client, c), c
}

func skill(description string) *agentsv1.Skill {
	return &agentsv1.Skill{Name: "pdf", Description: description}
}

func create(t *testing.T, s *postgres.Store) {
	t.Helper()
	if _, err := s.Create(t.Context(), "ws", skill("v1"), "body v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutResource(t.Context(), "ws", "pdf", &agentsv1.SkillResource{Path: "assets/a", ContentType: "v1"}, []byte("file v1")); err != nil {
		t.Fatal(err)
	}
}

// check verifies that the skill and its resource are all at one version.
func check(t *testing.T, s *postgres.Store, version string) {
	t.Helper()
	sk, err := s.Get(t.Context(), "ws", "pdf")
	if err != nil || sk.GetDescription() != version {
		t.Errorf("Get = %v, %v, want %s", sk, err, version)
	}
	if md, err := s.GetSkillMD(t.Context(), "ws", "pdf"); err != nil || md != "body "+version {
		t.Errorf("GetSkillMD = %q, %v, want %s", md, err, version)
	}
	res, content, err := s.GetResource(t.Context(), "ws", "pdf", "assets/a")
	if err != nil || res.GetContentType() != version || string(content) != "file "+version {
		t.Errorf("GetResource = %v, %q, %v, want %s", res, content, err, version)
	}
}

// Every LLM request lists the skills, so that must not read the object store.
func TestListingReadsNoContent(t *testing.T) {
	s, c := setup(t)
	create(t, s)
	if skills, err := s.List(t.Context(), "ws"); err != nil || len(skills) != 1 {
		t.Errorf("List = %v, %v", skills, err)
	}
	if _, err := s.Get(t.Context(), "ws", "pdf"); err != nil {
		t.Error(err)
	}
	if resources, err := s.ListResources(t.Context(), "ws", "pdf"); err != nil || len(resources) != 1 {
		t.Errorf("ListResources = %v, %v", resources, err)
	}
	if c.gets != 0 {
		t.Errorf("the object store was read %d times", c.gets)
	}
}

func TestAFailingObjectStoreChangesNothing(t *testing.T) {
	s, c := setup(t)
	down := errors.New("object store down")
	c.err = down
	if _, err := s.Create(t.Context(), "ws", skill("v1"), "body v1"); !errors.Is(err, down) {
		t.Errorf("Create: %v", err)
	}
	if _, err := s.Get(t.Context(), "ws", "pdf"); !errors.Is(err, skillrepo.ErrNotFound) {
		t.Errorf("Get after a failed Create: %v, want ErrNotFound", err)
	}
	c.err = nil
	create(t, s)
	c.err = down
	if _, err := s.Create(t.Context(), "ws", skill("v2"), "body v2"); !errors.Is(err, skillrepo.ErrAlreadyExists) {
		t.Errorf("creating it again: %v, want ErrAlreadyExists", err)
	}
	if _, err := s.Update(t.Context(), "ws", skill("v2"), "body v2"); !errors.Is(err, down) {
		t.Errorf("Update: %v", err)
	}
	if _, err := s.PutResource(t.Context(), "ws", "pdf", &agentsv1.SkillResource{Path: "assets/a", ContentType: "v2"}, []byte("file v2")); !errors.Is(err, down) {
		t.Errorf("PutResource: %v", err)
	}
	if err := s.DeleteResource(t.Context(), "ws", "pdf", "assets/a"); !errors.Is(err, down) {
		t.Errorf("DeleteResource: %v", err)
	}
	if err := s.Delete(t.Context(), "ws", "pdf"); !errors.Is(err, down) {
		t.Errorf("Delete: %v", err)
	}
	c.err = nil
	check(t, s, "v1")
	if err := s.Delete(t.Context(), "ws", "pdf"); err != nil {
		t.Errorf("Delete, tried again: %v", err)
	}
	if len(c.keys) != 0 {
		t.Errorf("objects left: %v", c.keys)
	}
}

// Whichever change comes last, metadata and content must both be its own.
func TestChangesAtOnceDoNotMix(t *testing.T) {
	s, _ := setup(t)
	create(t, s)
	for round := range 5 {
		var wg sync.WaitGroup
		for i := range 6 {
			version := fmt.Sprintf("r%d-%d", round, i)
			wg.Go(func() {
				if _, err := s.Update(t.Context(), "ws", skill(version), "body "+version); err != nil {
					t.Errorf("Update: %v", err)
				}
			})
			wg.Go(func() {
				if _, err := s.PutResource(t.Context(), "ws", "pdf", &agentsv1.SkillResource{Path: "assets/a", ContentType: version}, []byte("file "+version)); err != nil {
					t.Errorf("PutResource: %v", err)
				}
			})
		}
		wg.Wait()
		sk, err := s.Get(t.Context(), "ws", "pdf")
		if err != nil {
			t.Fatal(err)
		}
		if md, err := s.GetSkillMD(t.Context(), "ws", "pdf"); err != nil || md != "body "+sk.GetDescription() {
			t.Errorf("SKILL.md is %q, %v, but the metadata is from %s", md, err, sk.GetDescription())
		}
		res, content, err := s.GetResource(t.Context(), "ws", "pdf", "assets/a")
		if err != nil || string(content) != "file "+res.GetContentType() {
			t.Errorf("the resource is %q, %v, but its metadata is from %s", content, err, res.GetContentType())
		}
	}
}

// A skill deleted while files are added must not leave any behind.
func TestDeletingWhileFilesAreAdded(t *testing.T) {
	s, c := setup(t)
	for range 5 {
		create(t, s)
		var wg sync.WaitGroup
		for i := range 6 {
			wg.Go(func() {
				_, err := s.PutResource(t.Context(), "ws", "pdf", &agentsv1.SkillResource{Path: fmt.Sprintf("assets/%d", i)}, []byte("x"))
				if err != nil && !errors.Is(err, skillrepo.ErrNotFound) {
					t.Errorf("PutResource: %v", err)
				}
			})
		}
		wg.Go(func() {
			if err := s.Delete(t.Context(), "ws", "pdf"); err != nil {
				t.Errorf("Delete: %v", err)
			}
		})
		wg.Wait()
		if len(c.keys) != 0 {
			t.Fatalf("objects left: %v", c.keys)
		}
	}
}

// meanwhile is a content store that lets something happen during an upload.
type meanwhile struct {
	*contents
	during func()
}

func (m *meanwhile) Put(ctx context.Context, key, content string) error {
	if during := m.during; during != nil {
		m.during = nil
		during()
	}
	return m.contents.Put(ctx, key, content)
}

func TestARefusedSkillLeavesNoContent(t *testing.T) {
	client, _ := pgtest.New(t)
	c := &meanwhile{contents: newContents()}
	s := postgres.New(client, c)
	if _, err := quotapostgres.New(client).Change(t.Context(), "ws", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS: {Max: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	// Another creation takes the last place while this one uploads. It does not
	// have to wait for that.
	c.during = func() {
		if _, err := s.Create(t.Context(), "ws", &agentsv1.Skill{Name: "other"}, "other"); err != nil {
			t.Errorf("creating another: %v", err)
		}
	}
	var exceeded *quota.ExceededError
	if _, err := s.Create(t.Context(), "ws", skill("v1"), "body v1"); !errors.As(err, &exceeded) {
		t.Errorf("Create = %v", err)
	}
	if want := skillrepo.ContentKey("ws", "other"); len(c.keys) != 1 || !c.keys[want] {
		t.Errorf("there is the content of %v, want only %s", c.keys, want)
	}

	// Without a place nothing is uploaded, so this needs no object store.
	c.err = errors.New("object store down")
	if _, err := s.Create(t.Context(), "ws", skill("v1"), "body v1"); !errors.As(err, &exceeded) || errors.Is(err, c.err) {
		t.Errorf("Create without a place = %v", err)
	}
}

// When the transaction breaks, somebody else can have the name by the time that is
// noticed. Their content stays.
func TestABrokenTransactionDeletesNoContent(t *testing.T) {
	client, db := pgtest.New(t)
	c := &meanwhile{contents: newContents()}
	s := postgres.New(client, c)
	if _, err := quotapostgres.New(client).Change(t.Context(), "ws", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS: {Max: 9}}, nil); err != nil {
		t.Fatal(err)
	}
	c.during = func() {
		// Ends the connection that is in the middle of creating the skill.
		if _, err := db.ExecContext(t.Context(), `SELECT pg_terminate_backend(a.pid) FROM pg_stat_activity a JOIN pg_locks l USING (pid)
			WHERE l.relation = 'skills'::regclass AND a.pid <> pg_backend_pid() AND a.state = 'idle in transaction'`); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Create(t.Context(), "ws", skill("v2"), "body v2"); err != nil {
			t.Errorf("creating the same skill meanwhile: %v", err)
		}
	}
	if _, err := s.Create(t.Context(), "ws", skill("v1"), "body v1"); err == nil {
		t.Error("the broken creation succeeded")
	}
	if _, err := s.GetSkillMD(t.Context(), "ws", "pdf"); err != nil {
		t.Errorf("the other's content: %v", err)
	}
}
