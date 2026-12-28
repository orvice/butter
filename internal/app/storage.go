package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"butterfly.orx.me/core/log"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/postgres"
	agentcontentrepo "go.orx.me/apps/butter/internal/repo/agentcontent"
	agentcontentmemory "go.orx.me/apps/butter/internal/repo/agentcontent/memory"
	agentcontentmongo "go.orx.me/apps/butter/internal/repo/agentcontent/mongo"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	agentfilememory "go.orx.me/apps/butter/internal/repo/agentfile/memory"
	agentfilemongo "go.orx.me/apps/butter/internal/repo/agentfile/mongo"
	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	agentopmemory "go.orx.me/apps/butter/internal/repo/agentop/memory"
	agentopmongo "go.orx.me/apps/butter/internal/repo/agentop/mongo"
	agentoppostgres "go.orx.me/apps/butter/internal/repo/agentop/postgres"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	apitokenmemory "go.orx.me/apps/butter/internal/repo/apitoken/memory"
	apitokenmongo "go.orx.me/apps/butter/internal/repo/apitoken/mongo"
	"go.orx.me/apps/butter/internal/repo/auth"
	authmemory "go.orx.me/apps/butter/internal/repo/auth/memory"
	authmongo "go.orx.me/apps/butter/internal/repo/auth/mongo"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	barkmemory "go.orx.me/apps/butter/internal/repo/bark/memory"
	barkmongo "go.orx.me/apps/butter/internal/repo/bark/mongo"
	butterboxrepo "go.orx.me/apps/butter/internal/repo/butterbox"
	butterboxmemory "go.orx.me/apps/butter/internal/repo/butterbox/memory"
	butterboxmongo "go.orx.me/apps/butter/internal/repo/butterbox/mongo"
	cryptokeyrepo "go.orx.me/apps/butter/internal/repo/cryptokey"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	cryptokeymongo "go.orx.me/apps/butter/internal/repo/cryptokey/mongo"
	githostrepo "go.orx.me/apps/butter/internal/repo/githost"
	githostmemory "go.orx.me/apps/butter/internal/repo/githost/memory"
	githostmongo "go.orx.me/apps/butter/internal/repo/githost/mongo"
	"go.orx.me/apps/butter/internal/repo/inputpart"
	inputpartmongo "go.orx.me/apps/butter/internal/repo/inputpart/mongo"
	"go.orx.me/apps/butter/internal/repo/invocation"
	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	invocationmongo "go.orx.me/apps/butter/internal/repo/invocation/mongo"
	invocationpostgres "go.orx.me/apps/butter/internal/repo/invocation/postgres"
	linearrepo "go.orx.me/apps/butter/internal/repo/linear"
	linearmemory "go.orx.me/apps/butter/internal/repo/linear/memory"
	linearmongo "go.orx.me/apps/butter/internal/repo/linear/mongo"
	linearprocessingrepo "go.orx.me/apps/butter/internal/repo/linearprocessing"
	linearprocessingmemory "go.orx.me/apps/butter/internal/repo/linearprocessing/memory"
	linearprocessingmongo "go.orx.me/apps/butter/internal/repo/linearprocessing/mongo"
	linearprocessingpostgres "go.orx.me/apps/butter/internal/repo/linearprocessing/postgres"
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
	planememory "go.orx.me/apps/butter/internal/repo/plane/memory"
	planemongo "go.orx.me/apps/butter/internal/repo/plane/mongo"
	planedeliverymongo "go.orx.me/apps/butter/internal/repo/planedelivery/mongo"
	planedeliverypostgres "go.orx.me/apps/butter/internal/repo/planedelivery/postgres"
	planediagnosticmongo "go.orx.me/apps/butter/internal/repo/planediagnostic/mongo"
	planediagnosticpostgres "go.orx.me/apps/butter/internal/repo/planediagnostic/postgres"
	planeinstallationrepo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	planeinstallationmemory "go.orx.me/apps/butter/internal/repo/planeinstallation/memory"
	planeinstallationmongo "go.orx.me/apps/butter/internal/repo/planeinstallation/mongo"
	planeprocessingrepo "go.orx.me/apps/butter/internal/repo/planeprocessing"
	planeprocessingmemory "go.orx.me/apps/butter/internal/repo/planeprocessing/memory"
	planeprocessingmongo "go.orx.me/apps/butter/internal/repo/planeprocessing/mongo"
	planeprocessingpostgres "go.orx.me/apps/butter/internal/repo/planeprocessing/postgres"
	"go.orx.me/apps/butter/internal/repo/planeprogress"
	planeprogressmemory "go.orx.me/apps/butter/internal/repo/planeprogress/memory"
	planeprogressmongo "go.orx.me/apps/butter/internal/repo/planeprogress/mongo"
	planeprogresspostgres "go.orx.me/apps/butter/internal/repo/planeprogress/postgres"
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
	repocachepostgres "go.orx.me/apps/butter/internal/repo/repocache/postgres"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	skillmemory "go.orx.me/apps/butter/internal/repo/skill/memory"
	skillmongo "go.orx.me/apps/butter/internal/repo/skill/mongo"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	telegrammemory "go.orx.me/apps/butter/internal/repo/telegram/memory"
	telegrammongo "go.orx.me/apps/butter/internal/repo/telegram/mongo"
	telegramprocessingrepo "go.orx.me/apps/butter/internal/repo/telegramprocessing"
	telegramprocessingmemory "go.orx.me/apps/butter/internal/repo/telegramprocessing/memory"
	telegramprocessingmongo "go.orx.me/apps/butter/internal/repo/telegramprocessing/mongo"
	telegramprocessingpostgres "go.orx.me/apps/butter/internal/repo/telegramprocessing/postgres"
	telegramsettingrepo "go.orx.me/apps/butter/internal/repo/telegramsetting"
	telegramsettingmemory "go.orx.me/apps/butter/internal/repo/telegramsetting/memory"
	telegramsettingmongo "go.orx.me/apps/butter/internal/repo/telegramsetting/mongo"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	workspacememory "go.orx.me/apps/butter/internal/repo/workspace/memory"
	workspacemongo "go.orx.me/apps/butter/internal/repo/workspace/mongo"
	internalautomation "go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/plane"
	sessionmemory "go.orx.me/apps/butter/internal/runtime/session/memory"
	mongosession "go.orx.me/apps/butter/internal/runtime/session/mongo"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/secretbox"
	"go.orx.me/apps/butter/internal/workstation"
	workstationmemory "go.orx.me/apps/butter/internal/workstation/memory"
	workstationmongo "go.orx.me/apps/butter/internal/workstation/mongostore"
)

// errPostgresIncomplete is why storage_backend "postgres" does not start yet.
var errPostgresIncomplete = errors.New(`storage backend "postgres" cannot be used yet: the database is reachable and migrated, but most repositories have no PostgreSQL implementation`)

// newPostgresStorage opens the PostgreSQL backend and fills in the stores that
// have an implementation.
func newPostgresStorage(ctx context.Context, cfg *config.AppConfig, owner string) (*storage, error) {
	client, db, err := postgres.Open(ctx, cfg.Postgres)
	if err != nil {
		return nil, err
	}
	return buildPostgresStorage(client, db, owner), nil
}

// buildPostgresStorage fills in the stores PostgreSQL serves. It is not yet a
// complete backend — the remaining repositories and the production cutover
// belong to later slices — so openStorage still refuses to start on it. Wiring
// them here keeps one place that knows which stores PostgreSQL serves.
func buildPostgresStorage(client *ent.Client, db *sql.DB, owner string) *storage {
	st := &storage{close: func(context.Context) error { return db.Close() }}
	st.invRepo = invocationpostgres.New(client).WithOwner(owner)
	st.agentOpRepo = agentoppostgres.New(client)
	st.telegramProcessingRepo = telegramprocessingpostgres.New(client)
	st.linearProcessingRepo = linearprocessingpostgres.New(client)
	st.planeProcessingRepo = planeprocessingpostgres.New(client)
	st.planeProgressStore = planeprogresspostgres.New(client)
	st.planeDeliveryStore = planedeliverypostgres.New(client)
	st.planeDiagnosticStore = planediagnosticpostgres.New(client)
	st.cacheRepo = repocachepostgres.New(client)
	st.automationDefRepo = internalautomation.NewPostgresDefinitionStore(client)
	st.automationRunRepo = internalautomation.NewPostgresRunStore(client)
	st.automationStepRepo = internalautomation.NewPostgresStepRunStore(client)
	return st
}

// postgresCleanupTasks is every janitor task the PostgreSQL backend registers.
// The retention periods follow the configuration the way the Mongo TTL indexes
// do, so one backend's expiry is the other's.
func postgresCleanupTasks(cfg *config.AppConfig) []postgres.CleanupTask {
	tasks := append([]postgres.CleanupTask{},
		invocationpostgres.CleanupTasks(cfg.Invocations.EffectiveRetention())...)
	tasks = append(tasks, planediagnosticpostgres.CleanupTasks()...)
	tasks = append(tasks, telegramprocessingpostgres.CleanupTasks()...)
	tasks = append(tasks, linearprocessingpostgres.CleanupTasks()...)
	tasks = append(tasks, planeprogresspostgres.CleanupTasks()...)
	tasks = append(tasks, planedeliverypostgres.CleanupTasks()...)
	tasks = append(tasks, internalautomation.CleanupTasks()...)
	return tasks
}

// storage is everything the configured storage backend persists.
type storage struct {
	sessions  sessionstore.Store
	userRepo  auth.UserRepository
	tokenRepo apitoken.Repository
	invRepo   invocation.Repository
	// inputPartRepo is nil except on MongoDB: it only deletes the input parts the
	// retired async chat left there (#410).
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

	automationDefRepo  internalautomation.DefinitionRepo
	automationRunRepo  internalautomation.RunRepo
	automationStepRepo internalautomation.StepRunRepo

	planeDeliveryStore   plane.DeliveryStore
	planeProgressStore   planeprogress.Repository
	planeDiagnosticStore plane.DiagnosticStore

	// probe is nil when the backend has no database.
	probe application.StorageProbe
	close func(context.Context) error
}

// openStorage opens the backend cfg selects. owner is stamped on the
// Invocation records this process creates. Only the MongoDB backend connects
// to MongoDB.
func openStorage(ctx context.Context, cfg *config.AppConfig, owner string) (*storage, error) {
	switch backend := strings.ToLower(strings.TrimSpace(cfg.StorageBackend)); backend {
	case "", "mongo":
		return openMongoStorage(ctx, cfg, owner)
	case "memory":
		return newMemoryStorage(owner), nil
	case "postgres":
		// Connect, migrate and build what exists, then refuse: a half-open
		// backend that answered some reads and not others would be worse than
		// one that does not start. The stores it did build are the ones the
		// later slices and the janitor tasks below rely on.
		st, err := newPostgresStorage(ctx, cfg, owner)
		if err != nil {
			return nil, err
		}
		if err := st.close(context.WithoutCancel(ctx)); err != nil {
			return nil, err
		}
		return nil, errPostgresIncomplete
	default:
		return nil, fmt.Errorf("unsupported storage backend %q", cfg.StorageBackend)
	}
}

// mongoProbe reports whether the MongoDB server answers.
type mongoProbe struct{ db *mongo.Database }

func (p mongoProbe) Name() string                   { return p.db.Name() }
func (p mongoProbe) Ping(ctx context.Context) error { return p.db.Client().Ping(ctx, nil) }

func openMongoStorage(ctx context.Context, cfg *config.AppConfig, owner string) (*storage, error) {
	logger := log.FromContext(ctx)
	db, err := connectMongo(ctx, cfg)
	if err != nil {
		return nil, err
	}
	st := &storage{probe: mongoProbe{db}, close: db.Client().Disconnect}
	sessions, err := mongosession.New(ctx, db)
	if err != nil {
		logger.Error("failed to create mongo session service", "err", err)
		return nil, err
	}
	st.sessions = sessions
	st.userRepo = authmongo.New(db)
	st.tokenRepo = apitokenmongo.New(db)
	invMongo := invocationmongo.New(db).WithOwner(owner)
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
	st.invRepo = invMongo
	ipMongo := inputpartmongo.New(db)
	if err := ipMongo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create input part indexes", "err", err)
		return nil, err
	}
	st.inputPartRepo = ipMongo
	st.wsRepo = workspacemongo.New(db)
	st.oauthRepo = mcpoauthmongo.New(db)
	st.fileRepo = agentfilemongo.New(db, setupAgentFileContentStore(ctx, cfg))
	st.skillRepo = skillmongo.New(db, setupSkillContentStore(ctx, cfg))
	st.oauthStateRepo = oauthstatemongo.New(db)
	st.oauthHandoffRepo = oauthhandoffmongo.New(db)
	st.gitHostRepo = githostmongo.New(db)
	st.butterBoxRepo = butterboxmongo.New(db)
	st.barkRepo = barkmongo.New(db)
	st.memoryConfigRepo = memoryconfigmongo.New(db)
	st.workStationRepo = workstationmongo.New(db)
	st.bindingRepo = repobindingmongo.New(db)
	st.cacheRepo = repocachemongo.New(db)
	st.contentRepo = agentcontentmongo.New(db)
	agentOpMongo := agentopmongo.New(db)
	if err := agentOpMongo.EnsureIndexes(ctx); err != nil {
		logger.Error("failed to create agent operation indexes", "err", err)
		return nil, err
	}
	st.agentOpRepo = agentOpMongo
	st.telegramRepo = telegrammongo.New(db)
	st.cryptoKeyRepo = cryptokeymongo.New(db)
	st.telegramSettingRepo = telegramsettingmongo.New(db)
	st.telegramProcessingRepo = telegramprocessingmongo.New(db)
	st.linearRepo = linearmongo.New(db)
	st.linearSettingRepo = linearsettingmongo.New(db)
	st.linearStateRepo = linearstatemongo.New(db)
	st.linearProcessingRepo = linearprocessingmongo.New(db)
	st.planeRepo = planemongo.New(db)
	st.planeInstallationRepo = planeinstallationmongo.New(db, secretbox.NewKeyring(st.cryptoKeyRepo))
	st.planeInstallStateRepo = planestatemongo.New(db)
	st.planeProcessingRepo = planeprocessingmongo.New(db)
	st.planeSettingRepo = planesettingmongo.New(db)
	st.automationDefRepo = internalautomation.NewMongoDefinitionRepo(db)
	st.automationRunRepo = internalautomation.NewMongoRunRepo(db)
	st.automationStepRepo = internalautomation.NewMongoStepRunRepo(db)

	deliveries := planedeliverymongo.New(db)
	progress := planeprogressmongo.New(db)
	diagnostics := planediagnosticmongo.New(db)
	for name, store := range map[string]interface{ EnsureIndexes(context.Context) error }{
		"plane delivery":   deliveries,
		"plane progress":   progress,
		"plane diagnostic": diagnostics,
	} {
		if err := store.EnsureIndexes(ctx); err != nil {
			return nil, fmt.Errorf("%s indexes: %w", name, err)
		}
	}
	st.planeDeliveryStore = deliveries
	st.planeProgressStore = progress
	st.planeDiagnosticStore = diagnostics
	return st, nil
}

func newMemoryStorage(owner string) *storage {
	st := &storage{close: func(context.Context) error { return nil }}
	st.sessions = sessionmemory.New()
	st.userRepo = authmemory.New()
	st.tokenRepo = apitokenmemory.New()
	st.invRepo = invocationmemory.New().WithOwner(owner)
	st.wsRepo = workspacememory.New()
	st.oauthRepo = mcpoauthmemory.New()
	st.fileRepo = agentfilememory.New()
	st.skillRepo = skillmemory.New()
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
	st.automationDefRepo = internalautomation.NewMemoryDefinitionRepo()
	st.automationRunRepo = internalautomation.NewMemoryRunRepo()
	st.automationStepRepo = internalautomation.NewMemoryStepRunRepo()
	st.planeDeliveryStore = plane.NewMemoryDeliveryStore()
	st.planeProgressStore = planeprogressmemory.New()
	st.planeDiagnosticStore = plane.NewMemoryDiagnosticStore()
	return st
}
