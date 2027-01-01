// Package repotest is a conformance suite for the mcpgateway repositories: every
// backend must behave identically through this seam.
package repotest

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/mcpgateway"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Repository is what a backend's store implements.
type Repository interface {
	mcpgateway.KeyRepository
	mcpgateway.CallRepository
}

// Factory returns a fresh, empty repository for one subtest.
type Factory func(t *testing.T) Repository

// Run executes the conformance suite against the given repository factory.
func Run(t *testing.T, factory Factory) {
	t.Run("Keys", func(t *testing.T) { runKeys(t, factory) })
	t.Run("Calls", func(t *testing.T) { runCalls(t, factory) })
}

func grant(serverID string, tools ...string) *agentsv1.MCPGatewayGrant {
	return &agentsv1.MCPGatewayGrant{ServerId: serverID, Tools: tools, AllTools: len(tools) == 0}
}

func runKeys(t *testing.T, factory Factory) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	add := func(t *testing.T, repo Repository, key *agentsv1.MCPGatewayKey) *agentsv1.MCPGatewayKey {
		t.Helper()
		if key.CreatedAt == nil {
			key.CreatedAt = timestamppb.New(now.Add(-time.Hour))
		}
		if err := repo.CreateKey(ctx, key, "hash-"+key.GetId()); err != nil {
			t.Fatalf("CreateKey %s: %v", key.GetId(), err)
		}
		return key
	}
	get := func(t *testing.T, repo Repository, workspaceID, id string) *agentsv1.MCPGatewayKey {
		t.Helper()
		keys, err := repo.ListKeys(ctx, workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range keys {
			if key.GetId() == id {
				return key
			}
		}
		t.Fatalf("workspace %s does not list key %s", workspaceID, id)
		return nil
	}
	servers := func(key *agentsv1.MCPGatewayKey) []string {
		out := []string{}
		for _, g := range key.GetGrants() {
			out = append(out, g.GetServerId())
		}
		return out
	}

	t.Run("CreateListAndLookup", func(t *testing.T) {
		repo := factory(t)
		full := add(t, repo, &agentsv1.MCPGatewayKey{
			Id: "1", WorkspaceId: "w1", Name: "laptop", Prefix: "mgw_12345678", CreatedBy: "u1", ExpiresAt: timestamppb.New(now.Add(time.Hour)),
			Grants: []*agentsv1.MCPGatewayGrant{
				{ServerId: "notion", AllTools: true}, {ServerId: "github", Tools: []string{"b", "a", "<工具>"}}, {ServerId: "none"},
			},
		})
		plain := add(t, repo, &agentsv1.MCPGatewayKey{Id: "2", WorkspaceId: "w1", Name: "ci"})
		for _, want := range []*agentsv1.MCPGatewayKey{full, plain} {
			if got, err := repo.LookupKey(ctx, "hash-"+want.GetId(), now); err != nil || !proto.Equal(got, want) {
				t.Errorf("LookupKey %s = %v, %v, want %v", want.GetId(), got, err, want)
			}
			if got := get(t, repo, "w1", want.GetId()); !proto.Equal(got, want) {
				t.Errorf("ListKeys: %s = %v, want %v", want.GetId(), got, want)
			}
		}
	})

	t.Run("ListIsNewestFirstAndOfOneWorkspace", func(t *testing.T) {
		repo := factory(t)
		for _, key := range []*agentsv1.MCPGatewayKey{
			{Id: "early", WorkspaceId: "w1", CreatedAt: timestamppb.New(now.Add(-2 * time.Minute))},
			{Id: "other", WorkspaceId: "w2", CreatedAt: timestamppb.New(now.Add(-time.Minute))},
			{Id: "expired", WorkspaceId: "w1", CreatedAt: timestamppb.New(now.Add(-time.Minute)), ExpiresAt: timestamppb.New(now.Add(-time.Second))},
			{Id: "late b", WorkspaceId: "w1", CreatedAt: timestamppb.New(now)},
			{Id: "late a", WorkspaceId: "w1", CreatedAt: timestamppb.New(now)},
			{Id: "late B", WorkspaceId: "w1", CreatedAt: timestamppb.New(now)},
		} {
			add(t, repo, key)
		}
		if _, err := repo.RevokeKey(ctx, "w1", "early"); err != nil {
			t.Fatal(err)
		}
		for workspaceID, want := range map[string][]string{
			"w1": {"late b", "late a", "late B", "expired", "early"}, "w2": {"other"}, "w3": {}, "": {},
		} {
			keys, err := repo.ListKeys(ctx, workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, key := range keys {
				got = append(got, key.GetId())
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ListKeys(%q) = %v, want %v", workspaceID, got, want)
			}
		}
	})

	t.Run("ATakenIDOrHashIsRefused", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.MCPGatewayKey{Id: "1", WorkspaceId: "w1", Name: "first"})
		if err := repo.CreateKey(ctx, &agentsv1.MCPGatewayKey{Id: "1", WorkspaceId: "w2", CreatedAt: timestamppb.New(now)}, "other-hash"); err == nil {
			t.Error("a second key took the same ID")
		}
		if _, err := repo.LookupKey(ctx, "other-hash", now); !errors.Is(err, mcpgateway.ErrNotFound) {
			t.Errorf("the refused secret: err = %v, want ErrNotFound", err)
		}
		// The secret of a revoked key stays taken, or the key would come back.
		if _, err := repo.RevokeKey(ctx, "w1", "1"); err != nil {
			t.Fatal(err)
		}
		if err := repo.CreateKey(ctx, &agentsv1.MCPGatewayKey{Id: "2", WorkspaceId: "w1", CreatedAt: timestamppb.New(now)}, "hash-1"); err == nil {
			t.Error("a second key took the same hash")
		}
	})

	t.Run("OtherWorkspacesAndMissingKeysAreNotFound", func(t *testing.T) {
		repo := factory(t)
		want := add(t, repo, &agentsv1.MCPGatewayKey{Id: "1", WorkspaceId: "w1", Grants: []*agentsv1.MCPGatewayGrant{grant("s")}})
		for _, key := range []struct{ workspaceID, id string }{{"w2", "1"}, {"", "1"}, {"w1", "nope"}} {
			_, set := repo.SetGrants(ctx, key.workspaceID, key.id, nil)
			_, revoke := repo.RevokeKey(ctx, key.workspaceID, key.id)
			for name, err := range map[string]error{"SetGrants": set, "RevokeKey": revoke} {
				if !errors.Is(err, mcpgateway.ErrNotFound) {
					t.Errorf("%s(%q, %q): err = %v, want ErrNotFound", name, key.workspaceID, key.id, err)
				}
			}
		}
		for _, hash := range []string{"hash-nope", ""} {
			if _, err := repo.LookupKey(ctx, hash, now); !errors.Is(err, mcpgateway.ErrNotFound) {
				t.Errorf("LookupKey(%q): err = %v, want ErrNotFound", hash, err)
			}
		}
		if err := repo.TouchKey(ctx, "nope", now); err != nil {
			t.Errorf("touching a missing key: %v", err)
		}
		if got := get(t, repo, "w1", "1"); !proto.Equal(got, want) {
			t.Errorf("the key changed to %v", got)
		}
	})

	t.Run("SetGrantsReplacesAll", func(t *testing.T) {
		repo := factory(t)
		key := add(t, repo, &agentsv1.MCPGatewayKey{Id: "1", WorkspaceId: "w1", Name: "ci", Grants: []*agentsv1.MCPGatewayGrant{grant("old")}})
		for _, grants := range [][]*agentsv1.MCPGatewayGrant{{grant("a", "t1", "t2"), grant("b")}, nil} {
			key.Grants = grants
			if got, err := repo.SetGrants(ctx, "w1", "1", grants); err != nil || !proto.Equal(got, key) {
				t.Errorf("SetGrants = %v, %v, want %v", got, err, key)
			}
			if got, err := repo.LookupKey(ctx, "hash-1", now); err != nil || !proto.Equal(got, key) {
				t.Errorf("LookupKey = %v, %v, want %v", got, err, key)
			}
		}
	})

	t.Run("ARevokedKeyIsListedAndNothingElse", func(t *testing.T) {
		repo := factory(t)
		want := add(t, repo, &agentsv1.MCPGatewayKey{Id: "1", WorkspaceId: "w1", Grants: []*agentsv1.MCPGatewayGrant{grant("s")}})
		want.Revoked = true
		for range 2 { // revoking again changes nothing
			if got, err := repo.RevokeKey(ctx, "w1", "1"); err != nil || !proto.Equal(got, want) {
				t.Fatalf("RevokeKey = %v, %v, want %v", got, err, want)
			}
		}
		if _, err := repo.LookupKey(ctx, "hash-1", now); !errors.Is(err, mcpgateway.ErrNotFound) {
			t.Errorf("LookupKey: err = %v, want ErrNotFound", err)
		}
		if _, err := repo.SetGrants(ctx, "w1", "1", nil); !errors.Is(err, mcpgateway.ErrNotFound) {
			t.Errorf("SetGrants: err = %v, want ErrNotFound", err)
		}
		if got := get(t, repo, "w1", "1"); !proto.Equal(got, want) {
			t.Errorf("ListKeys: %v, want %v", got, want)
		}
	})

	t.Run("AnExpiredKeyIsNotFound", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.MCPGatewayKey{Id: "1", WorkspaceId: "w1", ExpiresAt: timestamppb.New(now)})
		if _, err := repo.LookupKey(ctx, "hash-1", now.Add(-time.Millisecond)); err != nil {
			t.Errorf("before it expires: %v", err)
		}
		for _, at := range []time.Time{now, now.Add(time.Hour)} {
			if _, err := repo.LookupKey(ctx, "hash-1", at); !errors.Is(err, mcpgateway.ErrNotFound) {
				t.Errorf("%v after it expired: err = %v, want ErrNotFound", at.Sub(now), err)
			}
		}
	})

	t.Run("TouchRecordsAUseAMinute", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.MCPGatewayKey{Id: "1", WorkspaceId: "w1"})
		add(t, repo, &agentsv1.MCPGatewayKey{Id: "2", WorkspaceId: "w1"})
		for _, step := range []struct{ at, want time.Duration }{
			{0, 0}, {59 * time.Second, 0}, {time.Minute, time.Minute}, {90 * time.Second, time.Minute}, {time.Second, time.Minute}, {time.Hour, time.Hour},
		} {
			if err := repo.TouchKey(ctx, "1", now.Add(step.at)); err != nil {
				t.Fatal(err)
			}
			if got := get(t, repo, "w1", "1").GetLastUsedAt().AsTime(); !got.Equal(now.Add(step.want)) {
				t.Errorf("used at %v: last use on record = %v, want %v", step.at, got.Sub(now), step.want)
			}
		}
		if got := get(t, repo, "w1", "2").GetLastUsedAt(); got != nil {
			t.Errorf("last use of the other key = %v", got)
		}
	})

	t.Run("RemoveServerTakesItOutOfEveryKeyOfTheWorkspace", func(t *testing.T) {
		repo := factory(t)
		add(t, repo, &agentsv1.MCPGatewayKey{Id: "1", WorkspaceId: "w1", Grants: []*agentsv1.MCPGatewayGrant{grant("a"), grant("gone", "t"), grant("b")}})
		add(t, repo, &agentsv1.MCPGatewayKey{Id: "2", WorkspaceId: "w1", Grants: []*agentsv1.MCPGatewayGrant{grant("gone")}})
		add(t, repo, &agentsv1.MCPGatewayKey{Id: "3", WorkspaceId: "w1", Grants: []*agentsv1.MCPGatewayGrant{grant("gone too")}})
		add(t, repo, &agentsv1.MCPGatewayKey{Id: "4", WorkspaceId: "w2", Grants: []*agentsv1.MCPGatewayGrant{grant("gone")}})
		for range 2 { // removing it again changes nothing
			if err := repo.RemoveServer(ctx, "w1", "gone"); err != nil {
				t.Fatal(err)
			}
		}
		for id, want := range map[string][]string{"1": {"a", "b"}, "2": {}, "3": {"gone too"}, "4": {"gone"}} {
			key, err := repo.LookupKey(ctx, "hash-"+id, now)
			if err != nil {
				t.Fatal(err)
			}
			if got := servers(key); !reflect.DeepEqual(got, want) {
				t.Errorf("key %s may use %v, want %v", id, got, want)
			}
		}
	})

	t.Run("ConcurrentChangesDoNotUndoEachOther", func(t *testing.T) {
		repo := factory(t)
		const n = 8
		var grants []*agentsv1.MCPGatewayGrant
		for i := range n {
			grants = append(grants, grant(fmt.Sprintf("gone-%d", i)))
		}
		for _, id := range []string{"1", "2", "3"} {
			add(t, repo, &agentsv1.MCPGatewayKey{Id: id, WorkspaceId: "w1", Grants: append([]*agentsv1.MCPGatewayGrant{grant("stays")}, grants...)})
		}
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				if err := repo.RemoveServer(ctx, "w1", fmt.Sprintf("gone-%d", i)); err != nil {
					t.Errorf("RemoveServer: %v", err)
				}
			})
		}
		wg.Go(func() {
			if _, err := repo.SetGrants(ctx, "w1", "3", []*agentsv1.MCPGatewayGrant{grant("new")}); err != nil {
				t.Errorf("SetGrants: %v", err)
			}
		})
		wg.Wait()
		for id, want := range map[string][]string{"1": {"stays"}, "2": {"stays"}, "3": {"new"}} {
			if got := servers(get(t, repo, "w1", id)); !reflect.DeepEqual(got, want) {
				t.Errorf("key %s may use %v, want %v", id, got, want)
			}
		}
	})

	t.Run("CallersDoNotShareTheStoredKey", func(t *testing.T) {
		repo := factory(t)
		key := add(t, repo, &agentsv1.MCPGatewayKey{Id: "1", WorkspaceId: "w1", Grants: []*agentsv1.MCPGatewayGrant{grant("s", "t")}})
		want := proto.Clone(key)
		key.Grants[0].AllTools = true
		found, err := repo.LookupKey(ctx, "hash-1", now)
		if err != nil {
			t.Fatal(err)
		}
		found.Grants[0].ServerId = "other"
		if got := get(t, repo, "w1", "1"); !proto.Equal(got, want) {
			t.Errorf("the stored key changed to %v", got)
		}
	})
}

func runCalls(t *testing.T, factory Factory) {
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	const denied, success = agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_DENIED, agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_SUCCESS

	// record adds a call of w1 that started ago before now.
	record := func(t *testing.T, repo Repository, id string, ago time.Duration, call *agentsv1.MCPGatewayCall) *agentsv1.MCPGatewayCall {
		t.Helper()
		call.Id, call.StartedAt = id, timestamppb.New(now.Add(-ago))
		if call.WorkspaceId == "" {
			call.WorkspaceId = "w1"
		}
		if call.ExpiresAt == nil {
			call.ExpiresAt = timestamppb.New(now.Add(time.Hour))
		}
		if err := repo.RecordCall(ctx, call); err != nil {
			t.Fatalf("RecordCall %s: %v", id, err)
		}
		return call
	}
	ids := func(calls []*agentsv1.MCPGatewayCall) []string {
		out := []string{}
		for _, call := range calls {
			out = append(out, call.GetId())
		}
		return out
	}
	list := func(t *testing.T, repo Repository, filter mcpgateway.CallFilter) []*agentsv1.MCPGatewayCall {
		t.Helper()
		calls, next, err := repo.ListCalls(ctx, "w1", filter, 100, "", now)
		if err != nil || next != "" {
			t.Fatalf("ListCalls(%+v): next = %q, %v", filter, next, err)
		}
		return calls
	}

	t.Run("RecordAndList", func(t *testing.T) {
		repo := factory(t)
		want := record(t, repo, "1", time.Second, &agentsv1.MCPGatewayCall{
			DurationMs: 1234, KeyId: "k", KeyName: "laptop", ServerId: "s", Method: "tools/call", Tool: "search", Result: denied,
			ErrorCode: "tool_not_allowed", Arguments: `{"q":"a\u0000b","password":"[REDACTED]`, ArgumentsSize: 1 << 40, ArgumentsTruncated: true,
		})
		if got := list(t, repo, mcpgateway.CallFilter{}); len(got) != 1 || !proto.Equal(got[0], want) {
			t.Errorf("ListCalls = %v, want %v", got, want)
		}
		if err := repo.RecordCall(ctx, want); err == nil {
			t.Error("a second call took the same ID")
		}
	})

	t.Run("WhatClientsSendIsAlwaysStored", func(t *testing.T) {
		repo := factory(t)
		long := strings.Repeat("x", 255)
		for name, c := range map[string]struct{ sent, want string }{
			"NUL":                  {"a\x00b", "a\uFFFDb"},
			"invalid UTF-8":        {"a\xffb", "a\uFFFDb"},
			"control characters":   {"a\n\t\x1b", "a\n\t\x1b"},
			"at the bound":         {long + "y", long + "y"},
			"over it":              {long + "yz", long + "y"},
			"a character cut":      {long + "工具", long},
			"far over it":          {strings.Repeat("工", 100_000), strings.Repeat("工", 85)},
			"only what is refused": {"\x00\x00", "\uFFFD\uFFFD"},
		} {
			sent := record(t, repo, name, 0, &agentsv1.MCPGatewayCall{KeyId: name, Tool: c.sent, ServerId: c.sent, Arguments: c.sent})
			// The name the client sent finds the call.
			for _, filter := range []mcpgateway.CallFilter{{KeyID: name, Tool: c.sent, ServerID: c.sent}, {KeyID: name, Tool: c.want}} {
				got := list(t, repo, filter)
				if len(got) != 1 {
					t.Errorf("%s: %d calls, want 1", name, len(got))
					continue
				}
				if got[0].GetTool() != c.want || got[0].GetServerId() != c.want {
					t.Errorf("%s: tool = %.300q, server = %.300q, want %.300q", name, got[0].GetTool(), got[0].GetServerId(), c.want)
				}
				if args := got[0].GetArguments(); !utf8.ValidString(args) || strings.Contains(args, "\x00") || len(args) < len(c.sent) {
					t.Errorf("%s: arguments = %.300q", name, args)
				}
			}
			if sent.GetTool() != c.sent {
				t.Errorf("%s: RecordCall changed the caller's call", name)
			}
		}
	})

	t.Run("Filters", func(t *testing.T) {
		repo := factory(t)
		record(t, repo, "1", 4*time.Minute, &agentsv1.MCPGatewayCall{KeyId: "k1", ServerId: "s1", Tool: "a", Result: success})
		record(t, repo, "2", 3*time.Minute, &agentsv1.MCPGatewayCall{KeyId: "k1", ServerId: "s2", Tool: "b", Result: denied})
		record(t, repo, "3", 2*time.Minute, &agentsv1.MCPGatewayCall{KeyId: "k2", ServerId: "s1", Tool: "b", Result: success})
		record(t, repo, "4", time.Minute, &agentsv1.MCPGatewayCall{KeyId: "k2", ServerId: "s1", Result: success}) // tools/list
		record(t, repo, "other", time.Minute, &agentsv1.MCPGatewayCall{WorkspaceId: "w2", KeyId: "k1", ServerId: "s1", Tool: "a", Result: success})
		for _, c := range []struct {
			name   string
			filter mcpgateway.CallFilter
			want   []string
		}{
			{"none", mcpgateway.CallFilter{}, []string{"4", "3", "2", "1"}},
			{"key", mcpgateway.CallFilter{KeyID: "k1"}, []string{"2", "1"}},
			{"server", mcpgateway.CallFilter{ServerID: "s1"}, []string{"4", "3", "1"}},
			{"tool", mcpgateway.CallFilter{Tool: "b"}, []string{"3", "2"}},
			{"result", mcpgateway.CallFilter{Result: denied}, []string{"2"}},
			{"from is included", mcpgateway.CallFilter{From: now.Add(-3 * time.Minute)}, []string{"4", "3", "2"}},
			{"to is not", mcpgateway.CallFilter{To: now.Add(-3 * time.Minute)}, []string{"1"}},
			{"all", mcpgateway.CallFilter{KeyID: "k2", ServerID: "s1", Tool: "b", Result: success, From: now.Add(-time.Hour), To: now}, []string{"3"}},
			{"no match", mcpgateway.CallFilter{KeyID: "k2", Result: denied}, []string{}},
		} {
			if got := ids(list(t, repo, c.filter)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s: ListCalls = %v, want %v", c.name, got, c.want)
			}
		}
		if calls, _, err := repo.ListCalls(ctx, "", mcpgateway.CallFilter{}, 100, "", now); err != nil || len(calls) != 0 {
			t.Errorf("without a workspace: %v, %v", calls, err)
		}
	})

	t.Run("ExpiredCallsAreNotReturned", func(t *testing.T) {
		repo := factory(t)
		record(t, repo, "1", 0, &agentsv1.MCPGatewayCall{ExpiresAt: timestamppb.New(now.Add(-time.Hour))})
		record(t, repo, "2", 0, &agentsv1.MCPGatewayCall{ExpiresAt: timestamppb.New(now)})
		record(t, repo, "3", 0, &agentsv1.MCPGatewayCall{ExpiresAt: timestamppb.New(now.Add(time.Millisecond))})
		if got := ids(list(t, repo, mcpgateway.CallFilter{})); !reflect.DeepEqual(got, []string{"3"}) {
			t.Errorf("ListCalls = %v, want only the one that has not expired", got)
		}
	})

	t.Run("StartedAtIsInWholeMilliseconds", func(t *testing.T) {
		repo := factory(t)
		// 1, 2 and 3 fall in the same millisecond, so their IDs order them, not
		// the rest of their times.
		for id, started := range map[string]time.Time{
			"1": now.Add(999_999), "2": now.Add(500_000), "3": now.Add(1), "4": now.Add(-1), "0": now.Add(time.Millisecond),
		} {
			record(t, repo, id, now.Sub(started), &agentsv1.MCPGatewayCall{})
		}
		var got []string
		for token, pages := "", 0; ; pages++ {
			calls, next, err := repo.ListCalls(ctx, "w1", mcpgateway.CallFilter{}, 1, token, now)
			if err != nil || pages > 5 {
				t.Fatalf("page %d: %v", pages, err)
			}
			for _, call := range calls {
				if at := call.GetStartedAt().AsTime(); !at.Equal(at.Truncate(time.Millisecond)) {
					t.Errorf("%s started at %v", call.GetId(), at)
				}
			}
			got = append(got, ids(calls)...)
			if token = next; token == "" {
				break
			}
		}
		if want := []string{"0", "3", "2", "1", "4"}; !reflect.DeepEqual(got, want) {
			t.Errorf("ListCalls = %v, want %v", got, want)
		}
		if got := ids(list(t, repo, mcpgateway.CallFilter{From: now, To: now.Add(time.Millisecond)})); !reflect.DeepEqual(got, []string{"3", "2", "1"}) {
			t.Errorf("ListCalls of one millisecond = %v", got)
		}
	})

	t.Run("CallsRecordedBetweenPagesNeitherRepeatNorHideOthers", func(t *testing.T) {
		repo := factory(t)
		want := []string{}
		for i := range 10 {
			id := fmt.Sprintf("call-%d", i)
			record(t, repo, id, time.Duration(i/2)*time.Second, &agentsv1.MCPGatewayCall{KeyId: "k"})
		}
		for i := range 5 {
			want = append(want, fmt.Sprintf("call-%d", 2*i+1), fmt.Sprintf("call-%d", 2*i))
		}
		var got []string
		token := ""
		for page := 0; ; page++ {
			calls, next, err := repo.ListCalls(ctx, "w1", mcpgateway.CallFilter{KeyID: "k"}, 3, token, now)
			if err != nil || page > 4 {
				t.Fatalf("page %d: %v", page, err)
			}
			got = append(got, ids(calls)...)
			record(t, repo, fmt.Sprintf("new-%d", page), -time.Duration(page)*time.Second, &agentsv1.MCPGatewayCall{KeyId: "k"})
			if token = next; token == "" {
				break
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("the pages hold %v, want %v", got, want)
		}
	})

	t.Run("AFullLastPageHasNoNext", func(t *testing.T) {
		repo := factory(t)
		for i := range 4 {
			record(t, repo, fmt.Sprint(i), time.Duration(i)*time.Second, &agentsv1.MCPGatewayCall{})
		}
		_, next, err := repo.ListCalls(ctx, "w1", mcpgateway.CallFilter{}, 2, "", now)
		if err != nil || next == "" {
			t.Fatalf("the first page: next = %q, %v", next, err)
		}
		if calls, next, err := repo.ListCalls(ctx, "w1", mcpgateway.CallFilter{}, 2, next, now); err != nil || len(calls) != 2 || next != "" {
			t.Errorf("the last page = %v, next = %q, %v", calls, next, err)
		}
	})

	t.Run("AnInvalidPageTokenIsRefused", func(t *testing.T) {
		repo := factory(t)
		record(t, repo, "1", 0, &agentsv1.MCPGatewayCall{})
		encode := func(raw string) string { return base64.StdEncoding.EncodeToString([]byte(raw)) }
		for _, token := range []string{
			"20", "not base64!", encode("v1"), encode("v1:12"), encode("v0:12:id"), encode("v1:now:id"),
			encode("v1:99999999999999999999:id"), encode("v1:9223372036854775807:id"), encode("v1:-9223372036854775808:id"),
			encode("v1:12:a\x00b"), encode("v1:12:\xff"),
		} {
			if calls, next, err := repo.ListCalls(ctx, "w1", mcpgateway.CallFilter{}, 10, token, now); !errors.Is(err, mcpgateway.ErrInvalidPageToken) {
				t.Errorf("token %q: %v, %q, %v, want ErrInvalidPageToken", token, calls, next, err)
			}
		}
	})
}
