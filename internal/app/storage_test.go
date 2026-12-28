package app

import (
	"context"
	"reflect"
	"testing"

	"go.orx.me/apps/butter/internal/config"
)

// The memory backend provides every store itself, so it starts without
// MongoDB: the address here refuses connections.
func TestMemoryStorageIsCompleteWithoutMongo(t *testing.T) {
	st, err := openStorage(context.Background(), &config.AppConfig{
		StorageBackend: "memory",
		MongoURI:       "mongodb://127.0.0.1:1/?serverSelectionTimeoutMS=200",
	}, "owner")
	if err != nil {
		t.Fatalf("openStorage: %v", err)
	}
	// What a backend may lack, and why, is documented on the fields.
	optional := map[string]bool{"inputPartRepo": true, "probe": true}
	v := reflect.ValueOf(*st)
	for i := range v.NumField() {
		if name := v.Type().Field(i).Name; v.Field(i).IsNil() && !optional[name] {
			t.Errorf("the memory backend has no %s", name)
		}
	}
	if err := st.close(context.Background()); err != nil {
		t.Errorf("close: %v", err)
	}
}

func TestOpenStorageRefusesUnfinishedAndUnknownBackends(t *testing.T) {
	// The postgres backend checks the database before refusing: an unreachable
	// or unconfigured database is reported as such, not as "incomplete".
	if _, err := openStorage(context.Background(), &config.AppConfig{StorageBackend: "postgres"}, "owner"); err == nil {
		t.Error("an unconfigured postgres backend was accepted")
	}
	if _, err := openStorage(context.Background(), &config.AppConfig{StorageBackend: "sqlite"}, "owner"); err == nil {
		t.Error("an unknown backend was accepted")
	}
}

func TestPostgresNeedsABucketForConversations(t *testing.T) {
	for name, bucket := range map[string]string{"none": "", "not configured": "nope"} {
		if _, err := setupSessionObjects(&config.AppConfig{Sessions: config.SessionsConfig{S3Bucket: bucket}}); err == nil {
			t.Errorf("%s: the backend would start without a place for images", name)
		}
	}
}
