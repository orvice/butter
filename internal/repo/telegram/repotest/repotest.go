// Package repotest is a conformance suite for telegram.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Run executes the conformance suite; factory returns a fresh, empty repository.
func Run(t *testing.T, factory func(t *testing.T) telegramrepo.Repository) {
	for _, tc := range []struct {
		name string
		test func(*testing.T, telegramrepo.Repository)
	}{
		{"CreateChannelStampsRevisionAndCredentialState", testCreateChannelStampsRevisionAndCredentialState},
		{"CreateChannelStoresWebhookSecretAtomically", testCreateChannelStoresWebhookSecretAtomically},
		{"SetWebhookSecretIfAbsentNeverOverwrites", testSetWebhookSecretIfAbsentNeverOverwrites},
		{"ChannelReadsNeverExposeCredentials", testChannelReadsNeverExposeCredentials},
		{"ChannelKeyIsUniquePerWorkspace", testChannelKeyIsUniquePerWorkspace},
		{"BotIDIsUniqueAcrossWorkspaces", testBotIDIsUniqueAcrossWorkspaces},
		{"UpdateChannelRequiresTheExpectedRevision", testUpdateChannelRequiresTheExpectedRevision},
		{"UpdateChannelPreservesImmutableFields", testUpdateChannelPreservesImmutableFields},
		{"RotateChannelCredentialIsAtomicWithTheRevision", testRotateChannelCredentialIsAtomicWithTheRevision},
		{"DeleteChannelIsBlockedWhileADestinationReferencesIt", testDeleteChannelIsBlockedWhileADestinationReferencesIt},
		{"DestinationAddressIsUnique", testDestinationAddressIsUnique},
		{"NonTopicAddressIsDistinctFromTopicAddresses", testNonTopicAddressIsDistinctFromTopicAddresses},
		{"UpdateDestinationPreservesTheAddress", testUpdateDestinationPreservesTheAddress},
		{"WorkspaceIsolation", testWorkspaceIsolation},
		{"ChannelsRoundTrip", testChannelsRoundTrip},
		{"DestinationsRoundTrip", testDestinationsRoundTrip},
		{"ListsAreInKeyOrder", testListsAreInKeyOrder},
		{"ClearedCredentials", testClearedCredentials},
		{"ADestinationNeedsItsChannel", testADestinationNeedsItsChannel},
		{"DestinationsAreGuardedByRevision", testDestinationsAreGuardedByRevision},
		{"ScopesAndMissing", testScopesAndMissing},
	} {
		t.Run(tc.name, func(t *testing.T) { tc.test(t, factory(t)) })
	}
}

func newChannel(id, key, botID string) *agentsv1.TelegramChannel {
	return &agentsv1.TelegramChannel{Id: id, Key: key, Name: key, BotId: botID}
}

func newDestination(id, key, channelID, chatID, threadID string) *agentsv1.TelegramDestination {
	return &agentsv1.TelegramDestination{
		Id: id, Key: key, ChannelId: channelID, ChatId: chatID, MessageThreadId: threadID,
	}
}

func seedChannel(t *testing.T, store telegramrepo.Repository, workspaceID, id, key, botID string) *agentsv1.TelegramChannel {
	t.Helper()
	created, err := store.CreateChannel(t.Context(), workspaceID, newChannel(id, key, botID),
		telegramrepo.ChannelCredentials{
			BotToken: telegramrepo.Credential{Ciphertext: "cipher-" + id, KeyID: "key-1"},
		})
	if err != nil {
		t.Fatalf("CreateChannel(%s): %v", id, err)
	}
	return created
}

func testCreateChannelStampsRevisionAndCredentialState(t *testing.T, store telegramrepo.Repository) {
	created := seedChannel(t, store, "ws", "ch-1", "main-bot", "42")

	if created.GetRevision() != 1 {
		t.Errorf("revision = %d, want 1", created.GetRevision())
	}
	if created.GetCredentialState() == agentsv1.TelegramCredentialState_TELEGRAM_CREDENTIAL_STATE_MISSING {
		t.Error("expected a stored credential to be reported as present")
	}
	if created.GetCredentialUpdatedAt() == nil {
		t.Error("expected credential_updated_at to be stamped")
	}
	if created.GetWorkspaceId() != "ws" {
		t.Errorf("workspace_id = %q", created.GetWorkspaceId())
	}
}

func testCreateChannelStoresWebhookSecretAtomically(t *testing.T, store telegramrepo.Repository) {
	created, err := store.CreateChannel(t.Context(), "ws", newChannel("ch-1", "main-bot", "42"),
		telegramrepo.ChannelCredentials{
			BotToken:      telegramrepo.Credential{Ciphertext: "token-cipher", KeyID: "key-1"},
			WebhookSecret: telegramrepo.Credential{Ciphertext: "secret-cipher", KeyID: "key-1"},
		})
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	if !created.GetWebhookSecretSet() {
		t.Fatal("created Webhook Channel does not report its stored secret")
	}
	secret, err := store.GetWebhookSecret(t.Context(), "ws", created.GetId())
	if err != nil {
		t.Fatalf("GetWebhookSecret: %v", err)
	}
	if secret.Ciphertext != "secret-cipher" || secret.KeyID != "key-1" {
		t.Fatalf("secret = %+v", secret)
	}
}

func testSetWebhookSecretIfAbsentNeverOverwrites(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main-bot", "42")

	first := telegramrepo.Credential{Ciphertext: "first", KeyID: "key-1"}
	stored, err := store.SetWebhookSecretIfAbsent(t.Context(), "ws", "ch-1", first)
	if err != nil {
		t.Fatalf("first SetWebhookSecretIfAbsent: %v", err)
	}
	if !stored {
		t.Fatal("first secret was not stored")
	}
	stored, err = store.SetWebhookSecretIfAbsent(t.Context(), "ws", "ch-1",
		telegramrepo.Credential{Ciphertext: "second", KeyID: "key-2"})
	if err != nil {
		t.Fatalf("second SetWebhookSecretIfAbsent: %v", err)
	}
	if stored {
		t.Fatal("second secret overwrote the first")
	}
	got, err := store.GetWebhookSecret(t.Context(), "ws", "ch-1")
	if err != nil {
		t.Fatalf("GetWebhookSecret: %v", err)
	}
	if got != first {
		t.Fatalf("secret = %+v, want %+v", got, first)
	}
}

// A Channel read must never carry credential material, and a Channel with no
// stored token must report MISSING regardless of what the spec said.
func testChannelReadsNeverExposeCredentials(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main-bot", "42")

	if err := store.SetChannelCredential(t.Context(), "ws", "ch-1", telegramrepo.Credential{}); err != nil {
		t.Fatalf("SetChannelCredential(clear): %v", err)
	}
	got, err := store.GetChannel(t.Context(), "ws", "ch-1")
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if got.GetCredentialState() != agentsv1.TelegramCredentialState_TELEGRAM_CREDENTIAL_STATE_MISSING {
		t.Errorf("credential_state = %v, want MISSING", got.GetCredentialState())
	}
	if got.GetCredentialUpdatedAt() != nil {
		t.Error("expected credential_updated_at to be cleared")
	}
	if _, err := store.GetChannelCredential(t.Context(), "ws", "ch-1"); !errors.Is(err, telegramrepo.ErrNoCredential) {
		t.Errorf("err = %v, want ErrNoCredential", err)
	}
}

func testChannelKeyIsUniquePerWorkspace(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main-bot", "42")

	_, err := store.CreateChannel(t.Context(), "ws", newChannel("ch-2", "main-bot", "43"), telegramrepo.ChannelCredentials{})
	if !errors.Is(err, telegramrepo.ErrKeyExists) {
		t.Fatalf("err = %v, want ErrKeyExists", err)
	}
	// The same key in another workspace is fine — keys are workspace-scoped.
	if _, err := store.CreateChannel(t.Context(), "other", newChannel("ch-3", "main-bot", "44"), telegramrepo.ChannelCredentials{}); err != nil {
		t.Fatalf("CreateChannel in other workspace: %v", err)
	}
}

// Bot IDs are global, not workspace-scoped: two Channels on one Bot would
// both consume its updates.
func testBotIDIsUniqueAcrossWorkspaces(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main-bot", "42")

	_, err := store.CreateChannel(t.Context(), "other", newChannel("ch-2", "other-bot", "42"), telegramrepo.ChannelCredentials{})
	if !errors.Is(err, telegramrepo.ErrBotExists) {
		t.Fatalf("err = %v, want ErrBotExists", err)
	}
}

func testUpdateChannelRequiresTheExpectedRevision(t *testing.T, store telegramrepo.Repository) {
	created := seedChannel(t, store, "ws", "ch-1", "main-bot", "42")

	created.Name = "Renamed"
	updated, err := store.UpdateChannel(t.Context(), "ws", created, 1)
	if err != nil {
		t.Fatalf("UpdateChannel: %v", err)
	}
	if updated.GetRevision() != 2 {
		t.Errorf("revision = %d, want 2", updated.GetRevision())
	}

	// Replaying the stale revision must not overwrite the newer state.
	stale := newChannel("ch-1", "main-bot", "42")
	stale.Name = "Clobbered"
	if _, err := store.UpdateChannel(t.Context(), "ws", stale, 1); !errors.Is(err, telegramrepo.ErrRevisionConflict) {
		t.Fatalf("err = %v, want ErrRevisionConflict", err)
	}
	current, err := store.GetChannel(t.Context(), "ws", "ch-1")
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if current.GetName() != "Renamed" {
		t.Errorf("name = %q, want the value from the winning write", current.GetName())
	}
}

func testUpdateChannelPreservesImmutableFields(t *testing.T, store telegramrepo.Repository) {
	created := seedChannel(t, store, "ws", "ch-1", "main-bot", "42")

	created.Key = "hijacked"
	created.BotId = "999"
	updated, err := store.UpdateChannel(t.Context(), "ws", created, 1)
	if err != nil {
		t.Fatalf("UpdateChannel: %v", err)
	}
	if updated.GetKey() != "main-bot" {
		t.Errorf("key = %q, want the stored key", updated.GetKey())
	}
	if updated.GetBotId() != "42" {
		t.Errorf("bot_id = %q, want the stored bot id", updated.GetBotId())
	}
}

func testRotateChannelCredentialIsAtomicWithTheRevision(t *testing.T, store telegramrepo.Repository) {
	created := seedChannel(t, store, "ws", "ch-1", "main-bot", "42")
	before, err := store.GetChannelCredential(t.Context(), "ws", "ch-1")
	if err != nil {
		t.Fatalf("GetChannelCredential: %v", err)
	}

	created.BotUsername = "renamed"
	if _, err := store.RotateChannelCredential(t.Context(), "ws", created,
		telegramrepo.Credential{Ciphertext: "new-cipher", KeyID: "key-2"}, 0); !errors.Is(err, telegramrepo.ErrRevisionConflict) {
		t.Fatalf("err = %v, want ErrRevisionConflict", err)
	}
	after, err := store.GetChannelCredential(t.Context(), "ws", "ch-1")
	if err != nil {
		t.Fatalf("GetChannelCredential after conflict: %v", err)
	}
	if after != before {
		t.Fatalf("credential changed after failed rotation: before=%+v after=%+v", before, after)
	}
	current, err := store.GetChannel(t.Context(), "ws", "ch-1")
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if current.GetBotUsername() == "renamed" {
		t.Fatal("channel metadata changed after failed rotation")
	}
}

func testDeleteChannelIsBlockedWhileADestinationReferencesIt(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main-bot", "42")
	if _, err := store.CreateDestination(t.Context(), "ws", newDestination("d-1", "ops", "ch-1", "-100", "")); err != nil {
		t.Fatalf("CreateDestination: %v", err)
	}

	if err := store.DeleteChannel(t.Context(), "ws", "ch-1"); !errors.Is(err, telegramrepo.ErrChannelInUse) {
		t.Fatalf("err = %v, want ErrChannelInUse", err)
	}
	if err := store.DeleteDestination(t.Context(), "ws", "d-1"); err != nil {
		t.Fatalf("DeleteDestination: %v", err)
	}
	if err := store.DeleteChannel(t.Context(), "ws", "ch-1"); err != nil {
		t.Fatalf("DeleteChannel after removing the reference: %v", err)
	}
}

// One inbound update must never match two Destinations, so the exact
// (channel, chat, thread) address is unique.
func testDestinationAddressIsUnique(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main-bot", "42")
	if _, err := store.CreateDestination(t.Context(), "ws", newDestination("d-1", "ops", "ch-1", "-100", "7")); err != nil {
		t.Fatalf("CreateDestination: %v", err)
	}

	_, err := store.CreateDestination(t.Context(), "ws", newDestination("d-2", "ops-dup", "ch-1", "-100", "7"))
	if !errors.Is(err, telegramrepo.ErrAddressExists) {
		t.Fatalf("err = %v, want ErrAddressExists", err)
	}
}

// An absent thread ID is a distinct address from any real thread, not a
// wildcard over the group.
func testNonTopicAddressIsDistinctFromTopicAddresses(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main-bot", "42")
	if _, err := store.CreateDestination(t.Context(), "ws", newDestination("d-1", "general", "ch-1", "-100", "")); err != nil {
		t.Fatalf("CreateDestination(general): %v", err)
	}
	if _, err := store.CreateDestination(t.Context(), "ws", newDestination("d-2", "topic", "ch-1", "-100", "7")); err != nil {
		t.Fatalf("CreateDestination(topic): %v", err)
	}

	general, err := store.FindDestinationByAddress(t.Context(), "ch-1", "-100", "")
	if err != nil {
		t.Fatalf("FindDestinationByAddress(general): %v", err)
	}
	if general.GetId() != "d-1" {
		t.Errorf("general resolved to %q", general.GetId())
	}
	topic, err := store.FindDestinationByAddress(t.Context(), "ch-1", "-100", "7")
	if err != nil {
		t.Fatalf("FindDestinationByAddress(topic): %v", err)
	}
	if topic.GetId() != "d-2" {
		t.Errorf("topic resolved to %q", topic.GetId())
	}
	if _, err := store.FindDestinationByAddress(t.Context(), "ch-1", "-100", "9"); !errors.Is(err, telegramrepo.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound for an unconfigured topic", err)
	}
}

func testUpdateDestinationPreservesTheAddress(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main-bot", "42")
	created, err := store.CreateDestination(t.Context(), "ws", newDestination("d-1", "ops", "ch-1", "-100", "7"))
	if err != nil {
		t.Fatalf("CreateDestination: %v", err)
	}

	created.ChatId = "-200"
	created.MessageThreadId = "9"
	created.Name = "Renamed"
	updated, err := store.UpdateDestination(t.Context(), "ws", created, 1)
	if err != nil {
		t.Fatalf("UpdateDestination: %v", err)
	}
	if updated.GetChatId() != "-100" || updated.GetMessageThreadId() != "7" {
		t.Errorf("address changed to chat %q thread %q", updated.GetChatId(), updated.GetMessageThreadId())
	}
	if updated.GetName() != "Renamed" {
		t.Errorf("name = %q, want the updated value", updated.GetName())
	}
}

func testWorkspaceIsolation(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main-bot", "42")

	if _, err := store.GetChannel(t.Context(), "other", "ch-1"); !errors.Is(err, telegramrepo.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound across workspaces", err)
	}
	// The receive path has no workspace context, so an unscoped lookup must
	// still resolve.
	if _, err := store.FindChannel(t.Context(), "ch-1"); err != nil {
		t.Fatalf("FindChannel: %v", err)
	}
}

func testChannelsRoundTrip(t *testing.T, store telegramrepo.Repository) {
	in := &agentsv1.TelegramChannel{
		Id: "ch-1", Key: "main", Name: "主机器人", BotId: "42", BotUsername: "bot", InboundEnabled: true,
		ReceiveMode:     agentsv1.TelegramReceiveMode_TELEGRAM_RECEIVE_MODE_LONG_POLLING,
		CredentialState: agentsv1.TelegramCredentialState_TELEGRAM_CREDENTIAL_STATE_VALID,
	}
	created, err := store.CreateChannel(t.Context(), "ws", in, telegramrepo.ChannelCredentials{BotToken: telegramrepo.Credential{Ciphertext: "c", KeyID: "k"}})
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	want := proto.Clone(in).(*agentsv1.TelegramChannel)
	want.WorkspaceId, want.Revision = "ws", 1
	want.CreatedAt, want.UpdatedAt, want.CredentialUpdatedAt = created.GetCreatedAt(), created.GetUpdatedAt(), created.GetCredentialUpdatedAt()
	if created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil || !proto.Equal(created, want) {
		t.Errorf("CreateChannel = %v, want %v", created, want)
	}
	change := &agentsv1.TelegramChannel{Id: "ch-1", Name: "renamed", CredentialState: agentsv1.TelegramCredentialState_TELEGRAM_CREDENTIAL_STATE_INVALID}
	updated, err := store.UpdateChannel(t.Context(), "ws", change, 1)
	if err != nil {
		t.Fatalf("UpdateChannel: %v", err)
	}
	want = proto.Clone(change).(*agentsv1.TelegramChannel)
	want.WorkspaceId, want.Key, want.BotId, want.Revision = "ws", "main", "42", 2
	want.CreatedAt, want.UpdatedAt, want.CredentialUpdatedAt = created.GetCreatedAt(), updated.GetUpdatedAt(), updated.GetCredentialUpdatedAt()
	if updated.GetUpdatedAt() == nil || updated.GetCredentialUpdatedAt() == nil || !proto.Equal(updated, want) {
		t.Errorf("UpdateChannel = %v, want %v", updated, want)
	}
	rotated, err := store.RotateChannelCredential(t.Context(), "ws", change, telegramrepo.Credential{Ciphertext: "c2", KeyID: "k2"}, 2)
	if err != nil || rotated.GetRevision() != 3 {
		t.Fatalf("RotateChannelCredential = %v, %v", rotated, err)
	}
	if got, err := store.GetChannelCredential(t.Context(), "ws", "ch-1"); err != nil || got != (telegramrepo.Credential{Ciphertext: "c2", KeyID: "k2"}) {
		t.Errorf("GetChannelCredential = %v, %v", got, err)
	}
	if got, err := store.FindChannel(t.Context(), "ch-1"); err != nil || !proto.Equal(got.GetCreatedAt(), created.GetCreatedAt()) || got.GetName() != "renamed" {
		t.Errorf("FindChannel = %v, %v", got, err)
	}
}

func testDestinationsRoundTrip(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main", "42")
	in := &agentsv1.TelegramDestination{
		Id: "d-1", Key: "ops", Name: "运维", ChannelId: "ch-1", ChatId: "-100", MessageThreadId: "7", InboundEnabled: true,
		Config: &agentsv1.TelegramDestinationConfig{AllowedUserIds: []string{"1", "2"}},
	}
	created, err := store.CreateDestination(t.Context(), "ws", in)
	if err != nil {
		t.Fatalf("CreateDestination: %v", err)
	}
	want := proto.Clone(in).(*agentsv1.TelegramDestination)
	want.WorkspaceId, want.Revision, want.CreatedAt, want.UpdatedAt = "ws", 1, created.GetCreatedAt(), created.GetUpdatedAt()
	if created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil || !proto.Equal(created, want) {
		t.Errorf("CreateDestination = %v, want %v", created, want)
	}
	updated, err := store.UpdateDestination(t.Context(), "ws", &agentsv1.TelegramDestination{Id: "d-1", Name: "renamed"}, 1)
	if err != nil {
		t.Fatalf("UpdateDestination: %v", err)
	}
	want.Name, want.InboundEnabled, want.Config, want.Revision, want.UpdatedAt = "renamed", false, nil, 2, updated.GetUpdatedAt()
	if !proto.Equal(updated, want) {
		t.Errorf("UpdateDestination = %v, want %v", updated, want)
	}
	if got, err := store.GetDestination(t.Context(), "ws", "d-1"); err != nil || !proto.Equal(got, updated) {
		t.Errorf("GetDestination = %v, %v, want %v", got, err, updated)
	}
}

func testListsAreInKeyOrder(t *testing.T, store telegramrepo.Repository) {
	for i, c := range [][3]string{{"ws", "c-3", "b"}, {"ws", "c-1", "a"}, {"ws-2", "c-2", "b"}, {"ws", "c-4", "B"}} {
		seedChannel(t, store, c[0], c[1], c[2], fmt.Sprint(i))
		if _, err := store.CreateDestination(t.Context(), c[0], newDestination("d"+c[1], c[2], c[1], "-1", "")); err != nil {
			t.Fatalf("CreateDestination: %v", err)
		}
	}
	channels := func(items []*agentsv1.TelegramChannel, err error) (ids []string) {
		if err != nil {
			t.Errorf("list channels: %v", err)
		}
		for _, item := range items {
			ids = append(ids, item.GetId())
		}
		return ids
	}
	destinations := func(items []*agentsv1.TelegramDestination, err error) (ids []string) {
		if err != nil {
			t.Errorf("list destinations: %v", err)
		}
		for _, item := range items {
			ids = append(ids, item.GetId())
		}
		return ids
	}
	for what, lists := range map[string][2][]string{
		"channels of a workspace":     {channels(store.ListChannels(t.Context(), "ws")), {"c-4", "c-1", "c-3"}},
		"channels":                    {channels(store.ListChannelsAcrossWorkspaces(t.Context())), {"c-4", "c-1", "c-2", "c-3"}},
		"destinations of a workspace": {destinations(store.ListDestinations(t.Context(), "ws", "")), {"dc-4", "dc-1", "dc-3"}},
		"destinations of a channel":   {destinations(store.ListDestinations(t.Context(), "ws", "c-3")), {"dc-3"}},
		"another workspace's channel": {destinations(store.ListDestinations(t.Context(), "ws", "c-2")), nil},
		"destinations":                {destinations(store.ListDestinationsAcrossWorkspaces(t.Context())), {"dc-4", "dc-1", "dc-2", "dc-3"}},
	} {
		if !slices.Equal(lists[0], lists[1]) {
			t.Errorf("%s = %q, want %q", what, lists[0], lists[1])
		}
	}
}

func testClearedCredentials(t *testing.T, store telegramrepo.Repository) {
	created := seedChannel(t, store, "ws", "ch-1", "main", "42")
	secret := telegramrepo.Credential{Ciphertext: "s", KeyID: "k"}
	if _, err := store.GetWebhookSecret(t.Context(), "ws", "ch-1"); !errors.Is(err, telegramrepo.ErrNoCredential) {
		t.Errorf("GetWebhookSecret before it is set: %v, want ErrNoCredential", err)
	}
	if err := store.SetWebhookSecret(t.Context(), "ws", "ch-1", secret); err != nil {
		t.Fatalf("SetWebhookSecret: %v", err)
	}
	if ch, err := store.UpdateChannel(t.Context(), "ws", created, 1); err != nil || !ch.GetWebhookSecretSet() || ch.GetCredentialUpdatedAt() == nil {
		t.Errorf("UpdateChannel dropped a secret: %v, %v", ch, err)
	}
	if err := store.SetWebhookSecret(t.Context(), "ws", "ch-1", telegramrepo.Credential{}); err != nil {
		t.Fatalf("SetWebhookSecret(clear): %v", err)
	}
	if ch, err := store.GetChannel(t.Context(), "ws", "ch-1"); err != nil || ch.GetWebhookSecretSet() || ch.GetCredentialUpdatedAt() == nil {
		t.Errorf("after clearing the webhook secret: %v, %v", ch, err)
	}
	if stored, err := store.SetWebhookSecretIfAbsent(t.Context(), "ws", "ch-1", secret); err != nil || !stored {
		t.Errorf("SetWebhookSecretIfAbsent after clearing = %v, %v", stored, err)
	}
	ch, err := store.RotateChannelCredential(t.Context(), "ws", created, telegramrepo.Credential{}, 2)
	if err != nil || ch.GetCredentialUpdatedAt() != nil || ch.GetCredentialState() != agentsv1.TelegramCredentialState_TELEGRAM_CREDENTIAL_STATE_MISSING || !ch.GetWebhookSecretSet() {
		t.Errorf("rotating to no credential: %v, %v", ch, err)
	}
}

func testADestinationNeedsItsChannel(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main", "42")
	for ws, channel := range map[string]string{"ws": "none", "ws-2": "ch-1"} {
		if _, err := store.CreateDestination(t.Context(), ws, newDestination("d-1", "ops", channel, "-1", "")); !errors.Is(err, telegramrepo.ErrNotFound) {
			t.Errorf("CreateDestination in %s on channel %s: %v, want ErrNotFound", ws, channel, err)
		}
	}
}

func testDestinationsAreGuardedByRevision(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main", "42")
	dest, err := store.CreateDestination(t.Context(), "ws", newDestination("d-1", "ops", "ch-1", "-1", ""))
	if err != nil {
		t.Fatalf("CreateDestination: %v", err)
	}
	if _, err := store.CreateDestination(t.Context(), "ws", newDestination("d-2", "ops", "ch-1", "-2", "")); !errors.Is(err, telegramrepo.ErrKeyExists) {
		t.Errorf("a second destination with that key: %v, want ErrKeyExists", err)
	}
	const writers = 6
	var wg sync.WaitGroup
	results := make([]error, writers)
	for i := range writers {
		wg.Go(func() { _, results[i] = store.UpdateDestination(t.Context(), "ws", dest, 1) })
	}
	wg.Wait()
	won := 0
	for _, err := range results {
		if err == nil {
			won++
		} else if !errors.Is(err, telegramrepo.ErrRevisionConflict) {
			t.Errorf("UpdateDestination: %v, want ErrRevisionConflict", err)
		}
	}
	if won != 1 {
		t.Errorf("%d updates of revision 1 succeeded", won)
	}
}

func testScopesAndMissing(t *testing.T, store telegramrepo.Repository) {
	seedChannel(t, store, "ws", "ch-1", "main", "42")
	ch, err := store.GetChannel(t.Context(), "ws", "ch-1") // in the precision it is stored in
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	dest, err := store.CreateDestination(t.Context(), "ws", newDestination("d-1", "ops", "ch-1", "-1", ""))
	if err != nil {
		t.Fatalf("CreateDestination: %v", err)
	}
	ctx, cred := t.Context(), telegramrepo.Credential{Ciphertext: "x", KeyID: "k"}
	calls := map[string]func(ws string) error{
		"GetChannel":               func(ws string) error { _, err := store.GetChannel(ctx, ws, "ch-1"); return err },
		"UpdateChannel":            func(ws string) error { _, err := store.UpdateChannel(ctx, ws, ch, 1); return err },
		"RotateChannelCredential":  func(ws string) error { _, err := store.RotateChannelCredential(ctx, ws, ch, cred, 1); return err },
		"DeleteChannel":            func(ws string) error { return store.DeleteChannel(ctx, ws, "ch-1") },
		"SetChannelCredential":     func(ws string) error { return store.SetChannelCredential(ctx, ws, "ch-1", cred) },
		"GetChannelCredential":     func(ws string) error { _, err := store.GetChannelCredential(ctx, ws, "ch-1"); return err },
		"SetWebhookSecret":         func(ws string) error { return store.SetWebhookSecret(ctx, ws, "ch-1", cred) },
		"SetWebhookSecretIfAbsent": func(ws string) error { _, err := store.SetWebhookSecretIfAbsent(ctx, ws, "ch-1", cred); return err },
		"GetWebhookSecret":         func(ws string) error { _, err := store.GetWebhookSecret(ctx, ws, "ch-1"); return err },
		"GetDestination":           func(ws string) error { _, err := store.GetDestination(ctx, ws, "d-1"); return err },
		"UpdateDestination":        func(ws string) error { _, err := store.UpdateDestination(ctx, ws, dest, 1); return err },
		"DeleteDestination":        func(ws string) error { return store.DeleteDestination(ctx, ws, "d-1") },
	}
	for name, call := range calls {
		if err := call("ws-2"); !errors.Is(err, telegramrepo.ErrNotFound) {
			t.Errorf("%s from another workspace: %v, want ErrNotFound", name, err)
		}
	}
	if got, err := store.GetChannel(ctx, "ws", "ch-1"); err != nil || !proto.Equal(got, ch) {
		t.Errorf("the channel changed to %v, %v", got, err)
	}
	if got, err := store.GetDestination(ctx, "ws", "d-1"); err != nil || !proto.Equal(got, dest) {
		t.Errorf("the destination changed to %v, %v", got, err)
	}
	if _, err := store.FindChannel(ctx, "none"); !errors.Is(err, telegramrepo.ErrNotFound) {
		t.Errorf("FindChannel: %v, want ErrNotFound", err)
	}
}
