package application

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/repo/config/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestNotifyGroupServiceServer_ValidatesNotifyGroup(t *testing.T) {
	ctx := testCtx()

	tests := []struct {
		name  string
		group *agentsv1.NotifyGroup
	}{
		{
			name:  "missing group",
			group: nil,
		},
		{
			name:  "empty name",
			group: &agentsv1.NotifyGroup{},
		},
		{
			name: "empty target type",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
				}},
			},
		},
		{
			name: "telegram missing config",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_TELEGRAM,
				}},
			},
		},
		{
			name: "telegram missing chat",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled:  true,
					Type:     agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_TELEGRAM,
					Telegram: &agentsv1.TelegramNotifyTarget{BotToken: "token"},
				}},
			},
		},
		{
			name: "lark missing webhook",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_LARK_WEBHOOK,
					Lark:    &agentsv1.LarkNotifyTarget{},
				}},
			},
		},
		{
			name: "discord missing webhook",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK,
					Discord: &agentsv1.DiscordNotifyTarget{},
				}},
			},
		},
		{
			name: "bark missing config",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
				}},
			},
		},
		{
			name: "bark missing destination id",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
					Bark:    &agentsv1.BarkNotifyTarget{DestinationId: "  "},
				}},
			},
		},
		{
			name: "bark legacy inline device key",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
					Bark:    &agentsv1.BarkNotifyTarget{DestinationId: "d1", DeviceKey: "k"},
				}},
			},
		},
		{
			name: "bark legacy inline device key without destination",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
					Bark:    &agentsv1.BarkNotifyTarget{DeviceKey: "k"},
				}},
			},
		},
		{
			name: "bark legacy inline server url",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
					Bark:    &agentsv1.BarkNotifyTarget{DestinationId: "d1", ServerUrl: "https://example.com"},
				}},
			},
		},
		{
			name: "bark duplicate destination in one group",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{
					{Enabled: true, Type: agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK, Bark: &agentsv1.BarkNotifyTarget{DestinationId: "d1"}},
					{Enabled: true, Type: agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK, Bark: &agentsv1.BarkNotifyTarget{DestinationId: " d1 "}},
				},
			},
		},
		{
			name: "bark bad level",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
					Bark:    &agentsv1.BarkNotifyTarget{DestinationId: "d1", Level: "loud"},
				}},
			},
		},
		{
			name: "bark bad icon",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
					Bark:    &agentsv1.BarkNotifyTarget{DestinationId: "d1", Icon: "icon.png"},
				}},
			},
		},
		{
			name: "bark url without scheme",
			group: &agentsv1.NotifyGroup{
				Name: "ops",
				Targets: []*agentsv1.NotifyTarget{{
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
					Bark:    &agentsv1.BarkNotifyTarget{DestinationId: "d1", Url: "example.com/x"},
				}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := memory.New()
			svc := NewNotifyGroupServiceServer(store)
			_, err := svc.CreateNotifyGroup(ctx, connect.NewRequest(&agentsv1.CreateNotifyGroupRequest{NotifyGroup: tt.group}))
			if twerr, ok := err.(*connect.Error); !ok || twerr.Code() != connect.CodeInvalidArgument {
				t.Fatalf("expected validation error, got %v", err)
			}
			if _, err := store.GetNotifyGroup(ctx, wsTest, "ops"); !errors.Is(err, configrepo.ErrNotFound) {
				t.Fatalf("expected invalid group not to be persisted, got %v", err)
			}
		})
	}
}

func TestNotifyGroupServiceServer_AcceptsSupportedTargets(t *testing.T) {
	store := memory.New()
	svc := NewNotifyGroupServiceServer(store)

	_, err := svc.CreateNotifyGroup(testCtx(), connect.NewRequest(&agentsv1.CreateNotifyGroupRequest{
		NotifyGroup: &agentsv1.NotifyGroup{
			Name:    "ops",
			Enabled: true,
			Targets: []*agentsv1.NotifyTarget{
				{
					Name:    "telegram",
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_TELEGRAM,
					// A Telegram target now carries only a Destination ID
					// (issue #264); the raw bot token and chat ID are rejected.
					Telegram: &agentsv1.TelegramNotifyTarget{DestinationId: "dest-1"},
				},
				{
					Name:    "lark",
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_LARK_WEBHOOK,
					Lark:    &agentsv1.LarkNotifyTarget{WebhookUrl: "https://example.com/lark"},
				},
				{
					Name:    "discord",
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK,
					Discord: &agentsv1.DiscordNotifyTarget{
						WebhookUrl: "https://example.com/discord",
					},
				},
				{
					Name:    "bark",
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
					Bark: &agentsv1.BarkNotifyTarget{
						DestinationId: "bark-dest-1",
						Group:         "ops",
						Level:         "timeSensitive",
						Sound:         "minuet",
						Icon:          "https://example.com/icon.png",
						Url:           "myapp://open/alerts",
					},
				},
				{
					Name:    "bark minimal",
					Enabled: true,
					Type:    agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK,
					Bark:    &agentsv1.BarkNotifyTarget{DestinationId: "bark-dest-2"},
				},
			},
		},
	}))
	if err != nil {
		t.Fatalf("expected valid notify group to pass, got %v", err)
	}
}
