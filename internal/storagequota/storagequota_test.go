package storagequota_test

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/storagequota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	storage = agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES
	large   = sessionstore.InlineLimit + 1
)

// asked counts the questions to the database, which can be out of reach.
type asked struct {
	*quotamemory.Store
	times int
	err   error
}

func (a *asked) Limit(ctx context.Context, workspaceID string, resource agentsv1.QuotaResource) (quota.Limit, error) {
	a.times++
	if a.err != nil {
		return quota.Limit{}, a.err
	}
	return a.Store.Limit(ctx, workspaceID, resource)
}

func image(size int) *genai.Part { return genai.NewPartFromBytes(make([]byte, size), "image/png") }

func TestImagesThatHaveNoRoom(t *testing.T) {
	limits := &asked{Store: quotamemory.New()}
	checker := storagequota.New(limits)
	check := func(workspaceID string, parts ...*genai.Part) error {
		return checker.Check(t.Context(), workspaceID, parts)
	}
	passes := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	passes("without a limit", check("ws", image(large)))
	if _, err := limits.Change(t.Context(), "", quota.Limits{storage: {Max: 2 * large}}, nil); err != nil {
		t.Fatal(err)
	}
	limits.AddStorage("ws", large)
	passes("one just fits", check("ws", genai.NewPartFromText("look"), image(large)))
	passes("small ones do not count", check("ws", image(large), image(sessionstore.InlineLimit), nil))
	passes("another workspace has more room", check("other", image(large), image(large)))

	want := quota.ExceededError{Resource: storage, Used: large, Max: 2 * large, Requested: 2 * large}
	for what, err := range map[string]error{
		"by their content": check("ws", image(large), genai.NewPartFromText("look"), image(large), image(1)),
		"by their size":    checker.CheckSizes(t.Context(), "ws", large, large, 1),
	} {
		var exceeded *quota.ExceededError
		if !errors.As(err, &exceeded) || *exceeded != want {
			t.Errorf("%s: %v, want %v", what, err, &want)
		}
	}

	// A full workspace still takes text and small images, and is not asked about them.
	limits.AddStorage("ws", 10*large)
	limits.times = 0
	passes("text", check("ws", genai.NewPartFromText("hi")))
	passes("a small image", check("ws", image(sessionstore.InlineLimit)))
	passes("outside of any workspace", check("", image(large)))
	if limits.times != 0 {
		t.Errorf("the limit was read %d times", limits.times)
	}
	limits.err = errors.New("database down")
	passes("without the database", check("ws", image(large)))
	passes("without a checker", (*storagequota.Checker)(nil).Check(t.Context(), "ws", []*genai.Part{image(large)}))
}
