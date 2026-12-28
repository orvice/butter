package app

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/config"
)

// Butterfly's logger masks the password of a well-formed URI. These tests log
// without it: what connectMongo writes must need no masking, since a malformed
// URI, or a credential among its options, gets past that.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func TestConnectMongoLogsHostsAndNoCredentials(t *testing.T) {
	logs := captureLogs(t)
	db, err := connectMongo(t.Context(), &config.AppConfig{
		MongoURI: "mongodb://AKID:hunter2@db-a:27017,db-b:27018/admin?authMechanism=MONGODB-AWS&authMechanismProperties=AWS_SESSION_TOKEN:session-secret",
		MongoDB:  "butter-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Client().Disconnect(context.Background()) })
	if db.Name() != "butter-test" {
		t.Errorf("the database is %q", db.Name())
	}

	for _, want := range []string{"db-a:27017", "db-b:27018", "butter-test"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the log lacks %q: %s", want, logs)
		}
	}
	for _, secret := range []string{"AKID", "hunter2", "session-secret"} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the log has %q: %s", secret, logs)
		}
	}
}

func TestConnectMongoKeepsAMalformedURIToItself(t *testing.T) {
	for name, tc := range map[string]struct{ uri, reason string }{
		"no @ before the host":    {"mongodb://butter:hunter2db:27017/x", "invalid host"},
		"no host":                 {"mongodb://butter:hunter2/x", "invalid host"},
		"a slash in the password": {"mongodb://butter:hunter2/3@db:27017/x", "unescaped slash in password"},
		"an @ in the password":    {"mongodb://butter:hunter2@3@db:27017/x", "unescaped @ sign in user info"},
		"no scheme":               {"butter:hunter2@db:27017/x", "scheme must be"},
		"a password option":       {"mongodb://db/x?tlsCertificateKeyFilePassword=%zzhunter2", "invalid option value"},
		"an unknown property":     {"mongodb://db/x?authMechanism=MONGODB-AWS&authMechanismProperties=hunter2", "invalid authMechanism property"},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			_, err := connectMongo(t.Context(), &config.AppConfig{MongoURI: tc.uri})
			if err == nil {
				t.Fatal("the URI was accepted")
			}
			if !strings.Contains(err.Error(), "mongo_uri") || !strings.Contains(err.Error(), tc.reason) {
				t.Errorf("the error does not say what is wrong: %v", err)
			}
			for where, text := range map[string]string{"error": err.Error(), "log": logs.String()} {
				if strings.Contains(text, "hunter2") {
					t.Errorf("the %s has the password: %s", where, text)
				}
			}
		})
	}
}
