package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"butterfly.orx.me/core/log"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"google.golang.org/adk/v2/plugin"
	"google.golang.org/adk/v2/session"

	internalagent "go.orx.me/apps/butter/internal/agent"
	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/auth/provider"
	"go.orx.me/apps/butter/internal/channel"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/mcpoauth"
	"go.orx.me/apps/butter/internal/planeapi"
	"go.orx.me/apps/butter/internal/redislease"
	agentcontentrepo "go.orx.me/apps/butter/internal/repo/agentcontent"
	agentcontentmemory "go.orx.me/apps/butter/internal/repo/agentcontent/memory"
	agentcontentmongo "go.orx.me/apps/butter/internal/repo/agentcontent/mongo"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	agentfilememory "go.orx.me/apps/butter/internal/repo/agentfile/memory"
	agentfilemongo "go.orx.me/apps/butter/internal/repo/agentfile/mongo"
	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	agentopmemory "go.orx.me/apps/butter/internal/repo/agentop/memory"
	agentopmongo "go.orx.me/apps/butter/internal/repo/agentop/mongo"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	apitokenmemory "go.orx.me/apps/butter/internal/repo/apitoken/memory"
	apitokenmongo "go.orx.me/apps/butter/internal/repo/apitoken/mongo"
	"go.orx.me/apps/butter/internal/repo/auth"
	authmongo "go.orx.me/apps/butter/internal/repo/auth/mongo"
	authredis "go.orx.me/apps/butter/internal/repo/auth/redis"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	barkmemory "go.orx.me/apps/butter/internal/repo/bark/memory"
	barkmongo "go.orx.me/apps/butter/internal/repo/bark/mongo"
	butterboxrepo "go.orx.me/apps/butter/internal/repo/butterbox"
	butterboxmemory "go.orx.me/apps/butter/internal/repo/butterbox/memory"
	butterboxmongo "go.orx.me/apps/butter/internal/repo/butterbox/mongo"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	cryptokeyrepo "go.orx.me/apps/butter/internal/repo/cryptokey"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	cryptokeymongo "go.orx.me/apps/butter/internal/repo/cryptokey/mongo"
	githostrepo "go.orx.me/apps/butter/internal/repo/githost"
	githostmemory "go.orx.me/apps/butter/internal/repo/githost/memory"
	githostmongo "go.orx.me/apps/butter/internal/repo/githost/mongo"
	"go.orx.me/apps/butter/internal/repo/inputpart"
	inputpartmemory "go.orx.me/apps/butter/internal/repo/inputpart/memory"
	inputpartmongo "go.orx.me/apps/butter/internal/repo/inputpart/mongo"
	"go.orx.me/apps/butter/internal/repo/invocation"
	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	invocationmongo "go.orx.me/apps/butter/internal/repo/invocation/mongo"
	linearrepo "go.orx.me/apps/butter/internal/repo/linear"
	linearmemory "go.orx.me/apps/butter/internal/repo/linear/memory"
	linearmongo "go.orx.me/apps/butter/internal/repo/linear/mongo"
	linearprocessingrepo "go.orx.me/apps/butter/internal/repo/linearprocessing"
	linearprocessingmemory "go.orx.me/apps/butter/internal/repo/linearprocessing/memory"
	linearprocessingmongo "go.orx.me/apps/butter/internal/repo/linearprocessing/mongo"
	linearsettingrepo "go.orx.me/apps/butter/internal/repo/linearsetting"
	linearsettingmemory "go.orx.me/apps/butter/internal/repo/linearsetting/memory"
	linearsettingmongo "go.orx.me/apps/butter/internal/repo/linearsetting/mongo"
	linearstaterepo "go.orx.me/apps/butter/internal/repo/linearstate"
	linearstatememory "go.orx.me/apps/butter/internal/repo/linearstate/memory"
	linearstatemongo "go.orx.me/apps/butter/internal/repo/linearstate/mongo"
	mcpoauthrepo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	mcpoauthmemory "go.orx.me/apps/butter/internal/repo/mcpoauth/memory"
	mcpoauthmongo "go.orx.me/apps/butter/internal/repo/mcpoauth/mongo"
	memoryconfigrepo "go.orx.me/apps/butter/internal/repo/memoryconfig"
	memoryconfigmem "go.orx.me/apps/butter/internal/repo/memoryconfig/memory"
	memoryconfigmongo "go.orx.me/apps/butter/internal/repo/memoryconfig/mongo"
	"go.orx.me/apps/butter/internal/repo/oauthhandoff"
	oauthhandoffmemory "go.orx.me/apps/butter/internal/repo/oauthhandoff/memory"
	oauthhandoffmongo "go.orx.me/apps/butter/internal/repo/oauthhandoff/mongo"
	"go.orx.me/apps/butter/internal/repo/oauthstate"
	oauthstatememory "go.orx.me/apps/butter/internal/repo/oauthstate/memory"
	oauthstatemongo "go.orx.me/apps/butter/internal/repo/oauthstate/mongo"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	planedeliverymongo "go.orx.me/apps/butter/internal/repo/planedelivery/mongo"
	planediagfactory "go.orx.me/apps/butter/internal/repo/planeproduction/mongo"
	planedeliveryrepo "go.orx.me/apps/butter/internal/runtime/plane"
	planediagnosticrepo "go.orx.me/apps/butter/internal/runtime/plane"

	systemagent "go.orx.me/apps/butter/internal/agent/system"
	planememory "go.orx.me/apps/butter/internal/repo/plane/memory"
	planemongo "go.orx.me/apps/butter/internal/repo/plane/mongo"
	planeinstallationrepo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	planeinstallationmemory "go.orx.me/apps/butter/internal/repo/planeinstallation/memory"
	planeinstallationmongo "go.orx.me/apps/butter/internal/repo/planeinstallation/mongo"
	planeprocessingrepo "go.orx.me/apps/butter/internal/repo/planeprocessing"
	planeprocessingmemory "go.orx.me/apps/butter/internal/repo/planeprocessing/memory"
	planeprocessingmongo "go.orx.me/apps/butter/internal/repo/planeprocessing/mongo"
	planesettingrepo "go.orx.me/apps/butter/internal/repo/planesetting"
	planesettingmemory "go.orx.me/apps/butter/internal/repo/planesetting/memory"
	planesettingmongo "go.orx.me/apps/butter/internal/repo/planesetting/mongo"
	planestaterepo "go.orx.me/apps/butter/internal/repo/planestate"
	planestatememory "go.orx.me/apps/butter/internal/repo/planestate/memory"
	planestatemongo "go.orx.me/apps/butter/internal/repo/planestate/mongo"
	repobindingrepo "go.orx.me/apps/butter/internal/repo/repobinding"
	repobindingmemory "go.orx.me/apps/butter/internal/repo/repobinding/memory"
	repobindingmongo "go.orx.me/apps/butter/internal/repo/repobinding/mongo"
	"go.orx.me/apps/butter/internal/repo/repocache"
	repocachememory "go.orx.me/apps/butter/internal/repo/repocache/memory"
	repocachemongo "go.orx.me/apps/butter/internal/repo/repocache/mongo"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	skillmemory "go.orx.me/apps/butter/internal/repo/skill/memory"
	skillmongo "go.orx.me/apps/butter/internal/repo/skill/mongo"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	telegrammemory "go.orx.me/apps/butter/internal/repo/telegram/memory"
	telegrammongo "go.orx.me/apps/butter/internal/repo/telegram/mongo"
	telegramprocessingrepo "go.orx.me/apps/butter/internal/repo/telegramprocessing"
	telegramprocessingmemory "go.orx.me/apps/butter/internal/repo/telegramprocessing/memory"
	telegramprocessingmongo "go.orx.me/apps/butter/internal/repo/telegramprocessing/mongo"
	telegramsettingrepo "go.orx.me/apps/butter/internal/repo/telegramsetting"
	telegramsettingmemory "go.orx.me/apps/butter/internal/repo/telegramsetting/memory"
	telegramsettingmongo "go.orx.me/apps/butter/internal/repo/telegramsetting/mongo"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	workspacememory "go.orx.me/apps/butter/internal/repo/workspace/memory"
	workspacemongo "go.orx.me/apps/butter/internal/repo/workspace/mongo"
	internalautomation "go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/cursorbox"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	"go.orx.me/apps/butter/internal/runtime/mem0memory"
	"go.orx.me/apps/butter/internal/runtime/memoryconn"
	"go.orx.me/apps/butter/internal/runtime/memoryhook"
	"go.orx.me/apps/butter/internal/runtime/pibox"
	"go.orx.me/apps/butter/internal/runtime/runner"
	mongosession "go.orx.me/apps/butter/internal/runtime/session/mongo"
	"go.orx.me/apps/butter/internal/secretbox"
	"go.orx.me/apps/butter/internal/workstation"
	workstationmemory "go.orx.me/apps/butter/internal/workstation/memory"
	workstationmongo "go.orx.me/apps/butter/internal/workstation/mongostore"
)

// BootstrapResult holds the services created during bootstrap.
type BootstrapResult struct {
	RunnerSvc              *runner.Service
	SessionSvc             session.Service
	AutomationEngine       *internalautomation.Engine
	AutomationScheduler    *internalautomation.Scheduler
	AutomationDefRepo      internalautomation.DefinitionRepo
	AutomationRunRepo      internalautomation.RunRepo
	AutomationStepRepo     internalautomation.StepRunRepo
	ChannelMgr             *channel.Manager
	MongoDB                *mongo.Database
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
	if r.MongoDB != nil {
		return errors.Join(closeErr, r.MongoDB.Client().Disconnect(ctx))
	}
	return closeErr
}

// StartChannels initializes MongoDB, Redis, runner service, channel manager,
// and the automation scheduler. It returns the bootstrap result.
// agentRepo is the shared agent repository used by the system agent for agent queries.
func StartChannels(ctx context.Context, cfg *config.AppConfig, agentRepo configrepo.AgentRepository, channelRepo configrepo.ChannelRepository, notifyGroupRepo configrepo.NotifyGroupRepository, daemonRegistry *daemon.Registry, automations systemagent.AutomationService) (*BootstrapResult, error) {
	logger := log.FromContext(ctx)

	// Connect to MongoDB.
	db, err := connectMongo(ctx, cfg)
	if err != nil {
		return nil, err
	}

	sessionSvc, err := mongosession.New(ctx, db)
	if err != nil {
		logger.Error("failed to create mongo session service", "err", err)
		return nil, err
	}

	// Connect to Redis.
	rdb := connectRedis(ctx, cfg)

	// Every Invocation record this process creates carries its instance ID as
	// the owner stamp, so its liveness is published before any record can be
	// written (#390).
	live := startProcessLiveness(ctx, rdb)

	// Pick auth, API token + invocation repository backends.
	var (
		authRepo               auth.Repository
		tokenRepo              apitoken.Repository
		invRepo                invocation.Repository
		inputPartRepo          inputpart.Repository
		wsRepo                 workspacerepo.Repository
		oauthRepo              mcpoauthrepo.Repository
		fileRepo               agentfile.Repository
		skillRepo              skillrepo.Repository
		oauthStateRepo         oauthstate.Repository
		oauthHandoffRepo       oauthhandoff.Repository
		gitHostRepo            githostrepo.Repository
		butterBoxRepo          butterboxrepo.Repository
		barkRepo               barkrepo.Repository
		workStationRepo        workstation.Repository
		memoryConfigRepo       memoryconfigrepo.Repository
		bindingRepo            repobindingrepo.Repository
		cacheRepo              repocache.Repository
		contentRepo            agentcontentrepo.Repository
		agentOpRepo            agentoprepo.Repository
		telegramRepo           telegramrepo.Repository
		cryptoKeyRepo          cryptokeyrepo.Repository
		telegramSettingRepo    telegramsettingrepo.Repository
		telegramProcessingRepo telegramprocessingrepo.Repository
		linearRepo             linearrepo.Repository
		linearSettingRepo      linearsettingrepo.Repository
		linearStateRepo        linearstaterepo.Repository
		linearProcessingRepo   linearprocessingrepo.Repository
		planeRepo              planerepo.Repository
		planeInstallationRepo  planeinstallationrepo.Repository
		planeProcessingRepo    planeprocessingrepo.RuntimeRepository
		planeInstallStateRepo  planestaterepo.Repository
		planeSettingRepo       planesettingrepo.Repository
	)
	authUserRepo := authmongo.New(db)
	logger.Info("initializing auth bootstrap")
	if err := application.BootstrapInitialAdmin(ctx, authUserRepo, cfg.Auth); err != nil {
		logger.Error("failed to initialize auth", "err", err)
		return nil, err
	}
	logger.Info("auth bootstrap completed")
	authRepo = authredis.New(authUserRepo, rdb)
	switch backend := strings.ToLower(strings.TrimSpace(cfg.StorageBackend)); backend {
	case "", "mongo":
		tokenRepo = apitokenmongo.New(db)
		invMongo := invocationmongo.New(db).WithOwner(live.instanceID)
		if err := invMongo.EnsureIndexes(ctx); err != nil {
			logger.Error("failed to create invocation indexes", "err", err)
			return nil, err
		}
		if n, err := invMongo.BackfillAccessFields(ctx); err != nil {
			logger.Error("failed to backfill invocation access fields", "err", err)
			return nil, err
		} else if n > 0 {
			logger.Info("backfilled invocation access fields", "records", n)
		}
		invRepo = invMongo
		ipMongo := inputpartmongo.New(db)
		if err := ipMongo.EnsureIndexes(ctx); err != nil {
			logger.Error("failed to create input part indexes", "err", err)
			return nil, err
		}
		inputPartRepo = ipMongo
		wsRepo = workspacemongo.New(db)
		oauthRepo = mcpoauthmongo.New(db)
		fileRepo = agentfilemongo.New(db, setupAgentFileContentStore(ctx, cfg))
		skillRepo = skillmongo.New(db, setupSkillContentStore(ctx, cfg))
		oauthStateRepo = oauthstatemongo.New(db)
		oauthHandoffRepo = oauthhandoffmongo.New(db)
		gitHostRepo = githostmongo.New(db)
		butterBoxRepo = butterboxmongo.New(db)
		barkRepo = barkmongo.New(db)
		memoryConfigRepo = memoryconfigmongo.New(db)
		workStationRepo = workstationmongo.New(db)
		bindingRepo = repobindingmongo.New(db)
		cacheRepo = repocachemongo.New(db)
		contentRepo = agentcontentmongo.New(db)
		agentOpMongo := agentopmongo.New(db)
		if err := agentOpMongo.EnsureIndexes(ctx); err != nil {
			logger.Error("failed to create agent operation indexes", "err", err)
			return nil, err
		}
		agentOpRepo = agentOpMongo
		telegramRepo = telegrammongo.New(db)
		cryptoKeyRepo = cryptokeymongo.New(db)
		telegramSettingRepo = telegramsettingmongo.New(db)
		telegramProcessingRepo = telegramprocessingmongo.New(db)
		linearRepo = linearmongo.New(db)
		linearSettingRepo = linearsettingmongo.New(db)
		linearStateRepo = linearstatemongo.New(db)
		linearProcessingRepo = linearprocessingmongo.New(db)
		planeRepo = planemongo.New(db)
		planeInstallationRepo = planeinstallationmongo.New(db, secretbox.NewKeyring(cryptoKeyRepo))
		planeInstallStateRepo = planestatemongo.New(db)
		planeProcessingRepo = planeprocessingmongo.New(db)
		planeSettingRepo = planesettingmongo.New(db)
	case "memory":
		tokenRepo = apitokenmemory.New()
		invRepo = invocationmemory.New().WithOwner(live.instanceID)
		inputPartRepo = inputpartmemory.New()
		wsRepo = workspacememory.New()
		oauthRepo = mcpoauthmemory.New()
		fileRepo = agentfilememory.New()
		skillRepo = skillmemory.New()
		oauthStateRepo = oauthstatememory.New()
		oauthHandoffRepo = oauthhandoffmemory.New()
		gitHostRepo = githostmemory.New()
		butterBoxRepo = butterboxmemory.New()
		barkRepo = barkmemory.New()
		memoryConfigRepo = memoryconfigmem.New()
		workStationRepo = workstationmemory.New()
		bindingRepo = repobindingmemory.New()
		cacheRepo = repocachememory.New()
		contentRepo = agentcontentmemory.New()
		agentOpRepo = agentopmemory.New()
		telegramRepo = telegrammemory.New()
		cryptoKeyRepo = cryptokeymemory.New()
		telegramSettingRepo = telegramsettingmemory.New()
		telegramProcessingRepo = telegramprocessingmemory.New()
		linearRepo = linearmemory.New()
		linearSettingRepo = linearsettingmemory.New()
		linearStateRepo = linearstatememory.New()
		linearProcessingRepo = linearprocessingmemory.New()
		planeRepo = planememory.New()
		planeInstallationRepo = planeinstallationmemory.New()
		planeInstallStateRepo = planestatememory.New()
		planeProcessingRepo = planeprocessingmemory.New()
		planeSettingRepo = planesettingmemory.New()
	default:
		return nil, fmt.Errorf("unsupported storage backend %q", cfg.StorageBackend)
	}
	if err := planeProcessingRepo.EnsureIndexes(ctx); err != nil {
		return nil, err
	}
	if err := planeInstallationRepo.EnsureIndexes(ctx); err != nil {
		return nil, err
	}
	if err := planeInstallStateRepo.EnsureIndexes(ctx); err != nil {
		return nil, err
	}
	if err := workStationRepo.EnsureIndexes(ctx); err != nil {
		return nil, err
	}
	if err := wsRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create workspace indexes", "err", err)
		return nil, err
	}
	if err := application.BootstrapDefaultWorkspace(ctx, wsRepo, authRepo); err != nil {
		logger.Error("failed to bootstrap default workspace", "err", err)
		return nil, err
	}
	if err := oauthRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create mcp oauth indexes", "err", err)
		return nil, err
	}
	if err := fileRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create agent file indexes", "err", err)
		return nil, err
	}
	if err := skillRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create skill indexes", "err", err)
		return nil, err
	}
	if err := oauthStateRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create oauth state indexes", "err", err)
		return nil, err
	}
	if err := oauthHandoffRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create oauth handoff indexes", "err", err)
		return nil, err
	}
	if err := gitHostRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create git host indexes", "err", err)
		return nil, err
	}
	if err := barkRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create bark destination indexes", "err", err)
		return nil, err
	}
	if err := butterBoxRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create butterbox indexes", "err", err)
		return nil, err
	}
	if err := memoryConfigRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create workspace memory config indexes", "err", err)
		return nil, err
	}
	if err := bindingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create repo binding indexes", "err", err)
		return nil, err
	}
	if err := cacheRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create repo cache indexes", "err", err)
		return nil, err
	}
	if err := contentRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create Agent Content snapshot indexes", "err", err)
		return nil, err
	}
	// The Telegram indexes are the enforcement point for global Bot
	// uniqueness and exact-address uniqueness, so a failure here is fatal
	// rather than a warning: without them concurrent creates would silently
	// register two Channels for one Bot.
	if err := telegramRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create telegram indexes", "err", err)
		return nil, err
	}
	if err := cryptoKeyRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create crypto key indexes", "err", err)
		return nil, err
	}
	if err := telegramSettingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create telegram settings indexes", "err", err)
		return nil, err
	}
	// The (channel, update) unique index is the dedupe guarantee and the TTL
	// index is what bounds Telegram content retention; both are fatal.
	if err := telegramProcessingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create telegram processing indexes", "err", err)
		return nil, err
	}
	// The Linear client ID index is what keeps one Linear app from being
	// registered twice, so a failure is fatal like Telegram's.
	if err := linearRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create linear indexes", "err", err)
		return nil, err
	}
	if err := linearSettingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create linear settings indexes", "err", err)
		return nil, err
	}
	if err := linearStateRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create linear install state indexes", "err", err)
		return nil, err
	}
	// The (app, delivery) unique index is the dedupe guarantee and the TTL
	// index bounds retention of Linear replies; both are fatal.
	if err := linearProcessingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create linear processing indexes", "err", err)
		return nil, err
	}
	// The Plane (provider profile, client ID) index is what keeps one Plane
	// app from being registered twice, so a failure is fatal like Linear's.
	if err := planeRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create plane indexes", "err", err)
		return nil, err
	}
	if err := planeSettingRepo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create plane settings indexes", "err", err)
		return nil, err
	}
	if err := applyActiveContent(ctx, cfg.Agents, bindingRepo, contentRepo); err != nil {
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
	oauthSvc := mcpoauth.NewService(oauthRepo, mcpoauth.NewMemoryFlowStore(), oauthConfigProvider)
	mcpAuthResolver := mcpoauth.NewResolver(oauthRepo, oauthConfigProvider)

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
	boxKeyring := secretbox.NewKeyring(cryptoKeyRepo)
	boxBuilders := &internalagent.BoxAgentBuilders{
		Pi:     pibox.AgentBuilder(pibox.NewFactory(butterBoxRepo, boxKeyring)),
		Cursor: cursorbox.AgentBuilder(cursorbox.NewFactory(butterBoxRepo, boxKeyring)),
	}

	// Workspace/Agent Memory (ADR-0013) lives on each workspace's mem0 OSS
	// server; the service resolves the WorkspaceMemoryConfig per call and is
	// a no-op for workspaces without an enabled one.
	memorySvc := mem0memory.New(memoryconn.NewResolver(memoryConfigRepo, secretbox.NewKeyring(cryptoKeyRepo)))

	// Build runner service.
	logger.Info("building runner service", "agent_count", len(cfg.Agents))
	runnerSvc, err := runner.NewServiceWithMCPHTTPClientFactory(ctx, cfg.Agents, cfg.ModelProviders, cfg.ModelGroups, cfg.MCPServerConfigs, cfg.RemoteAgents, daemonRegistry, sessionSvc, memorySvc, artifactSvc, fileRepo, cfg.AgentFiles.EffectiveMaxFileBytes(), skillRepo, pluginConfig, mcpAuthResolver, boxBuilders)
	if err == nil {
		runnerSvc.SetInvocationRecorder(invRepo)
		runnerSvc.SetMemoryHooks(memoryhook.New(memorySvc, sessionSvc))
	}
	if err != nil {
		logger.Error("failed to build runner service", "err", err)
		return nil, err
	}

	automationDefRepo := internalautomation.NewMongoDefinitionRepo(db)
	automationRunRepo := internalautomation.NewMongoRunRepo(db)
	automationStepRepo := internalautomation.NewMongoStepRunRepo(db)
	for name, repo := range map[string]interface{ EnsureIndexes(context.Context) error }{
		"automation definitions": automationDefRepo,
		"automation runs":        automationRunRepo,
		"automation step runs":   automationStepRepo,
	} {
		if err := repo.EnsureIndexes(ctx); err != nil {
			logger.Error("failed to create automation indexes", "repo", name, "err", err)
			return nil, err
		}
	}
	// One instance ID for this Pod's automation leases: scheduler leadership
	// and the per-automation run locks.
	automationInstanceID := uuid.NewString()
	automationEngine := internalautomation.NewEngine(automationDefRepo, automationRunRepo, automationStepRepo, internalautomation.EngineOptions{
		Runner:          runnerSvc,
		NotifyGroupRepo: notifyGroupRepo,
		SessionService:  sessionSvc,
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
	automationScheduler, err := internalautomation.NewScheduler(ctx, automationDefRepo, automationEngine)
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
	startInvocationSweep(ctx, invRepo, live, invocation.LegacyStaleAge)

	// TEMPORARY (#411): delete the old dashboard Chat's leftover web-chat
	// data, in the background and on one Pod, unless
	// maintenance.delete_web_chat is false (webchat_cleanup.go). Remove it in
	// a later release, once it has run in production.
	newWebChatCleanup(cfg.Maintenance, db, rdb, live.instanceID, logger).start(ctx)

	// Final Agent-ID cutover verifier (issue #241, replaces the retired #213
	// startup backfill): read-only, logs each record that still violates the
	// agent_id contract so operators can fix it. Never blocks startup.
	if findings, vErr := application.RunAgentIDCutoverVerifier(ctx, application.AgentCutoverSources{
		Agents:       agentRepo,
		Channels:     channelRepo,
		Automations:  automationDefRepo,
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

	planeDeliveryStore := planedeliverymongo.New(db)
	if err := planeDeliveryStore.EnsureIndexes(ctx); err != nil {
		return nil, err
	}
	stores, err := planediagfactory.New(ctx, db)
	if err != nil {
		return nil, err
	}
	profile, err := planeProfileProvider(cfg)()
	if err != nil {
		_ = rdb.Close()
		_ = db.Client().Disconnect(ctx)
		return nil, err
	}
	if profile.APIBaseURL == "" {
		_ = rdb.Close()
		_ = db.Client().Disconnect(ctx)
		return nil, fmt.Errorf("plane activity API credential is missing")
	}
	tokenSource := &planedeliveryrepo.InstallationTokenSource{Apps: planeRepo, Installations: planeInstallationRepo, Keyring: secretbox.NewKeyring(cryptoKeyRepo), Client: planeapi.NewClient(http.DefaultClient, profile), FencedLease: &planedeliveryrepo.RedisFencedTokenLease{Client: rdb, Prefix: "butter:"}, Owner: live.instanceID}
	activityClient := planedeliveryrepo.NewActivityHTTPClient(profile.APIBaseURL, http.DefaultClient, tokenSource.Token)
	lease := &planedeliveryrepo.RedisFencedTokenLease{Client: rdb, Prefix: "butter:"}
	runtime, err := (planedeliveryrepo.PlaneRuntimeFactory{}).Build(planedeliveryrepo.PlaneRuntimeDependencies{Installations: planeInstallationRepo, Invocations: invRepo, Queue: planedeliveryrepo.NewQueue(rdb), Resolver: scopedPlaneResolver{apps: planeRepo, installations: planeInstallationRepo}, Runner: runnerSvc, Activity: activityClient, Token: tokenSource.Token, Delivery: planeDeliveryStore, Processing: planeProcessingRepo, Progress: stores.Progress, Diagnostics: stores.Diagnostics, TokenLease: lease, Consumer: live.instanceID})
	if err != nil {
		_ = rdb.Close()
		_ = db.Client().Disconnect(ctx)
		return nil, err
	}
	owner := planedeliveryrepo.NewPlaneResourceOwner(planedeliveryrepo.NewRuntimeCoordinator(runtime), rdb, planedeliveryrepo.CloseFunc(func() error { return db.Client().Disconnect(context.Background()) }))
	if err := owner.Start(ctx); err != nil {
		owner.Stop()
		_ = rdb.Close()
		_ = db.Client().Disconnect(ctx)
		return nil, err
	}
	return &BootstrapResult{
		RunnerSvc:              runnerSvc,
		SessionSvc:             sessionSvc,
		SessionTitleStore:      newMongoTitleStore(sessionSvc),
		SessionWSStore:         sessionSvc,
		SessionReadStore:       newMongoReadStore(sessionSvc),
		AutomationEngine:       automationEngine,
		AutomationScheduler:    automationScheduler,
		AutomationDefRepo:      automationDefRepo,
		AutomationRunRepo:      automationRunRepo,
		AutomationStepRepo:     automationStepRepo,
		ChannelMgr:             mgr,
		MongoDB:                db,
		Redis:                  rdb,
		AuthRepo:               authRepo,
		OAuthStateRepo:         oauthStateRepo,
		OAuthHandoffRepo:       oauthHandoffRepo,
		OAuthProviders:         oauthProviders,
		APITokenRepo:           tokenRepo,
		InvocationRepo:         invRepo,
		InputPartRepo:          inputPartRepo,
		WorkspaceRepo:          wsRepo,
		MCPOAuthRepo:           oauthRepo,
		MCPOAuthSvc:            oauthSvc,
		MCPAuthResolver:        mcpAuthResolver,
		AgentFileRepo:          fileRepo,
		GitHostRepo:            gitHostRepo,
		ButterBoxRepo:          butterBoxRepo,
		BarkRepo:               barkRepo,
		MemoryConfigRepo:       memoryConfigRepo,
		WorkStationRepo:        workStationRepo,
		RepoBindingRepo:        bindingRepo,
		TelegramRepo:           telegramRepo,
		TelegramSettingRepo:    telegramSettingRepo,
		TelegramProcessingRepo: telegramProcessingRepo,
		LinearRepo:             linearRepo,
		LinearSettingRepo:      linearSettingRepo,
		LinearStateRepo:        linearStateRepo,
		LinearProcessingRepo:   linearProcessingRepo,
		PlaneRepo:              planeRepo,
		PlaneInstallationRepo:  planeInstallationRepo,
		PlaneDeliveryStore:     planeDeliveryStore,
		PlaneProgressStore:     stores.Progress,
		PlaneDiagnosticStore:   stores.Diagnostics,
		PlaneResources:         owner,
		PlaneRuntime:           runtime,
		PlaneActivityClient:    activityClient,
		PlaneWorker:            runtime.Worker,
		PlaneProcessingRepo:    planeProcessingRepo,
		PlaneInstallStateRepo:  planeInstallStateRepo,
		PlaneSettingRepo:       planeSettingRepo,
		CryptoKeyRepo:          cryptoKeyRepo,
		RepoCacheRepo:          cacheRepo,
		AgentContentRepo:       contentRepo,
		AgentOperationRepo:     agentOpRepo,
		SkillRepo:              skillRepo,
		SkillMDMaxBytes:        cfg.Skills.EffectiveMaxSkillMDBytes(),
		SkillResourceMaxCount:  cfg.Skills.EffectiveMaxResourcesPerSkill(),
		AgentFileMaxBytes:      cfg.AgentFiles.EffectiveMaxFileBytes(),
		LangfuseHost:           cfg.Langfuse.Host,
		SessionCounter:         sessionSvc.CountSessions,
		ChatTitleModel:         cfg.ChatTitleModel,
	}, nil
}
