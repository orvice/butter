package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	"go.orx.me/apps/butter/internal/repo/agentop"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/repo/quota"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	"go.orx.me/apps/butter/internal/storagequota"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Each store of the memory backend has to be given its limits, and the one for
// agents the operations that go with them.
func TestTheMemoryBackendKeepsToTheLimits(t *testing.T) {
	_, handlers := SetupRoutes(&config.AppConfig{}, daemon.NewRegistry())
	st := newMemoryStorage("owner", nil)
	handlers.Wire(&BootstrapResult{
		QuotaRepo: st.quotaRepo, WorkspaceRepo: st.wsRepo, AutomationDefRepo: st.automationDefRepo,
		SkillRepo: st.skillRepo, AgentOperationRepo: st.agentOpRepo,
	})
	ctx := t.Context()
	agents := handlers.configStore
	for resource, create := range map[agentsv1.QuotaResource]func() error{
		agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS: func() error {
			_, err := agents.CreateAgent(ctx, "ws", &agentsv1.Agent{AgentId: "a", Name: "a"})
			return err
		},
		agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS: func() error {
			return st.automationDefRepo.Create(ctx, &agentsv1.Automation{WorkspaceId: "ws", Name: "a"})
		},
		agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS: func() error {
			_, err := st.skillRepo.Create(ctx, "ws", &agentsv1.Skill{Name: "a"}, "")
			return err
		},
		agentsv1.QuotaResource_QUOTA_RESOURCE_WORKSPACES_PER_USER: func() error {
			_, err := st.wsRepo.CreateWorkspaceFor(ctx, &agentsv1.Workspace{Id: "ws", Slug: "ws"}, "ann", false)
			return err
		},
	} {
		if _, err := st.quotaRepo.Change(ctx, "", quota.Limits{resource: {Max: 0}}, nil); err != nil {
			t.Fatal(err)
		}
		var exceeded *quota.ExceededError
		if err := create(); !errors.As(err, &exceeded) || exceeded.Resource != resource {
			t.Errorf("creating one of %s = %v", resource, err)
		}
		if _, err := st.quotaRepo.Change(ctx, "", nil, []agentsv1.QuotaResource{resource}); err != nil {
			t.Fatal(err)
		}
	}

	for i := range configrepo.DeletedAgentsKept + 1 {
		id := fmt.Sprint("a", i)
		if _, err := agents.CreateAgent(ctx, "ws", &agentsv1.Agent{
			AgentId: id, Name: id, LifecycleStatus: agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED, DeletedAt: timestamppb.New(time.Unix(int64(i), 0)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.agentOpRepo.Create(ctx, "ws", &agentsv1.AgentOperation{Id: "op", WorkspaceId: "ws", AgentId: "a0"}); err != nil {
		t.Fatal(err)
	}
	if purged, err := agents.PurgeDeletedAgents(ctx, "ws"); err != nil || len(purged) != 1 {
		t.Errorf("PurgeDeletedAgents = %v, %v", purged, err)
	}
	if _, err := st.agentOpRepo.Get(ctx, "ws", "op"); !errors.Is(err, agentop.ErrNotFound) {
		t.Errorf("the operation of the purged agent: %v", err)
	}
}

// Agent files, skills and images have one limit together, and each store has to know
// what is in the others.
func TestStorageIsSharedByFilesSkillsAndImages(t *testing.T) {
	const resource = agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES
	for backend, open := range map[string]func(t *testing.T) *storage{
		"Memory": func(*testing.T) *storage { return newMemoryStorage("owner", nil) },
		"Postgres": func(t *testing.T) *storage {
			client, _ := pgtest.New(t)
			st, _ := newPostgresStorage(client, nil, "owner", &config.AppConfig{}, postgresContent{
				sessions: objectstore.NewMemory(), skills: skillrepo.NewMemoryContentStore(), agentFiles: agentfile.NewMemoryContentStore(),
			})
			return st
		},
	} {
		t.Run(backend, func(t *testing.T) {
			const size = 20 << 10
			st, ctx := open(t), workspace.WithID(t.Context(), "ws")
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			_, err := st.quotaRepo.Change(ctx, "", quota.Limits{resource: {Max: 3 * size}}, nil)
			must(err)
			content := strings.Repeat("x", size)
			_, err = st.fileRepo.CreateSpace(ctx, "ws", &agentsv1.AgentFileSpace{Id: "docs", Name: "Docs"})
			must(err)
			created, err := st.sessions.Create(ctx, &session.CreateRequest{AppName: "api", UserID: "u", SessionID: "s"})
			must(err)
			draw := func(author string) error {
				evt := session.NewEvent(ctx, "i")
				evt.Author, evt.Content = author, genai.NewContentFromBytes([]byte(content), "image/png", genai.RoleModel)
				return st.sessions.AppendEvent(ctx, created.Session, evt)
			}
			saves := map[string]func(name string) error{
				"a file": func(name string) error {
					_, err := st.fileRepo.WriteFile(ctx, "ws", "docs", name, content, "", nil)
					return err
				},
				"a skill": func(name string) error {
					_, err := st.skillRepo.Create(ctx, "ws", &agentsv1.Skill{Name: name}, content)
					return err
				},
				"an image": func(string) error { return storagequota.New(st.quotaRepo).CheckSizes(ctx, "ws", size) },
			}
			must(saves["a file"]("one"))
			must(saves["a skill"]("one"))
			must(saves["an image"](""))
			must(draw("user"))
			for what, save := range saves {
				var exceeded *quota.ExceededError
				if err := save("two"); !errors.As(err, &exceeded) || *exceeded != (quota.ExceededError{Resource: resource, Used: 3 * size, Max: 3 * size, Requested: size}) {
					t.Errorf("one more of %s: %v", what, err)
				}
			}
			must(draw("agent")) // only a note of it is stored
			if used, err := st.quotaRepo.StorageUsed(ctx, ""); err != nil || len(used) != 1 || used["ws"] != 3*size {
				t.Errorf("StorageUsed = %v, %v", used, err)
			}
			must(st.eraseWorkspace(ctx, "ws"))
			if used, err := st.quotaRepo.StorageUsed(ctx, "ws"); err != nil || used["ws"] != 0 {
				t.Errorf("after the workspace is gone StorageUsed = %v, %v", used, err)
			}
		})
	}
}
