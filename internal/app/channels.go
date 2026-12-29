package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"google.golang.org/adk/v2/plugin"

	internalagent "go.orx.me/apps/butter/internal/agent"
	systemagent "go.orx.me/apps/butter/internal/agent/system"
	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/auth/provider"
	"go.orx.me/apps/butter/internal/channel"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/mcpoauth"
	"go.orx.me/apps/butter/internal/planeapi"
	"go.orx.me/apps/butter/internal/redislease"
	agentcontentrepo "go.orx.me/apps/butter/internal/repo/agentcontent"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	"go.orx.me/apps/butter/internal/repo/auth"
	authredis "go.orx.me/apps/butter/internal/repo/auth/redis"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	butterboxrepo "go.orx.me/apps/butter/internal/repo/butterbox"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	cryptokeyrepo "go.orx.me/apps/butter/internal/repo/cryptokey"
	githostrepo "go.orx.me/apps/butter/internal/repo/githost"
	"go.orx.me/apps/butter/internal/repo/inputpart"
	"go.orx.me/apps/butter/internal/repo/invocation"
	linearrepo "go.orx.me/apps/butter/internal/repo/linear"
	linearprocessingrepo "go.orx.me/apps/butter/internal/repo/linearprocessing"
	linearsettingrepo "go.orx.me/apps/butter/internal/repo/linearsetting"
	linearstaterepo "go.orx.me/apps/butter/internal/repo/linearstate"
	mcpoauthrepo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	memoryconfigrepo "go.orx.me/apps/butter/internal/repo/memoryconfig"
	"go.orx.me/apps/butter/internal/repo/oauthhandoff"
	"go.orx.me/apps/butter/internal/repo/oauthstate"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	planeinstallationrepo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	planeprocessingrepo "go.orx.me/apps/butter/internal/repo/planeprocessing"
	planesettingrepo "go.orx.me/apps/butter/internal/repo/planesetting"
	planestaterepo "go.orx.me/apps/butter/internal/repo/planestate"
	"go.orx.me/apps/butter/internal/repo/redisonce"
	repobindingrepo "go.orx.me/apps/butter/internal/repo/repobinding"
	"go.orx.me/apps/butter/internal/repo/repocache"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	telegramprocessingrepo "go.orx.me/apps/butter/internal/repo/telegramprocessing"
	telegramsettingrepo "go.orx.me/apps/butter/internal/repo/telegramsetting"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	internalautomation "go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/cursorbox"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	"go.orx.me/apps/butter/internal/runtime/mem0memory"
	"go.orx.me/apps/butter/internal/runtime/memoryconn"
	"go.orx.me/apps/butter/internal/runtime/memoryhook"
	"go.orx.me/apps/butter/internal/runtime/pibox"
	planedeliveryrepo "go.orx.me/apps/butter/internal/runtime/plane"
	planediagnosticrepo "go.orx.me/apps/butter/internal/runtime/plane"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/runtime/sessionguard"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/secretbox"
	"go.orx.me/apps/butter/internal/workstation"
)

// BootstrapResult holds the services created during bootstrap.
type BootstrapResult struct {
	RunnerSvc           *runner.Service
	SessionSvc          sessionstore.Store
	AutomationEngine    *internalautomation.Engine
	AutomationScheduler *internalautomation.Scheduler
	AutomationDefRepo   internalautomation.DefinitionRepo
	AutomationRunRepo   internalautomation.RunRepo
	AutomationStepRepo  internalautomation.StepRunRepo
	ChannelMgr          *channel.Manager
	// StorageProbe is nil when the storage backend has no database.
	StorageProbe           application.StorageProbe
	closeStorage           func(context.Context) error
	eraseWorkspace         func(ctx context.Context, id string) error
	Redis                  *redis.Client
	AuthRepo               auth.Repository
	OAuthStateRepo         oauthstate.Repository
	OAuthHandoffRepo       oauthhandoff.Repository
	OAuthProviders         *provider.Registry
	APITokenRepo           apitoken.Repository
	InvocationRepo         invocation.Repository
	InputPartRepo          inputpart.Repository
	WorkspaceRepo          workspacerepo.Repository
	MCPOAuthRepo           mcpoauthrepo.Repository
	MCPOAuthSvc            *mcpoauth.Service
	MCPAuthResolver        *mcpoauth.Resolver
	AgentFileRepo          agentfile.Repository
	AgentFileMaxBytes      int64
	GitHostRepo            githostrepo.Repository
	ButterBoxRepo          butterboxrepo.Repository
	BarkRepo               barkrepo.Repository
	WorkStationRepo        workstation.Repository
	MemoryConfigRepo       memoryconfigrepo.Repository
	RepoBindingRepo        repobindingrepo.Repository
	TelegramRepo           telegramrepo.Repository
	TelegramSettingRepo    telegramsettingrepo.Repository
	TelegramProcessingRepo telegramprocessingrepo.Repository
	LinearRepo             linearrepo.Repository
	LinearSettingRepo      linearsettingrepo.Repository
	LinearStateRepo        linearstaterepo.Repository
	LinearProcessingRepo   linearprocessingrepo.Repository
	PlaneRepo              planerepo.Repository
	PlaneInstallationRepo  planeinstallationrepo.Repository
	PlaneProcessingRepo    planeprocessingrepo.RuntimeRepository
	PlaneInstallStateRepo  planestaterepo.Repository
	PlaneDeliveryStore     planedeliveryrepo.DeliveryStore
	PlaneProgressStore     planediagnosticrepo.ProgressSink
	PlaneDiagnosticStore   planediagnosticrepo.DiagnosticStore
	PlaneResources         *planedeliveryrepo.PlaneResourceOwner
	PlaneRuntime           *planedeliveryrepo.PlaneRuntime
	PlaneActivityClient    planedeliveryrepo.ActivityClient
	PlaneWorker            *planedeliveryrepo.Worker
	PlaneSettingRepo       planesettingrepo.Repository

	CryptoKeyRepo         cryptokeyrepo.Repository
	RepoCacheRepo         repocache.Repository
	AgentContentRepo      agentcontentrepo.Repository
	AgentOperationRepo    agentoprepo.Repository
	SkillRepo             skillrepo.Repository
	SkillMDMaxBytes       int64
	SkillResourceMaxCount int
	LangfuseHost          string
	SessionCounter        func(ctx context.Context) (int64, error)
	SessionTitleStore     application.SessionTitleStore
	SessionWSStore        application.WorkspaceSessionStore
	SessionReadStore      application.SessionReadStore
	ChatTitleModel        string
}

func (r *BootstrapResult) Close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	// The runner owns the MCP sessions its agents opened; closing it first
	// stops new turns and releases those connections while datastores are
	// still up.
	var closeErr error
	if r.RunnerSvc != nil {
		closeErr = r.RunnerSvc.Close()
	}
	if r.PlaneResources != nil {
		r.PlaneResources.Stop()
		return closeErr
	}
	if r.Redis != nil {
		_ = r.Redis.Close()
	}
	if r.closeStorage != nil {
		return errors.Join(closeErr, r.closeStorage(ctx))
	}
	return closeErr
}

// tokenRefreshLeaseTTL bounds how long a crashed process blocks the refresh of an
// OAuth token; the lease is renewed while the refresh runs.
const tokenRefreshLeaseTTL = 30 * time.Second

// StartChannels initializes the storage backend, Redis, runner service, channel manager,
// and the automation scheduler. It returns the bootstrap result.
// agentRepo is the shared agent repository used by the system agent for agent queries.
func StartChannels(ctx context.Context, cfg *config.AppConfig, agentRepo configrepo.AgentRepository, channelRepo configrepo.ChannelRepository, notifyGroupRepo configrepo.NotifyGroupRepository, daemonRegistry *daemon.Registry, automations systemagent.AutomationService) (*BootstrapResult, error) {
	logger := log.FromContext(ctx)

	// Connect to Redis.
	rdb := connectRedis(ctx, cfg)

	// Every Invocation record this process creates carries its instance ID as
	// the owner stamp, so its liveness is published before any record can be
	// written (#390).
	live := startProcessLiveness(ctx, rdb)

	st, err := openStorage(ctx, cfg, live.instanceID, rdb)
	if err != nil {
		return nil, err
	}
	logger.Info("initializing auth bootstrap")
	if err := application.BootstrapInitialAdmin(ctx, st.userRepo, cfg.Auth); err != nil {
		logger.Error("failed to initialize auth", "err", err)
		return nil, err
	}
	logger.Info("auth bootstrap completed")
	// Dashboard sign-in sessions live in Redis whatever the storage backend.
	authRepo := authredis.New(st.userRepo, rdb)
	if err := st.planeProcessingRepo.EnsureIndexes(ctx); err != nil {
		return nil, err
	}
	if err := st.planeInstallationRepo.EnsureIndexes(ctx); err != nil {
		return nil, err
	}
	if err := st.planeInstallStateRepo.EnsureIndexes(ctx); err != nil {
		return nil, err
	}
	if err := st.workStationRepo.EnsureIndexes(ctx); err != nil {
		return nil, err
	}
	if err := st.wsRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create workspace indexes", "err", err)
		return nil, err
	}
	if err := application.BootstrapDefaultWorkspace(ctx, st.wsRepo, authRepo); err != nil {
		logger.Error("failed to bootstrap default workspace", "err", err)
		return nil, err
	}
	if err := st.oauthRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create mcp oauth indexes", "err", err)
		return nil, err
	}
	if err := st.fileRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create agent file indexes", "err", err)
		return nil, err
	}
	if err := st.skillRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create skill indexes", "err", err)
		return nil, err
	}
	if err := st.oauthStateRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create oauth state indexes", "err", err)
		return nil, err
	}
	if err := st.oauthHandoffRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create oauth handoff indexes", "err", err)
		return nil, err
	}
	if err := st.gitHostRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create git host indexes", "err", err)
		return nil, err
	}
	if err := st.barkRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create bark destination indexes", "err", err)
		return nil, err
	}
	if err := st.butterBoxRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create butterbox indexes", "err", err)
		return nil, err
	}
	if err := st.memoryConfigRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create workspace memory config indexes", "err", err)
		return nil, err
	}
	if err := st.bindingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create repo binding indexes", "err", err)
		return nil, err
	}
	if err := st.cacheRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create repo cache indexes", "err", err)
		return nil, err
	}
	if err := st.contentRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create Agent Content snapshot indexes", "err", err)
		return nil, err
	}
	// The Telegram indexes are the enforcement point for global Bot
	// uniqueness and exact-address uniqueness, so a failure here is fatal
	// rather than a warning: without them concurrent creates would silently
	// register two Channels for one Bot.
	if err := st.telegramRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create telegram indexes", "err", err)
		return nil, err
	}
	if err := st.cryptoKeyRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create crypto key indexes", "err", err)
		return nil, err
	}
	if err := st.telegramSettingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create telegram settings indexes", "err", err)
		return nil, err
	}
	// The (channel, update) unique index is the dedupe guarantee and the TTL
	// index is what bounds Telegram content retention; both are fatal.
	if err := st.telegramProcessingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create telegram processing indexes", "err", err)
		return nil, err
	}
	// The Linear client ID index is what keeps one Linear app from being
	// registered twice, so a failure is fatal like Telegram's.
	if err := st.linearRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create linear indexes", "err", err)
		return nil, err
	}
	if err := st.linearSettingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create linear settings indexes", "err", err)
		return nil, err
	}
	if err := st.linearStateRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create linear install state indexes", "err", err)
		return nil, err
	}
	// The (app, delivery) unique index is the dedupe guarantee and the TTL
	// index bounds retention of Linear replies; both are fatal.
	if err := st.linearProcessingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create linear processing indexes", "err", err)
		return nil, err
	}
	// The Plane (provider profile, client ID) index is what keeps one Plane
	// app from being registered twice, so a failure is fatal like Linear's.
	if err := st.planeRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create plane indexes", "err", err)
		return nil, err
	}
	if err := st.planeSettingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create plane settings indexes", "err", err)
		return nil, err
	}
	if err := applyActiveContent(ctx, cfg.Agents, st.bindingRepo, st.contentRepo); err != nil {
		logger.Warn("initial Active Agent Content overlay incomplete; reconciliation will retry", "err", err)
	}
	oauthProviders := provider.BuildRegistry(cfg.Auth)
	if oauthProviders != nil {
		logger.Info("oauth login providers configured", "count", len(oauthProviders.List()))
	}
	oauthConfigProvider := func() mcpoauth.Config {
		return mcpoauth.Config{
			CallbackBaseURL:   cfg.MCPOAuth.CallbackBaseURL,
			DashboardBaseURL:  cfg.MCPOAuth.DashboardBaseURL,
			EncryptionKey:     cfg.MCPOAuth.EncryptionKey,
			AllowInsecureHTTP: cfg.MCPOAuth.AllowInsecureHTTP,
		}
	}
	oauthSvc := mcpoauth.NewService(st.oauthRepo, redisonce.New[string](rdb, "butter:mcp:oauth:flow:"), oauthConfigProvider)
	mcpAuthResolver := mcpoauth.NewResolver(st.oauthRepo, oauthConfigProvider)
	mcpAuthResolver.SetRefreshGuard(sessionguard.NewRedis(rdb, live.instanceID, "butter:mcp:lease:refresh:", tokenRefreshLeaseTTL))

	// Setup Langfuse plugin if configured.
	pluginConfig, err := setupLangfuse(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// The memory injection plugin goes first so Langfuse records, and
	// ContextGuard counts, the request with recalled memories in it.
	pluginConfig.Plugins = append([]*plugin.Plugin{memoryhook.InjectionPlugin()}, pluginConfig.Plugins...)

	// Setup S3-backed artifact service if configured. nil disables artifacts.
	artifactSvc := setupArtifactService(ctx, cfg)

	// PI agents (ADR-0011) bridge to a ButterBox's PiService and CURSOR
	// agents to its CursorService; box tokens go through the same
	// database-backed master-key keyring as the other credential seams.
	boxKeyring := secretbox.NewKeyring(st.cryptoKeyRepo)
	boxBuilders := &internalagent.BoxAgentBuilders{
		Pi:     pibox.AgentBuilder(pibox.NewFactory(st.butterBoxRepo, boxKeyring)),
		Cursor: cursorbox.AgentBuilder(cursorbox.NewFactory(st.butterBoxRepo, boxKeyring)),
	}

	// Workspace/Agent Memory (ADR-0013) lives on each workspace's mem0 OSS
	// server; the service resolves the WorkspaceMemoryConfig per call and is
	// a no-op for workspaces without an enabled one.
	memorySvc := mem0memory.New(memoryconn.NewResolver(st.memoryConfigRepo, secretbox.NewKeyring(st.cryptoKeyRepo)))

	// Build runner service.
	logger.Info("building runner service", "agent_count", len(cfg.Agents))
	runnerSvc, err := runner.NewServiceWithMCPHTTPClientFactory(ctx, cfg.Agents, cfg.ModelProviders, cfg.ModelGroups, cfg.MCPServerConfigs, cfg.RemoteAgents, daemonRegistry, st.sessions, memorySvc, artifactSvc, st.fileRepo, cfg.AgentFiles.EffectiveMaxFileBytes(), st.skillRepo, pluginConfig, mcpAuthResolver, boxBuilders)
	if err == nil {
		runnerSvc.SetInvocationRecorder(st.invRepo)
		runnerSvc.SetMemoryHooks(memoryhook.New(memorySvc, st.sessions))
	}
	if err != nil {
		logger.Error("failed to build runner service", "err", err)
		return nil, err
	}

	for name, repo := range map[string]interface{ EnsureIndexes(context.Context) error }{
		"automation definitions": st.automationDefRepo,
		"automation runs":        st.automationRunRepo,
		"automation step runs":   st.automationStepRepo,
	} {
		if err := repo.EnsureIndexes(ctx); err != nil {
			logger.Error("failed to create automation indexes", "repo", name, "err", err)
			return nil, err
		}
	}
	// One instance ID for this Pod's automation leases: scheduler leadership
	// and the per-automation run locks.
	automationInstanceID := uuid.NewString()
	automationEngine := internalautomation.NewEngine(st.automationDefRepo, st.automationRunRepo, st.automationStepRepo, internalautomation.EngineOptions{
		Runner:          runnerSvc,
		NotifyGroupRepo: notifyGroupRepo,
		SessionService:  st.sessions,
		RunGuard:        redislease.NewGuard(rdb, automationInstanceID, internalautomation.RunLeaseTTL),
		Context:         ctx,
	})
	// Close the resume loop (issue #176): the engine observes every runner turn
	// so a session reply that completes a paused workflow also finalizes the
	// session's WAITING_INPUT automation run, whatever entry point the reply
	// used.
	runnerSvc.AddTurnListener(automationEngine.HandleTurn)
	// A crashed process leaves its runs RUNNING forever; fail the ones old
	// enough that no live process can still own them.
	if stale, staleErr := automationEngine.ReconcileStaleRuns(ctx); staleErr != nil {
		logger.Warn("automation stale-run reconciliation failed", "err", staleErr)
	} else if stale > 0 {
		logger.Info("reconciled stale automation runs", "count", stale)
	}
	automationScheduler, err := internalautomation.NewScheduler(ctx, st.automationDefRepo, automationEngine)
	if err != nil {
		logger.Error("failed to create automation scheduler", "err", err)
		return nil, err
	}
	// Every Pod registers every schedule; the lease decides whose fires run,
	// so multi-Pod deployments do not execute each schedule once per Pod.
	automationScheduler.SetLeader(redislease.New(rdb,
		internalautomation.SchedulerLeaseKey, automationInstanceID, internalautomation.SchedulerLeaseTTL))
	// A tick is claimed before it runs, so one scheduled fire executes once
	// even across a leadership change.
	if claimer := redislease.NewClaimer(rdb); claimer != nil {
		automationScheduler.SetFireClaimer(claimer)
	} else {
		automationScheduler.SetFireClaimer(redislease.NewMemoryClaimer())
	}
	automationScheduler.Start()
	logger.Info("automation scheduler started")

	go func() {
		<-ctx.Done()
		stopCtx := automationScheduler.Stop()
		<-stopCtx.Done()
		logger.Info("automation scheduler stopped")
	}()

	// Register built-in system agent before channel manager so it appears
	// in the agent list exposed to Telegram/Discord.
	registerSystemAgent(ctx, cfg, runnerSvc, agentRepo, automations)

	modelInfos := internalagent.AllModelAliases(cfg.ModelProviders)
	modelNames := make([]string, len(modelInfos))
	for i, m := range modelInfos {
		modelNames[i] = m.Alias
	}

	// The legacy channel manager starts nothing after the Telegram cutover
	// (#273); it only reports records that will not run.
	mgr, err := channel.NewManager(ctx, channelRepo)
	if err != nil {
		logger.Error("failed to create channel manager", "err", err)
		return nil, err
	}
	go mgr.Start(ctx)

	// Fail the QUEUED/RUNNING invocations whose owning process is gone, at
	// startup and periodically. A record survives other Pods starting for as
	// long as its owner's liveness holds. Owner-less records from before owner
	// stamps wait out a cutoff longer than any run allowed to still be going.
	startInvocationSweep(ctx, st.invRepo, live, invocation.LegacyStaleAge)

	// Final Agent-ID cutover verifier (issue #241, replaces the retired #213
	// startup backfill): read-only, logs each record that still violates the
	// agent_id contract so operators can fix it. Never blocks startup.
	if findings, vErr := application.RunAgentIDCutoverVerifier(ctx, application.AgentCutoverSources{
		Agents:       agentRepo,
		Channels:     channelRepo,
		Automations:  st.automationDefRepo,
		ReservedName: runnerSvc.IsReservedAgentName,
	}); vErr != nil {
		logger.Warn("agent-id cutover verifier failed", "err", vErr)
	} else if len(findings) > 0 {
		for _, f := range findings {
			logger.Warn("agent-id cutover finding",
				"workspace_id", f.GetWorkspaceId(),
				"check", f.GetCheck(),
				"entity_kind", f.GetEntityKind(),
				"entity", f.GetEntity(),
				"detail", f.GetDetail(),
			)
		}
		logger.Warn("agent-id cutover verifier found violations", "count", len(findings))
	} else {
		logger.Info("agent-id cutover verifier passed")
	}

	profile, err := planeProfileProvider(cfg)()
	if err != nil {
		_ = rdb.Close()
		_ = st.close(ctx)
		return nil, err
	}
	if profile.APIBaseURL == "" {
		_ = rdb.Close()
		_ = st.close(ctx)
		return nil, fmt.Errorf("plane activity API credential is missing")
	}
	tokenSource := &planedeliveryrepo.InstallationTokenSource{Apps: st.planeRepo, Installations: st.planeInstallationRepo, Keyring: secretbox.NewKeyring(st.cryptoKeyRepo), Client: planeapi.NewClient(http.DefaultClient, profile), Guard: sessionguard.NewRedis(rdb, live.instanceID, "butter:plane:lease:refresh:", tokenRefreshLeaseTTL)}
	activityClient := planedeliveryrepo.NewActivityHTTPClient(profile.APIBaseURL, http.DefaultClient, tokenSource.Token, tokenSource.ForceRefresh)
	runtime, err := (planedeliveryrepo.PlaneRuntimeFactory{}).Build(planedeliveryrepo.PlaneRuntimeDependencies{Installations: st.planeInstallationRepo, Invocations: st.invRepo, Queue: planedeliveryrepo.NewQueue(rdb), Resolver: scopedPlaneResolver{apps: st.planeRepo, installations: st.planeInstallationRepo}, Runner: runnerSvc, Activity: activityClient, Token: tokenSource.Token, Delivery: st.planeDeliveryStore, Processing: st.planeProcessingRepo, Progress: st.planeProgressStore, Diagnostics: st.planeDiagnosticStore, Consumer: live.instanceID})
	if err != nil {
		_ = rdb.Close()
		_ = st.close(ctx)
		return nil, err
	}
	owner := planedeliveryrepo.NewPlaneResourceOwner(planedeliveryrepo.NewRuntimeCoordinator(runtime), rdb, planedeliveryrepo.CloseFunc(func() error { return st.close(context.Background()) }))
	if err := owner.Start(ctx); err != nil {
		owner.Stop()
		_ = rdb.Close()
		_ = st.close(ctx)
		return nil, err
	}
	return &BootstrapResult{
		RunnerSvc:              runnerSvc,
		SessionSvc:             st.sessions,
		SessionTitleStore:      sessionTitleStore{st.sessions},
		SessionWSStore:         st.sessions,
		SessionReadStore:       sessionReadStore{st.sessions},
		AutomationEngine:       automationEngine,
		AutomationScheduler:    automationScheduler,
		AutomationDefRepo:      st.automationDefRepo,
		AutomationRunRepo:      st.automationRunRepo,
		AutomationStepRepo:     st.automationStepRepo,
		ChannelMgr:             mgr,
		StorageProbe:           st.probe,
		closeStorage:           st.close,
		eraseWorkspace:         st.eraseWorkspace,
		Redis:                  rdb,
		AuthRepo:               authRepo,
		OAuthStateRepo:         st.oauthStateRepo,
		OAuthHandoffRepo:       st.oauthHandoffRepo,
		OAuthProviders:         oauthProviders,
		APITokenRepo:           st.tokenRepo,
		InvocationRepo:         st.invRepo,
		InputPartRepo:          st.inputPartRepo,
		WorkspaceRepo:          st.wsRepo,
		MCPOAuthRepo:           st.oauthRepo,
		MCPOAuthSvc:            oauthSvc,
		MCPAuthResolver:        mcpAuthResolver,
		AgentFileRepo:          st.fileRepo,
		GitHostRepo:            st.gitHostRepo,
		ButterBoxRepo:          st.butterBoxRepo,
		BarkRepo:               st.barkRepo,
		MemoryConfigRepo:       st.memoryConfigRepo,
		WorkStationRepo:        st.workStationRepo,
		RepoBindingRepo:        st.bindingRepo,
		TelegramRepo:           st.telegramRepo,
		TelegramSettingRepo:    st.telegramSettingRepo,
		TelegramProcessingRepo: st.telegramProcessingRepo,
		LinearRepo:             st.linearRepo,
		LinearSettingRepo:      st.linearSettingRepo,
		LinearStateRepo:        st.linearStateRepo,
		LinearProcessingRepo:   st.linearProcessingRepo,
		PlaneRepo:              st.planeRepo,
		PlaneInstallationRepo:  st.planeInstallationRepo,
		PlaneDeliveryStore:     st.planeDeliveryStore,
		PlaneProgressStore:     st.planeProgressStore,
		PlaneDiagnosticStore:   st.planeDiagnosticStore,
		PlaneResources:         owner,
		PlaneRuntime:           runtime,
		PlaneActivityClient:    activityClient,
		PlaneWorker:            runtime.Worker,
		PlaneProcessingRepo:    st.planeProcessingRepo,
		PlaneInstallStateRepo:  st.planeInstallStateRepo,
		PlaneSettingRepo:       st.planeSettingRepo,
		CryptoKeyRepo:          st.cryptoKeyRepo,
		RepoCacheRepo:          st.cacheRepo,
		AgentContentRepo:       st.contentRepo,
		AgentOperationRepo:     st.agentOpRepo,
		SkillRepo:              st.skillRepo,
		SkillMDMaxBytes:        cfg.Skills.EffectiveMaxSkillMDBytes(),
		SkillResourceMaxCount:  cfg.Skills.EffectiveMaxResourcesPerSkill(),
		AgentFileMaxBytes:      cfg.AgentFiles.EffectiveMaxFileBytes(),
		LangfuseHost:           cfg.Langfuse.Host,
		SessionCounter:         st.sessions.CountSessions,
		ChatTitleModel:         cfg.ChatTitleModel,
	}, nil
}
