package telegram

import (
	"fmt"
	"reflect"
	"testing"

	adkrunner "google.golang.org/adk/v2/runner"

	internalagent "go.orx.me/apps/butter/internal/agent"
	"go.orx.me/apps/butter/internal/runtime/pibox"
	"go.orx.me/apps/butter/internal/runtime/runner"
	sessionmemory "go.orx.me/apps/butter/internal/runtime/session/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// The real runner stores the turns, so /clear is held to the keys it really
// uses. A Pi agent keeps its box session in session state: opening a new one
// is how a member's state shows it was forgotten.
func TestClearForgetsTheStoredConversation(t *testing.T) {
	const controller, member = "7", "8"
	for _, tc := range []struct {
		name   string
		policy agentsv1.TelegramSessionPolicy
		// left is who still holds a session after the controller's /clear.
		left []string
	}{
		{"one conversation for the destination", agentsv1.TelegramSessionPolicy_TELEGRAM_SESSION_POLICY_DESTINATION, []string{}},
		{"one conversation per user", agentsv1.TelegramSessionPolicy_TELEGRAM_SESSION_POLICY_USER, []string{member}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			box := &telegramPiClient{}
			store := sessionmemory.New()
			agents, err := runner.NewServiceWithMCPHTTPClientFactory(
				t.Context(), []agentsv1.Agent{{
					Name: "pi-coder", AgentId: "pi-coder", WorkspaceId: "ws-a",
					Type:   agentsv1.AgentType_AGENT_TYPE_PI,
					Config: &agentsv1.AgentConfig{Pi: &agentsv1.PiAgentConfig{ButterboxId: "box-1", WorkingDir: "projects/demo"}},
				}, { // a namesake in another workspace
					Name: "pi-coder", AgentId: "pi-coder", WorkspaceId: "ws-b",
					Type:   agentsv1.AgentType_AGENT_TYPE_PI,
					Config: &agentsv1.AgentConfig{Pi: &agentsv1.PiAgentConfig{ButterboxId: "box-2"}},
				}}, nil, nil, nil, nil, nil,
				store, nil, nil, nil, 0, nil, adkrunner.PluginConfig{}, nil,
				&internalagent.BoxAgentBuilders{Pi: pibox.AgentBuilder(telegramPiFactory{client: box})},
			)
			if err != nil {
				t.Fatalf("build runner: %v", err)
			}
			fx := newOrchestratorFixture(t, func(c *agentsv1.TelegramDestinationConfig) {
				c.AgentId = "pi-coder"
				c.ControllerUserIds = []string{controller}
				c.SessionPolicy = tc.policy
			})
			fx.orchestrator.runner = agents
			fx.orchestrator.SetSessionClearer(store)

			send := func(user, text, extra string) {
				t.Helper()
				from := fmt.Sprintf(`{"id":%s,"is_bot":false,"username":"u%s"}`, user, user)
				if err := fx.orchestrator.Handle(t.Context(), fx.eventForStored(message(from, text, extra))); err != nil {
					t.Fatalf("%s sends %q: %v", user, text, err)
				}
			}
			boxSessions := func() int {
				creates, _ := box.snapshot()
				return len(creates)
			}
			holders := func() []string {
				t.Helper()
				sessions, err := store.ListByWorkspace(t.Context(), "ws-a", "", "")
				if err != nil {
					t.Fatal(err)
				}
				out := []string{}
				for _, s := range sessions {
					out = append(out, s.UserID())
				}
				return out
			}

			for range 2 {
				send(controller, "remember the launch code", "")
				send(member, "and the date", "")
			}
			if n := boxSessions(); n != 2 || len(holders()) != 2 {
				t.Fatalf("before /clear: %d box sessions, sessions of %v; want one each for two members", n, holders())
			}

			send(controller, "/clear", `"entities":[{"type":"bot_command","offset":0,"length":6}]`)
			if got := holders(); !reflect.DeepEqual(got, tc.left) {
				t.Errorf("sessions left after /clear: %v, want %v", got, tc.left)
			}

			// Whoever was cleared starts over; anyone else carries on.
			send(controller, "hello again", "")
			send(member, "hello again", "")
			if n, want := boxSessions(), 4-len(tc.left); n != want {
				t.Errorf("%d box sessions after /clear, want %d", n, want)
			}
		})
	}
}
