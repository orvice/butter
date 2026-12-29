// Package barksend is the single outbound path to Bark (KON-275).
//
// Every Bark push — Notify Group delivery, Automation delivery, Dashboard test
// messages — goes through Sender.SendToDestination with a Destination ID. There
// is deliberately no exported way to push to a raw device key: raw addressing is
// what spread device keys through every Notify Group in the first place.
//
// The device key is decrypted per push (no cache, so a rotation or a disabled
// Destination takes effect on the next send) and only ever travels in the JSON
// body of POST <server>/push, never in the URL path. Errors never echo it.
package barksend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"go.orx.me/apps/butter/internal/netguard"
	"go.orx.me/apps/butter/internal/notify"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// DefaultServerURL is the official Bark server, used when a Destination leaves
// server_url empty.
const DefaultServerURL = "https://api.day.app"

var (
	// ErrDestinationNotFound means no such Destination exists in the workspace.
	ErrDestinationNotFound = errors.New("bark destination not found")
	// ErrDestinationUnavailable means the Destination is not currently allowed
	// to send. Callers surface it rather than skipping: a silently dropped
	// alert is worse than a failed one.
	ErrDestinationUnavailable = errors.New("bark destination is not available for outbound delivery")
	// ErrNotConfigured means the sender is missing a dependency.
	ErrNotConfigured = errors.New("bark sender is not configured")
)

// Sender resolves Bark Destinations and pushes messages through them. It
// satisfies notify.BarkDelivery.
type Sender struct {
	repo    barkrepo.Repository
	keyring *secretbox.Keyring
	client  *http.Client
}

var _ notify.BarkDelivery = (*Sender)(nil)

// New builds a Sender. A nil client uses notify.DefaultHTTPTimeout.
func New(repo barkrepo.Repository, keyring *secretbox.Keyring, client *http.Client) *Sender {
	if client == nil {
		client = netguard.Client(notify.DefaultHTTPTimeout)
	}
	return &Sender{repo: repo, keyring: keyring, client: client}
}

// resolved is a Destination together with its decrypted device key. The key is
// held only for the duration of one push.
type resolved struct {
	destination *agentsv1.BarkDestination
	deviceKey   string
}

// resolve loads the current Destination and credential and checks that
// outbound delivery is allowed.
func (s *Sender) resolve(ctx context.Context, workspaceID, destinationID string) (*resolved, error) {
	if s == nil || s.repo == nil || s.keyring == nil {
		return nil, ErrNotConfigured
	}
	dest, err := s.repo.Get(ctx, workspaceID, destinationID)
	if err != nil {
		if errors.Is(err, barkrepo.ErrNotFound) {
			return nil, fmt.Errorf("%w: %s", ErrDestinationNotFound, destinationID)
		}
		return nil, err
	}
	if !dest.GetOutboundEnabled() {
		return nil, fmt.Errorf("%w: destination %s has outbound delivery disabled",
			ErrDestinationUnavailable, dest.GetKey())
	}
	cred, err := s.repo.GetCredential(ctx, workspaceID, destinationID)
	if err != nil {
		if errors.Is(err, barkrepo.ErrNoCredential) {
			return nil, fmt.Errorf("%w: destination %s has no device key", ErrDestinationUnavailable, dest.GetKey())
		}
		return nil, err
	}
	plaintext, err := s.keyring.Decrypt(ctx, cred.Ciphertext, cred.KeyID)
	if err != nil {
		return nil, fmt.Errorf("decrypt device key for bark destination %s: %w", dest.GetKey(), err)
	}
	deviceKey := strings.TrimSpace(string(plaintext))
	if deviceKey == "" {
		return nil, fmt.Errorf("%w: destination %s has no device key", ErrDestinationUnavailable, dest.GetKey())
	}
	return &resolved{destination: dest, deviceKey: deviceKey}, nil
}

// SendToDestination pushes msg through the Destination, applying the target's
// overrides on top of the Destination's default parameters.
func (s *Sender) SendToDestination(ctx context.Context, workspaceID, destinationID string, msg notify.Message, overrides notify.BarkOverrides) error {
	r, err := s.resolve(ctx, workspaceID, destinationID)
	if err != nil {
		return err
	}
	return s.push(ctx, r, msg, overrides)
}

// pick returns the override when set, else the Destination default.
func pick(override, fallback string) string {
	if v := strings.TrimSpace(override); v != "" {
		return v
	}
	return strings.TrimSpace(fallback)
}

// push issues Bark's JSON API call. Error strings are scrubbed of the device
// key so neither a transport error nor a server that echoes the key back can
// leak it into logs or API responses.
func (s *Sender) push(ctx context.Context, r *resolved, msg notify.Message, overrides notify.BarkOverrides) error {
	err := s.doPush(ctx, r, msg, overrides)
	if err == nil {
		return nil
	}
	return scrub(err, r.deviceKey)
}

type scrubbedError struct {
	msg   string
	cause error
}

func (e *scrubbedError) Error() string { return e.msg }
func (e *scrubbedError) Unwrap() error { return e.cause }

func scrub(err error, secret string) error {
	if secret == "" || !strings.Contains(err.Error(), secret) {
		return err
	}
	// Keep the cause chain (context.DeadlineExceeded must stay detectable) but
	// replace the message: the secret may sit in any wrapped layer.
	return &scrubbedError{msg: strings.ReplaceAll(err.Error(), secret, "***"), cause: errors.Unwrap(err)}
}

func (s *Sender) doPush(ctx context.Context, r *resolved, msg notify.Message, overrides notify.BarkOverrides) error {
	dest := r.destination
	server := strings.TrimRight(strings.TrimSpace(dest.GetServerUrl()), "/")
	if server == "" {
		server = DefaultServerURL
	}
	body := msg.Text
	if strings.TrimSpace(body) == "" {
		body = msg.Title
	}
	payload := map[string]any{
		"device_key": r.deviceKey,
		"body":       body,
	}
	if strings.TrimSpace(msg.Title) != "" {
		payload["title"] = msg.Title
	}
	for key, value := range map[string]string{
		"group": pick(overrides.Group, dest.GetGroup()),
		"level": pick(overrides.Level, dest.GetLevel()),
		"sound": pick(overrides.Sound, dest.GetSound()),
		"icon":  pick(overrides.Icon, dest.GetIcon()),
		"url":   pick(overrides.URL, dest.GetUrl()),
	} {
		if value != "" {
			payload[key] = value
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
