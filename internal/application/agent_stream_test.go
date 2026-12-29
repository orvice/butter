package application

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/repo/config/memory"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/transport/connectx"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
)

// streamTestRunner records the parts forwarded by the service so tests can
// assert on what the runner would execute. When events is non-empty, RunSSE
// replays them through onEvent before returning, so tests can exercise the
// text-delta/run-event wire translation.
type streamTestRunner struct {
	gotAgent string
	gotParts []*genai.Part
	response string
	events   []*session.Event
	idToName map[string]string
}

func (r *streamTestRunner) IsReservedAgentName(string) bool { return false }

// ResolveAgentRef resolves agent_id to a runtime name. When idToName is nil
// the fake runs in identity mode (any non-empty id resolves to itself); when
// it is non-nil only its entries resolve, so tests can assert a miss.
func (r *streamTestRunner) ResolveAgentRef(_, agentID string) (string, bool) {
	if agentID == "" {
		return "", false
	}
	if r.idToName == nil {
		return agentID, true
	}
	name, ok := r.idToName[agentID]
	return name, ok
}

func (r *streamTestRunner) GetAgentIdentity(_, name string) (string, string, bool) {
	for id, n := range r.idToName {
		if n == name {
			return id, name, true
		}
	}
	return name, name, true
}

func (r *streamTestRunner) Run(_ context.Context, agentName string, parts []*genai.Part, _ string, _ *agentsv1.ContextInfo, _ runner.EventCallback, _ runner.CompactionCallback) (string, error) {
	r.gotAgent, r.gotParts = agentName, parts
	return r.response, nil
}

func (r *streamTestRunner) RunSSE(_ context.Context, agentName string, parts []*genai.Part, _ string, _ *agentsv1.ContextInfo, onEvent runner.EventCallback, _ runner.CompactionCallback) (string, error) {
	r.gotAgent, r.gotParts = agentName, parts
	for _, evt := range r.events {
		onEvent(evt)
	}
	return r.response, nil
}

func (r *streamTestRunner) CancelInvocation(string, string) bool { return false }

// newStreamAgentTestClient serves the real Connect handler over httptest so
// StreamAgent is exercised end-to-end through the RPC seam. The middleware
// injects the workspace id the same way the production auth middleware does.
func newStreamAgentTestClient(t *testing.T, fake *streamTestRunner) agentsv1connect.AgentServiceClient {
	t.Helper()
	svc := NewAgentServiceServer(memory.New())
	svc.runnerSvc = fake
	svc.SetSessionAuthorizer(allowAllTurns{})
	path, handler := agentsv1connect.NewAgentServiceHandler(svc, connectx.HandlerOptions()...)
	mux := http.NewServeMux()
	mux.Handle(path, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		handler.ServeHTTP(w, req.WithContext(workspace.WithID(req.Context(), wsTest)))
	}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return agentsv1connect.NewAgentServiceClient(srv.Client(), srv.URL)
}

// runStreamAgent drives the stream to completion and returns the final
// response text, or the stream error.
func runStreamAgent(t *testing.T, client agentsv1connect.AgentServiceClient, req *agentsv1.StreamAgentRequest) (string, error) {
	t.Helper()
	stream, err := client.StreamAgent(context.Background(), connect.NewRequest(req))
	if err != nil {
		return "", err
	}
	defer stream.Close()
	var final string
	for stream.Receive() {
		if f := stream.Msg().GetFinal(); f != nil {
			final = f.GetResponse()
		}
	}
	if err := stream.Err(); err != nil {
		return "", err
	}
	return final, nil
}

func textInput(text string) *agentsv1.InputPart {
	return &agentsv1.InputPart{Part: &agentsv1.InputPart_Text{Text: text}}
}

func imageInput(mimeType string, data []byte) *agentsv1.InputPart {
	return &agentsv1.InputPart{Part: &agentsv1.InputPart_InlineData{
		InlineData: &agentsv1.InlineData{MimeType: mimeType, Data: data},
	}}
}

func TestStreamAgent_PartsTextAndImageReachRunner(t *testing.T) {
	fake := &streamTestRunner{response: "the image shows a cat"}
	client := newStreamAgentTestClient(t, fake)

	imgData := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3}
	final, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "vision-agent",
		Parts: []*agentsv1.InputPart{
			textInput("what is in this picture?"),
			imageInput("image/png", imgData),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if final != "the image shows a cat" {
		t.Fatalf("expected final response from runner, got %q", final)
	}
	if fake.gotAgent != "vision-agent" {
		t.Fatalf("expected runner invoked for vision-agent, got %q", fake.gotAgent)
	}
	if len(fake.gotParts) != 2 {
		t.Fatalf("expected 2 genai parts forwarded to runner, got %d", len(fake.gotParts))
	}
	if fake.gotParts[0].Text != "what is in this picture?" {
		t.Fatalf("expected first part text, got %+v", fake.gotParts[0])
	}
	img := fake.gotParts[1].InlineData
	if img == nil {
		t.Fatalf("expected second part to be inline data, got %+v", fake.gotParts[1])
	}
	if img.MIMEType != "image/png" || !bytes.Equal(img.Data, imgData) {
		t.Fatalf("expected png bytes forwarded unchanged, got mime=%q len=%d", img.MIMEType, len(img.Data))
	}
}

func TestStreamAgent_MessageOnlyBackwardCompat(t *testing.T) {
	fake := &streamTestRunner{response: "hello"}
	client := newStreamAgentTestClient(t, fake)

	final, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "chat-agent",
		Message: "hi there",
	})
	if err != nil {
		t.Fatal(err)
	}
	if final != "hello" {
		t.Fatalf("expected final response, got %q", final)
	}
	if len(fake.gotParts) != 1 || fake.gotParts[0].Text != "hi there" {
		t.Fatalf("expected single text part from message, got %+v", fake.gotParts)
	}
}

func TestStreamAgent_PartsTakePriorityOverMessage(t *testing.T) {
	fake := &streamTestRunner{response: "ok"}
	client := newStreamAgentTestClient(t, fake)

	_, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "chat-agent",
		Message: "ignored legacy text",
		Parts:   []*agentsv1.InputPart{textInput("from parts")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.gotParts) != 1 || fake.gotParts[0].Text != "from parts" {
		t.Fatalf("expected parts to win over message, runner got %+v", fake.gotParts)
	}
}

func TestStreamAgent_ImageOnlyPartsAccepted(t *testing.T) {
	fake := &streamTestRunner{response: "a screenshot"}
	client := newStreamAgentTestClient(t, fake)

	final, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "vision-agent",
		Parts:   []*agentsv1.InputPart{imageInput("image/jpeg", []byte{0xff, 0xd8, 0xff})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if final != "a screenshot" {
		t.Fatalf("expected image-only request to succeed, got %q", final)
	}
	if len(fake.gotParts) != 1 || fake.gotParts[0].InlineData == nil {
		t.Fatalf("expected single inline data part, got %+v", fake.gotParts)
	}
}

func assertInvalidArgument(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected CodeInvalidArgument error, got nil")
	}
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) || connectErr.Code() != connect.CodeInvalidArgument {
		t.Fatalf("expected CodeInvalidArgument, got %v", err)
	}
}

func TestStreamAgent_UnsupportedMimeTypeRejected(t *testing.T) {
	fake := &streamTestRunner{}
	client := newStreamAgentTestClient(t, fake)

	_, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "vision-agent",
		Parts:   []*agentsv1.InputPart{imageInput("application/pdf", []byte("%PDF-1.7"))},
	})
	assertInvalidArgument(t, err)
	if fake.gotParts != nil {
		t.Fatalf("runner must not be invoked for rejected input, got %+v", fake.gotParts)
	}
}

func TestStreamAgent_OversizedImageRejected(t *testing.T) {
	fake := &streamTestRunner{}
	client := newStreamAgentTestClient(t, fake)

	oversized := make([]byte, 10<<20+1)
	_, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "vision-agent",
		Parts:   []*agentsv1.InputPart{imageInput("image/png", oversized)},
	})
	assertInvalidArgument(t, err)
	if fake.gotParts != nil {
		t.Fatalf("runner must not be invoked for rejected input, got %d parts", len(fake.gotParts))
	}
}

func TestStreamAgent_TotalPayloadOverLimitRejected(t *testing.T) {
	fake := &streamTestRunner{}
	client := newStreamAgentTestClient(t, fake)

	// Three 7 MiB images: each under the 10 MiB per-image cap, 21 MiB total.
	img := make([]byte, 7<<20)
	_, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "vision-agent",
		Parts: []*agentsv1.InputPart{
			imageInput("image/png", img),
			imageInput("image/png", img),
			imageInput("image/png", img),
		},
	})
	assertInvalidArgument(t, err)
	if fake.gotParts != nil {
		t.Fatalf("runner must not be invoked for rejected input, got %d parts", len(fake.gotParts))
	}
}

func TestStreamAgent_TooManyImagesRejected(t *testing.T) {
	fake := &streamTestRunner{}
	client := newStreamAgentTestClient(t, fake)

	parts := make([]*agentsv1.InputPart, 0, 11)
	for range 11 {
		parts = append(parts, imageInput("image/png", []byte{1}))
	}
	_, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "vision-agent",
		Parts:   parts,
	})
	assertInvalidArgument(t, err)
	if fake.gotParts != nil {
		t.Fatalf("runner must not be invoked for rejected input, got %d parts", len(fake.gotParts))
	}
}

func TestStreamAgent_EmptyPartsAndMessageRejected(t *testing.T) {
	fake := &streamTestRunner{}
	client := newStreamAgentTestClient(t, fake)

	_, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "chat-agent",
	})
	assertInvalidArgument(t, err)
}

func TestStreamAgent_OversizedTextPartRejected(t *testing.T) {
	fake := &streamTestRunner{}
	client := newStreamAgentTestClient(t, fake)

	// Text parts carry the same 1 MiB cap as the legacy message field so
	// `parts` cannot bypass the text input limit.
	huge := strings.Repeat("a", 1<<20+1)
	_, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId: "chat-agent",
		Parts:   []*agentsv1.InputPart{textInput(huge)},
	})
	assertInvalidArgument(t, err)
	if fake.gotParts != nil {
		t.Fatalf("runner must not be invoked for rejected input, got %d parts", len(fake.gotParts))
	}
}

func TestStreamAgent_EventsStreamAsTextDeltaAndRunEventFrames(t *testing.T) {
	textOnly := &session.Event{ID: "evt-text"}
	textOnly.Partial = true
	textOnly.Content = &genai.Content{Parts: []*genai.Part{{Text: "hel"}}}

	mixed := &session.Event{ID: "evt-mixed"}
	mixed.Partial = true
	mixed.Content = &genai.Content{Parts: []*genai.Part{
		{Text: "lo "},
		{FunctionCall: &genai.FunctionCall{Name: "lookup"}},
	}}

	fake := &streamTestRunner{response: "hello world", events: []*session.Event{textOnly, mixed}}
	client := newStreamAgentTestClient(t, fake)

	stream, err := client.StreamAgent(context.Background(), connect.NewRequest(&agentsv1.StreamAgentRequest{
		AgentId: "chat-agent",
		Message: "hi",
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var kinds []string
	var deltas []string
	var runEventIDs []string
	var final string
	for stream.Receive() {
		switch evt := stream.Msg().GetEvent().(type) {
		case *agentsv1.StreamAgentResponse_Started:
			kinds = append(kinds, "started")
		case *agentsv1.StreamAgentResponse_TextDelta:
			kinds = append(kinds, "delta")
			deltas = append(deltas, evt.TextDelta.GetText())
		case *agentsv1.StreamAgentResponse_RunEvent:
			kinds = append(kinds, "event")
			runEventIDs = append(runEventIDs, evt.RunEvent.GetEventId())
		case *agentsv1.StreamAgentResponse_Final:
			kinds = append(kinds, "final")
			final = evt.Final.GetResponse()
		}
	}
	if err := stream.Err(); err != nil {
		t.Fatal(err)
	}

	wantKinds := []string{"started", "delta", "delta", "event", "final"}
	if !reflect.DeepEqual(kinds, wantKinds) {
		t.Fatalf("expected frame order %v, got %v", wantKinds, kinds)
	}
	wantDeltas := []string{"hel", "lo "}
	if !reflect.DeepEqual(deltas, wantDeltas) {
		t.Fatalf("expected text deltas %v, got %v", wantDeltas, deltas)
	}
	wantRunEventIDs := []string{"evt-mixed"}
	if !reflect.DeepEqual(runEventIDs, wantRunEventIDs) {
		t.Fatalf("expected run event ids %v (text-only event fully covered by its delta), got %v", wantRunEventIDs, runEventIDs)
	}
	if final != "hello world" {
		t.Fatalf("expected final response %q, got %q", "hello world", final)
	}
}

func TestStreamAgent_ByAgentID(t *testing.T) {
	fake := &streamTestRunner{response: "resolved", idToName: map[string]string{"vision-v2": "vision-agent"}}
	client := newStreamAgentTestClient(t, fake)

	stream, err := client.StreamAgent(context.Background(), connect.NewRequest(&agentsv1.StreamAgentRequest{
		AgentId: "vision-v2",
		Message: "hello",
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var startedAgentID, finalAgentID, final string
	for stream.Receive() {
		if s := stream.Msg().GetStarted(); s != nil {
			startedAgentID = s.GetAgentId()
		}
		if f := stream.Msg().GetFinal(); f != nil {
			final, finalAgentID = f.GetResponse(), f.GetAgentId()
		}
	}
	if err := stream.Err(); err != nil {
		t.Fatal(err)
	}
	if fake.gotAgent != "vision-agent" {
		t.Fatalf("runner invoked with %q, want vision-agent (resolved from agent_id)", fake.gotAgent)
	}
	if final != "resolved" {
		t.Fatalf("final = %q, want resolved", final)
	}
	if startedAgentID != "vision-v2" || finalAgentID != "vision-v2" {
		t.Fatalf("agent_id echo = started %q final %q, want vision-v2", startedAgentID, finalAgentID)
	}
}

func TestStreamAgent_UnknownAgentIDIsNotFound(t *testing.T) {
	fake := &streamTestRunner{idToName: map[string]string{}}
	client := newStreamAgentTestClient(t, fake)

	_, err := runStreamAgent(t, client, &agentsv1.StreamAgentRequest{
		AgentId:   "ghost",
		AgentName: "vision-agent", // must not fall back to the legacy name
		Message:   "hello",
	})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("err = %v, want CodeNotFound", err)
	}
	if fake.gotAgent != "" {
		t.Fatalf("runner was invoked with %q despite unknown agent_id", fake.gotAgent)
	}
}
