package app

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// checkComplete reports every store st lacks and does not document as optional.
func checkComplete(t *testing.T, st *storage, optional ...string) {
	t.Helper()
	v := reflect.ValueOf(*st)
	for i := range v.NumField() {
		if name := v.Type().Field(i).Name; v.Field(i).IsNil() && !slices.Contains(optional, name) {
			t.Errorf("the backend has no %s", name)
		}
	}
	if err := st.close(context.Background()); err != nil {
		t.Errorf("close: %v", err)
	}
}

// The memory backend provides every store itself, so it starts without a
// database.
func TestMemoryStorageIsComplete(t *testing.T) {
	st, err := openStorage(context.Background(), &config.AppConfig{StorageBackend: "memory"}, "owner", nil)
	if err != nil {
		t.Fatalf("openStorage: %v", err)
	}
	checkComplete(t, st, "probe", "eraseRows")
}

func TestPostgresStorageIsComplete(t *testing.T) {
	client, db := pgtest.New(t)
	st, cleanup := newPostgresStorage(client, nil, "owner", &config.AppConfig{}, postgresContent{
		sessions: objectstore.NewMemory(), skills: skillrepo.NewMemoryContentStore(), agentFiles: agentfile.NewMemoryContentStore(),
	})
	checkComplete(t, st, "probe") // openPostgresStorage sets the probe

	if ran, err := postgres.NewJanitor(db, cleanup...).RunOnce(t.Context()); err != nil || !ran {
		t.Errorf("the janitor's pass: ran = %v, err = %v", ran, err)
	}

	// Without an owner, a run whose process died would look alive for a day.
	if err := st.invRepo.Save(t.Context(), &agentsv1.Invocation{Id: "run", WorkspaceId: "ws", StartedAt: timestamppb.Now()}); err != nil {
		t.Fatal(err)
	}
	var owner string
	if err := db.QueryRowContext(t.Context(), `SELECT owner FROM invocations`).Scan(&owner); err != nil || owner != "owner" {
		t.Errorf("the record's owner is %q, %v", owner, err)
	}
}

func TestPostgresCleanupFollowsTheRetentionSettings(t *testing.T) {
	client, _ := pgtest.New(t)
	tasks := func(sessionDays, runDays int) []string {
		_, cleanup := newPostgresStorage(client, nil, "owner", &config.AppConfig{
			Sessions:    config.SessionsConfig{RetentionDays: sessionDays},
			Invocations: config.InvocationsConfig{RetentionDays: runDays},
		}, postgresContent{sessions: objectstore.NewMemory()})
		var names []string
		for _, task := range cleanup {
			names = append(names, task.Name)
		}
		slices.Sort(names)
		return names
	}
	always := []string{
		"expired automation runs", "expired linear processing records", "expired plane diagnostics",
		"expired telegram processing records", "session attachments", "data of deleted workspaces", "expired mcp gateway calls", "credentials that are not sealed", "deleted agents", "resources of mcp connections",
		"old versions of agent files", "text of dropped agent file versions", "sizes of skill files", "surplus avatars",
	}
	ofRuns := []string{
		"expired invocations", "expired plane deliveries", "expired plane processing records", "expired plane progress", "expired plane run claims",
	}
	const forever = -1
	for _, tc := range []struct {
		name           string
		sessions, runs int
		want           []string
	}{
		{"by default", 0, 0, slices.Concat(always, ofRuns, []string{"expired sessions"})},
		{"sessions forever", forever, 0, slices.Concat(always, ofRuns)},
		{"runs forever", 0, forever, append(slices.Clone(always), "expired sessions")},
	} {
		slices.Sort(tc.want)
		if got := tasks(tc.sessions, tc.runs); !slices.Equal(got, tc.want) {
			t.Errorf("%s: tasks\n%q, want\n%q", tc.name, got, tc.want)
		}
	}
}

func TestOpenStorageRefusesUnknownBackends(t *testing.T) {
	for _, backend := range []string{"sqlite", "mongo"} {
		cfg := &config.AppConfig{StorageBackend: backend}
		if _, err := openStorage(context.Background(), cfg, "owner", nil); err == nil || !strings.Contains(err.Error(), backend) {
			t.Errorf("openStorage with %s: %v", backend, err)
		}
		if err := NewConfigStore().InitFromConfig(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), backend) {
			t.Errorf("InitFromConfig with %s: %v", backend, err)
		}
	}
}

func TestPostgresNeedsBuckets(t *testing.T) {
	for name, bucket := range map[string]string{"none": "", "not configured": "nope"} {
		_, err := openPostgresContent(&config.AppConfig{
			Sessions:   config.SessionsConfig{S3Bucket: bucket},
			Skills:     config.SkillsConfig{S3Bucket: bucket},
			AgentFiles: config.AgentFilesConfig{S3Bucket: bucket},
		})
		for _, setting := range []string{"sessions.s3_bucket", "skills.s3_bucket", "agent_files.s3_bucket"} {
			if err == nil || !strings.Contains(err.Error(), setting) {
				t.Errorf("%s: %v does not name %s", name, err, setting)
			}
		}
	}
}
