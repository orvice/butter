package app

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/auth/signin"
	"go.orx.me/apps/butter/internal/barksend"
	"go.orx.me/apps/butter/internal/config"
	httpHandler "go.orx.me/apps/butter/internal/handler/http"
	"go.orx.me/apps/butter/internal/mcpgateway"
	"go.orx.me/apps/butter/internal/mcpoauth"
	workspacemcp "go.orx.me/apps/butter/internal/mcpserver"
	"go.orx.me/apps/butter/internal/netguard"
	"go.orx.me/apps/butter/internal/publicurl"
	"go.orx.me/apps/butter/internal/repo"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	"go.orx.me/apps/butter/internal/repo/auth"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	"go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	linearruntime "go.orx.me/apps/butter/internal/runtime/linear"
	"go.orx.me/apps/butter/internal/runtime/mem0memory"
	"go.orx.me/apps/butter/internal/runtime/memoryconn"
	planeruntime "go.orx.me/apps/butter/internal/runtime/plane"
	"go.orx.me/apps/butter/internal/runtime/runlog"
	"go.orx.me/apps/butter/internal/runtime/runstate"
	"go.orx.me/apps/butter/internal/runtime/sessionguard"
	telegramruntime "go.orx.me/apps/butter/internal/runtime/telegram"
	"go.orx.me/apps/butter/internal/secretbox"
	"go.orx.me/apps/butter/internal/service"
	"go.orx.me/apps/butter/internal/storagequota"
	"go.orx.me/apps/butter/internal/telegramapi"
	"go.orx.me/apps/butter/internal/telegramqueue"
	"go.orx.me/apps/butter/internal/telegramsend"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
)

// Handlers holds all HTTP and ConnectRPC handlers that need post-bootstrap wiring.
type Handlers struct {
	a2aHandler               *httpHandler.A2AHandler
	openAIHandler            *httpHandler.OpenAIHandler
	aguiHandler              *httpHandler.AGUIHandler
	agentSvcServer           *application.AgentServiceServer
	agentFileSvcServer       *application.AgentFileServiceServer
	skillSvcServer           *application.SkillServiceServer
	mcpSvcServer             *application.MCPServerServiceServer
	modelProviderSvcServer   *application.ModelProviderServiceServer
	modelGroupSvcServer      *application.ModelGroupServiceServer
	notifyGroupSvcServer     *application.NotifyGroupServiceServer
	remoteSvcServer          *application.RemoteAgentServiceServer
	automationSvcServer      *application.AutomationServiceServer
	sessionSvcServer         *application.SessionServiceServer
	channelSvcServer         *application.ChannelServiceServer
	dashboardSvcServer       *application.DashboardServiceServer
	daemonSvcServer          *application.DaemonServiceServer
	daemonConnectorHandler   *daemon.GRPCHandler
	apiTokenSvcServer        *application.APITokenServiceServer
	mcpGateway               *mcpgateway.Gateway
	mcpGatewaySvcServer      *application.MCPGatewayServiceServer
	authSvcServer            *application.AuthServiceServer
	signIn                   *signin.Settings
	publicURLs               *publicurl.URLs
	deploymentAdminSvcServer *application.DeploymentAdminServiceServer
	workspaceSvcServer       *application.WorkspaceServiceServer
	gitHostSvcServer         *application.GitHostServiceServer
	butterBoxSvcServer       *application.ButterBoxServiceServer
	barkDestSvcServer        *application.BarkDestinationServiceServer
	workStationSvcServer     *application.WorkStationServiceServer
	workStationHostSvcServer *application.WorkStationHostServiceServer
	stopWorkStation          context.CancelFunc
	workStationDone          chan struct{}
	memoryConfigSvcServer    *application.WorkspaceMemoryConfigServiceServer
	memoriesSvcServer        *application.WorkspaceMemoryServiceServer
	repoBindingSvcServer     *application.RepoBindingServiceServer
	tgChannelSvcServer       *application.TelegramChannelServiceServer
	tgDestinationSvcServer   *application.TelegramDestinationServiceServer
	tgAdminSvcServer         *application.TelegramAdminServiceServer
	tgProcessingSvcServer    *application.TelegramProcessingServiceServer
	linearAppSvcServer       *application.LinearAppServiceServer
	linearAdminSvcServer     *application.LinearAdminServiceServer
	quotaSvcServer           *application.QuotaServiceServer
	uploadSvc                *service.UploadService
	linearProcSvcServer      *application.LinearProcessingServiceServer
	planeAppSvcServer        *application.PlaneAppServiceServer
	planeReceiver            *planeReceiverHolder

	planeAdminSvcServer *application.PlaneAdminServiceServer
	linearReceiver      linearReceiverHolder
	linearWorker        *linearruntime.Worker
	tgReceiver          atomic.Value // *telegram.Receiver
	tgReconciler        *telegramruntime.Reconciler
	tgWorker            *telegramruntime.Worker
	tgPoller            *telegramruntime.Poller
	workspaceMCPSvc     *workspacemcp.Service
	authRepo            atomic.Value // auth.Repository
	apiTokenRepo        atomic.Value // apitoken.Repository
	workspaceRepo       atomic.Value // workspace.Repository
	configStore         *ConfigStore
	configRuntime       *ConfigRuntime
	agentRepo           configrepo.AgentRepository
	mcpServerRepo       configrepo.MCPServerRepository
	modelProviderRepo   configrepo.ModelProviderRepository
	notifyGroupRepo     configrepo.NotifyGroupRepository
	remoteAgentRepo     configrepo.RemoteAgentRepository
	channelRepo         configrepo.ChannelRepository
	cfg                 *config.AppConfig
	reconciler          *Reconciler
}

// Authenticate implements httpHandler.TelegramReceiver. The public callback
// route is registered before bootstrap wires the receiver, so the lookup is
// atomic and a request that arrives too early is told to retry rather than
// panicking.
func (h *Handlers) Authenticate(ctx *gin.Context, channelID, secret string) (telegramruntime.AuthenticatedChannel, error) {
	receiver := h.telegramReceiver()
	if receiver == nil {
		return telegramruntime.AuthenticatedChannel{}, errTelegramReceiveNotReady
	}
	return receiver.Authenticate(ctx.Request.Context(), channelID, secret)
}

// Deliver implements httpHandler.TelegramReceiver.
func (h *Handlers) Deliver(ctx *gin.Context, channel telegramruntime.AuthenticatedChannel, raw []byte) (telegramruntime.Decision, error) {
	receiver := h.telegramReceiver()
	if receiver == nil {
		return telegramruntime.DecisionIgnored, errTelegramReceiveNotReady
	}
	return receiver.Deliver(ctx.Request.Context(), channel, raw)
}

var errTelegramReceiveNotReady = errors.New("telegram receive is not ready")

// telegramFileClientFactory builds a per-request Telegram file client from
// the Channel's current credential. Like the sender, it caches nothing: a
// rotated token must take effect on the next download.
func telegramFileClientFactory(repo telegramrepo.Repository, keyring *secretbox.Keyring) func(context.Context, string, string) (telegramapi.FileClient, error) {
	return func(ctx context.Context, workspaceID, channelID string) (telegramapi.FileClient, error) {
		cred, err := repo.GetChannelCredential(ctx, workspaceID, channelID)
		if err != nil {
			return nil, err
		}
		token, err := keyring.Decrypt(ctx, cred.Ciphertext, cred.KeyID)
		if err != nil {
			return nil, err
		}
		return telegramapi.New(string(token)), nil
	}
}

const (
	// telegramLeaseTTL bounds how long a crashed leader blocks the fleet.
	telegramLeaseTTL = 30 * time.Second
	// telegramReconcileInterval is how often the leader compares desired and
	// observed Webhook registration. Reconciliation is a read unless they
	// differ, so a short interval costs little.
	telegramReconcileInterval = 30 * time.Second
)

func (h *Handlers) telegramReceiver() *telegramruntime.Receiver {
	if h == nil {
		return nil
	}
	v := h.tgReceiver.Load()
	if v == nil {
		return nil
	}
	receiver, _ := v.(*telegramruntime.Receiver)
	return receiver
}

// StopTelegramRuntime halts the reconciler and worker for a graceful exit.
func (h *Handlers) StopTelegramRuntime() {
	if h == nil {
		return
	}
	if h.tgPoller != nil {
		h.tgPoller.Stop()
	}
	if h.tgWorker != nil {
		h.tgWorker.Stop()
	}
	if h.tgReconciler != nil {
		h.tgReconciler.Stop()
	}
}

// gatewayPatience is how long a shutdown lets calls through the MCP Gateway go on
// before it cuts them short. They need a moment more to be recorded.
const gatewayPatience = 10 * time.Second

// Drain ends what clients are still waiting for before the stores close: calls
// through the MCP Gateway finish, or are cut short and recorded, and Detached
// AG-UI runs end FAILED. Both wait on their own count, because the servers cannot
// be relied on for it: one of them also holds the connections of the daemons,
// which never end.
func (h *Handlers) Drain(ctx context.Context) error {
	var gateway, agui error
	var wg sync.WaitGroup
	wg.Go(func() {
		patient, cancel := context.WithTimeout(ctx, gatewayPatience)
		defer cancel()
		gateway = h.mcpGateway.Shutdown(patient)
	})
	wg.Go(func() { agui = h.ShutdownAGUI(ctx) })
	wg.Wait()
	return errors.Join(gateway, agui)
}

// ShutdownAGUI ends this process's Detached AG-UI runs for a graceful process
// exit: each ends FAILED with a shutdown reason and releases its thread's
// lease. The call blocks until they have, or ctx expires.
func (h *Handlers) ShutdownAGUI(ctx context.Context) error {
	if h == nil || h.aguiHandler == nil {
		return nil
	}
	return h.aguiHandler.Shutdown(ctx)
}

// apiTokenRepoFromHolder returns the currently wired apitoken repository, if any.
func (h *Handlers) apiTokenRepoFromHolder() apitoken.Repository {
	if h == nil {
		return nil
	}
	v := h.apiTokenRepo.Load()
	if v == nil {
		return nil
	}
	repo, _ := v.(apitoken.Repository)
	return repo
}

func (h *Handlers) authRepoFromHolder() auth.Repository {
	if h == nil {
		return nil
	}
	v := h.authRepo.Load()
	if v == nil {
		return nil
	}
	repo, _ := v.(auth.Repository)
	return repo
}

func (h *Handlers) workspaceRepoFromHolder() workspace.Repository {
	if h == nil {
		return nil
	}
	v := h.workspaceRepo.Load()
	if v == nil {
		return nil
	}
	repo, _ := v.(workspace.Repository)
	return repo
}

// runningIn counts the runs that go on now in one workspace, or in all if workspaceID
// is empty.
func runningIn(ctx context.Context, gate *admission.Gate, workspaces workspace.Repository, workspaceID string) (map[string]int64, error) {
	ids := []string{workspaceID}
	if workspaceID == "" {
		all, err := workspaces.ListWorkspaces(ctx)
		if err != nil {
			return nil, err
		}
		ids = ids[:0]
		for _, ws := range all {
			ids = append(ids, ws.GetId())
		}
	}
	return gate.Running(ctx, ids)
}

// Wire connects the bootstrap result to the handlers.
func (h *Handlers) Wire(result *BootstrapResult) {
	if result == nil {
		return
	}
	// What asks before a run whether the storage has room for its images.
	var images *storagequota.Checker
	if result.QuotaRepo != nil {
		images = storagequota.New(result.QuotaRepo)
	}
	h.agentSvcServer.SetImageCheck(images)
	h.sessionSvcServer.SetImageCheck(images)
	h.aguiHandler.SetImageCheck(images)
	if result.RunnerSvc != nil {
		result.RunnerSvc.SetImageCheck(images)
		h.a2aHandler.SetRunnerService(result.RunnerSvc)
		h.openAIHandler.SetRunnerService(result.RunnerSvc)
		h.aguiHandler.SetRunnerService(result.RunnerSvc)
		h.aguiHandler.SetAdmission(result.Admission)
		// Serialize AG-UI threads across Pods, record each run's state next
		// to its thread lease, and keep each Detached Run's Run Log for its
		// observers on any Pod (ADR-0016). Without Redis there is one
		// process, and the in-process lease, run state and Run Log serve it.
		if result.Redis != nil {
			h.aguiHandler.SetSessionGuard(sessionguard.NewRedis(result.Redis,
				uuid.NewString(), httpHandler.AGUISessionLeaseKeyPrefix, httpHandler.AGUISessionLeaseTTL))
			h.aguiHandler.SetRunStateStore(runstate.NewRedis(result.Redis,
				httpHandler.AGUIRunStateKeyPrefix, httpHandler.AGUISessionLeaseTTL))
			h.aguiHandler.SetRunLogStore(runlog.NewRedis(result.Redis, httpHandler.AGUIRunLogKeyPrefix))
		} else {
			h.aguiHandler.SetSessionGuard(sessionguard.NewMemory())
			h.aguiHandler.SetRunStateStore(runstate.NewMemory(httpHandler.AGUISessionLeaseTTL))
			h.aguiHandler.SetRunLogStore(runlog.NewMemory())
		}
		if h.cfg != nil {
			h.aguiHandler.SetMaxRunDuration(h.cfg.AGUI.EffectiveMaxRunDuration())
		}
		h.sessionSvcServer.SetRunnerService(result.RunnerSvc)
		h.agentSvcServer.SetRunnerService(result.RunnerSvc)
	}
	if result.InvocationRepo != nil {
		h.agentSvcServer.SetInvocationRepo(result.InvocationRepo)
		if h.dashboardSvcServer != nil {
			h.dashboardSvcServer.SetInvocationRepo(result.InvocationRepo)
		}
		// A Detached AG-UI run owns its Invocation record; the store stamps
		// it with this process as its owner.
		h.aguiHandler.SetInvocationRepo(result.InvocationRepo)
	}
	if result.SessionSvc != nil {
		// The AG-UI handler validates client tool results against the pending
		// calls recorded on the session before resuming a run.
		h.aguiHandler.SetSessionService(result.SessionSvc)
	}
	if result.MCPOAuthSvc != nil {
		h.mcpSvcServer.SetOAuthService(result.MCPOAuthSvc)
	}
	if result.AgentFileRepo != nil && h.agentFileSvcServer != nil {
		h.agentFileSvcServer.SetRepo(result.AgentFileRepo)
		h.agentFileSvcServer.SetMaxFileBytes(result.AgentFileMaxBytes)
	}
	if result.SkillRepo != nil && h.skillSvcServer != nil {
		h.skillSvcServer.SetRepo(result.SkillRepo)
		h.skillSvcServer.SetSkillMDMaxBytes(result.SkillMDMaxBytes)
		h.skillSvcServer.SetSkillResourceMaxCount(result.SkillResourceMaxCount)
	}
	if result.AvatarRepo != nil {
		h.uploadSvc.SetAvatars(result.AvatarRepo, h.configStore, result.AuthRepo)
	}
	if result.AgentFileRepo != nil && h.workspaceMCPSvc != nil {
		h.workspaceMCPSvc.SetAgentFileRepo(result.AgentFileRepo)
	}
	if result.MCPAuthResolver != nil {
		h.mcpSvcServer.SetMCPHTTPClientFactory(result.MCPAuthResolver)
	}
	if result.LangfuseHost != "" {
		h.sessionSvcServer.SetLangfuseHost(result.LangfuseHost)
	}
	if result.SessionSvc != nil {
		h.sessionSvcServer.SetSessionService(result.SessionSvc)
	}
	if result.SessionTitleStore != nil {
		h.sessionSvcServer.SetTitleStore(result.SessionTitleStore)
	}
	if result.SessionWSStore != nil {
		h.sessionSvcServer.SetWorkspaceSessionStore(result.SessionWSStore)
	}
	if result.SessionReadStore != nil {
		h.sessionSvcServer.SetReadStore(result.SessionReadStore)
	}
	if result.InvocationRepo != nil {
		h.sessionSvcServer.SetInvocationRepo(result.InvocationRepo)
	}
	if result.RunnerSvc != nil {
		h.sessionSvcServer.SetTitleModelResolver(result.RunnerSvc)
	}
	if h.modelProviderRepo != nil {
		h.sessionSvcServer.SetTitleProviderLister(h.modelProviderRepo)
	}
	if result.ChatTitleModel != "" {
		h.sessionSvcServer.SetChatTitleModel(result.ChatTitleModel)
	}
	if h.automationSvcServer != nil {
		if result.AutomationDefRepo != nil || result.AutomationRunRepo != nil || result.AutomationStepRepo != nil {
			h.automationSvcServer.SetRepos(result.AutomationDefRepo, result.AutomationRunRepo, result.AutomationStepRepo)
		}
		if result.AutomationEngine != nil {
			h.automationSvcServer.SetEngine(result.AutomationEngine)
			// Deleting a paused session abandons its workflow (ADR 0002); the
			// engine cancels the session's WAITING_INPUT automation run (#176).
			h.sessionSvcServer.AddSessionDeleteListener(result.AutomationEngine.HandleSessionDeleted)
		}
		if result.RunnerSvc != nil {
			h.automationSvcServer.SetAgentValidator(result.RunnerSvc)
		}
		if result.AutomationScheduler != nil {
			h.automationSvcServer.SetScheduler(result.AutomationScheduler)
		}
		if result.TelegramRepo != nil {
			h.automationSvcServer.SetTelegramRepo(result.TelegramRepo)
		}
	}
	if h.configRuntime != nil {
		if result.RunnerSvc != nil {
			h.configRuntime.SetRunnerService(result.RunnerSvc)
		}
		if result.ChannelMgr != nil {
			h.configRuntime.SetChannelManager(result.ChannelMgr)
		}
		h.agentSvcServer.SetRuntime(h.configRuntime)
		h.mcpSvcServer.SetRuntime(h.configRuntime)
		h.modelProviderSvcServer.SetRuntime(h.configRuntime)
		if h.modelGroupSvcServer != nil {
			h.modelGroupSvcServer.SetRuntime(h.configRuntime)
		}
		h.remoteSvcServer.SetRuntime(h.configRuntime)
	}
	if result.APITokenRepo != nil {
		h.apiTokenRepo.Store(result.APITokenRepo)
		if h.apiTokenSvcServer != nil {
			h.apiTokenSvcServer.SetRepo(result.APITokenRepo)
		}
		if h.daemonSvcServer != nil {
			h.daemonSvcServer.SetAPITokenRepo(result.APITokenRepo)
		}
		if h.daemonConnectorHandler != nil {
			h.daemonConnectorHandler.SetAPITokenRepo(result.APITokenRepo)
		}
	}
	if result.AuthRepo != nil {
		h.authRepo.Store(result.AuthRepo)
		if h.authSvcServer != nil {
			h.authSvcServer.SetRepo(result.AuthRepo)
		}
		if h.workspaceSvcServer != nil {
			h.workspaceSvcServer.SetUserRepo(result.AuthRepo)
		}
		if h.sessionSvcServer != nil {
			h.sessionSvcServer.SetUserRepo(result.AuthRepo)
		}
	}
	if h.authSvcServer != nil {
		if result.OAuthStateRepo != nil {
			h.authSvcServer.SetOAuthStateRepo(result.OAuthStateRepo)
		}
		if result.OAuthHandoffRepo != nil {
			h.authSvcServer.SetOAuthHandoffRepo(result.OAuthHandoffRepo)
		}
	}
	if h.publicURLs != nil {
		h.publicURLs.SetStores(publicurl.Stores{
			Deployment: result.DeploymentSettingRepo, Telegram: result.TelegramSettingRepo,
			Linear: result.LinearSettingRepo, Plane: result.PlaneSettingRepo,
		})
	}
	if h.deploymentAdminSvcServer != nil && result.DeploymentSettingRepo != nil {
		h.deploymentAdminSvcServer.SetRepo(result.DeploymentSettingRepo)
	}
	if result.MCPOAuthSvc != nil {
		result.MCPOAuthSvc.SetBaseURLs(h.publicURLs.MCPOAuth, h.publicURLs.Dashboard)
	}
	if h.signIn != nil && result.AuthSettingRepo != nil && result.LoginProviderRepo != nil {
		h.signIn.SetStores(result.AuthSettingRepo, result.LoginProviderRepo, secretbox.NewKeyring(result.CryptoKeyRepo))
	}
	if result.WorkspaceRepo != nil {
		h.workspaceRepo.Store(result.WorkspaceRepo)
		if h.workspaceSvcServer != nil {
			h.workspaceSvcServer.SetRepo(result.WorkspaceRepo)
			if result.eraseWorkspace != nil {
				h.workspaceSvcServer.SetEraser(func(ctx context.Context, id string) error {
					return h.eraseWorkspace(ctx, id, result.eraseWorkspace)
				})
			}
		}
		if h.workspaceMCPSvc != nil {
			h.workspaceMCPSvc.SetWorkspaceRepo(result.WorkspaceRepo)
		}
		if h.authSvcServer != nil {
			h.authSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		}
		h.agentSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		if h.sessionSvcServer != nil {
			h.sessionSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		}
		if h.apiTokenSvcServer != nil {
			h.apiTokenSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		}
		if h.repoBindingSvcServer != nil {
			h.repoBindingSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		}
		h.mcpSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		h.mcpGatewaySvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
	}
	if gateway := result.MCPGatewayRepo; gateway != nil {
		h.mcpSvcServer.SetGatewayKeys(gateway)
		h.mcpGatewaySvcServer.SetRepo(gateway, gateway)
		h.mcpGateway.SetBackend(mcpgateway.Backend{
			Keys: gateway, Servers: h.mcpServerRepo, Calls: gateway,
			Client:             result.MCPAuthResolver.HTTPClientForMCP,
			NeedsAuthorization: func(err error) bool { return errors.Is(err, mcpoauth.ErrAuthorizationRequired) },
		})
	}
	// Consumer-record sources for the read-only VerifyAgentIDCutover RPC
	// (issue #241).
	cutoverSources := application.AgentCutoverSources{
		Agents:      h.configStore,
		Channels:    h.configStore,
		Automations: result.AutomationDefRepo,
	}
	if result.RunnerSvc != nil {
		cutoverSources.ReservedName = result.RunnerSvc.IsReservedAgentName
	}
	h.agentSvcServer.SetCutoverSources(cutoverSources)
	if h.gitHostSvcServer != nil && result.GitHostRepo != nil {
		h.gitHostSvcServer.SetRepo(result.GitHostRepo)
	}
	// Bark Destinations (KON-275): device keys go through the same
	// database-backed master key as Telegram and ButterBox credentials. One
	// sender backs every outbound Bark path: Dashboard test messages, Notify
	// Groups, and Automation delivery.
	if result.BarkRepo != nil {
		barkKeyring := secretbox.NewKeyring(result.CryptoKeyRepo)
		barkSender := barksend.New(result.BarkRepo, barkKeyring, nil)
		if h.barkDestSvcServer != nil {
			h.barkDestSvcServer.SetRepo(result.BarkRepo)
			h.barkDestSvcServer.SetKeyring(barkKeyring)
			h.barkDestSvcServer.SetSender(barkSender)
			h.barkDestSvcServer.SetNotifyGroupRepo(h.notifyGroupRepo)
		}
		if h.notifyGroupSvcServer != nil {
			h.notifyGroupSvcServer.SetBarkRepo(result.BarkRepo)
		}
		if result.AutomationEngine != nil {
			result.AutomationEngine.SetBarkDelivery(barkSender)
		}
	}
	// ButterBoxes (ADR-0011). Box tokens go through the same database-backed
	// master key as Telegram bot tokens. The two reference checks are
	// symmetric: an agent write verifies its box exists, a box delete is
	// refused while PI agents still bind it.
	if h.butterBoxSvcServer != nil && result.ButterBoxRepo != nil {
		h.butterBoxSvcServer.SetRepo(result.ButterBoxRepo)
		h.butterBoxSvcServer.SetKeyring(secretbox.NewKeyring(result.CryptoKeyRepo))
		h.butterBoxSvcServer.SetAgentRepo(h.agentRepo)
		h.agentSvcServer.SetButterBoxRepo(result.ButterBoxRepo)
	}
	h.wireWorkStation(result)
	// Workspace Memory Config (ADR-0013). The mem0 API key goes through the
	// same database-backed master key as ButterBox and Telegram tokens.
	if h.memoryConfigSvcServer != nil && result.MemoryConfigRepo != nil {
		h.memoryConfigSvcServer.SetRepo(result.MemoryConfigRepo)
		h.memoryConfigSvcServer.SetKeyring(secretbox.NewKeyring(result.CryptoKeyRepo))
		h.memoryConfigSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
	}
	// Memory management (#339) reads and prunes the same mem0 servers; the
	// service resolves each workspace's config per call, so a separate
	// instance from the runner's is equivalent.
	if h.memoriesSvcServer != nil && result.MemoryConfigRepo != nil {
		h.memoriesSvcServer.SetMemory(mem0memory.New(memoryconn.NewResolver(result.MemoryConfigRepo, secretbox.NewKeyring(result.CryptoKeyRepo))))
		h.memoriesSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
	}
	// Telegram Channels/Destinations (issue #264). The keyring is shared by
	// both services so a Bot Token encrypted by one is readable by the other.
	if result.TelegramRepo != nil {
		keyring := secretbox.NewKeyring(result.CryptoKeyRepo)
		if h.tgChannelSvcServer != nil {
			h.tgChannelSvcServer.SetRepo(result.TelegramRepo)
			h.tgChannelSvcServer.SetKeyring(keyring)
		}
		// One sender instance backs every outbound Telegram path: Dashboard
		// test messages, Notify Groups, and Automation delivery.
		sender := telegramsend.New(result.TelegramRepo, keyring, nil)
		if h.tgDestinationSvcServer != nil {
			h.tgDestinationSvcServer.SetRepo(result.TelegramRepo)
			h.tgDestinationSvcServer.SetSender(sender)
			h.tgDestinationSvcServer.SetReferenceRepos(h.notifyGroupRepo, result.AutomationDefRepo)
			if store := telegramruntime.NewRedisPreferenceStore(result.Redis); store != nil {
				h.tgDestinationSvcServer.SetPreferenceCleaner(store)
			}
		}
		if h.notifyGroupSvcServer != nil {
			h.notifyGroupSvcServer.SetTelegramRepo(result.TelegramRepo)
		}
		// Telegram Destinations hold strong references to Agents and Models;
		// the guard turns "the topic silently stopped working" into a
		// deliberate decision at delete time (#264).
		guard := application.NewTelegramReferenceGuard(result.TelegramRepo)
		h.agentSvcServer.SetTelegramGuard(guard)
		if h.modelProviderSvcServer != nil {
			h.modelProviderSvcServer.SetTelegramGuard(guard)
		}
		if h.tgProcessingSvcServer != nil && result.TelegramProcessingRepo != nil {
			h.tgProcessingSvcServer.SetRepo(result.TelegramProcessingRepo)
			h.tgProcessingSvcServer.SetSender(sender)
		}
		if h.tgAdminSvcServer != nil && result.TelegramSettingRepo != nil {
			h.tgAdminSvcServer.SetRepo(result.TelegramSettingRepo)
		}
		if h.tgChannelSvcServer != nil {
			h.tgChannelSvcServer.SetBaseURL(h.publicURLs.Telegram)
		}

		// The receive runtime only exists when Redis is available: Webhook
		// mode treats Redis as durable queue infrastructure, not a cache, so
		// standing it up without one would accept updates nothing can hold.
		queue := telegramqueue.New(result.Redis)
		if queue.Available() {
			h.tgChannelSvcServer.SetQueueProbe(queue)
			router := telegramruntime.NewRouter(result.TelegramRepo, queue)
			h.tgReceiver.Store(telegramruntime.NewReceiver(result.TelegramRepo, keyring, router))

			instanceID := uuid.NewString()
			lease := telegramqueue.NewLease(result.Redis,
				telegramqueue.WebhookReconcilerLeaseKey, instanceID, telegramLeaseTTL)
			h.tgReconciler = telegramruntime.NewReconciler(
				result.TelegramRepo, h.publicURLs.Telegram, keyring, nil, lease,
				telegramReconcileInterval)
			h.tgReconciler.Start(context.Background())
			h.tgChannelSvcServer.SetWebhookStatusSource(h.tgReconciler)

			// `/where` is answered by the transport-level handler; everything
			// else falls through to the Destination-scoped orchestrator.
			var interactions telegramruntime.EventHandler
			if result.RunnerSvc != nil {
				orchestrator := telegramruntime.NewOrchestrator(result.TelegramRepo, sender, result.RunnerSvc)
				if h.configStore != nil {
					orchestrator.SetModelGroupLister(h.configStore)
				}
				if result.SessionSvc != nil {
					orchestrator.SetSessionClearer(result.SessionSvc)
				}
				// Selections live in Redis rather than process memory: any Pod
				// may handle the next message for the same destination, and a
				// choice must outlive a restart.
				orchestrator.SetImageCheck(images)
				orchestrator.SetPreferenceStore(telegramruntime.NewRedisPreferenceStore(result.Redis))
				// Media is downloaded on the worker immediately before
				// invocation, so Redis never holds binary data.
				orchestrator.SetFileClientFactory(telegramFileClientFactory(result.TelegramRepo, keyring))
				// The durable state machine and the session lease are what
				// make a crashed worker's work reclaimable without repeating
				// agent side effects.
				if result.TelegramProcessingRepo != nil {
					orchestrator.SetProcessingRepo(result.TelegramProcessingRepo)
				}
				orchestrator.SetSessionGuard(telegramruntime.NewRedisSessionGuard(result.Redis, instanceID))
				interactions = orchestrator
			}
			h.tgWorker = telegramruntime.NewWorker(queue,
				telegramruntime.NewWhereHandler(sender, interactions), instanceID)
			if err := h.tgWorker.Start(context.Background()); err != nil {
				h.tgWorker = nil
			}

			// Long Polling is an alternative transport, not an alternative
			// pipeline: it feeds the same router, queue, and workers.
			h.tgPoller = telegramruntime.NewPoller(
				result.TelegramRepo, keyring, router,
				telegramruntime.NewRedisOffsetStore(result.Redis), nil,
				telegramruntime.RedisPollingLeaseFactory(result.Redis, instanceID),
				instanceID)
			h.tgPoller.Start(context.Background())
			h.tgChannelSvcServer.SetPollingStatusSource(h.tgPoller)
		}
		if result.AutomationEngine != nil {
			result.AutomationEngine.SetTelegramDelivery(sender)
		}
	}
	if h.configStore != nil {
		mgGuard := application.NewModelGroupReferenceGuard(
			h.configStore, h.configStore, result.AutomationDefRepo, result.TelegramRepo)
		if h.modelGroupSvcServer != nil {
			h.modelGroupSvcServer.SetReferenceGuard(mgGuard)
		}
		if h.modelProviderSvcServer != nil {
			h.modelProviderSvcServer.SetModelGroupGuard(mgGuard)
		}
	}
	// Linear Apps (ADR-0015). Their secrets go through the same
	// database-backed master key as Telegram and ButterBox credentials.
	if result.LinearRepo != nil {
		linearKeyring := secretbox.NewKeyring(result.CryptoKeyRepo)
		if h.linearAppSvcServer != nil {
			h.linearAppSvcServer.SetRepo(result.LinearRepo)
			h.linearAppSvcServer.SetKeyring(linearKeyring)
			h.linearAppSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
			h.linearAppSvcServer.SetBaseURL(h.publicURLs.Linear)
			h.linearAppSvcServer.SetInstallStateRepo(result.LinearStateRepo)
		}
		h.agentSvcServer.SetLinearGuard(application.NewLinearReferenceGuard(result.LinearRepo))
		if h.linearProcSvcServer != nil && result.LinearProcessingRepo != nil {
			h.linearProcSvcServer.SetRepo(result.LinearProcessingRepo)
			h.linearProcSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		}
		h.wireLinearRuntime(result, linearKeyring)
	}
	if h.linearAdminSvcServer != nil && result.LinearSettingRepo != nil {
		h.linearAdminSvcServer.SetRepo(result.LinearSettingRepo)
		h.linearAdminSvcServer.SetBaseURL(h.publicURLs.Linear)
	}
	// Plane management and signed receive dependencies. Execution and its
	// processing projection belong to the worker; authenticated permanent
	// rejections use the shared durable diagnostic store before transport ACK.
	// Secrets use the same database-backed master key as other credentials.
	if result.PlaneRepo != nil {
		planeKeyring := secretbox.NewKeyring(result.CryptoKeyRepo)
		if h.planeAppSvcServer != nil {
			h.planeAppSvcServer.SetRepo(result.PlaneRepo)
			h.planeAppSvcServer.SetPlaneInstallationRepo(result.PlaneInstallationRepo)
			h.planeAppSvcServer.SetPlaneProcessingRepo(result.PlaneProcessingRepo)
			h.planeAppSvcServer.SetPlaneInstallStateRepo(result.PlaneInstallStateRepo)
			h.planeAppSvcServer.SetKeyring(planeKeyring)
			h.planeAppSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
			h.planeAppSvcServer.SetBaseURL(h.publicURLs.Plane)
			h.planeAppSvcServer.SetProfileProvider(planeProfileProvider(h.cfg))
			if result.PlaneRuntime != nil {
				h.planeAppSvcServer.SetPlaneDeliveryManagement(planeruntime.NewDeliveryManagement(result.PlaneRuntime.Publisher, result.PlaneDeliveryStore))
			}
		}
		h.agentSvcServer.SetPlaneGuard(application.NewPlaneReferenceGuard(result.PlaneRepo))
		if h.planeReceiver != nil && result.Redis != nil && result.PlaneInstallationRepo != nil {
			r := planeruntime.NewReceiver(result.PlaneRepo, result.PlaneInstallationRepo, planeKeyring, planeruntime.NewQueue(result.Redis))
			r.SetDiagnosticStore(result.PlaneDiagnosticStore)
			h.planeReceiver.receiver.Store(r)
		}
	}
	if h.planeAdminSvcServer != nil && result.PlaneSettingRepo != nil {
		h.planeAdminSvcServer.SetRepo(result.PlaneSettingRepo)
		h.planeAdminSvcServer.SetProfileProvider(planeProfileProvider(h.cfg))
	}
	if result.WorkspaceRepo != nil {
		if h.tgChannelSvcServer != nil {
			h.tgChannelSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		}
		if h.tgDestinationSvcServer != nil {
			h.tgDestinationSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		}
		if h.tgProcessingSvcServer != nil {
			h.tgProcessingSvcServer.SetWorkspaceRepo(result.WorkspaceRepo)
		}
	}
	if h.repoBindingSvcServer != nil && result.RepoBindingRepo != nil && result.GitHostRepo != nil {
		h.repoBindingSvcServer.SetRepos(result.RepoBindingRepo, result.GitHostRepo)
	}
	if h.repoBindingSvcServer != nil && result.RepoCacheRepo != nil {
		h.repoBindingSvcServer.SetCacheRepo(result.RepoCacheRepo)
	}
	if h.repoBindingSvcServer != nil && result.AgentContentRepo != nil {
		h.repoBindingSvcServer.SetContentRepo(result.AgentContentRepo)
		h.repoBindingSvcServer.SetConfigRuntime(h.configRuntime)
	}
	// Wire the Agent lifecycle Saga (issue #218): the durable operation store
	// and the Git content seam (satisfied by the repo-binding service). Only
	// when both are present does CreateAgent/DeleteAgent take the Saga path.
	if result.QuotaRepo != nil {
		h.configStore.Connect(result.QuotaRepo, result.AgentOperationRepo)
		h.quotaSvcServer.SetRepos(result.QuotaRepo, result.WorkspaceRepo, map[agentsv1.QuotaResource]application.CountByWorkspace{
			agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS:      h.configStore.CountAgents,
			agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS: result.AutomationDefRepo.Count,
			agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS:      result.SkillRepo.Count,
			agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS: func(ctx context.Context, workspaceID string) (map[string]int64, error) {
				return runningIn(ctx, result.Admission, result.WorkspaceRepo, workspaceID)
			},
			agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY: func(ctx context.Context, workspaceID string) (map[string]int64, error) {
				return result.InvocationRepo.CountStartedSince(ctx, workspaceID, time.Now().Add(-admission.Window))
			},
			agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: result.QuotaRepo.StorageUsed,
		})
		h.quotaSvcServer.SetStorage(result.AgentFileRepo, result.SkillRepo, result.SessionImages, h.sessionSvcServer)
	}
	if result.AgentOperationRepo != nil {
		h.agentSvcServer.SetOperationRepo(result.AgentOperationRepo)
	}
	if h.repoBindingSvcServer != nil {
		h.agentSvcServer.SetContentCoordinator(h.repoBindingSvcServer)
	}
	if h.configRuntime != nil && result.RepoBindingRepo != nil && result.AgentContentRepo != nil {
		h.configRuntime.SetAgentContentRepos(result.RepoBindingRepo, result.AgentContentRepo)
	}
	if h.repoBindingSvcServer != nil && result.RepoBindingRepo != nil {
		reconciler := NewReconciler(result.RepoBindingRepo, h.repoBindingSvcServer, h.cfg.Git.EffectiveReconcileInterval())
		h.reconciler = reconciler
		reconciler.Start(context.Background())
	}
	if h.dashboardSvcServer != nil {
		if result.StorageProbe != nil {
			h.dashboardSvcServer.SetStorageProbe(result.StorageProbe)
		}
		if result.Redis != nil {
			h.dashboardSvcServer.SetRedis(result.Redis)
		}
		if result.AutomationDefRepo != nil {
			h.dashboardSvcServer.SetAutomationRepo(result.AutomationDefRepo)
		}
		if result.AutomationRunRepo != nil {
			h.dashboardSvcServer.SetAutomationRunRepo(result.AutomationRunRepo)
		}
		if result.SessionCounter != nil {
			h.dashboardSvcServer.SetSessionCounter(result.SessionCounter)
		}
		if result.RunnerSvc != nil {
			runner := result.RunnerSvc
			h.dashboardSvcServer.SetRunnerReady(func() bool { return runner != nil })
		}
	}
}

// StopReconciler stops the background reconciler if running.
func (h *Handlers) StopReconciler() {
	if h.reconciler != nil {
		h.reconciler.Stop()
	}
}

// AgentRepo returns the agent repository.
func (h *Handlers) AgentRepo() configrepo.AgentRepository {
	return h.agentRepo
}

// ChannelRepo returns the channel repository.
func (h *Handlers) ChannelRepo() configrepo.ChannelRepository {
	return h.channelRepo
}

// NotifyGroupRepo returns the notify group repository.
func (h *Handlers) NotifyGroupRepo() configrepo.NotifyGroupRepository {
	return h.notifyGroupRepo
}

// AutomationService returns the AutomationService implementation. The system
// agent's tools call it so they share its workspace scoping and validation.
func (h *Handlers) AutomationService() *application.AutomationServiceServer {
	return h.automationSvcServer
}

// ConfigStore returns the shared workspace-scoped configuration repository.
func (h *Handlers) ConfigStore() *ConfigStore {
	return h.configStore
}

// SeedConfig applies the loaded AppConfig: SetupRoutes runs before core.New
// loads YAML into it. It also initializes the config repositories.
func (h *Handlers) SeedConfig(ctx context.Context, cfg *config.AppConfig) error {
	if err := netguard.Configure(cfg.Outbound.Allow); err != nil {
		return err
	}
	if h.authSvcServer != nil {
		h.authSvcServer.SetNativeReturnURIs(cfg.Auth.NativeReturnURIs)
	}
	if h.publicURLs != nil {
		h.publicURLs.Configure(cfg)
	}
	if h.signIn != nil {
		h.signIn.Configure(cfg.Auth)
	}
	if h.configStore == nil {
		return nil
	}
	return h.configStore.InitFromConfig(ctx, cfg)
}

// SetupRoutes creates all handlers and returns a Gin router function plus
// the Handlers struct for post-bootstrap wiring.
func SetupRoutes(cfg *config.AppConfig, daemonRegistry *daemon.Registry) (func(r *gin.Engine), *Handlers) {
	configStore := NewConfigStore()
	configRuntime := NewConfigRuntime(configStore, cfg)

	healthRepo := repo.NewHealthRepository()
	healthService := service.NewHealthService(healthRepo, cfg)
	healthHandler := httpHandler.NewHealthHandler(healthService)
	statusService := service.NewStatusService(cfg, configStore)
	statusHandler := httpHandler.NewStatusHandler(statusService)
	a2aHandler := httpHandler.NewA2AHandler(cfg)
	openAIHandler := httpHandler.NewOpenAIHandler(configStore)
	aguiHandler := httpHandler.NewAGUIHandler(configStore)
	aguiHandler.SetModelProviderRepo(configStore)
	aguiHandler.SetModelGroupRepo(configStore)
	// Lazy provider: SetupRoutes runs before core.New loads YAML into cfg,
	// so we read cfg.Static on every request instead of snapshotting now.
	uploadSvc := service.NewUploadServiceLazy(func() config.StaticConfig { return cfg.Static })
	uploadHandler := httpHandler.NewUploadHandler(uploadSvc)

	agentSvcServer := application.NewAgentServiceServer(configStore)
	agentSvcServer.SetModelGroupRepo(configStore)
	agentFileSvcServer := application.NewAgentFileServiceServer(nil)
	skillSvcServer := application.NewSkillServiceServer(nil)
	mcpSvcServer := application.NewMCPServerServiceServer(configStore)
	modelProviderSvcServer := application.NewModelProviderServiceServer(configStore)
	modelGroupSvcServer := application.NewModelGroupServiceServer(configStore, configStore)
	notifyGroupSvcServer := application.NewNotifyGroupServiceServer(configStore)
	remoteSvcServer := application.NewRemoteAgentServiceServer(configStore)
	remoteSvcServer.SetDaemonRegistry(daemonRegistry)
	automationSvcServer := application.NewAutomationServiceServer()
	automationSvcServer.SetModelGroupRepo(configStore)
	// Every Connect handler shares the same option set so the wire format
	// matches the pre-migration Twirp behavior (snake_case JSON). Without
	// this, dashboard callers that still read response fields like
	// connected_daemons / base_url / space_id without camelCase fallbacks
	// silently see undefined.
	connectOpts := connectx.HandlerOptions()
	agentConnectPath, agentConnectHandler := agentsv1connect.NewAgentServiceHandler(agentSvcServer, connectOpts...)
	agentFileConnectPath, agentFileConnectHandler := agentsv1connect.NewAgentFileServiceHandler(agentFileSvcServer, connectOpts...)
	skillConnectPath, skillConnectHandler := agentsv1connect.NewSkillServiceHandler(skillSvcServer, connectOpts...)
	mcpConnectPath, mcpConnectHandler := agentsv1connect.NewMCPServerServiceHandler(mcpSvcServer, connectOpts...)
	modelProviderConnectPath, modelProviderConnectHandler := agentsv1connect.NewModelProviderServiceHandler(modelProviderSvcServer, connectOpts...)
	modelGroupConnectPath, modelGroupConnectHandler := agentsv1connect.NewModelGroupServiceHandler(modelGroupSvcServer, connectOpts...)
	notifyGroupConnectPath, notifyGroupConnectHandler := agentsv1connect.NewNotifyGroupServiceHandler(notifyGroupSvcServer, connectOpts...)
	remoteConnectPath, remoteConnectHandler := agentsv1connect.NewRemoteAgentServiceHandler(remoteSvcServer, connectOpts...)
	automationConnectPath, automationConnectHandler := agentsv1connect.NewAutomationServiceHandler(automationSvcServer, connectOpts...)
	channelSvcServer := application.NewChannelServiceServer(configStore)
	channelSvcServer.SetAgentRepo(configStore)
	channelConnectPath, channelConnectHandler := agentsv1connect.NewChannelServiceHandler(channelSvcServer, connectOpts...)
	sessionSvcServer := application.NewSessionServiceServer()
	sessionSvcServer.SetModelGroupRepo(configStore)
	// StreamAgent and InvokeAgent run turns on sessions, so they answer to
	// the same session access policy as ReplySession.
	agentSvcServer.SetSessionAuthorizer(sessionSvcServer)
	// A successful AG-UI run titles an untitled thread on the server.
	aguiHandler.SetSessionTitler(sessionSvcServer)
	// CancelAgentInvocation on an AG-UI-owned Invocation, and deleting an
	// AG-UI thread, go through the AG-UI Stop, which reaches the run on any
	// Pod (ADR-0016 decisions 4 and 7).
	agentSvcServer.SetAGUIRunStopper(aguiHandler)
	sessionSvcServer.SetAGUIThreads(aguiHandler)
	sessionConnectPath, sessionConnectHandler := agentsv1connect.NewSessionServiceHandler(sessionSvcServer, connectOpts...)
	dashboardSvcServer := application.NewDashboardServiceServer(configStore, daemonRegistry)
	dashboardConnectPath, dashboardConnectHandler := agentsv1connect.NewDashboardServiceHandler(dashboardSvcServer, connectOpts...)
	daemonSvcServer := application.NewDaemonServiceServer(configStore, daemonRegistry)
	daemonConnectPath, daemonConnectHandler := agentsv1connect.NewDaemonServiceHandler(daemonSvcServer, connectOpts...)
	daemonConnectorHandler := daemon.NewGRPCHandler(daemonRegistry, nil, configStore)
	daemonConnectorConnectPath, daemonConnectorConnectHandler := agentsv1connect.NewDaemonConnectorServiceHandler(daemonConnectorHandler, connectOpts...)
	apiTokenSvcServer := application.NewAPITokenServiceServer(nil)
	apiTokenConnectPath, apiTokenConnectHandler := agentsv1connect.NewAPITokenServiceHandler(apiTokenSvcServer, connectOpts...)
	mcpGatewaySvcServer := application.NewMCPGatewayServiceServer()
	mcpGatewaySvcServer.SetMCPServers(configStore)
	mcpGatewayConnectPath, mcpGatewayConnectHandler := agentsv1connect.NewMCPGatewayServiceHandler(mcpGatewaySvcServer, connectOpts...)
	gateway := mcpgateway.New()
	globalMCPSvcServer := application.NewGlobalMCPServerServiceServer(configStore, mcpSvcServer)
	globalMCPConnectPath, globalMCPConnectHandler := agentsv1connect.NewGlobalMCPServerServiceHandler(globalMCPSvcServer, connectOpts...)
	// SeedConfig gives these two the configuration, and Wire the stores.
	publicURLs := &publicurl.URLs{}
	signIn := &signin.Settings{}
	authSvcServer := application.NewAuthServiceServer(nil, signIn)
	authConnectPath, authConnectHandler := agentsv1connect.NewAuthServiceHandler(authSvcServer, connectOpts...)
	deploymentAdminSvcServer := application.NewDeploymentAdminServiceServer(publicURLs)
	deploymentAdminConnectPath, deploymentAdminConnectHandler := agentsv1connect.NewDeploymentAdminServiceHandler(deploymentAdminSvcServer, connectOpts...)
	authAdminConnectPath, authAdminConnectHandler := agentsv1connect.NewAuthAdminServiceHandler(application.NewAuthAdminServiceServer(signIn), connectOpts...)
	workspaceSvcServer := application.NewWorkspaceServiceServer(nil)
	workspaceConnectPath, workspaceConnectHandler := agentsv1connect.NewWorkspaceServiceHandler(workspaceSvcServer, connectOpts...)
	gitHostSvcServer := application.NewGitHostServiceServer(nil)
	gitHostConnectPath, gitHostConnectHandler := agentsv1connect.NewGitHostServiceHandler(gitHostSvcServer, connectOpts...)
	butterBoxSvcServer := application.NewButterBoxServiceServer(nil)
	barkDestSvcServer := application.NewBarkDestinationServiceServer(nil)
	barkDestConnectPath, barkDestConnectHandler := agentsv1connect.NewBarkDestinationServiceHandler(barkDestSvcServer, connectOpts...)
	butterBoxConnectPath, butterBoxConnectHandler := agentsv1connect.NewButterBoxServiceHandler(butterBoxSvcServer, connectOpts...)
	workStationHostSvcServer := application.NewWorkStationHostServiceServer()
	workStationHostConnectPath, workStationHostConnectHandler := agentsv1connect.NewWorkStationHostServiceHandler(workStationHostSvcServer, connectOpts...)
	workStationSvcServer := application.NewWorkStationServiceServer()
	workStationConnectPath, workStationConnectHandler := agentsv1connect.NewWorkStationServiceHandler(workStationSvcServer, connectOpts...)
	memoryConfigSvcServer := application.NewWorkspaceMemoryConfigServiceServer(nil)
	memoryConfigConnectPath, memoryConfigConnectHandler := agentsv1connect.NewWorkspaceMemoryConfigServiceHandler(memoryConfigSvcServer, connectOpts...)
	memoriesSvcServer := application.NewWorkspaceMemoryServiceServer(nil)
	memoriesConnectPath, memoriesConnectHandler := agentsv1connect.NewWorkspaceMemoryServiceHandler(memoriesSvcServer, connectOpts...)
	repoBindingSvcServer := application.NewRepoBindingServiceServer(nil, nil)
	repoBindingSvcServer.SetAgentRepo(configStore)
	// Lazy provider: SetupRoutes runs before core.New loads YAML into cfg.
	repoBindingSvcServer.SetEncryptionKeyProvider(func() string { return cfg.Git.EncryptionKey })
	repoBindingSvcServer.SetCacheLimitsProvider(func() (int64, int64) {
		return cfg.Git.EffectiveMaxFileBytes(), cfg.Git.EffectiveMaxWorkspaceCacheBytes()
	})
	repoBindingSvcServer.SetWebhookBaseURL(publicURLs.GitWebhooks)
	repoBindingConnectPath, repoBindingConnectHandler := agentsv1connect.NewWorkspaceRepoBindingServiceHandler(repoBindingSvcServer, connectOpts...)
	tgChannelSvcServer := application.NewTelegramChannelServiceServer(nil)
	tgChannelConnectPath, tgChannelConnectHandler := agentsv1connect.NewTelegramChannelServiceHandler(tgChannelSvcServer, connectOpts...)
	tgDestinationSvcServer := application.NewTelegramDestinationServiceServer(nil)
	tgDestinationSvcServer.SetConfigRepos(configStore, configStore)
	tgDestinationSvcServer.SetModelGroupRepo(configStore)
	tgDestinationConnectPath, tgDestinationConnectHandler := agentsv1connect.NewTelegramDestinationServiceHandler(tgDestinationSvcServer, connectOpts...)
	tgAdminSvcServer := application.NewTelegramAdminServiceServer(nil)
	tgAdminConnectPath, tgAdminConnectHandler := agentsv1connect.NewTelegramAdminServiceHandler(tgAdminSvcServer, connectOpts...)
	tgProcessingSvcServer := application.NewTelegramProcessingServiceServer(nil)
	tgProcessingConnectPath, tgProcessingConnectHandler := agentsv1connect.NewTelegramProcessingServiceHandler(tgProcessingSvcServer, connectOpts...)
	linearAppSvcServer := application.NewLinearAppServiceServer(nil)
	linearAppSvcServer.SetAgentRepo(configStore)
	linearAppSvcServer.SetDashboardBaseURL(publicURLs.Dashboard)
	linearAppConnectPath, linearAppConnectHandler := agentsv1connect.NewLinearAppServiceHandler(linearAppSvcServer, connectOpts...)
	linearAdminSvcServer := application.NewLinearAdminServiceServer(nil)
	linearAdminConnectPath, linearAdminConnectHandler := agentsv1connect.NewLinearAdminServiceHandler(linearAdminSvcServer, connectOpts...)
	quotaSvcServer := application.NewQuotaServiceServer()
	quotaConnectPath, quotaConnectHandler := agentsv1connect.NewQuotaServiceHandler(quotaSvcServer, connectOpts...)
	quotaAdminConnectPath, quotaAdminConnectHandler := agentsv1connect.NewQuotaAdminServiceHandler(quotaSvcServer, connectOpts...)
	linearProcSvcServer := application.NewLinearProcessingServiceServer(nil)
	linearProcConnectPath, linearProcConnectHandler := agentsv1connect.NewLinearProcessingServiceHandler(linearProcSvcServer, connectOpts...)
	planeAppSvcServer := application.NewPlaneAppServiceServer(nil)
	planeAppSvcServer.SetPlaneDashboardBaseURL(publicURLs.Dashboard)
	planeAppSvcServer.SetAgentRepo(configStore)
	planeAppConnectPath, planeAppConnectHandler := agentsv1connect.NewPlaneAppServiceHandler(planeAppSvcServer, connectOpts...)
	planeAdminSvcServer := application.NewPlaneAdminServiceServer(nil)
	planeAdminConnectPath, planeAdminConnectHandler := agentsv1connect.NewPlaneAdminServiceHandler(planeAdminSvcServer, connectOpts...)
	workspaceMCPSvc := workspacemcp.NewService(configStore)
	workspaceMCPSvc.SetAgentService(agentSvcServer)
	workspaceMCPSvc.SetAutomationService(automationSvcServer)

	handlers := &Handlers{
		uploadSvc:                uploadSvc,
		a2aHandler:               a2aHandler,
		openAIHandler:            openAIHandler,
		aguiHandler:              aguiHandler,
		agentSvcServer:           agentSvcServer,
		agentFileSvcServer:       agentFileSvcServer,
		skillSvcServer:           skillSvcServer,
		mcpSvcServer:             mcpSvcServer,
		modelProviderSvcServer:   modelProviderSvcServer,
		modelGroupSvcServer:      modelGroupSvcServer,
		notifyGroupSvcServer:     notifyGroupSvcServer,
		remoteSvcServer:          remoteSvcServer,
		automationSvcServer:      automationSvcServer,
		sessionSvcServer:         sessionSvcServer,
		channelSvcServer:         channelSvcServer,
		dashboardSvcServer:       dashboardSvcServer,
		daemonSvcServer:          daemonSvcServer,
		daemonConnectorHandler:   daemonConnectorHandler,
		apiTokenSvcServer:        apiTokenSvcServer,
		mcpGateway:               gateway,
		mcpGatewaySvcServer:      mcpGatewaySvcServer,
		authSvcServer:            authSvcServer,
		signIn:                   signIn,
		publicURLs:               publicURLs,
		deploymentAdminSvcServer: deploymentAdminSvcServer,
		workspaceSvcServer:       workspaceSvcServer,
		gitHostSvcServer:         gitHostSvcServer,
		butterBoxSvcServer:       butterBoxSvcServer,
		barkDestSvcServer:        barkDestSvcServer,
		workStationSvcServer:     workStationSvcServer,
		workStationHostSvcServer: workStationHostSvcServer,
		memoryConfigSvcServer:    memoryConfigSvcServer,
		memoriesSvcServer:        memoriesSvcServer,
		repoBindingSvcServer:     repoBindingSvcServer,
		tgChannelSvcServer:       tgChannelSvcServer,
		tgDestinationSvcServer:   tgDestinationSvcServer,
		tgAdminSvcServer:         tgAdminSvcServer,
		tgProcessingSvcServer:    tgProcessingSvcServer,
		linearAppSvcServer:       linearAppSvcServer,
		linearAdminSvcServer:     linearAdminSvcServer,
		quotaSvcServer:           quotaSvcServer,
		linearProcSvcServer:      linearProcSvcServer,
		planeAppSvcServer:        planeAppSvcServer,
		planeReceiver:            &planeReceiverHolder{},
		planeAdminSvcServer:      planeAdminSvcServer,
		workspaceMCPSvc:          workspaceMCPSvc,
		configStore:              configStore,
		configRuntime:            configRuntime,
		agentRepo:                configStore,
		mcpServerRepo:            configStore,
		modelProviderRepo:        configStore,
		notifyGroupRepo:          configStore,
		remoteAgentRepo:          configStore,
		channelRepo:              configStore,
		cfg:                      cfg,
	}

	router := func(r *gin.Engine) {
		r.Use(httpHandler.AuthMiddleware(cfg, handlers.authRepoFromHolder, handlers.apiTokenRepoFromHolder, handlers.workspaceRepoFromHolder))
		healthHandler.Register(r)
		statusHandler.Register(r)
		a2aHandler.Register(r)
		openAIHandler.Register(r)
		aguiHandler.Register(r)
		uploadHandler.Register(r)
		httpHandler.RegisterWorkspaceMCP(r, workspaceMCPSvc.Handler(), handlers.workspaceRepoFromHolder)
		httpHandler.RegisterMCPGateway(r, gateway)
		httpHandler.NewMCPOAuthCallbackHandler(mcpSvcServer, publicURLs.Dashboard).Register(r)

		// Connect handlers mount at /agents.v1.XxxService/ by default; we
		// strip the /api prefix before forwarding so the public URLs
		// (/api/agents.v1.XxxService/Method) stay stable across the
		// migration.
		r.Any("/api"+authConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", authConnectHandler)))
		r.Any("/api"+workspaceConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", workspaceConnectHandler)))
		r.Any("/api"+apiTokenConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", apiTokenConnectHandler)))
		r.Any("/api"+agentConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", agentConnectHandler)))
		r.Any("/api"+mcpGatewayConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", mcpGatewayConnectHandler)))
		r.Any("/api"+mcpConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", mcpConnectHandler)))
		r.Any("/api"+modelProviderConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", modelProviderConnectHandler)))
		r.Any("/api"+modelGroupConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", modelGroupConnectHandler)))
		r.Any("/api"+notifyGroupConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", notifyGroupConnectHandler)))
		r.Any("/api"+remoteConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", remoteConnectHandler)))
		r.Any("/api"+automationConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", automationConnectHandler)))
		r.Any("/api"+channelConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", channelConnectHandler)))
		r.Any("/api"+agentFileConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", agentFileConnectHandler)))
		r.Any("/api"+skillConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", skillConnectHandler)))
		r.Any("/api"+sessionConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", sessionConnectHandler)))
		r.Any("/api"+dashboardConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", dashboardConnectHandler)))
		r.Any("/api"+daemonConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", daemonConnectHandler)))
		r.Any("/api"+daemonConnectorConnectPath+"*path", gin.WrapH(enableFullDuplex(http.StripPrefix("/api", daemonConnectorConnectHandler))))
		r.Any("/api"+globalMCPConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", globalMCPConnectHandler)))
		r.Any("/api"+gitHostConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", gitHostConnectHandler)))
		r.Any("/api"+butterBoxConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", butterBoxConnectHandler)))
		r.Any("/api"+barkDestConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", barkDestConnectHandler)))
		r.Any("/api"+workStationHostConnectPath+"*path", gin.WrapH(workStationNoCache(http.StripPrefix("/api", workStationHostConnectHandler))))
		r.Any("/api"+workStationConnectPath+"*path", gin.WrapH(workStationNoCache(http.StripPrefix("/api", workStationConnectHandler))))
		r.Any("/api"+memoryConfigConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", memoryConfigConnectHandler)))
		r.Any("/api"+memoriesConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", memoriesConnectHandler)))
		r.Any("/api"+repoBindingConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", repoBindingConnectHandler)))
		r.Any("/api"+tgChannelConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", tgChannelConnectHandler)))
		r.Any("/api"+tgDestinationConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", tgDestinationConnectHandler)))
		r.Any("/api"+deploymentAdminConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", deploymentAdminConnectHandler)))
		r.Any("/api"+authAdminConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", authAdminConnectHandler)))
		r.Any("/api"+tgAdminConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", tgAdminConnectHandler)))
		r.Any("/api"+tgProcessingConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", tgProcessingConnectHandler)))
		r.Any("/api"+linearAppConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", linearAppConnectHandler)))
		r.Any("/api"+linearAdminConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", linearAdminConnectHandler)))
		r.Any("/api"+quotaConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", quotaConnectHandler)))
		r.Any("/api"+quotaAdminConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", quotaAdminConnectHandler)))
		r.Any("/api"+linearProcConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", linearProcConnectHandler)))
		r.Any("/api"+planeAppConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", planeAppConnectHandler)))
		r.Any("/api"+planeAdminConnectPath+"*path", gin.WrapH(http.StripPrefix("/api", planeAdminConnectHandler)))

		// The Telegram callback is public: it authenticates with the
		// per-Channel secret Telegram echoes, not with a Butter session, and
		// it must be reachable on every Pod behind the load balancer.
		httpHandler.NewTelegramWebhookHandler(handlers).Register(r)
		// The Linear OAuth callback is public for the same reason: the
		// browser arrives from Linear, authenticated only by the
		// single-use install state (ADR-0015).
		httpHandler.NewLinearOAuthHandler(linearAppSvcServer).Register(r)
		httpHandler.NewPlaneOAuthHandler(planeAppSvcServer).Register(r)
		httpHandler.NewPlaneWebhookHandler(handlers.planeReceiver).Register(r)
		// The Linear webhook is public and signed by Linear (ADR-0015).
		httpHandler.NewLinearWebhookHandler(&handlers.linearReceiver).Register(r)

		// The repository webhook is public and signed by the Git host.
		httpHandler.NewWebhookHandler(repoBindingSvcServer).Register(r)
	}

	return router, handlers
}

func enableFullDuplex(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).EnableFullDuplex()
		handler.ServeHTTP(w, r)
	})
}

func workStationNoCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
