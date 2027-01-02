package application

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/agentop"
	agentopmemory "go.orx.me/apps/butter/internal/repo/agentop/memory"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	agentActive  = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_ACTIVE
	agentDeleted = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED
)

// limitedAgents sends the requests of an owner in a workspace with a limit.
type limitedAgents struct {
	t      *testing.T
	svc    *AgentServiceServer
	agents *configmemory.Store
	rt     *fakeConfigRuntime
}

func newLimitedAgents(t *testing.T, most int64) limitedAgents {
	t.Helper()
	svc, agents, rt := newLifecycleAgentService(t)
	limits := quotamemory.New()
	if _, err := limits.Change(t.Context(), "", quota.Limits{quotaAgents: {Max: most}}, nil); err != nil {
		t.Fatal(err)
	}
	agents.SetLimits(limits)
	operations := agentopmemory.New()
	agents.SetOperations(operations)
	svc.SetOperationRepo(operations)
	return limitedAgents{t, svc, agents, rt}
}

func (b limitedAgents) create(id string) (*agentsv1.CreateAgentResponse, error) {
	resp, err := b.svc.CreateAgent(ownerCtx(), connect.NewRequest(&agentsv1.CreateAgentRequest{Agent: llmAgent(id)}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func (b limitedAgents) delete(id, operation string) error {
	_, err := b.svc.DeleteAgent(ownerCtx(), connect.NewRequest(&agentsv1.DeleteAgentRequest{AgentId: id, OperationId: operation}))
	return err
}

func (b limitedAgents) restore(id, operation string) error {
	_, err := b.svc.RestoreAgent(ownerCtx(), connect.NewRequest(&agentsv1.RestoreAgentRequest{AgentId: id, OperationId: operation}))
	return err
}

func (b limitedAgents) retry(operation string) error {
	_, err := b.svc.RetryAgentOperation(ownerCtx(), connect.NewRequest(&agentsv1.RetryAgentOperationRequest{OperationId: operation}))
	return err
}

func (b limitedAgents) must(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b limitedAgents) mustCreate(id string) {
	b.t.Helper()
	_, err := b.create(id)
	b.must(err)
}

func (b limitedAgents) status(id string, want agentsv1.AgentLifecycleStatus) {
	b.t.Helper()
	agent, err := b.agents.GetAgent(b.t.Context(), "ws-a", id)
	if err != nil || agent.GetLifecycleStatus() != want {
		b.t.Errorf("%s is %v, %v, want %v", id, agent.GetLifecycleStatus(), err, want)
	}
}

// refused checks that the limit refused the request.
func (b limitedAgents) refused(err error) {
	b.t.Helper()
	have, countErr := b.agents.CountAgents(b.t.Context(), "ws-a")
	b.must(countErr)
	wantExceeded(b.t, err, &agentsv1.QuotaExceeded{Resource: quotaAgents, Used: have["ws-a"], Max: have["ws-a"]})
}

// What is refused leaves no operation: there could be any number of them, and a
// later retry could hit another agent with the ID.
func TestARefusalLeavesNoOperation(t *testing.T) {
	b := newLimitedAgents(t, 1)
	b.mustCreate("old")
	b.must(b.delete("old", ""))
	b.mustCreate("first")
	_, err := b.create("second")
	b.refused(err)
	if _, err := b.agents.GetAgent(t.Context(), "ws-a", "second"); !errors.Is(err, configrepo.ErrNotFound) {
		t.Errorf("the refused agent: %v", err)
	}
	b.refused(b.restore("old", "restore"))
	if _, err := b.svc.opRepo.Get(t.Context(), "ws-a", "restore"); !errors.Is(err, agentop.ErrNotFound) {
		t.Errorf("the refused restoration is there: %v", err)
	}
	// With room again, the same request succeeds.
	b.must(b.delete("first", ""))
	b.must(b.restore("old", "restore"))
	b.status("old", agentActive)
}

func TestADeletedAgentNeedsAPlaceToComeBack(t *testing.T) {
	for name, back := range map[string]func(b limitedAgents) func() error{
		"restored": func(b limitedAgents) func() error {
			b.mustCreate("old")
			b.must(b.delete("old", ""))
			return func() error { return b.restore("old", "") }
		},
		"by retrying a restoration": func(b limitedAgents) func() error {
			b.mustCreate("old")
			b.must(b.delete("old", ""))
			b.rt.reloadErr = errors.New("out of reach")
			if err := b.restore("old", "op"); err == nil {
				b.t.Fatal("the restoration did not fail")
			}
			b.rt.reloadErr = nil
			return func() error { return b.retry("op") }
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newLimitedAgents(t, 1)
			comeBack := back(b)
			b.mustCreate("newer")
			b.refused(comeBack())
			b.status("old", agentDeleted)
			b.must(b.delete("newer", ""))
			b.must(comeBack())
			b.status("old", agentActive)
		})
	}
}

// Somebody can take the place while the deletion is undone. The agent comes back
// all the same: it was never deleted.
func TestAFailedDeletionIsUndoneWhateverTheLimit(t *testing.T) {
	for name, operations := range map[string]bool{"with operations": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			b := newLimitedAgents(t, 1)
			b.mustCreate("old")
			if !operations {
				b.svc.SetOperationRepo(nil)
			}
			b.svc.SetRuntime(reloadFunc(func(ctx context.Context) error {
				agent, err := b.agents.GetAgent(ctx, "ws-a", "old")
				if err != nil || agent.GetLifecycleStatus() != agentDeleted {
					return err
				}
				if _, err := b.agents.CreateAgent(ctx, "ws-a", &agentsv1.Agent{AgentId: "newer", Name: "newer"}); err != nil {
					t.Errorf("the place is not free: %v", err)
				}
				return errors.New("the runtime cannot be reloaded")
			}))
			if err := b.delete("old", ""); connect.CodeOf(err) == connect.CodeResourceExhausted || err == nil {
				t.Errorf("DeleteAgent = %v", err)
			}
			agent, err := b.agents.GetAgent(t.Context(), "ws-a", "old")
			if err != nil || configrepo.IsDeleted(agent) {
				t.Errorf("the agent is %v, %v", agent.GetLifecycleStatus(), err)
			}
		})
	}
}

// Retrying a deletion that another one has completed does nothing, and needs no
// place for the agent.
func TestRetryingADeletionThatIsDone(t *testing.T) {
	b := newLimitedAgents(t, 1)
	b.mustCreate("old")
	b.rt.reloadErr = errors.New("out of reach")
	if err := b.delete("old", "op"); err == nil {
		t.Fatal("the deletion did not fail")
	}
	b.rt.reloadErr = nil
	b.must(b.delete("old", ""))
	before, err := b.agents.GetAgent(t.Context(), "ws-a", "old")
	b.must(err)
	b.mustCreate("newer")
	b.must(b.retry("op"))
	after, err := b.agents.GetAgent(t.Context(), "ws-a", "old")
	if err != nil || !proto.Equal(before, after) {
		t.Errorf("the agent is %v, %v, want %v", after, err, before)
	}
}

type reloadFunc func(context.Context) error

func (f reloadFunc) ReloadRunner(ctx context.Context) error { return f(ctx) }
func (f reloadFunc) ReloadChannels(context.Context) error   { return nil }

func TestOldDeletedAgentsArePurged(t *testing.T) {
	for name, operations := range map[string]bool{"with operations": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			b := newLimitedAgents(t, 1)
			b.mustCreate("oldest")
			b.must(b.delete("oldest", "delete oldest"))
			for i := range configrepo.DeletedAgentsKept - 1 {
				id := fmt.Sprint("old", i)
				if _, err := b.agents.CreateAgent(t.Context(), "ws-a", &agentsv1.Agent{
					AgentId: id, Name: id, LifecycleStatus: agentDeleted, DeletedAt: timestamppb.New(time.Now().Add(time.Minute)),
				}); err != nil {
					t.Fatal(err)
				}
			}
			b.status("oldest", agentDeleted) // the last that is kept
			b.mustCreate("another")
			ops := b.svc.opRepo
			if !operations {
				b.svc.SetOperationRepo(nil)
			}
			b.must(b.delete("another", ""))
			b.status("another", agentDeleted)
			b.svc.SetOperationRepo(ops)

			wantCode(t, b.restore("oldest", ""), connect.CodeNotFound)
			if _, err := ops.Get(t.Context(), "ws-a", "delete oldest"); !errors.Is(err, agentop.ErrNotFound) {
				t.Errorf("the operation of the purged agent: %v", err)
			}
			again, err := b.create("oldest")
			if err != nil || !again.GetAgentIdReused() {
				t.Errorf("a new agent with the ID = %v, %v", again, err)
			}
			b.must(b.delete("oldest", ""))
			fresh, err := b.create("fresh")
			if err != nil || fresh.GetAgentIdReused() {
				t.Errorf("a new agent with a new ID = %v, %v", fresh, err)
			}
		})
	}
}
