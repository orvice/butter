package app

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/redis/go-redis/v9"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/postgres"
	agentcontentpostgres "go.orx.me/apps/butter/internal/repo/agentcontent/postgres"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	agentfilepostgres "go.orx.me/apps/butter/internal/repo/agentfile/postgres"
	agentoppostgres "go.orx.me/apps/butter/internal/repo/agentop/postgres"
	apitokenpostgres "go.orx.me/apps/butter/internal/repo/apitoken/postgres"
	authpostgres "go.orx.me/apps/butter/internal/repo/auth/postgres"
	avatarpostgres "go.orx.me/apps/butter/internal/repo/avatar/postgres"
	barkpostgres "go.orx.me/apps/butter/internal/repo/bark/postgres"
	butterboxpostgres "go.orx.me/apps/butter/internal/repo/butterbox/postgres"
	configpostgres "go.orx.me/apps/butter/internal/repo/config/postgres"
	cryptokeypostgres "go.orx.me/apps/butter/internal/repo/cryptokey/postgres"
	githostpostgres "go.orx.me/apps/butter/internal/repo/githost/postgres"
	invocationpostgres "go.orx.me/apps/butter/internal/repo/invocation/postgres"
	linearpostgres "go.orx.me/apps/butter/internal/repo/linear/postgres"
	linearprocessingpostgres "go.orx.me/apps/butter/internal/repo/linearprocessing/postgres"
	linearstateredis "go.orx.me/apps/butter/internal/repo/linearstate/redis"
	loginproviderpostgres "go.orx.me/apps/butter/internal/repo/loginprovider/postgres"
	mcpgatewaypostgres "go.orx.me/apps/butter/internal/repo/mcpgateway/postgres"
	mcpoauthpostgres "go.orx.me/apps/butter/internal/repo/mcpoauth/postgres"
	memoryconfigpostgres "go.orx.me/apps/butter/internal/repo/memoryconfig/postgres"
	oauthhandoffredis "go.orx.me/apps/butter/internal/repo/oauthhandoff/redis"
	oauthstateredis "go.orx.me/apps/butter/internal/repo/oauthstate/redis"
	planepostgres "go.orx.me/apps/butter/internal/repo/plane/postgres"
	planedeliverypostgres "go.orx.me/apps/butter/internal/repo/planedelivery/postgres"
	planediagnosticpostgres "go.orx.me/apps/butter/internal/repo/planediagnostic/postgres"
	planeinstallationpostgres "go.orx.me/apps/butter/internal/repo/planeinstallation/postgres"
	planeprocessingpostgres "go.orx.me/apps/butter/internal/repo/planeprocessing/postgres"
	planeprogresspostgres "go.orx.me/apps/butter/internal/repo/planeprogress/postgres"
	planestateredis "go.orx.me/apps/butter/internal/repo/planestate/redis"
	platformsettingpostgres "go.orx.me/apps/butter/internal/repo/platformsetting/postgres"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	repobindingpostgres "go.orx.me/apps/butter/internal/repo/repobinding/postgres"
	repocachepostgres "go.orx.me/apps/butter/internal/repo/repocache/postgres"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	skillpostgres "go.orx.me/apps/butter/internal/repo/skill/postgres"
	telegrampostgres "go.orx.me/apps/butter/internal/repo/telegram/postgres"
	telegramprocessingpostgres "go.orx.me/apps/butter/internal/repo/telegramprocessing/postgres"
	workspacepostgres "go.orx.me/apps/butter/internal/repo/workspace/postgres"
	automationpostgres "go.orx.me/apps/butter/internal/runtime/automation/postgres"
	sessionpostgres "go.orx.me/apps/butter/internal/runtime/session/postgres"
	"go.orx.me/apps/butter/internal/secretbox"
	workstationpostgres "go.orx.me/apps/butter/internal/workstation/postgres"
)

// openPostgres connects and migrates, then checks the buckets the backend
// needs. Everything that opens the backend shares Butterfly's pool, and
// Butterfly closes it.
func openPostgres(ctx context.Context, cfg *config.AppConfig) (*ent.Client, *sql.DB, error) {
	client, db, err := postgres.Open(ctx, cfg.Postgres)
	if err != nil {
		return nil, nil, err
	}
	_, err = openPostgresContent(cfg)
	return client, db, err
}

// postgresProbe reports whether the PostgreSQL server answers.
type postgresProbe struct {
	db   *sql.DB
	name string
}

func (p postgresProbe) Name() string                   { return p.name }
func (p postgresProbe) Ping(ctx context.Context) error { return p.db.PingContext(ctx) }

func openPostgresStorage(ctx context.Context, cfg *config.AppConfig, owner string, rdb *redis.Client) (*storage, error) {
	client, db, err := openPostgres(ctx, cfg)
	if err != nil {
		return nil, err
	}
	content, err := openPostgresContent(cfg)
	if err != nil {
		return nil, err
	}
	st, cleanup := newPostgresStorage(client, rdb, owner, cfg, content)
	probe := postgresProbe{db: db}
	if err := db.QueryRowContext(ctx, `SELECT current_database()`).Scan(&probe.name); err != nil {
		return nil, fmt.Errorf("read the database's name: %w", err)
	}
	st.probe = probe
	postgres.NewJanitor(db, cleanup...).Start(ctx)
	return st, nil
}

// postgresContent is what the PostgreSQL backend keeps in object storage.
type postgresContent struct {
	sessions   objectstore.Store
	skills     skillrepo.ContentStore
	agentFiles agentfile.ContentStore
	avatars    objectstore.Store // nil without a bucket for static files
}

// newPostgresStorage returns the stores and the tasks that delete what they no
// longer need. The states of sign-ins and installations, which are used once and
// within minutes, are kept in Redis.
func newPostgresStorage(client *ent.Client, rdb *redis.Client, owner string, cfg *config.AppConfig, content postgresContent) (*storage, []postgres.CleanupTask) {
	sessions := sessionpostgres.New(client, content.sessions)
	cryptoKeys := cryptokeypostgres.New(client)
	workspaces := workspacepostgres.New(client)
	configs := configpostgres.New(client, secretbox.NewKeyring(cryptoKeys))
	files := agentfilepostgres.New(client, content.agentFiles)
	skills := skillpostgres.New(client, content.skills)
	avatars := avatarpostgres.New(client, content.avatars)
	st := &storage{
		sessions:               sessions,
		userRepo:               authpostgres.New(client),
		tokenRepo:              apitokenpostgres.New(client),
		invRepo:                invocationpostgres.New(client).WithOwner(owner),
		wsRepo:                 workspaces,
		quotaRepo:              quotapostgres.New(client),
		eraseRows:              workspaces.EraseWorkspace,
		oauthRepo:              mcpoauthpostgres.New(client),
		mcpGatewayRepo:         mcpgatewaypostgres.New(client),
		fileRepo:               files,
		skillRepo:              skills,
		avatarRepo:             avatars,
		oauthStateRepo:         oauthstateredis.New(rdb),
		oauthHandoffRepo:       oauthhandoffredis.New(rdb),
		gitHostRepo:            githostpostgres.New(client),
		butterBoxRepo:          butterboxpostgres.New(client),
		barkRepo:               barkpostgres.New(client),
		workStationRepo:        workstationpostgres.New(client),
		memoryConfigRepo:       memoryconfigpostgres.New(client),
		bindingRepo:            repobindingpostgres.New(client),
		cacheRepo:              repocachepostgres.New(client),
		contentRepo:            agentcontentpostgres.New(client),
		agentOpRepo:            agentoppostgres.New(client),
		telegramRepo:           telegrampostgres.New(client),
		cryptoKeyRepo:          cryptoKeys,
		authSettingRepo:        platformsettingpostgres.NewAuth(client),
		deploymentSettingRepo:  platformsettingpostgres.NewDeployment(client),
		loginProviderRepo:      loginproviderpostgres.New(client),
		telegramSettingRepo:    platformsettingpostgres.NewTelegram(client),
		telegramProcessingRepo: telegramprocessingpostgres.New(client),
		linearRepo:             linearpostgres.New(client),
		linearSettingRepo:      platformsettingpostgres.NewLinear(client),
		linearStateRepo:        linearstateredis.New(rdb),
		linearProcessingRepo:   linearprocessingpostgres.New(client),
		planeRepo:              planepostgres.New(client),
		planeInstallationRepo:  planeinstallationpostgres.New(client, secretbox.NewKeyring(cryptoKeys)),
		planeProcessingRepo:    planeprocessingpostgres.New(client),
		planeInstallStateRepo:  planestateredis.New(rdb),
		planeSettingRepo:       platformsettingpostgres.NewPlane(client),
		automationDefRepo:      automationpostgres.NewDefinitionRepo(client),
		automationRunRepo:      automationpostgres.NewRunRepo(client),
		automationStepRepo:     automationpostgres.NewStepRunRepo(client),
		planeDeliveryStore:     planedeliverypostgres.New(client),
		planeProgressStore:     planeprogresspostgres.New(client),
		planeDiagnosticStore:   planediagnosticpostgres.New(client),
		close:                  func(context.Context) error { return nil }, // the pool is Butterfly's
	}
	runs := cfg.Invocations.EffectiveRetention()
	return st, slices.Concat(
		sessions.CleanupTasks(cfg.Sessions.EffectiveRetention()),
		avatars.CleanupTasks(),
		invocationpostgres.CleanupTasks(runs),
		mcpgatewaypostgres.CleanupTasks(),
		planeprocessingpostgres.CleanupTasks(runs),
		planedeliverypostgres.CleanupTasks(runs),
		planeprogresspostgres.CleanupTasks(runs),
		planediagnosticpostgres.CleanupTasks(),
		telegramprocessingpostgres.CleanupTasks(),
		linearprocessingpostgres.CleanupTasks(),
		automationpostgres.CleanupTasks(),
		mcpoauthpostgres.CleanupTasks(),
		files.CleanupTasks(),
		[]postgres.CleanupTask{
			workspaces.CleanupTask(st.eraseWorkspace),
			configs.SealTask(),
			configs.DeletedAgentsTask(),
			skills.SizesTask(),
		},
	)
}
