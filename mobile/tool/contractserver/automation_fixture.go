package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/notify"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	barkmemory "go.orx.me/apps/butter/internal/repo/bark/memory"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	runtimeautomation "go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
)

const (
	automationWorkspace      = "automation"
	automationAgentID        = "auto-agent"
	automationNotifyGroup    = "alerts"
	automationTelegramDestID = "auto-destination"
	automationTelegramChan   = "auto-channel"
	automationBarkDestID     = "contract-bark-destination"
	automationSeededManual   = "seeded-manual"
	automationCondFail       = "cond-fail"
	automationWebhookFail    = "webhook-fail"
	automationSeededDaily    = "seeded-daily"
	automationWaitingRunID   = "run-waiting"
)

// contractTelegramDelivery accepts every Telegram delivery; the contract only
// exercises the fixture's own destinations.
type contractTelegramDelivery struct{}

func (contractTelegramDelivery) SendToDestination(context.Context, string, string, string) error {
	return nil
}

// contractBarkDelivery accepts every Bark push, so the contract exercises the
// real Bark Destination service without reaching a Bark server.
type contractBarkDelivery struct{}

func (contractBarkDelivery) SendToDestination(context.Context, string, string, notify.Message, notify.BarkOverrides) error {
	return nil
}

type contractHTTPClient struct {
	mu       sync.Mutex
	statuses []int
}

func (c *contractHTTPClient) Do(_ *http.Request) (*http.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	status := http.StatusOK
	if len(c.statuses) > 0 {
		status = c.statuses[0]
		c.statuses = c.statuses[1:]
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader("ok")),
		Header:     make(http.Header),
	}, nil
}

type contractNotifier struct {
	mu    sync.Mutex
	calls int
}

func (n *contractNotifier) Send(context.Context, string, *agentsv1.NotifyTarget, notify.Message) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.calls++
	return nil
}

func registerAutomationFixture(
	ctx context.Context,
	r *gin.Engine,
	opts []connect.HandlerOption,
	agentRepo *configmemory.Store,
	runnerSvc *runner.Service,
	sessions *chatSessions,
	telegramRepo telegramrepo.Repository,
	limits quota.Source,
) error {
	if _, err := agentRepo.CreateAgent(ctx, automationWorkspace, &agentsv1.Agent{
		AgentId: automationAgentID, Name: "auto-agent", WorkspaceId: automationWorkspace,
		Config: &agentsv1.AgentConfig{Model: chatModel},
	}); err != nil {
		return err
	}

	if _, err := agentRepo.CreateNotifyGroup(ctx, automationWorkspace, &agentsv1.NotifyGroup{
		Name: automationNotifyGroup, WorkspaceId: automationWorkspace, Enabled: true,
		Targets: []*agentsv1.NotifyTarget{
			{
				Name: "lark", Enabled: true,
				Type: agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_LARK_WEBHOOK,
				Lark: &agentsv1.LarkNotifyTarget{WebhookUrl: "https://example.test/lark"},
			},
		},
	}); err != nil {
		return err
	}

	if _, err := telegramRepo.CreateChannel(ctx, automationWorkspace,
		&agentsv1.TelegramChannel{
			Id: automationTelegramChan, Key: "auto", Name: "auto", BotId: "999002",
		},
		telegramrepo.ChannelCredentials{BotToken: telegramrepo.Credential{Ciphertext: "unused", KeyID: "contract"}}); err != nil {
		return err
	}
	if _, err := telegramRepo.CreateDestination(ctx, automationWorkspace, &agentsv1.TelegramDestination{
		Id: automationTelegramDestID, Key: "auto-topic", ChannelId: automationTelegramChan, ChatId: "-10088",
		OutboundEnabled: true,
		Config:          &agentsv1.TelegramDestinationConfig{AgentId: automationAgentID},
	}); err != nil {
		return err
	}

	defRepo := runtimeautomation.NewMemoryDefinitionRepo()
	defRepo.SetLimits(limits)
	runRepo := runtimeautomation.NewMemoryRunRepo()
	stepRepo := runtimeautomation.NewMemoryStepRunRepo()

	httpClient := &contractHTTPClient{statuses: []int{http.StatusOK, http.StatusInternalServerError}}
	notifier := &contractNotifier{}

	engine := runtimeautomation.NewEngine(defRepo, runRepo, stepRepo, runtimeautomation.EngineOptions{
		Runner:          runnerSvc,
		NotifyGroupRepo: agentRepo,
		Notifier:        notifier,
		HTTPClient:      httpClient,
		Context:         ctx,
	})

	// A confirmed reply to a paused run's session finishes the run.
	runnerSvc.AddTurnListener(engine.HandleTurn)

	sched, err := runtimeautomation.NewScheduler(ctx, defRepo, engine)
	if err != nil {
		return err
	}
	sched.Start()

	autoSvc := application.NewAutomationServiceServer()
	autoSvc.SetRepos(defRepo, runRepo, stepRepo)
	autoSvc.SetEngine(engine)
	autoSvc.SetScheduler(sched)
	autoSvc.SetAgentValidator(runnerSvc)
	autoSvc.SetTelegramRepo(telegramRepo)
	engine.SetTelegramDelivery(contractTelegramDelivery{})

	manual := &agentsv1.Automation{
		Name: automationSeededManual, Enabled: true, WorkspaceId: automationWorkspace,
		Trigger: &agentsv1.AutomationTrigger{
			Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL,
		},
		Steps: []*agentsv1.AutomationStep{
			{
				Name: "hook", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK,
				CallWebhook: &agentsv1.AutomationCallWebhookStep{
					Url: "https://contract.test/hook", Method: http.MethodPost, PayloadJson: `{"ok":true}`,
				},
			},
			{
				Name: "notify", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP,
				SendNotifyGroup: &agentsv1.AutomationSendNotifyGroupStep{
					NotifyGroupName: automationNotifyGroup, Title: "done", Message: "ok",
				},
			},
		},
	}
	if err := defRepo.Create(ctx, manual); err != nil {
		return err
	}

	condFail := &agentsv1.Automation{
		Name: automationCondFail, Enabled: true, WorkspaceId: automationWorkspace,
		Trigger: &agentsv1.AutomationTrigger{
			Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL,
		},
		Conditions: []*agentsv1.AutomationCondition{
			{
				Selector: "payload.kind", Operator: agentsv1.AutomationConditionOperator_AUTOMATION_CONDITION_OPERATOR_EQUALS,
				Value: "incident",
			},
		},
		Steps: []*agentsv1.AutomationStep{
			{
				Name: "hook", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK,
				CallWebhook: &agentsv1.AutomationCallWebhookStep{Url: "https://contract.test/skip"},
			},
		},
	}
	if err := defRepo.Create(ctx, condFail); err != nil {
		return err
	}

	webhookFail := &agentsv1.Automation{
		Name: automationWebhookFail, Enabled: true, WorkspaceId: automationWorkspace,
		Trigger: &agentsv1.AutomationTrigger{
			Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL,
		},
		Steps: []*agentsv1.AutomationStep{
			{
				Name: "hook", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK,
				CallWebhook: &agentsv1.AutomationCallWebhookStep{Url: "https://contract.test/fail"},
			},
		},
	}
	if err := defRepo.Create(ctx, webhookFail); err != nil {
		return err
	}

	// A scheduled single-agent job, the shape the simple form creates.
	if err := defRepo.Create(ctx, &agentsv1.Automation{
		Name: automationSeededDaily, Enabled: true, WorkspaceId: automationWorkspace,
		Trigger: &agentsv1.AutomationTrigger{
			Type:     agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
			Schedule: &agentsv1.AutomationScheduleTrigger{Schedule: "@daily", Timezone: "UTC"},
		},
		Steps: []*agentsv1.AutomationStep{{
			Name: "run", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT,
			InvokeAgent: &agentsv1.AutomationInvokeAgentStep{AgentId: automationAgentID, Input: "daily ping"},
		}},
		Delivery: &agentsv1.AutomationDelivery{Type: agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_LOG},
	}); err != nil {
		return err
	}

	// A run paused for human input. Its session id carries the automation:
	// prefix so a confirmed reply finishes the run.
	appName := "automation:" + automationSeededDaily
	userID := "automation:" + automationWorkspace
	sessionID := "automation:" + automationWaitingRunID
	if err := createSessionWithEvents(ctx, sessions, automationWorkspace, appName, userID, sessionID, "waiting"); err != nil {
		return err
	}
	if err := runRepo.Save(ctx, &agentsv1.AutomationRun{
		Id: automationWaitingRunID, WorkspaceId: automationWorkspace, AutomationName: automationSeededDaily,
		Status:         agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT,
		TriggerType:    agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL,
		AgentName:      "auto-agent",
		AgentId:        automationAgentID,
		StartedAt:      timestamppb.Now(),
		SessionAppName: appName, SessionUserId: userID, SessionId: sessionID,
	}); err != nil {
		return err
	}

	notifySvc := application.NewNotifyGroupServiceServer(agentRepo)
	notifySvc.SetTelegramRepo(telegramRepo)

	// Bark Destinations: the production service over in-memory storage, with the
	// same reference guard and write-time resolution as the server.
	barkRepo := barkmemory.New()
	barkSvc := application.NewBarkDestinationServiceServer(barkRepo)
	barkKeyring := secretbox.NewKeyring(cryptokeymemory.New())
	barkSvc.SetKeyring(barkKeyring)
	barkCipher, barkKeyID, err := barkKeyring.Encrypt(ctx, []byte("contract-device-key"))
	if err != nil {
		return err
	}
	if _, err := barkRepo.Create(ctx, automationWorkspace, &agentsv1.BarkDestination{
		Id: automationBarkDestID, Key: "phone", Name: "Phone", OutboundEnabled: true,
	}, barkrepo.Credential{Ciphertext: barkCipher, KeyID: barkKeyID}); err != nil {
		return err
	}
	barkSvc.SetSender(contractBarkDelivery{})
	barkSvc.SetNotifyGroupRepo(agentRepo)
	notifySvc.SetBarkRepo(barkRepo)
	barkPath, barkHandler := agentsv1connect.NewBarkDestinationServiceHandler(barkSvc, opts...)
	r.Any("/api"+barkPath+"*path", gin.WrapH(http.StripPrefix("/api", barkHandler)))
	notifyPath, notifyHandler := agentsv1connect.NewNotifyGroupServiceHandler(notifySvc, opts...)
	r.Any("/api"+notifyPath+"*path", gin.WrapH(http.StripPrefix("/api", notifyHandler)))

	autoPath, autoHandler := agentsv1connect.NewAutomationServiceHandler(autoSvc, opts...)
	r.Any("/api"+autoPath+"*path", gin.WrapH(http.StripPrefix("/api", autoHandler)))

	return nil
}

func init() {
	registerFixtureWorkspaces(
		fixtureWorkspace{ID: automationWorkspace, Owner: true, NoSeedAgent: true},
	)
}
