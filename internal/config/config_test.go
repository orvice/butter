package config

import (
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// TestRuntimeSnapshotFieldsAreNotYAMLInputs locks in that the runtime snapshot
// fields cannot be populated from the config file. They are rebuilt from the
// config store on every reload (app.ConfigStore.SyncToConfig), so a YAML value
// would be silently discarded before any reader observes it — a config file
// that looks like it defines agents but does nothing. Keeping them excluded
// from unmarshalling makes that inability explicit at the seam.
func TestRuntimeSnapshotFieldsAreNotYAMLInputs(t *testing.T) {
	const doc = `
redis_addr: "redis-test:6379"
agents:
  - name: yaml-agent
    type: 1
model_providers:
  - name: yaml-provider
    type: openai
mcp_server_configs:
  - id: yaml-mcp
    name: yaml-mcp
remote_agents:
  - id: yaml-remote
    name: yaml-remote
channels:
  - name: yaml-channel
`

	var cfg AppConfig
	if err := yaml.Unmarshal([]byte(doc), &cfg); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}

	// A real key still loads, so the assertions below exercise the tags rather
	// than a failed parse.
	if cfg.RedisAddr != "redis-test:6379" {
		t.Fatalf("expected redis_addr to load, got %q", cfg.RedisAddr)
	}

	if n := len(cfg.Agents); n != 0 {
		t.Errorf("expected agents to be ignored, got %d", n)
	}
	if n := len(cfg.ModelProviders); n != 0 {
		t.Errorf("expected model_providers to be ignored, got %d", n)
	}
	if n := len(cfg.MCPServerConfigs); n != 0 {
		t.Errorf("expected mcp_server_configs to be ignored, got %d", n)
	}
	if n := len(cfg.RemoteAgents); n != 0 {
		t.Errorf("expected remote_agents to be ignored, got %d", n)
	}
	if n := len(cfg.Channels); n != 0 {
		t.Errorf("expected channels to be ignored, got %d", n)
	}
}

func TestBackend(t *testing.T) {
	for _, tc := range []struct{ configured, want, err string }{
		{"", BackendPostgres, ""},
		{" Postgres ", BackendPostgres, ""},
		{"memory", BackendMemory, ""},
		{"mongo", "", "docs/postgres.md"},
		{"sqlite", "", "sqlite"},
	} {
		got, err := (&AppConfig{StorageBackend: tc.configured}).Backend()
		if got != tc.want || (tc.err == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tc.err) {
			t.Errorf("storage_backend %q: %q, %v; want %q, %q", tc.configured, got, err, tc.want, tc.err)
		}
	}
}

// The AG-UI maximum run duration loads from agui.max_run_duration and falls
// back to 30 minutes, as the async chat's does.
func TestAGUIMaxRunDuration(t *testing.T) {
	var cfg AppConfig
	if err := yaml.Unmarshal([]byte("agui:\n  max_run_duration: 45m\n"), &cfg); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if got := cfg.AGUI.EffectiveMaxRunDuration(); got != 45*time.Minute {
		t.Fatalf("configured max run duration = %v, want 45m", got)
	}
	if got := (AGUIConfig{}).EffectiveMaxRunDuration(); got != 30*time.Minute {
		t.Fatalf("default max run duration = %v, want 30m", got)
	}
}

func TestRetention(t *testing.T) {
	const day = 24 * time.Hour
	for days, want := range map[int]time.Duration{0: 90 * day, 7: 7 * day, -1: 0} {
		if got := (SessionsConfig{RetentionDays: days}).EffectiveRetention(); got != want {
			t.Errorf("sessions.retention_days %d = %v, want %v", days, got, want)
		}
		if got := (InvocationsConfig{RetentionDays: days}).EffectiveRetention(); got != want {
			t.Errorf("invocations.retention_days %d = %v, want %v", days, got, want)
		}
	}
}
