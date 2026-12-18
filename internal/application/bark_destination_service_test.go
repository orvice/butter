package application

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/barksend"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	barkmemory "go.orx.me/apps/butter/internal/repo/bark/memory"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	"go.orx.me/apps/butter/internal/secretbox"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const barkSecret = "bark-device-key-SECRET"

// fakeBarkServer is a minimal bark-server: it records every push body and can
// be told to fail.
type fakeBarkServer struct {
	*httptest.Server
	mu       sync.Mutex
	payloads []map[string]any
	status   int
	response string
}

func newFakeBarkServer(t *testing.T) *fakeBarkServer {
	t.Helper()
	f := &fakeBarkServer{status: http.StatusOK, response: `{"code":200,"message":"success"}`}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		f.mu.Lock()
		f.payloads = append(f.payloads, payload)
		status, response := f.status, f.response
		f.mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeBarkServer) last(t *testing.T) map[string]any {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.payloads) == 0 {
		t.Fatal("bark server received no push")
	}
	return f.payloads[len(f.payloads)-1]
}

func (f *fakeBarkServer) pushes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.payloads)
}

type barkFixture struct {
	svc    *BarkDestinationServiceServer
	groups *NotifyGroupServiceServer
	store  *configmemory.Store
	server *fakeBarkServer
	repo   *barkmemory.Store
	ctx    context.Context
}

func newBarkFixture(t *testing.T) *barkFixture {
	t.Helper()
	repo := barkmemory.New()
	keyring := secretbox.NewKeyring(cryptokeymemory.New())
	store := configmemory.New()
	server := newFakeBarkServer(t)

	svc := NewBarkDestinationServiceServer(repo)
	svc.SetKeyring(keyring)
	svc.SetSender(barksend.New(repo, keyring, server.Client()))
	svc.SetNotifyGroupRepo(store)

	groups := NewNotifyGroupServiceServer(store)
	groups.SetBarkRepo(repo)

	return &barkFixture{
		svc: svc, groups: groups, store: store, server: server, repo: repo,
		ctx: workspace.WithID(t.Context(), "ws1"),
	}
}

func (f *barkFixture) create(t *testing.T, key string) *agentsv1.BarkDestination {
	t.Helper()
	resp, err := f.svc.CreateBarkDestination(f.ctx, connect.NewRequest(&agentsv1.CreateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{
			Key:             key,
			ServerUrl:       f.server.URL + "/",
			OutboundEnabled: true,
			Group:           "default-group",
			Level:           "active",
		},
		DeviceKey: barkSecret,
	}))
	if err != nil {
		t.Fatalf("CreateBarkDestination: %v", err)
	}
	return resp.Msg.GetDestination()
}

// requireNoSecret fails when the device key shows up anywhere in v's wire form.
func requireNoSecret(t *testing.T, what string, v proto.Message) {
	t.Helper()
	raw, err := protojson.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %s: %v", what, err)
	}
	if strings.Contains(string(raw), barkSecret) {
		t.Fatalf("%s leaks the device key: %s", what, raw)
	}
}

func TestBarkDestinationCRUDNeverReturnsTheDeviceKey(t *testing.T) {
	f := newBarkFixture(t)

	created := f.create(t, "phone")
	if created.GetId() == "" {
		t.Fatal("no id assigned")
	}
	if created.GetName() != "phone" {
		t.Fatalf("name = %q, want defaulted to key", created.GetName())
	}
	if created.GetServerUrl() != f.server.URL {
		t.Fatalf("server_url = %q, want trailing slash trimmed", created.GetServerUrl())
	}
	if created.GetCredentialState() != agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_SET || created.GetCredentialUpdatedAt() == nil {
		t.Fatalf("credential fields = %v / %v", created.GetCredentialState(), created.GetCredentialUpdatedAt())
	}
	if created.GetWorkspaceId() != "ws1" {
		t.Fatalf("workspace_id = %q", created.GetWorkspaceId())
	}
	requireNoSecret(t, "create response", created)

	// The credential is stored encrypted, never as plaintext.
	cred, err := f.repo.GetCredential(f.ctx, "ws1", created.GetId())
	if err != nil {
		t.Fatalf("GetCredential: %v", err)
	}
	if cred.Ciphertext == "" || cred.Ciphertext == barkSecret || strings.Contains(cred.Ciphertext, barkSecret) {
		t.Fatalf("stored credential is not encrypted: %q", cred.Ciphertext)
	}
	if cred.KeyID == "" {
		t.Fatal("stored credential has no key id")
	}

	got, err := f.svc.GetBarkDestination(f.ctx, connect.NewRequest(&agentsv1.GetBarkDestinationRequest{Id: created.GetId()}))
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	requireNoSecret(t, "get response", got.Msg)
	list, err := f.svc.ListBarkDestinations(f.ctx, connect.NewRequest(&agentsv1.ListBarkDestinationsRequest{}))
	if err != nil || len(list.Msg.GetDestinations()) != 1 {
		t.Fatalf("List = %v, %v", list, err)
	}
	requireNoSecret(t, "list response", list.Msg)

	// Update changes the mutable fields and leaves the key and the credential
	// alone.
	updated, err := f.svc.UpdateBarkDestination(f.ctx, connect.NewRequest(&agentsv1.UpdateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{
			Id:              created.GetId(),
			Name:            "My phone",
			ServerUrl:       f.server.URL,
			OutboundEnabled: false,
			Sound:           "minuet",
		},
	}))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	d := updated.Msg.GetDestination()
	if d.GetName() != "My phone" || d.GetSound() != "minuet" || d.GetOutboundEnabled() || d.GetGroup() != "" {
		t.Fatalf("update not applied as a full replace of mutable fields: %+v", d)
	}
	if d.GetKey() != "phone" || d.GetCredentialState() != agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_SET {
		t.Fatalf("update touched key/credential: %+v", d)
	}
	requireNoSecret(t, "update response", d)

	if _, err := f.svc.DeleteBarkDestination(f.ctx, connect.NewRequest(&agentsv1.DeleteBarkDestinationRequest{Id: created.GetId()})); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := f.svc.GetBarkDestination(f.ctx, connect.NewRequest(&agentsv1.GetBarkDestinationRequest{Id: created.GetId()})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("Get after delete = %v, want NotFound", err)
	}
}

func TestBarkDestinationValidation(t *testing.T) {
	tests := []struct {
		name      string
		dest      *agentsv1.BarkDestination
		deviceKey string
		want      connect.Code
	}{
		{"missing destination", nil, barkSecret, connect.CodeInvalidArgument},
		{"missing key", &agentsv1.BarkDestination{Key: "  "}, barkSecret, connect.CodeInvalidArgument},
		{"missing device key", &agentsv1.BarkDestination{Key: "k"}, "  ", connect.CodeInvalidArgument},
		{"non-http server", &agentsv1.BarkDestination{Key: "k", ServerUrl: "ftp://example.com"}, barkSecret, connect.CodeInvalidArgument},
		{"server without host", &agentsv1.BarkDestination{Key: "k", ServerUrl: "https://"}, barkSecret, connect.CodeInvalidArgument},
		{"bad level", &agentsv1.BarkDestination{Key: "k", Level: "loud"}, barkSecret, connect.CodeInvalidArgument},
		{"bad icon", &agentsv1.BarkDestination{Key: "k", Icon: "icon.png"}, barkSecret, connect.CodeInvalidArgument},
		{"url without scheme", &agentsv1.BarkDestination{Key: "k", Url: "example.com/x"}, barkSecret, connect.CodeInvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newBarkFixture(t)
			_, err := f.svc.CreateBarkDestination(f.ctx, connect.NewRequest(&agentsv1.CreateBarkDestinationRequest{
				Destination: tt.dest, DeviceKey: tt.deviceKey,
			}))
			if connect.CodeOf(err) != tt.want {
				t.Fatalf("err = %v, want code %v", err, tt.want)
			}
			if list, _ := f.repo.List(f.ctx, "ws1"); len(list) != 0 {
				t.Fatalf("invalid destination was persisted: %v", list)
			}
		})
	}

	t.Run("path prefix and all levels are accepted", func(t *testing.T) {
		f := newBarkFixture(t)
		for _, level := range []string{"", "active", "timeSensitive", "passive", "critical"} {
			_, err := f.svc.CreateBarkDestination(f.ctx, connect.NewRequest(&agentsv1.CreateBarkDestinationRequest{
				Destination: &agentsv1.BarkDestination{Key: "k-" + level, ServerUrl: "https://example.com/bark", Level: level, Icon: "https://example.com/i.png", Url: "myapp://open"},
				DeviceKey:   barkSecret,
			}))
			if err != nil {
				t.Fatalf("level %q rejected: %v", level, err)
			}
		}
	})
}

func TestBarkDestinationKeyIsUniqueAndImmutable(t *testing.T) {
	f := newBarkFixture(t)
	created := f.create(t, "phone")

	_, err := f.svc.CreateBarkDestination(f.ctx, connect.NewRequest(&agentsv1.CreateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{Key: "phone"}, DeviceKey: barkSecret,
	}))
	if connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("duplicate key = %v, want AlreadyExists", err)
	}
	// The same key in another workspace is fine.
	other := workspace.WithID(t.Context(), "ws2")
	if _, err := f.svc.CreateBarkDestination(other, connect.NewRequest(&agentsv1.CreateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{Key: "phone"}, DeviceKey: barkSecret,
	})); err != nil {
		t.Fatalf("same key in another workspace: %v", err)
	}

	_, err = f.svc.UpdateBarkDestination(f.ctx, connect.NewRequest(&agentsv1.UpdateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{Id: created.GetId(), Key: "renamed"},
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("renaming key = %v, want InvalidArgument", err)
	}
}

func TestBarkDestinationWorkspaceIsolation(t *testing.T) {
	f := newBarkFixture(t)
	created := f.create(t, "phone")
	other := workspace.WithID(t.Context(), "ws2")

	if _, err := f.svc.GetBarkDestination(other, connect.NewRequest(&agentsv1.GetBarkDestinationRequest{Id: created.GetId()})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-workspace Get = %v, want NotFound", err)
	}
	if _, err := f.svc.UpdateBarkDestination(other, connect.NewRequest(&agentsv1.UpdateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{Id: created.GetId()},
	})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-workspace Update = %v, want NotFound", err)
	}
	if _, err := f.svc.DeleteBarkDestination(other, connect.NewRequest(&agentsv1.DeleteBarkDestinationRequest{Id: created.GetId()})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-workspace Delete = %v, want NotFound", err)
	}
	if _, err := f.svc.RotateBarkDestinationCredential(other, connect.NewRequest(&agentsv1.RotateBarkDestinationCredentialRequest{Id: created.GetId(), DeviceKey: "x"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-workspace Rotate = %v, want NotFound", err)
	}
	if _, err := f.svc.SendBarkTestMessage(other, connect.NewRequest(&agentsv1.SendBarkTestMessageRequest{Id: created.GetId()})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-workspace test message = %v, want NotFound", err)
	}
	if f.server.pushes() != 0 {
		t.Fatalf("cross-workspace calls pushed %d messages", f.server.pushes())
	}
	list, err := f.svc.ListBarkDestinations(other, connect.NewRequest(&agentsv1.ListBarkDestinationsRequest{}))
	if err != nil || len(list.Msg.GetDestinations()) != 0 {
		t.Fatalf("cross-workspace List = %v, %v", list, err)
	}
}

func TestBarkDestinationRequiresAKeyringToStoreADeviceKey(t *testing.T) {
	svc := NewBarkDestinationServiceServer(barkmemory.New())
	_, err := svc.CreateBarkDestination(workspace.WithID(t.Context(), "ws1"), connect.NewRequest(&agentsv1.CreateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{Key: "k"}, DeviceKey: barkSecret,
	}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("err = %v, want FailedPrecondition", err)
	}
	if err != nil && strings.Contains(err.Error(), barkSecret) {
		t.Fatalf("error leaks the device key: %v", err)
	}
}

func TestRotateDeviceKeyTakesEffectOnTheNextPush(t *testing.T) {
	f := newBarkFixture(t)
	created := f.create(t, "phone")

	send := func() {
		t.Helper()
		if _, err := f.svc.SendBarkTestMessage(f.ctx, connect.NewRequest(&agentsv1.SendBarkTestMessageRequest{Id: created.GetId()})); err != nil {
			t.Fatalf("SendBarkTestMessage: %v", err)
		}
	}
	send()
	if got := f.server.last(t)["device_key"]; got != barkSecret {
		t.Fatalf("device_key = %v, want original key", got)
	}

	before, _ := f.repo.GetCredential(f.ctx, "ws1", created.GetId())
	resp, err := f.svc.RotateBarkDestinationCredential(f.ctx, connect.NewRequest(&agentsv1.RotateBarkDestinationCredentialRequest{
		Id: created.GetId(), DeviceKey: "rotated-key",
	}))
	if err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	requireNoSecret(t, "rotate response", resp.Msg)
	if resp.Msg.GetDestination().GetCredentialState() != agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_SET {
		t.Fatalf("credential_state = %v", resp.Msg.GetDestination().GetCredentialState())
	}
	after, _ := f.repo.GetCredential(f.ctx, "ws1", created.GetId())
	if after.Ciphertext == before.Ciphertext || strings.Contains(after.Ciphertext, "rotated-key") {
		t.Fatalf("credential was not re-encrypted: %q -> %q", before.Ciphertext, after.Ciphertext)
	}
	send()
	if got := f.server.last(t)["device_key"]; got != "rotated-key" {
		t.Fatalf("device_key after rotation = %v", got)
	}

	if _, err := f.svc.RotateBarkDestinationCredential(f.ctx, connect.NewRequest(&agentsv1.RotateBarkDestinationCredentialRequest{
		Id: created.GetId(), DeviceKey: "  ",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty rotation = %v, want InvalidArgument", err)
	}
	// A rejected rotation leaves the working key in place.
	send()
	if got := f.server.last(t)["device_key"]; got != "rotated-key" {
		t.Fatalf("device_key after rejected rotation = %v", got)
	}
}

func TestSendBarkTestMessage(t *testing.T) {
	f := newBarkFixture(t)
	created := f.create(t, "phone")

	resp, err := f.svc.SendBarkTestMessage(f.ctx, connect.NewRequest(&agentsv1.SendBarkTestMessageRequest{Id: created.GetId(), Text: "hello bark"}))
	if err != nil {
		t.Fatalf("SendBarkTestMessage: %v", err)
	}
	requireNoSecret(t, "test message response", resp.Msg)
	payload := f.server.last(t)
	if payload["body"] != "hello bark" {
		t.Fatalf("body = %v", payload["body"])
	}
	// The Destination's defaults apply to the test push.
	if payload["group"] != "default-group" || payload["level"] != "active" {
		t.Fatalf("destination defaults not applied: %v", payload)
	}

	// Default text when none is given.
	if _, err := f.svc.SendBarkTestMessage(f.ctx, connect.NewRequest(&agentsv1.SendBarkTestMessageRequest{Id: created.GetId()})); err != nil {
		t.Fatalf("SendBarkTestMessage default text: %v", err)
	}
	if body, _ := f.server.last(t)["body"].(string); body == "" {
		t.Fatal("default test text is empty")
	}
}

func TestSendBarkTestMessageFailuresNeverLeakTheDeviceKey(t *testing.T) {
	f := newBarkFixture(t)
	created := f.create(t, "phone")

	f.server.mu.Lock()
	f.server.status = http.StatusBadRequest
	f.server.response = `{"code":400,"message":"bad key ` + barkSecret + `"}`
	f.server.mu.Unlock()

	_, err := f.svc.SendBarkTestMessage(f.ctx, connect.NewRequest(&agentsv1.SendBarkTestMessageRequest{Id: created.GetId()}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("err = %v, want FailedPrecondition", err)
	}
	if strings.Contains(err.Error(), barkSecret) {
		t.Fatalf("error leaks the device key: %v", err)
	}
}

func TestSendBarkTestMessageToADisabledDestinationFailsExplicitly(t *testing.T) {
	f := newBarkFixture(t)
	created := f.create(t, "phone")
	if _, err := f.svc.UpdateBarkDestination(f.ctx, connect.NewRequest(&agentsv1.UpdateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{Id: created.GetId(), OutboundEnabled: false},
	})); err != nil {
		t.Fatalf("disable: %v", err)
	}
	_, err := f.svc.SendBarkTestMessage(f.ctx, connect.NewRequest(&agentsv1.SendBarkTestMessageRequest{Id: created.GetId()}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("err = %v, want FailedPrecondition", err)
	}
	if f.server.pushes() != 0 {
		t.Fatal("a disabled destination pushed a message")
	}
}

func TestSendBarkTestMessageNeedsASender(t *testing.T) {
	svc := NewBarkDestinationServiceServer(barkmemory.New())
	_, err := svc.SendBarkTestMessage(workspace.WithID(t.Context(), "ws1"), connect.NewRequest(&agentsv1.SendBarkTestMessageRequest{Id: "x"}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("err = %v, want FailedPrecondition", err)
	}
}

// --- Notify Group binding ---------------------------------------------------

func barkGroup(name string, destinationIDs ...string) *agentsv1.NotifyGroup {
	group := &agentsv1.NotifyGroup{Name: name, Enabled: true}
	for _, id := range destinationIDs {
		group.Targets = append(group.Targets, &agentsv1.NotifyTarget{
			Name:    "bark-" + id,
			Enabled: true,
			Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
			Bark:    &agentsv1.BarkNotifyTarget{DestinationId: id},
		})
	}
	return group
}

func (f *barkFixture) createGroup(group *agentsv1.NotifyGroup) error {
	_, err := f.groups.CreateNotifyGroup(f.ctx, connect.NewRequest(&agentsv1.CreateNotifyGroupRequest{NotifyGroup: group}))
	return err
}

func TestNotifyGroupResolvesBarkDestinations(t *testing.T) {
	f := newBarkFixture(t)
	created := f.create(t, "phone")

	if err := f.createGroup(barkGroup("ops", created.GetId())); err != nil {
		t.Fatalf("bound group rejected: %v", err)
	}

	// Unknown Destination.
	if err := f.createGroup(barkGroup("ghost", "no-such-destination")); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unknown destination = %v, want InvalidArgument", err)
	}

	// Another workspace's Destination is unknown, not forbidden.
	otherCtx := workspace.WithID(t.Context(), "ws2")
	_, err := f.groups.CreateNotifyGroup(otherCtx, connect.NewRequest(&agentsv1.CreateNotifyGroupRequest{NotifyGroup: barkGroup("stolen", created.GetId())}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "unknown bark destination") {
		t.Fatalf("cross-workspace binding = %v, want InvalidArgument unknown destination", err)
	}

	// The same Destination in another group of the same workspace is fine.
	if err := f.createGroup(barkGroup("ops-2", created.GetId())); err != nil {
		t.Fatalf("same destination in a second group rejected: %v", err)
	}

	// A disabled Destination cannot be newly bound.
	disabled := f.create(t, "tablet")
	if _, err := f.svc.UpdateBarkDestination(f.ctx, connect.NewRequest(&agentsv1.UpdateBarkDestinationRequest{
		Destination: &agentsv1.BarkDestination{Id: disabled.GetId(), OutboundEnabled: false},
	})); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if err := f.createGroup(barkGroup("off", disabled.GetId())); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "outbound delivery disabled") {
		t.Fatalf("disabled destination = %v, want InvalidArgument outbound disabled", err)
	}

	// A Destination without a valid device key cannot be bound.
	keyless := f.create(t, "keyless")
	if _, err := f.repo.SetCredential(f.ctx, "ws1", keyless.GetId(), emptyBarkCredential()); err != nil {
		t.Fatalf("clear credential: %v", err)
	}
	if err := f.createGroup(barkGroup("nokey", keyless.GetId())); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "no device key") {
		t.Fatalf("keyless destination = %v, want InvalidArgument no device key", err)
	}

	// Update re-resolves too.
	if _, err := f.groups.UpdateNotifyGroup(f.ctx, connect.NewRequest(&agentsv1.UpdateNotifyGroupRequest{NotifyGroup: barkGroup("ops", "no-such-destination")})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("update to unknown destination = %v, want InvalidArgument", err)
	}
}

func TestNotifyGroupBarkTargetOverridesPersist(t *testing.T) {
	f := newBarkFixture(t)
	created := f.create(t, "phone")

	group := barkGroup("ops", created.GetId())
	group.Targets[0].Bark.Level = "critical"
	group.Targets[0].Bark.Sound = "alarm"
	if err := f.createGroup(group); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := f.groups.GetNotifyGroup(f.ctx, connect.NewRequest(&agentsv1.GetNotifyGroupRequest{Name: "ops"}))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	bark := got.Msg.GetNotifyGroup().GetTargets()[0].GetBark()
	if bark.GetDestinationId() != created.GetId() || bark.GetLevel() != "critical" || bark.GetSound() != "alarm" {
		t.Fatalf("bark target = %+v", bark)
	}
}

// Notify Groups saved before the Destination split still hold a plaintext
// device key. They must not return it again, and must not deliver.
func TestNotifyGroupResponsesNeverEchoALegacyInlineDeviceKey(t *testing.T) {
	f := newBarkFixture(t)
	legacy := barkGroup("legacy")
	legacy.Targets = []*agentsv1.NotifyTarget{{
		Name:    "old-bark",
		Enabled: true,
		Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
		//nolint:staticcheck // seeding a pre-KON-275 record
		Bark: &agentsv1.BarkNotifyTarget{DeviceKey: barkSecret, ServerUrl: "https://bark.example.com", Level: "active"},
	}}
	// Written straight to the repo, as the pre-split API would have.
	if _, err := f.store.CreateNotifyGroup(f.ctx, "ws1", legacy); err != nil {
		t.Fatalf("seed legacy group: %v", err)
	}

	got, err := f.groups.GetNotifyGroup(f.ctx, connect.NewRequest(&agentsv1.GetNotifyGroupRequest{Name: "legacy"}))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	requireNoSecret(t, "GetNotifyGroup response", got.Msg)
	list, err := f.groups.ListNotifyGroups(f.ctx, connect.NewRequest(&agentsv1.ListNotifyGroupsRequest{}))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	requireNoSecret(t, "ListNotifyGroups response", list.Msg)

	// Saving it back without a Destination is refused with a clear error.
	_, err = f.groups.UpdateNotifyGroup(f.ctx, connect.NewRequest(&agentsv1.UpdateNotifyGroupRequest{NotifyGroup: got.Msg.GetNotifyGroup()}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "destination_id") {
		t.Fatalf("saving a legacy target = %v, want InvalidArgument naming destination_id", err)
	}
	// The stored record is untouched by the response scrub.
	stored, _ := f.store.GetNotifyGroup(f.ctx, "ws1", "legacy")
	//nolint:staticcheck // reading the deprecated field to assert it was not mutated
	if stored.GetTargets()[0].GetBark().GetDeviceKey() != barkSecret {
		t.Fatal("scrubbing a response mutated the stored record")
	}
}

func TestDeleteBarkDestinationIsRefusedWhileAGroupReferencesIt(t *testing.T) {
	f := newBarkFixture(t)
	bound := f.create(t, "phone")
	free := f.create(t, "tablet")
	if err := f.createGroup(barkGroup("ops", bound.GetId())); err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := f.createGroup(barkGroup("pager", bound.GetId())); err != nil {
		t.Fatalf("create group: %v", err)
	}

	_, err := f.svc.DeleteBarkDestination(f.ctx, connect.NewRequest(&agentsv1.DeleteBarkDestinationRequest{Id: bound.GetId()}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("delete of a referenced destination = %v, want FailedPrecondition", err)
	}
	if !strings.Contains(err.Error(), "ops") || !strings.Contains(err.Error(), "pager") {
		t.Fatalf("error does not name the referencing groups: %v", err)
	}
	if _, err := f.repo.Get(f.ctx, "ws1", bound.GetId()); err != nil {
		t.Fatalf("referenced destination was deleted: %v", err)
	}

	// An unreferenced Destination deletes fine.
	if _, err := f.svc.DeleteBarkDestination(f.ctx, connect.NewRequest(&agentsv1.DeleteBarkDestinationRequest{Id: free.GetId()})); err != nil {
		t.Fatalf("delete unreferenced: %v", err)
	}

	// Once the references are gone the Destination can be deleted.
	for _, name := range []string{"ops", "pager"} {
		if _, err := f.groups.DeleteNotifyGroup(f.ctx, connect.NewRequest(&agentsv1.DeleteNotifyGroupRequest{Name: name})); err != nil {
			t.Fatalf("delete group %s: %v", name, err)
		}
	}
	if _, err := f.svc.DeleteBarkDestination(f.ctx, connect.NewRequest(&agentsv1.DeleteBarkDestinationRequest{Id: bound.GetId()})); err != nil {
		t.Fatalf("delete after unbinding: %v", err)
	}
}

// A group in another workspace that happens to hold the same ID never blocks a
// delete: references are checked within the caller's workspace.
func TestDeleteBarkDestinationIgnoresOtherWorkspacesGroups(t *testing.T) {
	f := newBarkFixture(t)
	created := f.create(t, "phone")
	if _, err := f.store.CreateNotifyGroup(f.ctx, "ws2", barkGroup("elsewhere", created.GetId())); err != nil {
		t.Fatalf("seed other workspace group: %v", err)
	}
	if _, err := f.svc.DeleteBarkDestination(f.ctx, connect.NewRequest(&agentsv1.DeleteBarkDestinationRequest{Id: created.GetId()})); err != nil {
		t.Fatalf("delete blocked by another workspace's group: %v", err)
	}
}

func emptyBarkCredential() barkrepo.Credential { return barkrepo.Credential{} }
