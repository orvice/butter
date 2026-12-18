package barksend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/notify"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	barkmemory "go.orx.me/apps/butter/internal/repo/bark/memory"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	testWS  = "ws-test"
	testKey = "secret-device-key"
)

type blockingTransport struct{}

func (blockingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	<-req.Context().Done()
	return nil, req.Context().Err()
}

type captureTransport struct {
	reqs []*http.Request
}

func (t *captureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.reqs = append(t.reqs, req)
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: make(http.Header), Request: req}, nil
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
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &capture.payload); err != nil {
			t.Errorf("decode payload: %v", err)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
}

// fixture builds a Sender over in-memory storage with one seeded Destination.
type fixture struct {
	repo    *barkmemory.Store
	keyring *secretbox.Keyring
	sender  *Sender
}

func newFixture(t *testing.T, client *http.Client) *fixture {
	t.Helper()
	repo := barkmemory.New()
	keyring := secretbox.NewKeyring(cryptokeymemory.New())
	return &fixture{repo: repo, keyring: keyring, sender: New(repo, keyring, client)}
}

// seed stores a Destination with an encrypted device key and returns its ID.
func (f *fixture) seed(t *testing.T, id string, mutate func(*agentsv1.BarkDestination)) string {
	t.Helper()
	dest := &agentsv1.BarkDestination{Id: id, Key: id, Name: id, OutboundEnabled: true}
	if mutate != nil {
		mutate(dest)
	}
	ciphertext, keyID, err := f.keyring.Encrypt(t.Context(), []byte(testKey))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if _, err := f.repo.Create(t.Context(), testWS, dest, barkrepo.Credential{Ciphertext: ciphertext, KeyID: keyID}); err != nil {
		t.Fatalf("seed destination: %v", err)
	}
	return id
}

func send(f *fixture, id string, msg notify.Message, ov notify.BarkOverrides) error {
	return f.sender.SendToDestination(context.Background(), testWS, id, msg, ov)
}

func TestSendUsesDestinationDefaults(t *testing.T) {
	var got barkCapture
	server := barkServer(t, &got, http.StatusOK, `{"code":200,"message":"success"}`)
	defer server.Close()
	f := newFixture(t, server.Client())
	id := f.seed(t, "d1", func(d *agentsv1.BarkDestination) {
		d.ServerUrl = server.URL + "/bark/"
		d.Group = "ops"
		d.Level = "timeSensitive"
		d.Sound = "minuet"
		d.Icon = "https://example.com/icon.png"
		d.Url = "myapp://open"
	})

	if err := send(f, id, notify.Message{Title: "title", Text: "body"}, notify.BarkOverrides{}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got.path != "/bark/push" {
		t.Fatalf("unexpected path %q", got.path)
	}
	if got.contentType != "application/json; charset=utf-8" {
		t.Fatalf("unexpected content type %q", got.contentType)
	}
	want := map[string]any{
		"device_key": testKey,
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

// Target-level overrides replace the Destination default field by field; an
// empty override (or whitespace) inherits.
func TestSendMergesTargetOverridesOverDestinationDefaults(t *testing.T) {
	var got barkCapture
	server := barkServer(t, &got, http.StatusOK, `{"code":200}`)
	defer server.Close()
	f := newFixture(t, server.Client())
	id := f.seed(t, "d1", func(d *agentsv1.BarkDestination) {
		d.ServerUrl = server.URL
		d.Group = "default-group"
		d.Level = "active"
		d.Sound = "default-sound"
		d.Icon = "https://example.com/default.png"
		d.Url = "default://url"
	})

	err := send(f, id, notify.Message{Text: "body"}, notify.BarkOverrides{
		Group: "override-group",
		Level: "critical",
		Sound: "  ",
		URL:   "override://url",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	for k, want := range map[string]string{
		"group": "override-group",
		"level": "critical",
		"sound": "default-sound",
		"icon":  "https://example.com/default.png",
		"url":   "override://url",
	} {
		if got.payload[k] != want {
			t.Fatalf("payload[%q] = %#v, want %q", k, got.payload[k], want)
		}
	}
}

func TestSendOmitsEmptyOptionalFields(t *testing.T) {
	var got barkCapture
	server := barkServer(t, &got, http.StatusOK, `{"code":200}`)
	defer server.Close()
	f := newFixture(t, server.Client())
	id := f.seed(t, "d1", func(d *agentsv1.BarkDestination) { d.ServerUrl = server.URL })

	if err := send(f, id, notify.Message{Title: "only title"}, notify.BarkOverrides{}); err != nil {
		t.Fatalf("send: %v", err)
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

func TestSendDefaultsToOfficialServer(t *testing.T) {
	transport := &captureTransport{}
	f := newFixture(t, &http.Client{Transport: transport})
	id := f.seed(t, "d1", nil)

	if err := send(f, id, notify.Message{Text: "hi"}, notify.BarkOverrides{}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(transport.reqs) != 1 {
		t.Fatalf("expected one request, got %d", len(transport.reqs))
	}
	got := transport.reqs[0].URL.String()
	if got != "https://api.day.app/push" {
		t.Fatalf("unexpected url %q", got)
	}
	if strings.Contains(got, testKey) {
		t.Fatalf("device key travels in the URL: %q", got)
	}
}

func TestSendRefusesUnavailableDestinations(t *testing.T) {
	transport := &captureTransport{}
	f := newFixture(t, &http.Client{Transport: transport})

	if err := send(f, "missing", notify.Message{Text: "hi"}, notify.BarkOverrides{}); !errors.Is(err, ErrDestinationNotFound) {
		t.Fatalf("unknown destination = %v, want ErrDestinationNotFound", err)
	}

	disabled := f.seed(t, "off", func(d *agentsv1.BarkDestination) { d.OutboundEnabled = false })
	if err := send(f, disabled, notify.Message{Text: "hi"}, notify.BarkOverrides{}); !errors.Is(err, ErrDestinationUnavailable) {
		t.Fatalf("disabled destination = %v, want ErrDestinationUnavailable", err)
	}

	// Another workspace's Destination is invisible.
	f.seed(t, "d1", nil)
	err := f.sender.SendToDestination(context.Background(), "other-ws", "d1", notify.Message{Text: "hi"}, notify.BarkOverrides{})
	if !errors.Is(err, ErrDestinationNotFound) {
		t.Fatalf("cross-workspace send = %v, want ErrDestinationNotFound", err)
	}

	// A Destination whose key was cleared cannot send.
	if _, err := f.repo.SetCredential(context.Background(), testWS, "d1", barkrepo.Credential{}); err != nil {
		t.Fatalf("clear credential: %v", err)
	}
	if err := send(f, "d1", notify.Message{Text: "hi"}, notify.BarkOverrides{}); !errors.Is(err, ErrDestinationUnavailable) {
		t.Fatalf("keyless destination = %v, want ErrDestinationUnavailable", err)
	}
	if len(transport.reqs) != 0 {
		t.Fatalf("%d requests were issued for unavailable destinations", len(transport.reqs))
	}
}

func TestSendFailsWhenUnconfigured(t *testing.T) {
	var s *Sender
	if err := s.SendToDestination(context.Background(), testWS, "d1", notify.Message{Text: "hi"}, notify.BarkOverrides{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil sender = %v, want ErrNotConfigured", err)
	}
	if err := New(nil, nil, nil).SendToDestination(context.Background(), testWS, "d1", notify.Message{Text: "hi"}, notify.BarkOverrides{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("unwired sender = %v, want ErrNotConfigured", err)
	}
}

// A rotation takes effect on the next push: nothing caches the old key.
func TestSendPicksUpRotatedDeviceKey(t *testing.T) {
	var got barkCapture
	server := barkServer(t, &got, http.StatusOK, `{"code":200}`)
	defer server.Close()
	f := newFixture(t, server.Client())
	id := f.seed(t, "d1", func(d *agentsv1.BarkDestination) { d.ServerUrl = server.URL })

	if err := send(f, id, notify.Message{Text: "one"}, notify.BarkOverrides{}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got.payload["device_key"] != testKey {
		t.Fatalf("device_key = %#v", got.payload["device_key"])
	}
	ciphertext, keyID, err := f.keyring.Encrypt(context.Background(), []byte("rotated-key"))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if _, err := f.repo.SetCredential(context.Background(), testWS, id, barkrepo.Credential{Ciphertext: ciphertext, KeyID: keyID}); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if err := send(f, id, notify.Message{Text: "two"}, notify.BarkOverrides{}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got.payload["device_key"] != "rotated-key" {
		t.Fatalf("device_key after rotation = %#v", got.payload["device_key"])
	}
}

func TestSendReportsFailuresWithoutLeakingTheDeviceKey(t *testing.T) {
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
		// A server that echoes the key back must not get it into our errors.
		{"server echoes key", http.StatusBadRequest, `{"code":400,"message":"bad key ` + testKey + `"}`, "bad key ***"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got barkCapture
			server := barkServer(t, &got, tt.status, tt.response)
			defer server.Close()
			f := newFixture(t, server.Client())
			id := f.seed(t, "d1", func(d *agentsv1.BarkDestination) { d.ServerUrl = server.URL })

			err := send(f, id, notify.Message{Text: "hi"}, notify.BarkOverrides{})
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %q does not contain %q", err, tt.want)
			}
			if strings.Contains(err.Error(), testKey) {
				t.Fatalf("error leaks device key: %v", err)
			}
		})
	}
}

// Responses that carry no "code" at all, or are not a JSON object, are not
// failures on a 2xx: only a present, valid-and-not-200 or invalid code is.
func TestSendAcceptsResponsesWithoutCode(t *testing.T) {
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
			f := newFixture(t, server.Client())
			id := f.seed(t, "d1", func(d *agentsv1.BarkDestination) { d.ServerUrl = server.URL })
			if err := send(f, id, notify.Message{Text: "hi"}, notify.BarkOverrides{}); err != nil {
				t.Fatalf("expected success, got %v", err)
			}
		})
	}
}

func TestSendHonorsContextTimeout(t *testing.T) {
	f := newFixture(t, &http.Client{Transport: blockingTransport{}})
	id := f.seed(t, "d1", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	err := f.sender.SendToDestination(ctx, testWS, id, notify.Message{Text: "hi"}, notify.BarkOverrides{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if strings.Contains(err.Error(), testKey) {
		t.Fatalf("error leaks device key: %v", err)
	}
}

// A transport error that embeds the key (e.g. a proxy echoing the request) is
// scrubbed, and the cause chain survives so callers can still classify it.
func TestScrubKeepsTheCauseChain(t *testing.T) {
	err := scrub(errors.New("boom "+testKey), testKey)
	if strings.Contains(err.Error(), testKey) || !strings.Contains(err.Error(), "***") {
		t.Fatalf("scrub = %q", err)
	}
	wrapped := scrub(fmt.Errorf("send %s: %w", testKey, context.DeadlineExceeded), testKey)
	if strings.Contains(wrapped.Error(), testKey) {
		t.Fatalf("scrub leaked: %q", wrapped)
	}
	if !errors.Is(wrapped, context.DeadlineExceeded) {
		t.Fatalf("scrub dropped the cause chain: %v", wrapped)
	}
}
