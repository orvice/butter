package main

import (
	"testing"

	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// In Chat the App has only these texts to tell which limit refused a run, so it
// reads the resource and the numbers from them. Who changes one here has to change
// mobile/lib/core/quota_errors.dart and its test, too, and the texts that the
// macOS client reads in desktop/internal/app/draft.go.
func TestTheAppCanReadWhichLimitRefusedARun(t *testing.T) {
	for want, refusal := range map[string]quota.ExceededError{
		"limit reached: at most 5 agent runs at the same time per workspace, and 5 are in use": {
			Resource: agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS, Used: 5, Max: 5,
		},
		"limit reached: at most 500 agent runs in 24 hours per workspace, and 501 are in use": {
			Resource: agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY, Used: 501, Max: 500,
		},
		"limit reached: at most 1.0 GiB of storage per workspace; 1020.0 MiB are in use, and this needs 5.5 MiB": {
			Resource: agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES, Used: 1020 << 20, Max: 1 << 30, Requested: 11 << 19,
		},
		"limit reached: at most 0 bytes of storage per workspace; 0 bytes are in use, and this needs 17.0 KiB": {
			Resource: agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES, Requested: 17 << 10,
		},
	} {
		if got := refusal.Error(); got != want {
			t.Errorf("the text is %q, want %q", got, want)
		}
	}
}
