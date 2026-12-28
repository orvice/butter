package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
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
	if _, err := openStorage(context.Background(), &config.AppConfig{StorageBackend: "postgres"}, "owner"); !errors.Is(err, errPostgresIncomplete) {
		t.Errorf("postgres: err = %v", err)
	}
	if _, err := openStorage(context.Background(), &config.AppConfig{StorageBackend: "sqlite"}, "owner"); err == nil {
		t.Error("an unknown backend was accepted")
	}
}

func TestPostgresNeedsBuckets(t *testing.T) {
	for name, bucket := range map[string]string{"none": "", "not configured": "nope"} {
		err := checkPostgresBuckets(&config.AppConfig{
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
