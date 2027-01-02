package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pgplumbing "go.orx.me/apps/butter/internal/postgres"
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

func TestStorage(t *testing.T) {
	repotest.RunStorage(t, func(t *testing.T) (skillrepo.Repository, quota.Repository) {
		client, _ := pgtest.New(t)
		return postgres.New(client, skillrepo.NewMemoryContentStore()), quotapostgres.New(client)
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

// limited is a store with a limit on storage, and a skill "pdf" of 10 bytes with a
// resource "assets/a" of 10.
func limited(t *testing.T, most int64) (repotest.Skills, *meanwhile, func() error) {
	t.Helper()
	client, db := pgtest.New(t)
	c := &meanwhile{contents: newContents()}
	store := postgres.New(client, c)
	s := repotest.Skills{Repository: store, T: t, Limits: quotapostgres.New(client)}
	s.Limit(most)
	s.Must(s.Add("pdf", 10))
	s.Must(s.Put("pdf", "assets/a", 10))
	return s, c, func() error {
		_, err := pgplumbing.NewJanitor(db, store.SizesTask()).RunOnce(t.Context())
		return err
	}
}

// Everybody in the workspace would wait for the upload if it held their lock.
func TestAnUploadHoldsUpNoOther(t *testing.T) {
	for name, save := range map[string]func(s repotest.Skills) error{
		"a growing skill":    func(s repotest.Skills) error { return s.Change("pdf", 50) },
		"a growing resource": func(s repotest.Skills) error { return s.Put("pdf", "assets/a", 50) },
		"a new skill":        func(s repotest.Skills) error { return s.Add("new", 40) },
		"a new resource":     func(s repotest.Skills) error { return s.Put("pdf", "assets/new", 40) },
	} {
		t.Run(name, func(t *testing.T) {
			s, c, janitor := limited(t, 1000)
			c.during = func() {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				if _, err := s.Create(ctx, "ws", &agentsv1.Skill{Name: "other", Description: "5"}, "other"); err != nil {
					t.Errorf("saving something else meanwhile: %v", err)
				}
				if err := janitor(); err != nil {
					t.Error(err)
				}
			}
			s.Must(save(s))
			s.Used(60 + 5)
			s.Sizes("other", 5, "", 0)
		})
	}
}

func TestTheRoomOfAGrowingFileIsTakenBeforeItsUpload(t *testing.T) {
	s, c, janitor := limited(t, 100)
	c.during = func() {
		if err := janitor(); err != nil { // which leaves the room alone
			t.Error(err)
		}
		s.Refused(s.Add("other", 21), 80, 100, 21)
		s.Must(s.Add("other", 20))
	}
	s.Must(s.Put("pdf", "assets/a", 70))
	s.Sizes("pdf", 10, "assets/a", 70)
	s.Used(100)

	// There is no going back after the old content is overwritten.
	c.err = errors.New("object store down")
	s.Refused(s.Put("pdf", "assets/a", 71), 100, 100, 1)
	s.Refused(s.Change("pdf", 11), 100, 100, 1)
}

func TestAFailedUploadGivesItsRoomBack(t *testing.T) {
	s, c, janitor := limited(t, 100)
	c.err = errors.New("object store down")
	for _, err := range []error{s.Change("pdf", 40), s.Put("pdf", "assets/a", 50)} {
		if !errors.Is(err, c.err) {
			t.Errorf("err = %v", err)
		}
	}
	c.err = nil
	s.Sizes("pdf", 10, "assets/a", 10)
	s.Must(s.Put("pdf", "assets/a", 50)) // it has the room already
	s.Must(janitor())
	s.Used(60)
	s.Must(s.Add("other", 40))
}

// Otherwise a client could store any amount that counts for nothing: what it uploaded
// would stay, without a row or with the size of the old content.
func TestAClientThatLeavesDoesNotSeparateContentAndSize(t *testing.T) {
	s, c, janitor := limited(t, 100)
	leaving := func(save func(ctx context.Context) error) error {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c.during = cancel
		return save(ctx)
	}
	put := func(path string, size int) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			_, err := s.PutResource(ctx, "ws", "pdf", &agentsv1.SkillResource{Path: path, ContentType: fmt.Sprint(size)}, make([]byte, size))
			return err
		}
	}
	s.Must(leaving(put("assets/a", 20)))
	s.Must(leaving(put("assets/new", 20)))
	s.Must(leaving(func(ctx context.Context) error {
		_, err := s.Update(ctx, "ws", &agentsv1.Skill{Name: "pdf", Description: "20"}, strings.Repeat("x", 20))
		return err
	}))
	s.Must(leaving(func(ctx context.Context) error {
		_, err := s.Create(ctx, "ws", &agentsv1.Skill{Name: "other", Description: "20"}, strings.Repeat("x", 20))
		return err
	}))
	s.Must(janitor())
	s.Used(80)
	s.Sizes("pdf", 20, "assets/a", 20)
	s.Refused(s.Put("pdf", "assets/b", 21), 80, 100, 21)
	if len(c.keys) != 4 {
		t.Errorf("there is the content of %v", c.keys)
	}
}

// Saves of one file take turns. Those who wait must leave connections for everybody
// else, and do nothing more when their client has left.
func TestSavesThatWaitLeaveConnections(t *testing.T) {
	client, db := pgtest.New(t)
	db.SetMaxOpenConns(5)
	c := &counting{contents: newContents()}
	s := postgres.New(client, c)
	create(t, s)
	first, err := client.Tx(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback() }()
	if _, err := first.ExecContext(t.Context(), `SELECT 1 FROM skills FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	c.puts.Store(0)
	ctx, leave := context.WithCancel(t.Context())
	var saves sync.WaitGroup
	for i := range 20 {
		saves.Go(func() {
			_, _ = s.PutResource(ctx, "ws", "pdf", &agentsv1.SkillResource{Path: "assets/a"}, []byte(fmt.Sprint(i)))
		})
	}
	time.Sleep(300 * time.Millisecond) // until they wait
	read, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := s.List(read, "other"); err != nil {
		t.Errorf("another workspace has to wait: %v", err)
	}
	leave()
	if err := first.Rollback(); err != nil {
		t.Error(err)
	}
	saves.Wait()
	if n := c.puts.Load(); n > 2 {
		t.Errorf("%d files were uploaded after their clients had left", n)
	}
}

// counting is a content store that counts uploads.
type counting struct {
	*contents
	puts atomic.Int32
}

func (c *counting) Put(ctx context.Context, key, content string) error {
	c.puts.Add(1)
	return c.contents.Put(ctx, key, content)
}

func TestARefusedResourceLeavesNoContent(t *testing.T) {
	s, c, _ := limited(t, 100)
	c.during = func() { s.Must(s.Add("other", 50)) } // has the room that was there before the upload
	s.Refused(s.Put("pdf", "assets/new", 50), 70, 100, 50)
	if key := skillrepo.ResourceContentKey("ws", "pdf", "assets/new"); c.keys[key] || len(c.keys) != 3 {
		t.Errorf("there is the content of %v", c.keys)
	}
}

// Files grow and shrink, come and go, and the janitor comes along at any time.
func TestChangesAtOnceKeepToTheLimit(t *testing.T) {
	const most = 200
	s, _, janitor := limited(t, most)
	done := make(chan struct{})
	var others, writers sync.WaitGroup
	others.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
			}
			if err := janitor(); err != nil {
				t.Error(err)
			}
			if used, err := s.Limits.StorageUsed(t.Context(), "ws"); err != nil || used["ws"] > most {
				t.Errorf("there are %v bytes in use, %v", used, err)
			}
		}
	})
	saved := atomic.Int32{}
	for i := range 6 {
		writers.Go(func() {
			for n := range 15 {
				size, path := (i*37+n*53)%120, fmt.Sprint("assets/", n%2)
				var err error
				switch {
				case i == 5 && n%3 == 0:
					err = s.DeleteResource(t.Context(), "ws", "pdf", path)
				case i == 4:
					err = s.Change("pdf", size)
				default:
					err = s.Put("pdf", path, size)
				}
				if err == nil {
					saved.Add(1)
				} else if !quota.Exceeded(err, agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES) && !errors.Is(err, skillrepo.ErrNotFound) {
					t.Errorf("worker %d: %v", i, err)
				}
			}
		})
	}
	writers.Wait()
	close(done)
	others.Wait()
	if saved.Load() < 20 {
		t.Errorf("only %d changes were saved", saved.Load())
	}
	s.Must(janitor())
	md, err := s.GetSkillMD(t.Context(), "ws", "pdf")
	s.Must(err)
	stored := int64(len(md))
	resources, err := s.ListResources(t.Context(), "ws", "pdf")
	s.Must(err)
	for _, r := range resources {
		_, content, err := s.GetResource(t.Context(), "ws", "pdf", r.GetPath())
		s.Must(err)
		if r.GetSizeBytes() != int64(len(content)) {
			t.Errorf("%v has %d bytes", r, len(content))
		}
		stored += int64(len(content))
	}
	s.Used(stored)
}

// A Pod of the earlier version writes no size_bytes. Its description can have
// anything in it, and so can the metadata.
func TestTheJanitorFillsInSizes(t *testing.T) {
	client, db := pgtest.New(t)
	store := postgres.New(client, newContents())
	s := repotest.Skills{Repository: store, T: t, Limits: quotapostgres.New(client)}
	_, err := s.Create(t.Context(), "ws", &agentsv1.Skill{Name: "pdf", Description: "\x00 \"sizeBytes\":\"9\"", Metadata: map[string]string{"sizeBytes": "8"}}, "seven b")
	s.Must(err)
	_, err = s.PutResource(t.Context(), "ws", "pdf", &agentsv1.SkillResource{Path: `assets/"sizeBytes":"9"`, ContentType: "\x00"}, []byte("five."))
	s.Must(err)
	s.Must(s.Put("pdf", "assets/empty", 0))
	s.Used(12)
	for _, size := range []int{0, 99} {
		for _, table := range []string{"skills", "skill_resources"} {
			if _, err := db.ExecContext(t.Context(), `UPDATE `+table+` SET size_bytes = $1`, size); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := pgplumbing.NewJanitor(db, store.SizesTask()).RunOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.Used(12)
	}
}
