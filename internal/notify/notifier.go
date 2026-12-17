package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type Message struct {
	Title string
	Text  string
}

const DefaultHTTPTimeout = 10 * time.Second

// TelegramDelivery delivers a message to one Telegram Destination.
//
// notify holds this as an interface rather than reaching for the Telegram
// repository directly: after issue #264 a notify target carries only a
// Destination ID, and resolving it — credential, chat, Forum Topic, Markdown
// handling, retry_after — is the unified sender's job, not this package's.
type TelegramDelivery interface {
	SendToDestination(ctx context.Context, workspaceID, destinationID, text string) error
}

type Sender struct {
	client   *http.Client
	telegram TelegramDelivery
}

func NewSender(client *http.Client) *Sender {
	if client == nil {
		client = &http.Client{Timeout: DefaultHTTPTimeout}
	}
	return &Sender{client: client}
}

// SetTelegramDelivery wires the unified Telegram sender. Without it, Telegram
// targets fail explicitly rather than being skipped: an alert that silently
// goes nowhere is worse than one that reports a failure.
func (s *Sender) SetTelegramDelivery(delivery TelegramDelivery) {
	s.telegram = delivery
}

func (s *Sender) Send(ctx context.Context, workspaceID string, target *agentsv1.NotifyTarget, msg Message) error {
	if target == nil {
		return fmt.Errorf("notify target is nil")
	}
	if !target.GetEnabled() {
		return nil
	}
	switch target.GetType() {
	case agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_TELEGRAM:
		return s.sendTelegram(ctx, workspaceID, target.GetTelegram(), msg)
	case agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_LARK_WEBHOOK:
		return s.sendLark(ctx, target.GetLark(), msg)
	case agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK:
		return s.sendDiscord(ctx, target.GetDiscord(), msg)
	case agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK:
		return s.sendBark(ctx, target.GetBark(), msg)
	default:
		return fmt.Errorf("unsupported notify target type %s", target.GetType().String())
	}
}

func (s *Sender) sendTelegram(ctx context.Context, workspaceID string, target *agentsv1.TelegramNotifyTarget, msg Message) error {
	destinationID := strings.TrimSpace(target.GetDestinationId())
	if destinationID == "" {
		return fmt.Errorf("telegram target requires destination_id")
	}
	if s.telegram == nil {
		return fmt.Errorf("telegram destination delivery is not configured")
	}
	if workspaceID == "" {
		return fmt.Errorf("telegram delivery requires a workspace")
	}
	return s.telegram.SendToDestination(ctx, workspaceID, destinationID, formatMessage(msg))
}

func (s *Sender) sendLark(ctx context.Context, target *agentsv1.LarkNotifyTarget, msg Message) error {
	if target.GetWebhookUrl() == "" {
		return fmt.Errorf("lark target requires webhook_url")
	}
	payload := map[string]any{
		"msg_type": "text",
		"content":  map[string]string{"text": formatMessage(msg)},
	}
	if target.GetSecret() != "" {
		timestamp := strconv.FormatInt(time.Now().Unix(), 10)
		payload["timestamp"] = timestamp
		payload["sign"] = larkSign(timestamp, target.GetSecret())
	}
	return s.postJSON(ctx, target.GetWebhookUrl(), payload)
}

func (s *Sender) sendDiscord(ctx context.Context, target *agentsv1.DiscordNotifyTarget, msg Message) error {
	if target.GetWebhookUrl() == "" {
		return fmt.Errorf("discord target requires webhook_url")
	}
	endpoint := target.GetWebhookUrl()
	if target.GetThreadId() != "" {
		u, err := url.Parse(endpoint)
		if err != nil {
			return fmt.Errorf("parse discord webhook_url: %w", err)
		}
		q := u.Query()
		q.Set("thread_id", target.GetThreadId())
		u.RawQuery = q.Encode()
		endpoint = u.String()
	}
	payload := map[string]any{"content": formatMessage(msg)}
	if target.GetUsername() != "" {
		payload["username"] = target.GetUsername()
	}
	if target.GetAvatarUrl() != "" {
		payload["avatar_url"] = target.GetAvatarUrl()
	}
	return s.postJSON(ctx, endpoint, payload)
}

// DefaultBarkServerURL is the official Bark server, used when a Bark target
// leaves server_url empty.
const DefaultBarkServerURL = "https://api.day.app"

// sendBark pushes through Bark's JSON API (POST <server>/push). The device key
// travels in the body, never the URL path, so it cannot leak into access logs
// or error strings; errors below deliberately never echo it.
func (s *Sender) sendBark(ctx context.Context, target *agentsv1.BarkNotifyTarget, msg Message) error {
	deviceKey := strings.TrimSpace(target.GetDeviceKey())
	if deviceKey == "" {
		return fmt.Errorf("bark target requires device_key")
	}
	server := strings.TrimRight(strings.TrimSpace(target.GetServerUrl()), "/")
	if server == "" {
		server = DefaultBarkServerURL
	}
	body := msg.Text
	if strings.TrimSpace(body) == "" {
		body = msg.Title
	}
	payload := map[string]any{
		"device_key": deviceKey,
		"body":       body,
	}
	if strings.TrimSpace(msg.Title) != "" {
		payload["title"] = msg.Title
	}
	for key, value := range map[string]string{
		"group": target.GetGroup(),
		"level": target.GetLevel(),
		"sound": target.GetSound(),
		"icon":  target.GetIcon(),
		"url":   target.GetUrl(),
	} {
		if v := strings.TrimSpace(value); v != "" {
			payload[key] = v
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal bark payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server+"/push", bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("create bark request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("send bark request: %w", err)
	}
	defer resp.Body.Close()

	const maxBodyRead = 4096
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyRead))
	// Decode into raw fields so a present-but-invalid "code" (null, a string,
	// a float, ...) is distinguishable from an absent one: only an absent
	// "code", or a body that is not a JSON object, is tolerated on 2xx.
	var fields map[string]json.RawMessage
	isObject := json.Unmarshal(respBody, &fields) == nil && fields != nil
	message := ""
	if isObject {
		var m string
		if raw, ok := fields["message"]; ok && json.Unmarshal(raw, &m) == nil {
			message = strings.TrimSpace(m)
		}
	}
	if resp.StatusCode >= 300 {
		if message != "" {
			return fmt.Errorf("bark request returned status %d: %s", resp.StatusCode, message)
		}
		return fmt.Errorf("bark request returned status %d", resp.StatusCode)
	}
	if !isObject {
		return nil
	}
	rawCode, hasCode := fields["code"]
	if !hasCode {
		return nil
	}
	code, err := strconv.ParseInt(strings.TrimSpace(string(rawCode)), 10, 64)
	if err != nil {
		// null, a string, a float or any other non-integer value.
		if message != "" {
			return fmt.Errorf("bark response has invalid code: %s", message)
		}
		return fmt.Errorf("bark response has invalid code")
	}
	if code != 200 {
		if message != "" {
			return fmt.Errorf("bark request failed with code %d: %s", code, message)
		}
		return fmt.Errorf("bark request failed with code %d", code)
	}
	return nil
}

func (s *Sender) postJSON(ctx context.Context, endpoint string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal notify payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create notify request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("send notify request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		const maxBodyRead = 512
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyRead))
		if len(respBody) > 0 {
			return fmt.Errorf("notify request returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}
		return fmt.Errorf("notify request returned status %d", resp.StatusCode)
	}
	return nil
}

func formatMessage(msg Message) string {
	if strings.TrimSpace(msg.Title) == "" {
		return msg.Text
	}
	if strings.TrimSpace(msg.Text) == "" {
		return msg.Title
	}
	return msg.Title + "\n" + msg.Text
}

func larkSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
