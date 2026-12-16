package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type blockingTransport struct{}

func (blockingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	<-req.Context().Done()
	return nil, req.Context().Err()
}

type captureTransport struct {
	reqBodies [][]byte
	reqs      []*http.Request
}

func (t *captureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	t.reqs = append(t.reqs, req)
	t.reqBodies = append(t.reqBodies, body)
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       http.NoBody,
		Header:     make(http.Header),
		Request:    req,
	}, nil
}

func TestNewSenderUsesDefaultTimeout(t *testing.T) {
	sender := NewSender(nil)
	if sender.client.Timeout != DefaultHTTPTimeout {
		t.Fatalf("expected default timeout %s, got %s", DefaultHTTPTimeout, sender.client.Timeout)
	}
}

func TestSendLarkPayload(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	err := NewSender(server.Client()).Send(context.Background(), "ws-test", &agentsv1.NotifyTarget{
		Enabled: true,
		Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_LARK_WEBHOOK,
		Lark:    &agentsv1.LarkNotifyTarget{WebhookUrl: server.URL},
	}, Message{Title: "title", Text: "body"})
	if err != nil {
		t.Fatalf("send lark: %v", err)
	}
	if payload["msg_type"] != "text" {
		t.Fatalf("unexpected msg_type %#v", payload["msg_type"])
	}
	content, ok := payload["content"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected content %#v", payload["content"])
	}
	if content["text"] != "title\nbody" {
		t.Fatalf("unexpected text %#v", content["text"])
	}
}

func TestSendDiscordPayload(t *testing.T) {
	var threadID string
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		threadID = r.URL.Query().Get("thread_id")
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	err := NewSender(server.Client()).Send(context.Background(), "ws-test", &agentsv1.NotifyTarget{
		Enabled: true,
		Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK,
		Discord: &agentsv1.DiscordNotifyTarget{
			WebhookUrl: server.URL + "?wait=true",
			Username:   "Butter",
			AvatarUrl:  "https://example.com/avatar.png",
			ThreadId:   "thread-1",
		},
	}, Message{Text: "body"})
	if err != nil {
		t.Fatalf("send discord: %v", err)
	}
	if threadID != "thread-1" {
		t.Fatalf("unexpected thread_id %q", threadID)
	}
	if payload["content"] != "body" {
		t.Fatalf("unexpected content %#v", payload["content"])
	}
	if payload["username"] != "Butter" {
		t.Fatalf("unexpected username %#v", payload["username"])
	}
	if payload["avatar_url"] != "https://example.com/avatar.png" {
		t.Fatalf("unexpected avatar_url %#v", payload["avatar_url"])
	}
}

type barkCapture struct {
	path        string
	contentType string
	payload     map[string]any
}

func barkServer(t *testing.T, capture *barkCapture, status int, response string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capture.path = r.URL.Path
		capture.contentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&capture.payload); err != nil {
			t.Errorf("decode payload: %v", err)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
}

func barkTarget(bark *agentsv1.BarkNotifyTarget) *agentsv1.NotifyTarget {
	return &agentsv1.NotifyTarget{
		Enabled: true,
		Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
		Bark:    bark,
	}
}

func TestSendBarkPayload(t *testing.T) {
	var got barkCapture
	server := barkServer(t, &got, http.StatusOK, `{"code":200,"message":"success"}`)
	defer server.Close()

	err := NewSender(server.Client()).Send(context.Background(), "ws-test", barkTarget(&agentsv1.BarkNotifyTarget{
		ServerUrl: server.URL + "/bark/",
		DeviceKey: "secret-key",
		Group:     "ops",
		Level:     "timeSensitive",
		Sound:     "minuet",
		Icon:      "https://example.com/icon.png",
		Url:       "myapp://open",
	}), Message{Title: "title", Text: "body"})
	if err != nil {
		t.Fatalf("send bark: %v", err)
	}
	if got.path != "/bark/push" {
		t.Fatalf("unexpected path %q", got.path)
	}
	if got.contentType != "application/json; charset=utf-8" {
		t.Fatalf("unexpected content type %q", got.contentType)
	}
	want := map[string]any{
		"device_key": "secret-key",
		"title":      "title",
		"body":       "body",
		"group":      "ops",
		"level":      "timeSensitive",
		"sound":      "minuet",
		"icon":       "https://example.com/icon.png",
		"url":        "myapp://open",
	}
	if len(got.payload) != len(want) {
		t.Fatalf("unexpected payload %#v", got.payload)
	}
	for k, v := range want {
		if got.payload[k] != v {
			t.Fatalf("payload[%q] = %#v, want %#v", k, got.payload[k], v)
		}
	}
}

func TestSendBarkOmitsEmptyOptionalFields(t *testing.T) {
	var got barkCapture
	server := barkServer(t, &got, http.StatusOK, `{"code":200}`)
	defer server.Close()

	err := NewSender(server.Client()).Send(context.Background(), "ws-test", barkTarget(&agentsv1.BarkNotifyTarget{
		ServerUrl: server.URL,
		DeviceKey: "k",
	}), Message{Title: "only title"})
	if err != nil {
		t.Fatalf("send bark: %v", err)
	}
	if got.path != "/push" {
		t.Fatalf("unexpected path %q", got.path)
	}
	if got.payload["body"] != "only title" {
		t.Fatalf("expected title to back-fill empty body, got %#v", got.payload["body"])
	}
	for _, k := range []string{"group", "level", "sound", "icon", "url"} {
		if _, ok := got.payload[k]; ok {
			t.Fatalf("expected %q to be omitted, payload %#v", k, got.payload)
		}
	}
}

func TestSendBarkDefaultsToOfficialServer(t *testing.T) {
	transport := &captureTransport{}
	err := NewSender(&http.Client{Transport: transport}).Send(context.Background(), "ws-test",
		barkTarget(&agentsv1.BarkNotifyTarget{DeviceKey: "k"}), Message{Text: "hi"})
	if err != nil {
		t.Fatalf("send bark: %v", err)
	}
	if len(transport.reqs) != 1 {
		t.Fatalf("expected one request, got %d", len(transport.reqs))
	}
	if got := transport.reqs[0].URL.String(); got != "https://api.day.app/push" {
		t.Fatalf("unexpected url %q", got)
	}
}

func TestSendBarkRequiresDeviceKey(t *testing.T) {
	err := NewSender(&http.Client{Transport: &captureTransport{}}).Send(context.Background(), "ws-test",
		barkTarget(&agentsv1.BarkNotifyTarget{DeviceKey: " "}), Message{Text: "hi"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestSendBarkReportsFailures(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		response string
		want     string
	}{
		{"http status", http.StatusBadRequest, `{"code":400,"message":"failed to push"}`, "failed to push"},
		{"http status without body", http.StatusInternalServerError, ``, "500"},
		{"json code", http.StatusOK, `{"code":400,"message":"device key invalid"}`, "device key invalid"},
		{"null code", http.StatusOK, `{"code":null,"message":"null code reported"}`, "invalid code"},
		{"null code without message", http.StatusOK, `{"code":null}`, "invalid code"},
		{"string code", http.StatusOK, `{"code":"200","message":"string code reported"}`, "invalid code"},
		{"float code", http.StatusOK, `{"code":200.5}`, "invalid code"},
		{"bool code", http.StatusOK, `{"code":true}`, "invalid code"},
		{"object code", http.StatusOK, `{"code":{"a":1},"message":"object code"}`, "invalid code"},
		{"zero code", http.StatusOK, `{"code":0,"message":"zero code"}`, "code 0"},
		{"invalid code with non-string message", http.StatusOK, `{"code":null,"message":5}`, "invalid code"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got barkCapture
			server := barkServer(t, &got, tt.status, tt.response)
			defer server.Close()
			err := NewSender(server.Client()).Send(context.Background(), "ws-test",
				barkTarget(&agentsv1.BarkNotifyTarget{ServerUrl: server.URL, DeviceKey: "secret-key"}), Message{Text: "hi"})
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not contain %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "secret-key") {
				t.Fatalf("error leaks device key: %v", err)
			}
		})
	}
}

// Responses that carry no "code" at all, or are not a JSON object, are not
// failures on a 2xx: only a present, valid-and-not-200 or invalid code is.
func TestSendBarkAcceptsResponsesWithoutCode(t *testing.T) {
	for name, response := range map[string]string{
		"empty body":     ``,
		"no code field":  `{"message":"success"}`,
		"empty object":   `{}`,
		"not json":       `OK`,
		"json array":     `[{"code":400}]`,
		"json null":      `null`,
		"code 200":       `{"code":200,"message":"success"}`,
		"non-string msg": `{"code":200,"message":5}`,
	} {
		t.Run(name, func(t *testing.T) {
			var got barkCapture
			server := barkServer(t, &got, http.StatusOK, response)
			defer server.Close()
			err := NewSender(server.Client()).Send(context.Background(), "ws-test",
				barkTarget(&agentsv1.BarkNotifyTarget{ServerUrl: server.URL, DeviceKey: "secret-key"}), Message{Text: "hi"})
			if err != nil {
				t.Fatalf("expected success, got %v", err)
			}
		})
	}
}

func TestSendBarkHonorsContextTimeout(t *testing.T) {
	sender := NewSender(&http.Client{Transport: blockingTransport{}})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	err := sender.Send(ctx, "ws-test", barkTarget(&agentsv1.BarkNotifyTarget{DeviceKey: "secret-key"}), Message{Text: "hi"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("error leaks device key: %v", err)
	}
}

func TestPostJSONIncludesResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"description":"Bad Request: can't parse entities"}`))
	}))
	defer server.Close()

	sender := NewSender(server.Client())
	err := sender.Send(context.Background(), "ws-test", &agentsv1.NotifyTarget{
		Enabled: true,
		Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_LARK_WEBHOOK,
		Lark:    &agentsv1.LarkNotifyTarget{WebhookUrl: server.URL},
	}, Message{Text: "body"})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "400") {
		t.Fatalf("expected status 400 in error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "can't parse entities") {
		t.Fatalf("expected response body in error, got: %v", err)
	}
}

func TestSendHonorsContextTimeout(t *testing.T) {
	sender := NewSender(&http.Client{Transport: blockingTransport{}})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	err := sender.Send(ctx, "ws-test", &agentsv1.NotifyTarget{
		Enabled: true,
		Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_LARK_WEBHOOK,
		Lark:    &agentsv1.LarkNotifyTarget{WebhookUrl: "https://example.invalid/hook"},
	}, Message{Text: "body"})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
}

// --- Telegram delegation (issue #264) --------------------------------------

// fakeTelegramDelivery records what the notifier handed to the unified sender.
type fakeTelegramDelivery struct {
	calls []struct{ workspaceID, destinationID, text string }
	err   error
}

func (f *fakeTelegramDelivery) SendToDestination(_ context.Context, workspaceID, destinationID, text string) error {
	f.calls = append(f.calls, struct{ workspaceID, destinationID, text string }{workspaceID, destinationID, text})
	return f.err
}

// A Telegram target now carries only a Destination ID; the notifier resolves
// nothing itself and issues no HTTP request of its own.
func TestSendTelegramDelegatesToTheUnifiedSender(t *testing.T) {
	transport := &captureTransport{}
	delivery := &fakeTelegramDelivery{}
	sender := NewSender(&http.Client{Transport: transport})
	sender.SetTelegramDelivery(delivery)

	err := sender.Send(context.Background(), "ws-test", &agentsv1.NotifyTarget{
		Enabled:  true,
		Type:     agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_TELEGRAM,
		Telegram: &agentsv1.TelegramNotifyTarget{DestinationId: "dest-1"},
	}, Message{Title: "Cron job job1: success", Text: "done"})
	if err != nil {
		t.Fatalf("send telegram: %v", err)
	}
	if len(transport.reqs) != 0 {
		t.Fatalf("notifier issued %d telegram HTTP requests itself", len(transport.reqs))
	}
	if len(delivery.calls) != 1 {
		t.Fatalf("expected one delivery, got %d", len(delivery.calls))
	}
	call := delivery.calls[0]
	if call.workspaceID != "ws-test" || call.destinationID != "dest-1" {
		t.Errorf("delivered to workspace %q destination %q", call.workspaceID, call.destinationID)
	}
	if call.text != "Cron job job1: success\ndone" {
		t.Errorf("text = %q", call.text)
	}
}

func TestSendTelegramRequiresADestination(t *testing.T) {
	sender := NewSender(&http.Client{Transport: &captureTransport{}})
	sender.SetTelegramDelivery(&fakeTelegramDelivery{})

	err := sender.Send(context.Background(), "ws-test", &agentsv1.NotifyTarget{
		Enabled:  true,
		Type:     agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_TELEGRAM,
		Telegram: &agentsv1.TelegramNotifyTarget{},
	}, Message{Text: "hi"})
	if err == nil {
		t.Fatal("expected a target without destination_id to fail")
	}
}

// An unconfigured delivery fails loudly. Skipping would turn a misconfigured
// deployment into alerts that silently go nowhere.
func TestSendTelegramFailsWhenDeliveryIsUnconfigured(t *testing.T) {
	sender := NewSender(&http.Client{Transport: &captureTransport{}})

	err := sender.Send(context.Background(), "ws-test", &agentsv1.NotifyTarget{
		Enabled:  true,
		Type:     agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_TELEGRAM,
		Telegram: &agentsv1.TelegramNotifyTarget{DestinationId: "dest-1"},
	}, Message{Text: "hi"})
	if err == nil {
		t.Fatal("expected an unconfigured telegram delivery to fail")
	}
}

func TestSendTelegramSurfacesDeliveryFailure(t *testing.T) {
	delivery := &fakeTelegramDelivery{err: errors.New("destination is disabled")}
	sender := NewSender(&http.Client{Transport: &captureTransport{}})
	sender.SetTelegramDelivery(delivery)

	err := sender.Send(context.Background(), "ws-test", &agentsv1.NotifyTarget{
		Enabled:  true,
		Type:     agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_TELEGRAM,
		Telegram: &agentsv1.TelegramNotifyTarget{DestinationId: "dest-1"},
	}, Message{Text: "hi"})
	if err == nil || !strings.Contains(err.Error(), "destination is disabled") {
		t.Fatalf("err = %v, want the delivery failure surfaced", err)
	}
}
