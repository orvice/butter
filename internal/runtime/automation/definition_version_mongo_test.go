package automation

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestMongoDefinitionVersionFencesConcurrentWriters(t *testing.T) {
	uri := os.Getenv("BUTTER_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("BUTTER_TEST_MONGO_URI not set")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetTimeout(10 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	db := client.Database("butter_mcp_test_" + uuid.NewString())
	t.Cleanup(func() { _ = db.Drop(context.Background()) })

	ctx := t.Context()
	repo := NewMongoDefinitionRepo(db)
	a := &agentsv1.Automation{Name: "daily", WorkspaceId: "ws-a", Enabled: true}
	legacy, err := definitionDocFromProto(a)
	if err != nil {
		t.Fatal(err)
	}
	legacy.Version = ""
	if _, err := repo.coll.InsertOne(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	left, version, err := repo.GetVersioned(ctx, "ws-a", a.GetName())
	if err != nil || version == "" {
		t.Fatalf("read legacy definition: version=%q, err=%v", version, err)
	}
	right, otherVersion, err := repo.GetVersioned(ctx, "ws-a", a.GetName())
	if err != nil || otherVersion != version {
		t.Fatalf("read same legacy definition: version=%q, err=%v", otherVersion, err)
	}

	left.Enabled = false
	right.Metadata = map[string]string{"parallel": "write"}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, edit := range []*agentsv1.Automation{left, right} {
		go func() {
			<-start
			_, err := repo.UpdateIfVersion(ctx, edit, version)
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first == nil {
		first, second = second, first
	}
	if !errors.Is(first, ErrAutomationVersionConflict) || second != nil {
		t.Fatalf("concurrent writes gave %v and %v, want one conflict and one success", first, second)
	}
	stored, current, err := repo.GetVersioned(ctx, "ws-a", a.GetName())
	if err != nil || current == version || current == "" {
		t.Fatalf("version after write=%q, previous=%q, err=%v", current, version, err)
	}
	if err := repo.Update(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpdateIfVersion(ctx, stored, current); !errors.Is(err, ErrAutomationVersionConflict) {
		t.Fatalf("conditional write after regular update: %v, want conflict", err)
	}
}
