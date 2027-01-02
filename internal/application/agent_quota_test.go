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
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	agentActive  = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_ACTIVE
	agentDeleted = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED
)

// boundAgents sends the requests of an owner in a workspace that is bound to a
// repository.
type boundAgents struct {
	t   *testing.T
	svc *AgentServiceServer
	fx  *bindingFixture
	rt  *fakeConfigRuntime
}

func newBoundAgents(t *testing.T, most int64) boundAgents {
	t.Helper()
	svc, fx, rt := newLifecycleAgentService(t)
	limits := quotamemory.New()
	have, err := fx.agentRepo.CountAgents(t.Context(), "ws-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := limits.Change(t.Context(), "", quota.Limits{quotaAgents: {Max: have["ws-a"] + most}}, nil); err != nil {
		t.Fatal(err)
	}
	fx.agentRepo.SetLimits(limits)
	operations := agentopmemory.New()
	fx.agentRepo.SetOperations(operations)
	svc.SetOperationRepo(operations)
	return boundAgents{t, svc, fx, rt}
}

func (b boundAgents) create(id, operation string) (*agentsv1.CreateAgentResponse, error) {
	resp, err := b.svc.CreateAgent(ownerCtx(), connect.NewRequest(&agentsv1.CreateAgentRequest{
		Agent:          &agentsv1.Agent{Name: id, AgentId: id, Type: agentsv1.AgentType_AGENT_TYPE_LLM},
		InitialContent: &agentsv1.AgentContentInput{Prompt: "hi"}, OperationId: operation,
	}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func (b boundAgents) delete(id, operation string) error {
	_, err := b.svc.DeleteAgent(ownerCtx(), connect.NewRequest(&agentsv1.DeleteAgentRequest{AgentId: id, OperationId: operation}))
	return err
}

func (b boundAgents) restore(id, operation string) error {
	_, err := b.svc.RestoreAgent(ownerCtx(), connect.NewRequest(&agentsv1.RestoreAgentRequest{AgentId: id, OperationId: operation}))
	return err
}

func (b boundAgents) retry(operation string) error {
	_, err := b.svc.RetryAgentOperation(ownerCtx(), connect.NewRequest(&agentsv1.RetryAgentOperationRequest{OperationId: operation}))
	return err
}

func (b boundAgents) must(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b boundAgents) mustCreate(id string) {
	b.t.Helper()
	_, err := b.create(id, "")
	b.must(err)
}

func (b boundAgents) status(id string, want agentsv1.AgentLifecycleStatus) {
	b.t.Helper()
	agent, err := b.fx.agentRepo.GetAgent(b.t.Context(), "ws-a", id)
	if err != nil || agent.GetLifecycleStatus() != want {
		b.t.Errorf("%s is %v, %v, want %v", id, agent.GetLifecycleStatus(), err, want)
	}
}

// refused checks that the limit refused the request.
func (b boundAgents) refused(err error) {
	b.t.Helper()
	have, countErr := b.fx.agentRepo.CountAgents(b.t.Context(), "ws-a")
	b.must(countErr)
	wantExceeded(b.t, err, &agentsv1.QuotaExceeded{Resource: quotaAgents, Used: have["ws-a"], Max: have["ws-a"]})
}

// What is refused leaves no operation: there could be any number of them, and a
// later retry could hit another agent with the ID.
func TestARefusalLeavesNoOperation(t *testing.T) {
	b := newBoundAgents(t, 1)
	b.mustCreate("old")
	b.must(b.delete("old", ""))
	b.mustCreate("first")
	commits := len(b.fx.fake.commits)
	_, err := b.create("second", "create")
	b.refused(err)
	b.refused(b.restore("old", "restore"))
	for _, op := range []string{"create", "restore"} {
		if _, err := b.svc.opRepo.Get(t.Context(), "ws-a", op); !errors.Is(err, agentop.ErrNotFound) {
			t.Errorf("the operation %s is there: %v", op, err)
		}
	}
	if _, err := b.fx.agentRepo.GetAgent(t.Context(), "ws-a", "second"); !errors.Is(err, configrepo.ErrNotFound) || len(b.fx.fake.commits) != commits {
		t.Errorf("the refused agent: %v, with %d new commits", err, len(b.fx.fake.commits)-commits)
	}
	// With room again, the same request succeeds.
	b.must(b.delete("first", ""))
	if _, err := b.create("second", "create"); err != nil {
		t.Fatal(err)
	}
	b.status("second", agentActive)
}

// Two requests at once can both find room. The one that is refused afterwards has
// an operation. Retrying that must not give its content to a later agent with the ID.
func TestRetryingACreationSparesAnotherAgentWithTheID(t *testing.T) {
	b := newBoundAgents(t, 1)
	request := connect.NewRequest(&agentsv1.CreateAgentRequest{
		Agent:          &agentsv1.Agent{Name: "writer", AgentId: "writer", Type: agentsv1.AgentType_AGENT_TYPE_LLM},
		InitialContent: &agentsv1.AgentContentInput{Prompt: "old"},
	})
	b.rt.reloadErr = errors.New("out of reach")
	_, _, _, err := b.svc.coordinator().RunCreate(ownerCtx(), "ws-a", request.Msg.GetAgent(), request.Msg.GetInitialContent(), "op")
	if err == nil {
		t.Fatal("the creation did not fail")
	}
	b.rt.reloadErr = nil
	b.mustCreate("writer")
	commits := len(b.fx.fake.commits)
	wantCode(t, b.retry("op"), connect.CodeAlreadyExists)
	if len(b.fx.fake.commits) != commits {
		t.Error("the retry committed the content of the old request")
	}
	b.status("writer", agentActive)
}

// The agent that takes the last place exists already when its creation is retried.
func TestRetryingTheCreationOfTheLastAgent(t *testing.T) {
	b := newBoundAgents(t, 1)
	b.svc.repo = purged{b.fx.agentRepo}
	b.fx.fake.treeErr = errors.New("tree unavailable")
	if _, err := b.create("last", "op"); err == nil {
		t.Fatal("the creation did not fail")
	}
	b.fx.fake.treeErr = nil
	retried, err := b.svc.RetryAgentOperation(ownerCtx(), connect.NewRequest(&agentsv1.RetryAgentOperationRequest{OperationId: "op"}))
	if err != nil || !retried.Msg.GetAgentIdReused() {
		t.Errorf("RetryAgentOperation = %v, %v", retried, err)
	}
	b.status("last", agentActive)
	again, err := b.create("last", "op")
	if err != nil || !again.GetAgentIdReused() {
		t.Errorf("the same request again = %v, %v", again, err)
	}
}

// purged says of every ID that it was purged.
type purged struct{ configrepo.AgentRepository }

func (purged) AgentIDPurged(context.Context, string, string) (bool, error) { return true, nil }

func TestADeletedAgentNeedsAPlaceToComeBack(t *testing.T) {
	// failing runs a request that one of the boundaries of the service breaks.
	failing := func(b boundAgents, fault *error, request func() error) {
		b.t.Helper()
		*fault = errors.New("out of reach")
		if err := request(); err == nil {
			b.t.Fatal("the request did not fail")
		}
		*fault = nil
	}
	for name, back := range map[string]func(b boundAgents) func() error{
		"restored": func(b boundAgents) func() error {
			b.mustCreate("old")
			b.must(b.delete("old", ""))
			return func() error { return b.restore("old", "") }
		},
		"by retrying a restoration": func(b boundAgents) func() error {
			b.mustCreate("old")
			b.must(b.delete("old", ""))
			failing(b, &b.rt.reloadErr, func() error { return b.restore("old", "op") })
			return func() error { return b.retry("op") }
		},
		"by retrying its creation": func(b boundAgents) func() error {
			failing(b, &b.fx.fake.treeErr, func() error { _, err := b.create("old", "op"); return err })
			b.must(b.delete("old", ""))
			return func() error { return b.retry("op") }
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBoundAgents(t, 1)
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
	for name, bound := range map[string]bool{"bound": true, "not bound": false} {
		t.Run(name, func(t *testing.T) {
			b := newBoundAgents(t, 1)
			b.mustCreate("old")
			if !bound {
				b.svc.SetOperationRepo(nil)
			}
			b.svc.SetRuntime(reloadFunc(func(ctx context.Context) error {
				agent, err := b.fx.agentRepo.GetAgent(ctx, "ws-a", "old")
				if err != nil || agent.GetLifecycleStatus() != agentDeleted {
					return err
				}
				if _, err := b.fx.agentRepo.CreateAgent(ctx, "ws-a", &agentsv1.Agent{AgentId: "newer", Name: "newer"}); err != nil {
					t.Errorf("the place is not free: %v", err)
				}
				return errors.New("the runtime cannot be reloaded")
			}))
			if err := b.delete("old", ""); connect.CodeOf(err) == connect.CodeResourceExhausted || err == nil {
				t.Errorf("DeleteAgent = %v", err)
			}
			agent, err := b.fx.agentRepo.GetAgent(t.Context(), "ws-a", "old")
			if err != nil || configrepo.IsDeleted(agent) {
				t.Errorf("the agent is %v, %v", agent.GetLifecycleStatus(), err)
			}
		})
	}
}

// Retrying a deletion that another one has completed does nothing, and needs no
// place for the agent.
func TestRetryingADeletionThatIsDone(t *testing.T) {
	b := newBoundAgents(t, 1)
	b.mustCreate("old")
	b.rt.reloadErr = errors.New("out of reach")
	if err := b.delete("old", "op"); err == nil {
		t.Fatal("the deletion did not fail")
	}
	b.rt.reloadErr = nil
	b.must(b.delete("old", ""))
	before, err := b.fx.agentRepo.GetAgent(t.Context(), "ws-a", "old")
	b.must(err)
	b.mustCreate("newer")
	b.must(b.retry("op"))
	after, err := b.fx.agentRepo.GetAgent(t.Context(), "ws-a", "old")
	if err != nil || !proto.Equal(before, after) {
		t.Errorf("the agent is %v, %v, want %v", after, err, before)
	}
}

type reloadFunc func(context.Context) error

func (f reloadFunc) ReloadRunner(ctx context.Context) error { return f(ctx) }
func (f reloadFunc) ReloadChannels(context.Context) error   { return nil }

func TestOldDeletedAgentsArePurged(t *testing.T) {
	for name, bound := range map[string]bool{"bound": true, "not bound": false} {
		t.Run(name, func(t *testing.T) {
			b := newBoundAgents(t, 1)
			if _, err := b.create("oldest", "create oldest"); err != nil {
				t.Fatal(err)
			}
			b.must(b.delete("oldest", "delete oldest"))
			for i := range configrepo.DeletedAgentsKept - 1 {
				id := fmt.Sprint("old", i)
				if _, err := b.fx.agentRepo.CreateAgent(t.Context(), "ws-a", &agentsv1.Agent{
					AgentId: id, Name: id, LifecycleStatus: agentDeleted, DeletedAt: timestamppb.New(time.Now().Add(time.Minute)),
				}); err != nil {
					t.Fatal(err)
				}
			}
			b.status("oldest", agentDeleted) // the last that is kept
			b.mustCreate("another")
			ops := b.svc.opRepo
			if !bound {
				b.svc.SetContentCoordinator(nil)
			}
			b.must(b.delete("another", ""))
			b.status("another", agentDeleted)
			b.svc.SetContentCoordinator(b.fx.svc)

			wantCode(t, b.restore("oldest", ""), connect.CodeNotFound)
			for _, op := range []string{"create oldest", "delete oldest"} {
				if _, err := ops.Get(t.Context(), "ws-a", op); err == nil {
					t.Errorf("the operation %q, which has the agent's configuration, is still there", op)
				}
			}
			again, err := b.create("oldest", "")
			if err != nil || !again.GetAgentIdReused() {
				t.Errorf("a new agent with the ID = %v, %v", again, err)
			}
			b.must(b.delete("oldest", ""))
			fresh, err := b.create("fresh", "")
			if err != nil || fresh.GetAgentIdReused() {
				t.Errorf("a new agent with a new ID = %v, %v", fresh, err)
			}
		})
	}
}
