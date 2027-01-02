package app

import (
	"context"

	"github.com/redis/go-redis/v9"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/objectstore"
	agentcontentrepo "go.orx.me/apps/butter/internal/repo/agentcontent"
	agentcontentmemory "go.orx.me/apps/butter/internal/repo/agentcontent/memory"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	agentfilememory "go.orx.me/apps/butter/internal/repo/agentfile/memory"
	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	agentopmemory "go.orx.me/apps/butter/internal/repo/agentop/memory"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	apitokenmemory "go.orx.me/apps/butter/internal/repo/apitoken/memory"
	"go.orx.me/apps/butter/internal/repo/auth"
	authmemory "go.orx.me/apps/butter/internal/repo/auth/memory"
	authsettingrepo "go.orx.me/apps/butter/internal/repo/authsetting"
	authsettingmemory "go.orx.me/apps/butter/internal/repo/authsetting/memory"
	avatarrepo "go.orx.me/apps/butter/internal/repo/avatar"
	avatarmemory "go.orx.me/apps/butter/internal/repo/avatar/memory"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	barkmemory "go.orx.me/apps/butter/internal/repo/bark/memory"
	butterboxrepo "go.orx.me/apps/butter/internal/repo/butterbox"
	butterboxmemory "go.orx.me/apps/butter/internal/repo/butterbox/memory"
	cryptokeyrepo "go.orx.me/apps/butter/internal/repo/cryptokey"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	deploymentsettingrepo "go.orx.me/apps/butter/internal/repo/deploymentsetting"
	deploymentsettingmemory "go.orx.me/apps/butter/internal/repo/deploymentsetting/memory"
	githostrepo "go.orx.me/apps/butter/internal/repo/githost"
	githostmemory "go.orx.me/apps/butter/internal/repo/githost/memory"
	"go.orx.me/apps/butter/internal/repo/invocation"
	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	linearrepo "go.orx.me/apps/butter/internal/repo/linear"
	linearmemory "go.orx.me/apps/butter/internal/repo/linear/memory"
	linearprocessingrepo "go.orx.me/apps/butter/internal/repo/linearprocessing"
	linearprocessingmemory "go.orx.me/apps/butter/internal/repo/linearprocessing/memory"
	linearsettingrepo "go.orx.me/apps/butter/internal/repo/linearsetting"
	linearsettingmemory "go.orx.me/apps/butter/internal/repo/linearsetting/memory"
	linearstaterepo "go.orx.me/apps/butter/internal/repo/linearstate"
	linearstatememory "go.orx.me/apps/butter/internal/repo/linearstate/memory"
	loginproviderrepo "go.orx.me/apps/butter/internal/repo/loginprovider"
	loginprovidermemory "go.orx.me/apps/butter/internal/repo/loginprovider/memory"
	mcpgatewayrepo "go.orx.me/apps/butter/internal/repo/mcpgateway"
	mcpgatewaymemory "go.orx.me/apps/butter/internal/repo/mcpgateway/memory"
	mcpoauthrepo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	mcpoauthmemory "go.orx.me/apps/butter/internal/repo/mcpoauth/memory"
	memoryconfigrepo "go.orx.me/apps/butter/internal/repo/memoryconfig"
	memoryconfigmem "go.orx.me/apps/butter/internal/repo/memoryconfig/memory"
	"go.orx.me/apps/butter/internal/repo/oauthhandoff"
	oauthhandoffmemory "go.orx.me/apps/butter/internal/repo/oauthhandoff/memory"
	"go.orx.me/apps/butter/internal/repo/oauthstate"
	oauthstatememory "go.orx.me/apps/butter/internal/repo/oauthstate/memory"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	planememory "go.orx.me/apps/butter/internal/repo/plane/memory"
	planeinstallationrepo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	planeinstallationmemory "go.orx.me/apps/butter/internal/repo/planeinstallation/memory"
	planeprocessingrepo "go.orx.me/apps/butter/internal/repo/planeprocessing"
	planeprocessingmemory "go.orx.me/apps/butter/internal/repo/planeprocessing/memory"
	"go.orx.me/apps/butter/internal/repo/planeprogress"
	planeprogressmemory "go.orx.me/apps/butter/internal/repo/planeprogress/memory"
	planesettingrepo "go.orx.me/apps/butter/internal/repo/planesetting"
	planesettingmemory "go.orx.me/apps/butter/internal/repo/planesetting/memory"
	planestaterepo "go.orx.me/apps/butter/internal/repo/planestate"
	planestatememory "go.orx.me/apps/butter/internal/repo/planestate/memory"
	quotarepo "go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	repobindingrepo "go.orx.me/apps/butter/internal/repo/repobinding"
	repobindingmemory "go.orx.me/apps/butter/internal/repo/repobinding/memory"
	"go.orx.me/apps/butter/internal/repo/repocache"
	repocachememory "go.orx.me/apps/butter/internal/repo/repocache/memory"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	skillmemory "go.orx.me/apps/butter/internal/repo/skill/memory"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	telegrammemory "go.orx.me/apps/butter/internal/repo/telegram/memory"
	telegramprocessingrepo "go.orx.me/apps/butter/internal/repo/telegramprocessing"
	telegramprocessingmemory "go.orx.me/apps/butter/internal/repo/telegramprocessing/memory"
	telegramsettingrepo "go.orx.me/apps/butter/internal/repo/telegramsetting"
	telegramsettingmemory "go.orx.me/apps/butter/internal/repo/telegramsetting/memory"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	workspacememory "go.orx.me/apps/butter/internal/repo/workspace/memory"
	internalautomation "go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/plane"
	sessionmemory "go.orx.me/apps/butter/internal/runtime/session/memory"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/workstation"
	workstationmemory "go.orx.me/apps/butter/internal/workstation/memory"
)

// storage is everything the configured storage backend persists.
type storage struct {
	sessions               sessionstore.Store
	userRepo               auth.UserRepository
	tokenRepo              apitoken.Repository
	invRepo                invocation.Repository
	wsRepo                 workspacerepo.Repository
	quotaRepo              quotarepo.Repository
	oauthRepo              mcpoauthrepo.Repository
	mcpGatewayRepo         mcpgatewayrepo.Repository
	fileRepo               agentfile.Repository
	skillRepo              skillrepo.Repository
	avatarRepo             avatarrepo.Repository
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
	authSettingRepo        authsettingrepo.Repository
	deploymentSettingRepo  deploymentsettingrepo.Repository
	loginProviderRepo      loginproviderrepo.Repository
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

	automationDefRepo  internalautomation.DefinitionRepo
	automationRunRepo  internalautomation.RunRepo
	automationStepRepo internalautomation.StepRunRepo

	planeDeliveryStore   plane.DeliveryStore
	planeProgressStore   planeprogress.Repository
	planeDiagnosticStore plane.DiagnosticStore

	// eraseRows deletes what the database holds of a deleted workspace, except
	// for what sessions, skillRepo, fileRepo and avatarRepo hold. The memory backend has none.
	eraseRows func(ctx context.Context, workspaceID string) error

	// probe is nil when the backend has no database.
	probe application.StorageProbe
	close func(context.Context) error
}

// openStorage opens the backend cfg selects. owner is stamped on the
// Invocation records this process creates. rdb is for the PostgreSQL backend,
// which leaves short-lived states to Redis.
func openStorage(ctx context.Context, cfg *config.AppConfig, owner string, rdb *redis.Client) (*storage, error) {
	backend, err := cfg.Backend()
	if err != nil {
		return nil, err
	}
	if backend == config.BackendMemory {
		return newMemoryStorage(owner, avatarObjects(cfg)), nil
	}
	return openPostgresStorage(ctx, cfg, owner, rdb)
}

func newMemoryStorage(owner string, avatars objectstore.Store) *storage {
	st := &storage{close: func(context.Context) error { return nil }}
	limits := quotamemory.New()
	st.quotaRepo = limits
	sessions := sessionmemory.New()
	sessions.SetStorage(limits)
	st.sessions = sessions
	st.userRepo = authmemory.New()
	st.tokenRepo = apitokenmemory.New()
	st.invRepo = invocationmemory.New().WithOwner(owner)
	workspaces := workspacememory.New()
	workspaces.SetLimits(limits)
	st.wsRepo = workspaces
	st.oauthRepo = mcpoauthmemory.New()
	st.mcpGatewayRepo = mcpgatewaymemory.New()
	files := agentfilememory.New()
	files.SetStorage(limits)
	st.fileRepo = files
	skills := skillmemory.New()
	skills.SetLimits(limits)
	skills.SetStorage(limits)
	st.skillRepo = skills
	st.avatarRepo = avatarmemory.New(avatars)
	st.oauthStateRepo = oauthstatememory.New()
	st.oauthHandoffRepo = oauthhandoffmemory.New()
	st.gitHostRepo = githostmemory.New()
	st.butterBoxRepo = butterboxmemory.New()
	st.barkRepo = barkmemory.New()
	st.memoryConfigRepo = memoryconfigmem.New()
	st.workStationRepo = workstationmemory.New()
	st.bindingRepo = repobindingmemory.New()
	st.cacheRepo = repocachememory.New()
	st.contentRepo = agentcontentmemory.New()
	st.agentOpRepo = agentopmemory.New()
	st.telegramRepo = telegrammemory.New()
	st.cryptoKeyRepo = cryptokeymemory.New()
	st.authSettingRepo = authsettingmemory.New()
	st.deploymentSettingRepo = deploymentsettingmemory.New()
	st.loginProviderRepo = loginprovidermemory.New()
	st.telegramSettingRepo = telegramsettingmemory.New()
	st.telegramProcessingRepo = telegramprocessingmemory.New()
	st.linearRepo = linearmemory.New()
	st.linearSettingRepo = linearsettingmemory.New()
	st.linearStateRepo = linearstatememory.New()
	st.linearProcessingRepo = linearprocessingmemory.New()
	st.planeRepo = planememory.New()
	st.planeInstallationRepo = planeinstallationmemory.New()
	st.planeInstallStateRepo = planestatememory.New()
	st.planeProcessingRepo = planeprocessingmemory.New()
	st.planeSettingRepo = planesettingmemory.New()
	automations := internalautomation.NewMemoryDefinitionRepo()
	automations.SetLimits(limits)
	st.automationDefRepo = automations
	st.automationRunRepo = internalautomation.NewMemoryRunRepo()
	st.automationStepRepo = internalautomation.NewMemoryStepRunRepo()
	st.planeDeliveryStore = plane.NewMemoryDeliveryStore()
	st.planeProgressStore = planeprogressmemory.New()
	st.planeDiagnosticStore = plane.NewMemoryDiagnosticStore()
	return st
}
