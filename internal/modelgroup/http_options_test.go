package modelgroup_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/modelgroup"
)

type filterLLM struct {
	*fakeLLM
	httpFn   func(*genai.HTTPOptions) *genai.HTTPOptions
	labelsFn func(map[string]string) map[string]string
}

func (f *filterLLM) RunHTTPOptions(opts *genai.HTTPOptions) *genai.HTTPOptions {
	if f.httpFn != nil {
		return f.httpFn(opts)
	}
	return opts
}

func (f *filterLLM) RunLabels(labels map[string]string) map[string]string {
	if f.labelsFn != nil {
		return f.labelsFn(labels)
	}
	return labels
}

func TestGroupLLMRunHTTPOptionsChainsMemberFilters(t *testing.T) {
	t.Parallel()
	opts := &genai.HTTPOptions{
		Timeout: genai.Ptr(5 * time.Second),
		Headers: http.Header{"X-Run": {"yes"}},
	}
	stripTimeout := func(opts *genai.HTTPOptions) *genai.HTTPOptions {
		if opts == nil || opts.Timeout == nil {
			return opts
		}
		return &genai.HTTPOptions{Headers: opts.Headers}
	}
	rejectIfTimeoutPresent := func(opts *genai.HTTPOptions) *genai.HTTPOptions {
		if opts == nil {
			return nil
		}
		if opts.Timeout != nil {
			return nil
		}
		return &genai.HTTPOptions{Headers: opts.Headers}
	}
	snap := testSnapshot(
		modelgroup.Member{Provider: "p1", Model: "m1", LLM: &filterLLM{
			fakeLLM: newFake("a"),
			httpFn:  stripTimeout,
		}},
		modelgroup.Member{Provider: "p2", Model: "m2", LLM: &filterLLM{
			fakeLLM: newFake("b"),
			httpFn:  rejectIfTimeoutPresent,
		}},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	got := g.RunHTTPOptions(opts)
	want := &genai.HTTPOptions{Headers: http.Header{"X-Run": {"yes"}}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("RunHTTPOptions (-want +got):\n%s", diff)
	}
}

func TestGroupLLMRunLabelsIntersectsMemberFilters(t *testing.T) {
	t.Parallel()
	labels := map[string]string{"a": "1", "b": "2", "c": "3"}
	snap := testSnapshot(
		modelgroup.Member{Provider: "p1", Model: "m1", LLM: &filterLLM{
			fakeLLM: newFake("a"),
			labelsFn: func(m map[string]string) map[string]string {
				return map[string]string{"a": m["a"], "b": m["b"]}
			},
		}},
		modelgroup.Member{Provider: "p2", Model: "m2", LLM: &filterLLM{
			fakeLLM: newFake("b"),
			labelsFn: func(m map[string]string) map[string]string {
				return map[string]string{"a": m["a"], "c": m["c"]}
			},
		}},
		modelgroup.Member{Provider: "p3", Model: "m3", LLM: newFake("c")},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	got := g.RunLabels(labels)
	want := map[string]string{"a": "1"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("RunLabels (-want +got):\n%s", diff)
	}
}

func TestGroupLLMCapabilitiesCommentedIntersection(t *testing.T) {
	t.Parallel()
	a := newFake("strict")
	a.capabilities = model.Capabilities{AcceptsOutputSchemaAndTools: false}
	b := newFake("loose")
	b.capabilities = model.Capabilities{AcceptsOutputSchemaAndTools: true}
	snap := testSnapshot(
		modelgroup.Member{Provider: "p1", Model: "m1", LLM: a},
		modelgroup.Member{Provider: "p2", Model: "m2", LLM: b},
	)
	g := modelgroup.NewLLM(snap, modelgroup.NewRegistry(), nil)
	if g.Capabilities().AcceptsOutputSchemaAndTools {
		t.Fatal("group should not advertise tools when any member rejects schema/tools path")
	}
}
