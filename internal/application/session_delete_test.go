package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"

	inputpartmemory "go.orx.me/apps/butter/internal/repo/inputpart/memory"
	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestDeleteSession_RedactsInvocationContent(t *testing.T) {
	invRepo := invocationmemory.New()
	stub := &stubSessionService{}

	svc := NewSessionServiceServer()
	svc.SetSessionService(stub)
	svc.SetInvocationRepo(invRepo)

	wsID := "ws-test"
	sessionID := "sess-1"

	inv := &agentsv1.Invocation{
		Id:          "inv-1",
		AgentName:   "agent-1",
		AgentId:     "aid-1",
		AppName:     "web-chat",
		UserId:      "user-1",
		SessionId:   sessionID,
		Status:      agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED,
		Input:       "sensitive input",
		Output:      "sensitive output",
		Error:       "sensitive error",
		WorkspaceId: wsID,
		StartedAt:   timestamppb.New(time.Now().Add(-time.Minute)),
		FinishedAt:  timestamppb.Now(),
		LatencyMs:   1234,
	}
	if err := invRepo.Save(context.Background(), inv); err != nil {
		t.Fatal(err)
	}

	ctx := testContextWithUser(wsID, "user-1")
	_, err := svc.DeleteSession(ctx, connect.NewRequest(&agentsv1.DeleteSessionRequest{
		AppName:   "web-chat",
		UserId:    "user-1",
		SessionId: sessionID,
	}))
	if err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}

	redacted, getErr := invRepo.Get(context.Background(), wsID, "inv-1")
	if getErr != nil {
		t.Fatalf("Get redacted invocation: %v", getErr)
	}
	if redacted.GetInput() != "" {
		t.Fatalf("expected input to be redacted, got %q", redacted.GetInput())
	}
	if redacted.GetOutput() != "" {
		t.Fatalf("expected output to be redacted, got %q", redacted.GetOutput())
	}
	if redacted.GetError() != "" {
		t.Fatalf("expected error to be redacted, got %q", redacted.GetError())
	}

	// Operational metadata preserved.
	if redacted.GetAgentName() != "agent-1" {
		t.Fatalf("agent_name should be preserved, got %q", redacted.GetAgentName())
	}
	if redacted.GetAgentId() != "aid-1" {
		t.Fatalf("agent_id should be preserved, got %q", redacted.GetAgentId())
	}
	if redacted.GetStatus() != agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED {
		t.Fatalf("status should be preserved, got %v", redacted.GetStatus())
	}
	if redacted.GetLatencyMs() != 1234 {
		t.Fatalf("latency_ms should be preserved, got %d", redacted.GetLatencyMs())
	}
	if redacted.GetStartedAt() == nil || redacted.GetFinishedAt() == nil {
		t.Fatal("timestamps should be preserved")
	}
}

func TestDeleteSession_DeletesInputParts(t *testing.T) {
	invRepo := invocationmemory.New()
	ipRepo := inputpartmemory.New()
	stub := &stubSessionService{}

	svc := NewSessionServiceServer()
	svc.SetSessionService(stub)
	svc.SetInvocationRepo(invRepo)
	svc.SetInputPartRepo(ipRepo)

	wsID := "ws-test"
	sessionID := "sess-1"

	inv := &agentsv1.Invocation{
		Id:          "inv-1",
		AgentName:   "agent-1",
		AppName:     "web-chat",
		UserId:      "user-1",
		SessionId:   sessionID,
		Status:      agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED,
		Input:       "hello",
		WorkspaceId: wsID,
		StartedAt:   timestamppb.Now(),
	}
	if err := invRepo.Save(context.Background(), inv); err != nil {
		t.Fatal(err)
	}

	parts := []*agentsv1.InputPart{
		{Part: &agentsv1.InputPart_Text{Text: "hello"}},
	}
	if err := ipRepo.SaveAll(context.Background(), "inv-1", parts); err != nil {
		t.Fatal(err)
	}

	ctx := testContextWithUser(wsID, "user-1")
	_, err := svc.DeleteSession(ctx, connect.NewRequest(&agentsv1.DeleteSessionRequest{
		AppName:   "web-chat",
		UserId:    "user-1",
		SessionId: sessionID,
	}))
	if err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}

	_, loadErr := ipRepo.Load(context.Background(), "inv-1")
	if loadErr == nil {
		t.Fatal("expected input parts to be deleted")
	}
}

func TestDeleteSession_NotifiesListenersAfterCleanup(t *testing.T) {
	invRepo := invocationmemory.New()
	stub := &stubSessionService{}

	svc := NewSessionServiceServer()
	svc.SetSessionService(stub)
	svc.SetInvocationRepo(invRepo)

	var got []deletedCoords
	svc.AddSessionDeleteListener(func(workspaceID, appName, userID, sessionID string) {
		got = append(got, deletedCoords{workspaceID, appName, userID, sessionID})
	})

	wsID := "ws-test"

	inv := &agentsv1.Invocation{
		Id:          "inv-1",
		AgentName:   "agent-1",
		AppName:     "web-chat",
		UserId:      "user-1",
		SessionId:   "sess-1",
		Status:      agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED,
		WorkspaceId: wsID,
		StartedAt:   timestamppb.Now(),
	}
	if err := invRepo.Save(context.Background(), inv); err != nil {
		t.Fatal(err)
	}

	ctx := testContextWithUser(wsID, "user-1")
	_, err := svc.DeleteSession(ctx, connect.NewRequest(&agentsv1.DeleteSessionRequest{
		AppName:   "web-chat",
		UserId:    "user-1",
		SessionId: "sess-1",
	}))
	if err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}

	want := deletedCoords{wsID, "web-chat", "user-1", "sess-1"}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("listener calls = %+v, want exactly one with %+v", got, want)
	}
}

func TestDeleteSession_SessionDeleteFailure_NoListenerNotification(t *testing.T) {
	invRepo := invocationmemory.New()

	svc := NewSessionServiceServer()
	svc.SetSessionService(&stubSessionService{deleteErr: errors.New("mongo unavailable")})
	svc.SetInvocationRepo(invRepo)

	wsID := "ws-test"
	inv := &agentsv1.Invocation{
		Id:          "inv-1",
		AgentName:   "agent-1",
		AppName:     "web-chat",
		UserId:      "user-1",
		SessionId:   "sess-1",
		Status:      agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED,
		Input:       "keep me",
		WorkspaceId: wsID,
		StartedAt:   timestamppb.Now(),
	}
	if err := invRepo.Save(context.Background(), inv); err != nil {
		t.Fatal(err)
	}

	calls := 0
	svc.AddSessionDeleteListener(func(_, _, _, _ string) { calls++ })

	ctx := testContextWithUser(wsID, "user-1")
	_, err := svc.DeleteSession(ctx, connect.NewRequest(&agentsv1.DeleteSessionRequest{
		AppName:   "web-chat",
		UserId:    "user-1",
		SessionId: "sess-1",
	}))
	if err == nil {
		t.Fatal("expected DeleteSession to fail")
	}
	if calls != 0 {
		t.Fatalf("listener calls = %d, want 0 on failed delete", calls)
	}
}

func TestDeleteSession_MultipleInvocationsAllRedacted(t *testing.T) {
	invRepo := invocationmemory.New()
	ipRepo := inputpartmemory.New()
	stub := &stubSessionService{}

	svc := NewSessionServiceServer()
	svc.SetSessionService(stub)
	svc.SetInvocationRepo(invRepo)
	svc.SetInputPartRepo(ipRepo)

	wsID := "ws-test"
	sessionID := "sess-1"

	for i, id := range []string{"inv-1", "inv-2", "inv-3"} {
		inv := &agentsv1.Invocation{
			Id:          id,
			AgentName:   "agent-1",
			AppName:     "web-chat",
			UserId:      "user-1",
			SessionId:   sessionID,
			Status:      agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED,
			Input:       "input-" + id,
			Output:      "output-" + id,
			WorkspaceId: wsID,
			StartedAt:   timestamppb.New(time.Now().Add(-time.Duration(3-i) * time.Minute)),
		}
		if err := invRepo.Save(context.Background(), inv); err != nil {
			t.Fatal(err)
		}
		parts := []*agentsv1.InputPart{
			{Part: &agentsv1.InputPart_Text{Text: "text-" + id}},
		}
		if err := ipRepo.SaveAll(context.Background(), id, parts); err != nil {
			t.Fatal(err)
		}
	}

	// Different session — must not be affected.
	otherInv := &agentsv1.Invocation{
		Id:          "inv-other",
		AgentName:   "agent-1",
		AppName:     "web-chat",
		UserId:      "user-1",
		SessionId:   "sess-other",
		Status:      agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED,
		Input:       "keep-this",
		Output:      "keep-that",
		WorkspaceId: wsID,
		StartedAt:   timestamppb.Now(),
	}
	if err := invRepo.Save(context.Background(), otherInv); err != nil {
		t.Fatal(err)
	}

	ctx := testContextWithUser(wsID, "user-1")
	_, err := svc.DeleteSession(ctx, connect.NewRequest(&agentsv1.DeleteSessionRequest{
		AppName:   "web-chat",
		UserId:    "user-1",
		SessionId: sessionID,
	}))
	if err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}

	for _, id := range []string{"inv-1", "inv-2", "inv-3"} {
		inv, getErr := invRepo.Get(context.Background(), wsID, id)
		if getErr != nil {
			t.Fatalf("Get %s: %v", id, getErr)
		}
		if inv.GetInput() != "" || inv.GetOutput() != "" {
			t.Fatalf("invocation %s should be redacted, input=%q output=%q", id, inv.GetInput(), inv.GetOutput())
		}
	}

	other, _ := invRepo.Get(context.Background(), wsID, "inv-other")
	if other.GetInput() != "keep-this" || other.GetOutput() != "keep-that" {
		t.Fatalf("other session's invocation should not be redacted")
	}
}

func TestDeleteSession_NoInvocations_StillDeletes(t *testing.T) {
	stub := &stubSessionService{}
	svc := NewSessionServiceServer()
	svc.SetSessionService(stub)
	svc.SetInvocationRepo(invocationmemory.New())

	_, err := svc.DeleteSession(testContextWithUser("ws-test", "user-1"), connect.NewRequest(&agentsv1.DeleteSessionRequest{
		AppName:   "web-chat",
		UserId:    "user-1",
		SessionId: "sess-empty",
	}))
	if err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if len(stub.deleted) != 1 {
		t.Fatalf("expected 1 delete call, got %d", len(stub.deleted))
	}
}

func TestDeleteSession_WrongWorkspace_Rejected252(t *testing.T) {
	wsStore := newFakeWSStore()
	wsStore.wsIDByCoord["web-chat/user-1/s1"] = "ws-beta"

	svc := NewSessionServiceServer()
	svc.SetSessionService(&fakeListSessionService{})
	svc.SetWorkspaceSessionStore(wsStore)
	svc.SetInvocationRepo(invocationmemory.New())

	ctx := testContextWithUser("ws-alpha", "user-1")

	_, err := svc.DeleteSession(ctx, connect.NewRequest(&agentsv1.DeleteSessionRequest{
		AppName:   "web-chat",
		UserId:    "user-1",
		SessionId: "s1",
	}))
	if err == nil {
		t.Fatal("expected error for wrong workspace delete")
	}
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeNotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}
}
