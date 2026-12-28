package http

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	cryptokeymem "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	planemem "go.orx.me/apps/butter/internal/repo/plane/memory"
	installationrepo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	installationmem "go.orx.me/apps/butter/internal/repo/planeinstallation/memory"
	planeruntime "go.orx.me/apps/butter/internal/runtime/plane"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type planeWebhookQueue struct {
	calls int
	err   error
}

func (q *planeWebhookQueue) Accept(context.Context, *planeruntime.Event) (string, error) {
	q.calls++
	return "1-0", q.err
}

func TestPlaneWebhookOfficialPayloadAndSafeDiagnostics(t *testing.T) {
	for _, mode := range []string{"accepted", "accepted envelope", "accepted envelope global scopes", "ignored comment", "authenticated unsupported", "queue unavailable", "missing identity", "conflicting identity", "invalid signature", "malformed type", "malformed syntax"} {
		t.Run(mode, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			apps, installations := planemem.New(), installationmem.New()
			ring := secretbox.NewKeyring(cryptokeymem.New())
			const secret = "private-webhook-secret"
			ciphertext, keyID, err := ring.Encrypt(t.Context(), []byte(secret))
			if err != nil {
				t.Fatal(err)
			}
			app, err := apps.CreateApp(t.Context(), "ws", &agentsv1.PlaneApp{Id: "private-app-id", ClientId: "client", AgentId: "agent", InboundEnabled: true}, planerepo.AppCredentials{WebhookSecret: planerepo.Credential{Ciphertext: ciphertext, KeyID: keyID}})
			if err != nil {
				t.Fatal(err)
			}
			scopes := []string{"agents.runs:read", "agents.run_activities:read", "agents.run_activities:write"}
			if strings.Contains(mode, "global scopes") {
				scopes = []string{"read", "write"}
			}
			_, err = installations.Upsert(t.Context(), "ws", app.GetId(), &agentsv1.PlaneInstallation{
				AppId:             app.GetId(),
				AppInstallationId: "private-installation-id", PlaneWorkspaceId: "plane-ws", AppBotUserId: "bot", Status: "installed",
				GrantedScopes: scopes,
			}, installationrepo.Tokens{})
			if err != nil {
				t.Fatal(err)
			}
			fixture := "../../runtime/plane/testdata/agent_run_user_prompt.json"
			if strings.Contains(mode, "envelope") {
				fixture = "../../runtime/plane/testdata/agent_run_user_prompt_envelope.json"
			}
			raw, err := os.ReadFile(fixture)
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]any
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "ignored comment":
				payload = map[string]any{"event": "issue_comment", "workspace_id": "plane-ws", "data": map[string]string{"id": "comment-1", "workspace": "plane-ws", "comment_html": "private ordinary comment"}}
			case "authenticated unsupported":
				payload = map[string]any{"event": "unsupported_notification", "data": map[string]string{"id": "private-resource"}}
			case "missing identity":
				delete(payload, "agent_user_id")
			case "conflicting identity":
				payload["agent_run_activity"].(map[string]any)["user_id"] = "private-conflicting-actor"
			case "malformed type":
				payload["agent_run_activity"].(map[string]any)["actor"] = map[string]string{"id": "private-expanded-actor"}
			}
			body, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "malformed syntax" {
				body = append(body, []byte(" private-invalid-token")...)
			}
			mac := hmac.New(sha256.New, []byte(secret))
			_, _ = mac.Write(body)
			signature := hex.EncodeToString(mac.Sum(nil))
			if mode == "invalid signature" {
				signature = strings.Repeat("0", 64)
			}
			q := &planeWebhookQueue{}
			if mode == "queue unavailable" {
				q.err = errors.New("queue unavailable")
			}
			router := gin.New()
			diagnostics := planeruntime.NewMemoryDiagnosticStore()
			receiver := planeruntime.NewReceiver(apps, installations, ring, q)
			receiver.SetDiagnosticStore(diagnostics)
			NewPlaneWebhookHandler(receiver).Register(router)
			req := httptest.NewRequest(http.MethodPost, "/api/plane/webhook/"+app.GetId(), bytes.NewReader(body))
			req.Header.Set(planeruntime.SignatureHeader, signature)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if strings.HasPrefix(mode, "accepted") {
				if response.Code != http.StatusOK || q.calls != 1 || !strings.Contains(logs.String(), `"decision":"accepted"`) {
					t.Fatalf("status=%d queued=%d logs=%s", response.Code, q.calls, logs.String())
				}
			} else if mode == "ignored comment" {
				if response.Code != http.StatusOK || q.calls != 0 || !strings.Contains(response.Body.String(), `"decision":"ignored"`) || !strings.Contains(logs.String(), `"decision":"ignored"`) {
					t.Fatalf("ordinary comment was not harmlessly acknowledged: status=%d queued=%d", response.Code, q.calls)
				}
			} else if mode == "queue unavailable" {
				rows, _ := diagnostics.List(t.Context(), "ws", app.GetId())
				if response.Code != http.StatusServiceUnavailable || q.calls != 1 || len(rows) != 0 {
					t.Fatal("failed durable admission was falsely acknowledged")
				}
			} else {
				if q.calls != 0 {
					t.Fatal("rejected request entered the work queue")
				}
				if mode == "invalid signature" {
					if response.Code != http.StatusUnauthorized || response.Body.String() != `{"error":"unauthorized"}` {
						t.Fatalf("unsigned request acknowledged: %d %s", response.Code, response.Body)
					}
					rows, _ := diagnostics.List(t.Context(), "ws", app.GetId())
					if len(rows) != 0 {
						t.Fatal("unverified request created a receipt")
					}
				} else {
					var ack struct {
						Decision string `json:"decision"`
						Receipt  string `json:"receipt_id"`
					}
					if err := json.Unmarshal(response.Body.Bytes(), &ack); err != nil {
						t.Fatal(err)
					}
					if response.Code != http.StatusOK || ack.Decision != "rejected" || ack.Receipt == "" {
						t.Fatalf("permanent rejection not durably acknowledged: %d %s", response.Code, response.Body)
					}
					row, err := diagnostics.Get(t.Context(), "ws", ack.Receipt)
					if err != nil || row.AppID != app.GetId() || row.Class != planeruntime.FailurePermanent || row.Recoverable {
						t.Fatalf("missing scoped rejection receipt: %v %v", row, err)
					}
				}
				reasons := map[string]string{
					"authenticated unsupported": "reason=missing field=app_client_id",
					"missing identity":          "reason=missing field=agent_user_id",
					"conflicting identity":      "reason=conflict field=activity.actor",
					"invalid signature":         "invalid plane webhook signature",
					"malformed type":            "reason=json_type field=agent_run_activity.actor expected_type=string actual_kind=object offset=",
					"malformed syntax":          "reason=json_syntax field=$ expected_type=unknown actual_kind=unknown offset=",
				}
				if !strings.Contains(logs.String(), reasons[mode]) {
					t.Fatalf("missing reject diagnosis: %s", logs.String())
				}
			}
			for _, sensitive := range []string{secret, signature, string(body), "private-app-id", "private-installation-id", "private-conflicting-actor", "private-expanded-actor", "private-invalid-token", "private-resource", "private ordinary comment", "What is the weather", "audit-event-1", "audit-author", "audit-resource", "Audit metadata is not a prompt"} {
				if strings.Contains(logs.String(), sensitive) {
					t.Fatalf("webhook logs leak %q", sensitive)
				}
			}
		})
	}
}
