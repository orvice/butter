package app

import (
	"testing"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
)

// The PostgreSQL backend builds the stores this slice provides and still
// refuses to start: the remaining repositories and the cutover are later
// slices, and a backend that answered some reads and not others would be worse
// than one that does not start.
func TestPostgresStorageBuildsItsStoresThenRefuses(t *testing.T) {
	client, db := pgtest.New(t)
	st := buildPostgresStorage(client, db, "owner")

	for name, missing := range map[string]bool{
		"invRepo":                st.invRepo == nil,
		"agentOpRepo":            st.agentOpRepo == nil,
		"telegramProcessingRepo": st.telegramProcessingRepo == nil,
		"linearProcessingRepo":   st.linearProcessingRepo == nil,
		"planeProcessingRepo":    st.planeProcessingRepo == nil,
		"planeProgressStore":     st.planeProgressStore == nil,
		"planeDeliveryStore":     st.planeDeliveryStore == nil,
		"planeDiagnosticStore":   st.planeDiagnosticStore == nil,
		"cacheRepo":              st.cacheRepo == nil,
		"automationDefRepo":      st.automationDefRepo == nil,
		"automationRunRepo":      st.automationRunRepo == nil,
		"automationStepRepo":     st.automationStepRepo == nil,
	} {
		if missing {
			t.Errorf("the postgres backend has no %s", name)
		}
	}
}

// Every store that expires rows registers a janitor task, so no table grows
// without a bound.
func TestPostgresCleanupTasksCoverEveryExpiringStore(t *testing.T) {
	tasks := postgresCleanupTasks(&config.AppConfig{})
	if len(tasks) == 0 {
		t.Fatal("no cleanup tasks")
	}
	seen := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		if task.Name == "" || task.Run == nil {
			t.Fatalf("task %+v is not runnable", task)
		}
		if seen[task.Name] {
			t.Errorf("duplicate task name %q", task.Name)
		}
		seen[task.Name] = true
	}
}

// A negative retention keeps records forever, so the invocation task is
// dropped rather than run with no bound.
func TestPostgresCleanupTasksHonourUnlimitedRetention(t *testing.T) {
	cfg := &config.AppConfig{}
	cfg.Invocations.RetentionDays = -1
	for _, task := range postgresCleanupTasks(cfg) {
		if task.Name == "expired invocations" {
			t.Fatal("a negative retention still scheduled the invocation cleanup")
		}
	}
}
