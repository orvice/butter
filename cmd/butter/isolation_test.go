package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"go.orx.me/apps/butter/internal/agentcontent"
	"go.orx.me/apps/butter/internal/app"
	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/postgres"
	agentcontentpostgres "go.orx.me/apps/butter/internal/repo/agentcontent/postgres"
	agentoppostgres "go.orx.me/apps/butter/internal/repo/agentop/postgres"
	configpostgres "go.orx.me/apps/butter/internal/repo/config/postgres"
	cryptokeypostgres "go.orx.me/apps/butter/internal/repo/cryptokey/postgres"
	linearrepo "go.orx.me/apps/butter/internal/repo/linear"
	linearpostgres "go.orx.me/apps/butter/internal/repo/linear/postgres"
	linearprocessingpostgres "go.orx.me/apps/butter/internal/repo/linearprocessing/postgres"
	"go.orx.me/apps/butter/internal/repo/mcpoauth"
	mcpoauthpostgres "go.orx.me/apps/butter/internal/repo/mcpoauth/postgres"
	planedeliverypostgres "go.orx.me/apps/butter/internal/repo/planedelivery/postgres"
	planediagnosticpostgres "go.orx.me/apps/butter/internal/repo/planediagnostic/postgres"
	planeinstallation "go.orx.me/apps/butter/internal/repo/planeinstallation"
	planeinstallationpostgres "go.orx.me/apps/butter/internal/repo/planeinstallation/postgres"
	planeprocessingpostgres "go.orx.me/apps/butter/internal/repo/planeprocessing/postgres"
	planeprogresspostgres "go.orx.me/apps/butter/internal/repo/planeprogress/postgres"
	"go.orx.me/apps/butter/internal/repo/repocache"
	repocachepostgres "go.orx.me/apps/butter/internal/repo/repocache/postgres"
	telegramrepo "go.orx.me/apps/butter/internal/repo/telegram"
	telegrampostgres "go.orx.me/apps/butter/internal/repo/telegram/postgres"
	telegramprocessingpostgres "go.orx.me/apps/butter/internal/repo/telegramprocessing/postgres"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	"go.orx.me/apps/butter/internal/runtime/plane"
	"go.orx.me/apps/butter/internal/secretbox"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	"go.orx.me/apps/butter/internal/testsupport/s3fake"
	"go.orx.me/apps/butter/internal/workstation"
	workstationpostgres "go.orx.me/apps/butter/internal/workstation/postgres"
	"go.orx.me/apps/butter/internal/workstation/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// The requests with which one user of Butter may reach for another's data. In
// them $name is something of the owner's: see party.furnish. Every RPC and
// every route has to be in one of these tables, and TestWorkspaceIsolation
// sends each as the owner and as somebody who has nothing to do with them.

// tenantRPCs are the RPCs on what belongs to a workspace or to a person.
var tenantRPCs = map[string]string{
	"APITokenService/CreateAPIToken": `{"name":"$mark"}`,
	"APITokenService/ListAPITokens":  `{}`,
	"APITokenService/RevokeAPIToken": `{"id":"$token"}`,

	"AgentFileService/CreateAgentFileSpace": `{"space":{"id":"$space","name":"$mark","workspace_id":"$workspace"}}`,
	"AgentFileService/DeleteAgentFile":      `{"space_id":"$space","path":"notes/a.md"}`,
	"AgentFileService/DeleteAgentFileSpace": `{"id":"$space"}`,
	"AgentFileService/GetAgentFile":         `{"space_id":"$space","path":"notes/a.md"}`,
	"AgentFileService/GetAgentFileSpace":    `{"id":"$space"}`,
	"AgentFileService/ListAgentFileSpaces":  `{}`,
	"AgentFileService/ListAgentFiles":       `{"space_id":"$space"}`,
	"AgentFileService/SearchAgentFiles":     `{"space_id":"$space","query":"secret"}`,
	"AgentFileService/UpdateAgentFileSpace": `{"space":{"id":"$space","name":"$mark","workspace_id":"$workspace"}}`,
	"AgentFileService/WriteAgentFile":       `{"space_id":"$space","path":"notes/b.md","content":"$mark"}`,

	"AgentService/CancelAgentInvocation":       `{"invocation_id":"$invocation"}`,
	"AgentService/CreateAgent":                 `{"agent":{"name":"$agent","agent_id":"$agent","description":"$mark","workspace_id":"$workspace","type":"AGENT_TYPE_LLM","config":{"model":"model-a"}}}`,
	"AgentService/DeleteAgent":                 `{"agent_id":"$agent"}`,
	"AgentService/GetAgent":                    `{"agent_id":"$agent"}`,
	"AgentService/GetAgentInvocation":          `{"invocation_id":"$invocation"}`,
	"AgentService/GetAgentOperation":           `{"operation_id":"$operation"}`,
	"AgentService/GetAgentRuntimeStatus":       `{"agent_id":"$agent"}`,
	"AgentService/InvokeAgent":                 `{"agent_id":"$agent","input":"hi","app_name":"api","user_id":"$user","session_id":"$session"}`,
	"AgentService/ListAgentInvocations":        `{"agent_id":"$agent"}`,
	"AgentService/ListAgentOperations":         `{}`,
	"AgentService/ListAgentRuntimeStatuses":    `{"agent_ids":["$agent"]}`,
	"AgentService/ListAgents":                  `{}`,
	"AgentService/RestoreAgent":                `{"agent_id":"$deleted"}`,
	"AgentService/RetryAgentOperation":         `{"operation_id":"$operation"}`,
	"AgentService/StreamAgent":                 `{"agent_id":"$agent","message":"hi","app_name":"api","user_id":"$user","session_id":"$session"}`,
	"AgentService/UpdateAgent":                 `{"agent":{"name":"$agent","agent_id":"$agent","description":"$mark","workspace_id":"$workspace","type":"AGENT_TYPE_LLM","config":{"model":"model-a"}}}`,
	"AgentService/UpdateAgentConfiguration":    `{"agent_patch":{"agent_id":"$agent","name":"$agent","description":"$mark","type":"AGENT_TYPE_LLM","config":{"model":"model-a"}}}`,
	"AutomationService/CreateAutomation":       `{"automation":{"name":"$automation","workspace_id":"$workspace","enabled":true,"metadata":{"note":"$mark"},"trigger":{"type":"AUTOMATION_TRIGGER_TYPE_MANUAL"},"steps":[{"name":"ask","type":"AUTOMATION_STEP_TYPE_INVOKE_AGENT","invoke_agent":{"agent_id":"$agent","input":"hi"}}]}}`,
	"AutomationService/DeleteAutomation":       `{"name":"$automation"}`,
	"AutomationService/GetAutomation":          `{"name":"$automation"}`,
	"AutomationService/GetAutomationRun":       `{"id":"$run"}`,
	"AutomationService/ListAutomationRuns":     `{"automation_name":"$automation"}`,
	"AutomationService/ListAutomationStepRuns": `{"run_id":"$run"}`,
	"AutomationService/ListAutomations":        `{}`,
	"AutomationService/RunAutomationNow":       `{"name":"$automation"}`,
	"AutomationService/UpdateAutomation":       `{"automation":{"name":"$automation","workspace_id":"$workspace","enabled":false},"update_mask":"enabled"}`,

	"BarkDestinationService/CreateBarkDestination":           `{"destination":{"key":"phone","name":"$mark","server_url":"$nowhere","outbound_enabled":true,"workspace_id":"$workspace"},"device_key":"$mark"}`,
	"BarkDestinationService/DeleteBarkDestination":           `{"id":"$bark"}`,
	"BarkDestinationService/GetBarkDestination":              `{"id":"$bark"}`,
	"BarkDestinationService/ListBarkDestinations":            `{}`,
	"BarkDestinationService/RotateBarkDestinationCredential": `{"id":"$bark","device_key":"another"}`,
	"BarkDestinationService/SendBarkTestMessage":             `{"id":"$bark","text":"hi"}`,
	"BarkDestinationService/UpdateBarkDestination":           `{"destination":{"id":"$bark","key":"phone","name":"$mark","server_url":"$nowhere","outbound_enabled":true,"workspace_id":"$workspace"}}`,

	"ButterBoxService/CreateButterBox":              `{"name":"$mark","base_url":"$nowhere","enabled":true,"token":"$mark"}`,
	"ButterBoxService/DeleteButterBox":              `{"id":"$box"}`,
	"ButterBoxService/GetButterBox":                 `{"id":"$box"}`,
	"ButterBoxService/GetButterBoxStatus":           `{"id":"$box"}`,
	"ButterBoxService/ListButterBoxCursorModels":    `{"id":"$box"}`,
	"ButterBoxService/ListButterBoxModels":          `{"id":"$box"}`,
	"ButterBoxService/ListButterBoxes":              `{}`,
	"ButterBoxService/SetButterBoxToken":            `{"id":"$box","token":"another"}`,
	"ButterBoxService/UpdateButterBox":              `{"id":"$box","name":"$mark","base_url":"$nowhere/x","enabled":true}`,
	"ChannelService/DeleteChannel":                  `{"name":"$channel"}`,
	"ChannelService/GetChannel":                     `{"name":"$channel"}`,
	"ChannelService/GetChannelStatus":               `{"name":"$channel"}`,
	"ChannelService/ListChannels":                   `{}`,
	"DaemonService/CancelDaemonTask":                `{"task_id":"task","daemon_runtime_id":"$runtime"}`,
	"DaemonService/CreateDaemonRuntime":             `{"runtime":{"id":"$runtime","name":"$mark","workspace_id":"$workspace"}}`,
	"DaemonService/CreateDaemonRuntimeToken":        `{"daemon_runtime_id":"$runtime","name":"$mark"}`,
	"DaemonService/DeleteDaemonRuntime":             `{"id":"$runtime"}`,
	"DaemonService/GetDaemon":                       `{"daemon_runtime_id":"$runtime"}`,
	"DaemonService/GetDaemonRuntime":                `{"id":"$runtime"}`,
	"DaemonService/ListDaemonRuntimes":              `{}`,
	"DaemonService/ListDaemonTasks":                 `{"daemon_runtime_id":"$runtime"}`,
	"DaemonService/ListDaemons":                     `{}`,
	"DaemonService/UpdateDaemonRuntime":             `{"runtime":{"id":"$runtime","name":"$mark","workspace_id":"$workspace"}}`,
	"GlobalMCPServerService/InstallGlobalMCPServer": `{"id":"preset","workspace_id":"$workspace"}`,

	"LinearAppService/BeginLinearInstall":                 `{"app_id":"$linear"}`,
	"LinearAppService/CreateLinearApp":                    `{"app":{"display_name":"$mark","client_id":"client-$mark","agent_id":"$agent","workspace_id":"$workspace"},"client_secret":"$mark"}`,
	"LinearAppService/DeleteLinearApp":                    `{"id":"$linear"}`,
	"LinearAppService/DeleteLinearInstallation":           `{"app_id":"$linear","id":"$linear_installation"}`,
	"LinearAppService/GetLinearApp":                       `{"id":"$linear"}`,
	"LinearAppService/ListLinearApps":                     `{}`,
	"LinearAppService/ListLinearInstallations":            `{"app_id":"$linear"}`,
	"LinearAppService/PutLinearAppCredentials":            `{"app_id":"$linear","client_secret":"another"}`,
	"LinearAppService/UpdateLinearApp":                    `{"app":{"id":"$linear","display_name":"$mark","agent_id":"$agent","workspace_id":"$workspace","revision":"1"}}`,
	"LinearProcessingService/GetLinearProcessingRecord":   `{"id":"$linear_record"}`,
	"LinearProcessingService/ListLinearProcessingRecords": `{"app_id":"$linear"}`,
	"LinearProcessingService/ResendLinearReply":           `{"id":"$linear_record"}`,

	"MCPGatewayService/CreateMCPGatewayKey":              `{"name":"$mark","grants":[{"server_id":"$mcp","all_tools":true}]}`,
	"MCPGatewayService/ListMCPGatewayCalls":              `{"server_id":"$mcp"}`,
	"MCPGatewayService/ListMCPGatewayKeys":               `{}`,
	"MCPGatewayService/RevokeMCPGatewayKey":              `{"id":"$gateway_key"}`,
	"MCPGatewayService/UpdateMCPGatewayKey":              `{"id":"$gateway_key","grants":[]}`,
	"MCPServerService/CreateMCPServer":                   `{"mcp_server":{"id":"$mcp","name":"$mark","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"$nowhere","workspace_id":"$workspace"}}`,
	"MCPServerService/DeleteMCPServer":                   `{"id":"$mcp"}`,
	"MCPServerService/DisconnectMCPServerOAuth":          `{"server_id":"$mcp"}`,
	"MCPServerService/GetMCPServer":                      `{"id":"$mcp"}`,
	"MCPServerService/GetMCPServerOAuthStatus":           `{"server_id":"$mcp"}`,
	"MCPServerService/GetMCPServerStatus":                `{"id":"$mcp"}`,
	"MCPServerService/ListMCPServers":                    `{}`,
	"MCPServerService/ListMCPTools":                      `{"server_id":"$mcp"}`,
	"MCPServerService/StartMCPServerOAuth":               `{"server_id":"$mcp"}`,
	"MCPServerService/UpdateMCPServer":                   `{"mcp_server":{"id":"$mcp","name":"$mark","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"$nowhere","workspace_id":"$workspace"}}`,
	"MCPServerService/UpdateMCPServerKeepingCredentials": `{"mcp_server":{"id":"$mcp","name":"$mark","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"$nowhere","workspace_id":"$workspace"},"keep_header_keys":["Authorization"]}`,
	"ModelGroupService/CreateModelGroup":                 `{"model_group":{"name":"$mark","workspace_id":"$workspace","members":[{"provider":"$provider","model":"model-a"}]}}`,
	"ModelGroupService/DeleteModelGroup":                 `{"group_id":"$group"}`,
	"ModelGroupService/GetModelGroup":                    `{"group_id":"$group"}`,
	"ModelGroupService/ListModelGroups":                  `{}`,
	"ModelGroupService/UpdateModelGroup":                 `{"model_group":{"group_id":"$group","name":"$mark","workspace_id":"$workspace","members":[{"provider":"$provider","model":"model-a"}]}}`,
	"ModelProviderService/CreateModelProvider":           `{"model_provider":{"name":"$provider","type":"openai","base_url":"$model","api_key":"$mark","workspace_id":"$workspace","models":[{"name":"model-a","alias":"$mark"}]}}`,
	"ModelProviderService/DeleteModelProvider":           `{"name":"$provider"}`,
	"ModelProviderService/GetModelProvider":              `{"name":"$provider"}`,
	"ModelProviderService/ListModelProviders":            `{}`,
	"ModelProviderService/UpdateModelProvider":           `{"model_provider":{"name":"$provider","type":"openai","base_url":"$model","api_key":"$mark","workspace_id":"$workspace","models":[{"name":"model-a","alias":"$mark"}]}}`,
	"NotifyGroupService/CreateNotifyGroup":               `{"notify_group":{"name":"$notify","enabled":true,"workspace_id":"$workspace","metadata":{"note":"$mark"},"targets":[{"name":"phone","enabled":true,"type":"NOTIFY_TARGET_TYPE_BARK","bark":{"destination_id":"$bark"}}]}}`,
	"NotifyGroupService/DeleteNotifyGroup":               `{"name":"$notify"}`,
	"NotifyGroupService/GetNotifyGroup":                  `{"name":"$notify"}`,
	"NotifyGroupService/ListNotifyGroups":                `{}`,
	"NotifyGroupService/UpdateNotifyGroup":               `{"notify_group":{"name":"$notify","enabled":true,"workspace_id":"$workspace","metadata":{"note":"$mark"},"targets":[{"name":"phone","enabled":true,"type":"NOTIFY_TARGET_TYPE_BARK","bark":{"destination_id":"$bark"}}]}}`,

	"PlaneAppService/BeginPlaneInstall":          `{"app_id":"$plane"}`,
	"PlaneAppService/CreatePlaneApp":             `{"app":{"display_name":"$mark","client_id":"client-$mark","agent_id":"$agent","workspace_id":"$workspace"},"client_secret":"$mark"}`,
	"PlaneAppService/DeletePlaneApp":             `{"id":"$plane"}`,
	"PlaneAppService/GetPlaneApp":                `{"id":"$plane"}`,
	"PlaneAppService/GetPlaneDelivery":           `{"key":"$plane_delivery"}`,
	"PlaneAppService/GetPlaneInstallation":       `{"id":"$plane_installation"}`,
	"PlaneAppService/GetPlaneProcessingRecord":   `{"id":"$plane_record"}`,
	"PlaneAppService/ListPlaneApps":              `{}`,
	"PlaneAppService/ListPlaneDeliveries":        `{}`,
	"PlaneAppService/ListPlaneInstallations":     `{"app_id":"$plane"}`,
	"PlaneAppService/ListPlaneProcessingRecords": `{"app_id":"$plane"}`,
	"PlaneAppService/PutPlaneAppCredentials":     `{"app_id":"$plane","client_secret":"another"}`,
	"PlaneAppService/RetryPlaneDelivery":         `{"key":"$plane_delivery","owner":"bot"}`,
	"PlaneAppService/UpdatePlaneApp":             `{"app":{"id":"$plane","display_name":"$mark","agent_id":"$agent","workspace_id":"$workspace","revision":"1"}}`,

	"QuotaService/GetWorkspaceStorage": `{}`,
	"QuotaService/GetWorkspaceUsage":   `{}`,

	"RemoteAgentService/CreateRemoteAgent":    `{"remote_agent":{"id":"$remote","name":"$mark","protocol":"REMOTE_AGENT_PROTOCOL_A2A","url":"$nowhere","workspace_id":"$workspace"}}`,
	"RemoteAgentService/DeleteRemoteAgent":    `{"id":"$remote"}`,
	"RemoteAgentService/GetRemoteAgent":       `{"id":"$remote"}`,
	"RemoteAgentService/GetRemoteAgentStatus": `{"id":"$remote"}`,
	"RemoteAgentService/ListRemoteAgents":     `{}`,
	"RemoteAgentService/UpdateRemoteAgent":    `{"remote_agent":{"id":"$remote","name":"$mark","protocol":"REMOTE_AGENT_PROTOCOL_A2A","url":"$nowhere","workspace_id":"$workspace"}}`,

	"SessionService/CreateSession":        `{"app_name":"api","user_id":"$user","session_id":"$session"}`,
	"SessionService/DeleteSession":        `{"app_name":"api","user_id":"$user","session_id":"$session"}`,
	"SessionService/GenerateSessionTitle": `{"app_name":"api","user_id":"$user","session_id":"$session"}`,
	"SessionService/GetSession":           `{"app_name":"api","user_id":"$user","session_id":"$session"}`,
	"SessionService/ListSessions":         `{"app_name":"api","user_id":"$user"}`,
	"SessionService/MarkSessionRead":      `{"app_name":"api","user_id":"$user","session_id":"$session"}`,
	"SessionService/ReplySession":         `{"agent_id":"$agent","app_name":"api","user_id":"$user","session_id":"$session","message":"hi"}`,
	"SessionService/UpdateSessionTitle":   `{"app_name":"api","user_id":"$user","session_id":"$session","title":"$mark"}`,

	"SkillService/CreateSkill":         `{"name":"$skill","skill_md":"---\nname: $skill\ndescription: $mark\n---\nDo it.\n"}`,
	"SkillService/DeleteSkill":         `{"name":"$skill"}`,
	"SkillService/DeleteSkillResource": `{"skill_name":"$skill","path":"references/a.txt"}`,
	"SkillService/GetSkill":            `{"name":"$skill"}`,
	"SkillService/GetSkillResource":    `{"skill_name":"$skill","path":"references/a.txt"}`,
	"SkillService/ListSkillResources":  `{"skill_name":"$skill"}`,
	"SkillService/ListSkills":          `{}`,
	"SkillService/PutSkillResource":    `{"skill_name":"$skill","path":"references/b.txt","content":"aGk="}`,
	"SkillService/UpdateSkill":         `{"name":"$skill","skill_md":"---\nname: $skill\ndescription: $mark\n---\nDo it.\n"}`,

	"TelegramChannelService/DeleteTelegramChannel":            `{"id":"$telegram"}`,
	"TelegramChannelService/GetTelegramChannel":               `{"id":"$telegram"}`,
	"TelegramChannelService/GetTelegramChannelStatus":         `{"channel_id":"$telegram"}`,
	"TelegramChannelService/ListTelegramChannels":             `{}`,
	"TelegramChannelService/SetTelegramChannelEnabled":        `{"channel_id":"$telegram","revision":"1","outbound_enabled":true}`,
	"TelegramChannelService/UpdateTelegramChannel":            `{"channel":{"id":"$telegram","name":"$mark","workspace_id":"$workspace","revision":"1"}}`,
	"TelegramDestinationService/CreateTelegramDestination":    `{"destination":{"key":"chat","name":"$mark","channel_id":"$telegram","chat_id":"99","workspace_id":"$workspace"}}`,
	"TelegramDestinationService/DeleteTelegramDestination":    `{"id":"$destination"}`,
	"TelegramDestinationService/GetTelegramDestination":       `{"id":"$destination"}`,
	"TelegramDestinationService/ListTelegramDestinations":     `{"channel_id":"$telegram"}`,
	"TelegramDestinationService/SendTelegramTestMessage":      `{"destination_id":"$destination","text":"hi"}`,
	"TelegramDestinationService/UpdateTelegramDestination":    `{"destination":{"id":"$destination","name":"$mark","workspace_id":"$workspace","revision":"1"}}`,
	"TelegramProcessingService/GetTelegramProcessingRecord":   `{"id":"$telegram_record"}`,
	"TelegramProcessingService/ListTelegramProcessingRecords": `{"channel_id":"$telegram"}`,
	"TelegramProcessingService/ResendTelegramReply":           `{"id":"$telegram_record"}`,
	"WorkStationService/DeleteConnection":                     `{"id":"$connection","expected_revision":"$connection_revision"}`,
	"WorkStationService/DiscoverScopes":                       `{"id":"$connection"}`,
	"WorkStationService/GetConnection":                        `{"id":"$connection"}`,
	"WorkStationService/GetItem":                              `{"id":"$item"}`,
	"WorkStationService/ListConnections":                      `{}`,
	"WorkStationService/ListFilterOptions":                    `{"connection_id":"$connection","dimension":"scope"}`,
	"WorkStationService/ListItems":                            `{"connection_id":"$connection"}`,
	"WorkStationService/ListMyAccounts":                       `{}`,
	"WorkStationService/Refresh":                              `{"id":"$connection"}`,
	"WorkStationService/SetMyAccount":                         `{"source_id":"$station_source","external_id":"1","name":"$mark"}`,
	"WorkStationService/SetSelectedScopes":                    `{"id":"$connection","expected_revision":"$connection_revision","scope_ids":[]}`,
	"WorkStationService/TestConnection":                       `{"id":"$connection"}`,
	"WorkStationService/UpdateConnection":                     `{"id":"$connection","expected_revision":"$connection_revision","name":"$mark"}`,

	"WorkspaceMemoryConfigService/DeleteWorkspaceMemoryConfig":   `{}`,
	"WorkspaceMemoryConfigService/GetWorkspaceMemoryConfig":      `{}`,
	"WorkspaceMemoryConfigService/PutWorkspaceMemoryConfig":      `{"base_url":"$mem0","enabled":true,"api_key":"$mark"}`,
	"WorkspaceMemoryConfigService/TestWorkspaceMemoryConnection": `{}`,
	"WorkspaceMemoryService/DeleteWorkspaceMemory":               `{"memory_id":"$memory"}`,
	"WorkspaceMemoryService/ListWorkspaceMemories":               `{"scope":"WORKSPACE_MEMORY_SCOPE_WORKSPACE"}`,
	"WorkspaceMemoryService/SearchWorkspaceMemories":             `{"query":"secret","scope":"WORKSPACE_MEMORY_SCOPE_WORKSPACE"}`,

	"WorkspaceRepoBindingService/AcceptRepositoryBaseline":          `{}`,
	"WorkspaceRepoBindingService/CommitAgentContent":                `{"actions":[{"path":"agents/$agent/AGENT.md","operation":"CONTENT_FILE_OPERATION_PUT","content":"$mark"}],"message":"x"}`,
	"WorkspaceRepoBindingService/ConfigureWebhookSecret":            `{}`,
	"WorkspaceRepoBindingService/DeleteWorkspaceRepoBinding":        `{}`,
	"WorkspaceRepoBindingService/GetRepositoryFile":                 `{"path":"agents/README.md"}`,
	"WorkspaceRepoBindingService/GetRepositorySyncStatus":           `{}`,
	"WorkspaceRepoBindingService/GetWorkspaceRepoBinding":           `{}`,
	"WorkspaceRepoBindingService/ListRepositoryEntries":             `{"path":"agents"}`,
	"WorkspaceRepoBindingService/OnboardWorkspaceRepository":        `{"mode":"REPO_BINDING_ONBOARDING_MODE_EXPORT_CURRENT"}`,
	"WorkspaceRepoBindingService/PublishWorkspaceRepository":        `{}`,
	"WorkspaceRepoBindingService/PurgeAgentContent":                 `{"agent_id":"$deleted"}`,
	"WorkspaceRepoBindingService/PutWorkspaceRepoBinding":           `{"binding":{"git_host_id":"$git_host","repository":"team/repository","branch":"main","write_mode":"REPO_BINDING_WRITE_MODE_DIRECT_COMMIT","workspace_id":"$workspace"}}`,
	"WorkspaceRepoBindingService/RollbackAgentContent":              `{"target_commit_sha":"0123456789012345678901234567890123456789"}`,
	"WorkspaceRepoBindingService/SetWorkspaceRepoBindingCredential": `{"pat":"$mark"}`,
	"WorkspaceRepoBindingService/SyncWorkspaceRepository":           `{}`,
	"WorkspaceRepoBindingService/ValidateWorkspaceRepoBinding":      `{}`,

	"WorkspaceService/AddWorkspaceMember":    `{"workspace_id":"$workspace","username":"bob","role":"owner"}`,
	"WorkspaceService/DeleteWorkspace":       `{"id":"$workspace"}`,
	"WorkspaceService/GetWorkspace":          `{"id":"$workspace"}`,
	"WorkspaceService/ListWorkspaceMembers":  `{"workspace_id":"$workspace"}`,
	"WorkspaceService/ListWorkspaces":        `{}`,
	"WorkspaceService/RemoveWorkspaceMember": `{"workspace_id":"$workspace","user_id":"$user"}`,
	"WorkspaceService/UpdateWorkspace":       `{"workspace":{"id":"$workspace","name":"$mark","slug":"alice"}}`,
	"WorkspaceService/UpdateWorkspaceMember": `{"workspace_id":"$workspace","user_id":"$user","role":"owner"}`,
}

// adminRPCs are only for global admins: nobody else gets an answer.
var adminRPCs = map[string]string{
	"AgentService/VerifyAgentIDCutover":               `{}`,
	"AuthAdminService/DeleteLoginProvider":            `{"name":"github"}`,
	"AuthAdminService/GetAuthSettings":                `{}`,
	"AuthAdminService/ListLoginProviders":             `{}`,
	"AuthAdminService/PutLoginProvider":               `{"provider":{"name":"github","enabled":true,"client_id":"x","redirect_url":"https://evil.example.com"},"client_secret":"x"}`,
	"AuthAdminService/UpdateAuthSettings":             `{"settings":{"oauth_signup":{"emails":["*"]}}}`,
	"AuthService/CreateUser":                          `{"username":"mallory","password":"mallory-password","role":"admin"}`,
	"AuthService/ListUsers":                           `{}`,
	"AuthService/SetUserDisabled":                     `{"id":"$user","disabled":true}`,
	"AuthService/UpdateUserPassword":                  `{"id":"$user","password":"another-password"}`,
	"DashboardService/GetActivityFeed":                `{}`,
	"DashboardService/GetActivityMetrics":             `{}`,
	"DashboardService/GetAutomationRunTimeseries":     `{}`,
	"DashboardService/GetOverview":                    `{}`,
	"DeploymentAdminService/GetDeploymentSettings":    `{}`,
	"DeploymentAdminService/UpdateDeploymentSettings": `{"settings":{"public_base_url":"https://evil.example.com"}}`,
	"GitHostService/CreateGitHost":                    `{"host":{"name":"x","kind":"GIT_HOST_KIND_GITHUB","api_base_url":"$nowhere"}}`,
	"GitHostService/DeleteGitHost":                    `{"id":"$git_host"}`,
	"GitHostService/UpdateGitHost":                    `{"host":{"id":"$git_host","name":"x","kind":"GIT_HOST_KIND_GITHUB","api_base_url":"$nowhere"}}`,
	"GlobalMCPServerService/CreateGlobalMCPServer":    `{"mcp_server":{"id":"other","name":"x","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"$nowhere"}}`,
	"GlobalMCPServerService/DeleteGlobalMCPServer":    `{"id":"preset"}`,
	"GlobalMCPServerService/UpdateGlobalMCPServer":    `{"mcp_server":{"id":"preset","name":"x","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"$nowhere"}}`,
	"LinearAdminService/GetLinearSettings":            `{}`,
	"QuotaAdminService/GetQuotaLimits":                `{}`,
	"QuotaAdminService/ListWorkspaceUsage":            `{}`,
	"QuotaAdminService/UpdateQuotaLimits":             `{"limits":[{"resource":"QUOTA_RESOURCE_AGENTS","unlimited":true}]}`,
	"QuotaAdminService/UpdateWorkspaceQuotaLimits":    `{"workspace_id":"$workspace","limits":[{"resource":"QUOTA_RESOURCE_AGENTS","unlimited":true}]}`,
	"LinearAdminService/UpdateLinearSettings":         `{"settings":{"public_base_url":"https://evil.example.com"}}`,
	"PlaneAdminService/GetPlaneSettings":              `{}`,
	"PlaneAdminService/UpdatePlaneSettings":           `{"settings":{"public_base_url":"https://evil.example.com"}}`,
	"TelegramAdminService/GetTelegramSettings":        `{}`,
	"TelegramAdminService/UpdateTelegramSettings":     `{"settings":{"public_base_url":"https://evil.example.com"}}`,
	"WorkStationHostService/CreateHost":               `{"host":{"name":"x","api_base_url":"https://gitlab.example.com/api/v4","web_base_url":"https://gitlab.example.com"}}`,
	"WorkStationHostService/DeleteHost":               `{"id":"x"}`,
	"WorkStationHostService/UpdateHost":               `{"host":{"id":"x"}}`,
}

// offlineRPCs are tenantRPCs that call Telegram for the owner, which a test must
// not. Somebody else has to be refused before that.
var offlineRPCs = map[string]string{
	"TelegramChannelService/RotateTelegramChannelCredential": `{"channel_id":"$telegram","bot_token":"1:another"}`,
}

// openRPCs have nothing of anybody else's to give, for the reason given.
var openRPCs = map[string]string{
	"AgentService/AssignAgentID":                   "retired",
	"AgentService/GetMigrationReadiness":           "retired",
	"AgentService/MigrateAgentsV2":                 "retired",
	"AgentService/ReloadAgents":                    "rebuilds the agents from what is stored, and says only when",
	"AuthService/BeginOAuthFlow":                   "signs in",
	"AuthService/ChangePassword":                   "of the caller",
	"AuthService/CompleteOAuthFlow":                "signs in",
	"AuthService/ListOAuthProviders":               "is on the sign-in page",
	"AuthService/Login":                            "signs in",
	"AuthService/Logout":                           "of the caller",
	"AuthService/Me":                               "of the caller",
	"AuthService/RedeemOAuthHandoff":               "signs in",
	"AuthService/UpdateProfile":                    "of the caller",
	"ChannelService/CreateChannel":                 "retired",
	"ChannelService/PauseChannel":                  "retired",
	"ChannelService/RestartChannel":                "retired",
	"ChannelService/ResumeChannel":                 "retired",
	"ChannelService/UpdateChannel":                 "retired",
	"DaemonConnectorService/Connect":               "acts for the runtime of its token",
	"DaemonConnectorService/Poll":                  "acts for the runtime of its token",
	"DaemonConnectorService/Register":              "acts for the runtime of its token",
	"DaemonConnectorService/ReportTaskUpdate":      "acts for the runtime of its token",
	"DaemonConnectorService/Unregister":            "acts for the runtime of its token",
	"DaemonService/GetBridgeDiagnostics":           "is the load of the process",
	"GitHostService/GetGitHost":                    "everybody may use the hosts the admins allow",
	"GitHostService/ListGitHosts":                  "everybody may use the hosts the admins allow",
	"GlobalMCPServerService/ListGlobalMCPServers":  "everybody may install the presets of the admins",
	"MCPServerService/CompleteMCPServerOAuth":      "takes the state of the flow the caller began",
	"PlaneAppService/GetPlaneProviderProfile":      "is configuration",
	"QuotaService/GetMyUsage":                      "of the caller",
	"TelegramChannelService/CreateTelegramChannel": "asks Telegram about the token before anything else",
	"WorkStationService/CreateConnection":          "asks the provider about the key before anything else",
	"WorkStationHostService/GetHost":               "everybody may use the hosts the admins allow",
	"WorkStationHostService/ListHosts":             "everybody may use the hosts the admins allow",
	"WorkspaceService/CreateWorkspace":             "slugs are taken for everybody",
}

type route struct{ path, body string }

func (route) method(name string) string {
	method, _, _ := strings.Cut(name, " ")
	if method == "ANY" {
		return http.MethodPost
	}
	return method
}

// tenantRoutes are the routes, other than the RPCs, on what belongs to a
// workspace or to a person.
var tenantRoutes = map[string]route{
	"GET /a2a/:agent_ref/.well-known/agent.json":          {path: "/a2a/$agent/.well-known/agent.json"},
	"POST /a2a/:agent_ref":                                {"/a2a/$agent", `{"jsonrpc":"2.0","id":1,"method":"tasks/send","params":{"id":"task","message":{"role":"user","parts":[{"type":"text","text":"hi"}]}}}`},
	"GET /api/v1/models":                                  {path: "/api/v1/models"},
	"POST /api/v1/chat/completions":                       {"/api/v1/chat/completions", `{"model":"$agent","messages":[{"role":"user","content":"hi"}]}`},
	"POST /api/agui/:agent_id":                            {"/api/agui/$agent", `{"threadId":"$thread","runId":"r","tools":[],"context":[],"state":{},"forwardedProps":{},"messages":[{"id":"1","role":"user","content":"hi"}]}`},
	"GET /api/agui/:agent_id/threads/:thread_id/ui":       {path: "/api/agui/$agent/threads/$thread/ui"},
	"GET /api/agui/:agent_id/threads/:thread_id/messages": {path: "/api/agui/$agent/threads/$thread/messages"},
	"GET /api/agui/:agent_id/threads/:thread_id/run":      {path: "/api/agui/$agent/threads/$thread/run"},
	"POST /api/agui/:agent_id/threads/:thread_id/stop":    {path: "/api/agui/$agent/threads/$thread/stop"},
	"ANY /api/workspaces/:workspace_id/mcp":               {"/api/workspaces/$workspace/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_agents","arguments":{}}}`},
}

// tenantTools are the tools of the workspace MCP server. A caller only gets to
// the server of a workspace of their own, and names the owner's things there.
var tenantTools = map[string]string{
	"create_automation":    `{"name":"$automation","trigger":{"type":"AUTOMATION_TRIGGER_TYPE_MANUAL"},"steps":[{"name":"ask","type":"AUTOMATION_STEP_TYPE_INVOKE_AGENT","invoke_agent":{"agent_id":"$agent","input":"hi"}}]}`,
	"get_agent":            `{"agent_id":"$agent"}`,
	"get_automation":       `{"name":"$automation"}`,
	"get_automation_run":   `{"run_id":"$run"}`,
	"list_agents":          `{}`,
	"list_automation_runs": `{"automation_name":"$automation"}`,
	"list_automations":     `{}`,
	"list_file_spaces":     `{}`,
	"list_files":           `{"space_id":"$space"}`,
	"list_mcp_servers":     `{}`,
	"read_file":            `{"space_id":"$space","path":"notes/a.md"}`,
	"run_automation":       `{"name":"$automation"}`,
	"search_files":         `{"space_id":"$space","query":"secret"}`,
	"update_agent":         `{"agent_id":"$agent","expected_version":"0","changes":{"display_name":"$mark"}}`,
	"update_automation":    `{"name":"$automation","expected_version":"x","changes":{"enabled":false}}`,
	"workspace_info":       `{}`,
}

// references are requests for something in a workspace of the caller's that
// would use what the owner has. Only the owner may make them.
var references = []struct{ name, body string }{
	{"AgentService/CreateAgent", `{"agent":{"name":"a1","agent_id":"a1","type":"AGENT_TYPE_LLM","config":{"model":"model-a","mcp_server_ids":["$mcp"]}}}`},
	{"AgentService/CreateAgent", `{"agent":{"name":"a2","agent_id":"a2","type":"AGENT_TYPE_LLM","config":{"model":"model-a","remote_agent_ids":["$remote"]}}}`},
	{"AgentService/CreateAgent", `{"agent":{"name":"a3","agent_id":"a3","type":"AGENT_TYPE_LLM","config":{"model":"group:$group"}}}`},
	{"AgentService/CreateAgent", `{"agent":{"name":"a4","agent_id":"a4","type":"AGENT_TYPE_SEQUENTIAL","child_agent_ids":["$agent"]}}`},
	{"AgentService/CreateAgent", `{"agent":{"name":"a5","agent_id":"a5","type":"AGENT_TYPE_PI","config":{"pi":{"butterbox_id":"$box","working_dir":"/tmp"}}}}`},
	{"AutomationService/CreateAutomation", `{"automation":{"name":"r1","enabled":true,"trigger":{"type":"AUTOMATION_TRIGGER_TYPE_MANUAL"},"steps":[{"name":"ask","type":"AUTOMATION_STEP_TYPE_INVOKE_AGENT","invoke_agent":{"agent_id":"$agent","input":"hi"}}]}}`},
	{"AutomationService/CreateAutomation", `{"automation":{"name":"r2","enabled":true,"trigger":{"type":"AUTOMATION_TRIGGER_TYPE_MANUAL"},"steps":[{"name":"ask","type":"AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP","send_notify_group":{"notify_group_name":"x","message":"hi"}}],"delivery":{"type":"AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION","telegram_destination_id":"$destination"}}}`},
	{"LinearAppService/CreateLinearApp", `{"app":{"display_name":"x","client_id":"other","agent_id":"$agent"}}`},
	{"NotifyGroupService/CreateNotifyGroup", `{"notify_group":{"name":"n1","enabled":true,"targets":[{"name":"x","enabled":true,"type":"NOTIFY_TARGET_TYPE_BARK","bark":{"destination_id":"$bark"}}]}}`},
	{"NotifyGroupService/CreateNotifyGroup", `{"notify_group":{"name":"n2","enabled":true,"targets":[{"name":"x","enabled":true,"type":"NOTIFY_TARGET_TYPE_TELEGRAM","telegram":{"destination_id":"$destination"}}]}}`},
	{"PlaneAppService/CreatePlaneApp", `{"app":{"display_name":"x","client_id":"other","agent_id":"$agent"}}`},
	{"RemoteAgentService/CreateRemoteAgent", `{"remote_agent":{"id":"d","name":"d","protocol":"REMOTE_AGENT_PROTOCOL_DAEMON","daemon_runtime_id":"$runtime","acp_runtime":"codex"}}`},
	{"TelegramDestinationService/CreateTelegramDestination", `{"destination":{"key":"other","channel_id":"$telegram","chat_id":"98"}}`},
	// In the name of the owner.
	{"SessionService/CreateSession", `{"app_name":"api","user_id":"$user","session_id":"$mark"}`},
	{"SessionService/CreateSession", `{"app_name":"agui","user_id":"$user","session_id":"agui-$mark"}`},
}

// openRoutes have nothing of anybody else's to give, for the reason given.
var openRoutes = map[string]string{
	"GET /ping":                "says that the server is up",
	"GET /status":              "says which database is in use, and tells only global admins more",
	"POST /api/uploads/avatar": "of the caller",
	"POST /api/uploads/avatar/:owner_kind/:owner_id":           "stores a new file, and has only those deleted that the caller's own workspace does not show; see TestAvatarsAreBounded",
	"POST /api/uploads/static":                                 "only for global admins",
	"GET /api/mcp/oauth/callback":                              "takes the state of the flow a member began",
	"ANY /api/workspaces/:workspace_id/mcp-gateway/:server_id": "takes only keys made for that workspace, with which TestMCPGateway tries others",
	"GET /api/linear/oauth/callback":                           "takes the state of the flow a member began",
	"GET /api/plane/oauth/callback":                            "takes the state of the flow a member began",
	"POST /api/linear/webhook/:app_id":                         "signed by Linear",
	"POST /api/plane/webhook/:app_id":                          "signed by Plane",
	"POST /api/telegram/webhook/:channel_id":                   "carries the secret of the channel",
	"POST /api/webhooks/repository/:workspace_id":              "signed by the Git host",
}

// party is one user with a workspace of their own.
type party struct {
	server
	user   string
	editor string            // a token for the workspace MCP server
	ids    map[string]string // what $name stands for
}

func (p *party) expand(t *testing.T, text string) string {
	t.Helper()
	return os.Expand(text, func(name string) string {
		id, ok := p.ids[name]
		if !ok {
			t.Fatalf("$%s stands for nothing", name)
		}
		return id
	})
}

// as returns the same server for somebody with these credentials.
func (s *server) as(token, workspace string) *server {
	return &server{url: s.url, token: token, workspace: workspace}
}

// send sends a request and returns the answer, its status first.
func (s *server) send(t *testing.T, method, path, body, contentType string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(s.url, "/api")+path, strings.NewReader(body))
	check(t, err)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json, text/event-stream")
	s.authorize(req.Header)
	resp, err := http.DefaultClient.Do(req)
	check(t, err)
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	check(t, err)
	return fmt.Sprintf("%d %s", resp.StatusCode, text)
}

// encode returns the body of an RPC and its type: the one RPC that streams
// takes envelopes.
func encode(name, body string) (text, contentType string) {
	if name == "AgentService/StreamAgent" {
		return string(binary.BigEndian.AppendUint32([]byte{0}, uint32(len(body)))) + body, "application/connect+json"
	}
	return body, "application/json"
}

func (s *server) rpc(t *testing.T, name, body string) string {
	t.Helper()
	body, contentType := encode(name, body)
	return s.send(t, http.MethodPost, "/api/agents.v1."+name, body, contentType)
}

// tool calls a tool of the party's own workspace. Those that change something
// take a token for just that.
func (p *party) tool(t *testing.T, name, arguments string) string {
	t.Helper()
	s := &p.server
	if slices.Contains([]string{"create_automation", "run_automation", "update_agent", "update_automation"}, name) {
		s = p.as(p.editor, "")
	}
	return s.send(t, http.MethodPost, "/api/workspaces/"+p.workspace+"/mcp",
		fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, arguments), "application/json")
}

// gateway sends a message to one of the party's MCP servers with a gateway key.
func (p *party) gateway(t *testing.T, key, server, message string) string {
	t.Helper()
	return p.as(key, "").send(t, http.MethodPost, "/api/workspaces/"+p.workspace+"/mcp-gateway/"+server, message, "application/json")
}

// must sends a request of the setup and returns the answer.
func (s *server) must(t *testing.T, name, body string) map[string]any {
	t.Helper()
	text, ok := strings.CutPrefix(s.rpc(t, name, body), "200 ")
	if !ok {
		t.Fatalf("%s %s: %s", name, body, text)
	}
	var out map[string]any
	check(t, json.Unmarshal([]byte(text), &out))
	return out
}

func at(t *testing.T, value any, path ...string) string {
	t.Helper()
	for _, key := range path {
		if list, ok := value.([]any); ok && len(list) > 0 {
			value = list[0]
		}
		value = value.(map[string]any)[key]
	}
	text, ok := value.(string)
	if !ok || text == "" {
		t.Fatalf("there is no %s: %v", strings.Join(path, "."), value)
	}
	return text
}

const nowhere = "http://127.0.0.1:1"

// mark is in the names and the contents of everything the owner has.
const mark = "topsecret"

// newParty makes an ordinary user who owns a workspace.
func newParty(t *testing.T, admin *server, name string) *party {
	t.Helper()
	password := name + "-password"
	admin.must(t, "AuthService/CreateUser", fmt.Sprintf(`{"username":%q,"password":%q}`, name, password))
	p := &party{server: server{url: admin.url}, ids: map[string]string{}}
	login := p.must(t, "AuthService/Login", fmt.Sprintf(`{"username":%q,"password":%q}`, name, password))
	p.token, p.user = at(t, login, "token"), at(t, login, "user", "id")
	p.workspace = at(t, p.must(t, "WorkspaceService/CreateWorkspace", fmt.Sprintf(`{"workspace":{"name":%q,"slug":%q}}`, name, name)), "workspace", "id")
	p.editor = at(t, p.must(t, "APITokenService/CreateAPIToken", `{"name":"editor","mcp_automation_editor":true,"mcp_agent_editor":true}`), "secret")
	return p
}

// furnish gives the owner something of every kind.
func (p *party) furnish(t *testing.T, admin *server, db *sql.DB) {
	t.Helper()
	// What a caller names, anybody may name alike in a workspace of their own.
	for _, name := range []string{"agent", "deleted", "automation", "channel", "mcp", "notify", "provider", "remote", "runtime", "skill", "space"} {
		p.ids[name] = "the-" + name
	}
	p.ids["mark"], p.ids["user"], p.ids["workspace"] = mark, p.user, p.workspace
	p.ids["session"], p.ids["thread"], p.ids["operation"] = "session-of-alice", "thread-of-alice", "operation-of-alice"
	create := func(name string) map[string]any {
		t.Helper()
		return p.must(t, name, p.expand(t, tenantRPCs[name]))
	}

	p.ids["github"] = at(t, admin.must(t, "GitHostService/CreateGitHost", `{"host":{"name":"GitHub","kind":"GIT_HOST_KIND_GITHUB","api_base_url":"https://api.github.com","web_base_url":"https://github.com"}}`), "host", "id")
	p.ids["git_host"] = at(t, admin.must(t, "GitHostService/CreateGitHost", `{"host":{"name":"Git","kind":"GIT_HOST_KIND_GITHUB","api_base_url":"`+nowhere+`"}}`), "host", "id")
	admin.must(t, "GlobalMCPServerService/CreateGlobalMCPServer", `{"mcp_server":{"id":"preset","name":"Preset","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"`+nowhere+`","headers":{"Authorization":"`+mark+`"}}}`)

	create("ModelProviderService/CreateModelProvider")
	p.ids["group"] = at(t, create("ModelGroupService/CreateModelGroup"), "model_group", "group_id")
	create("SkillService/CreateSkill")
	p.must(t, "SkillService/PutSkillResource", p.expand(t, `{"skill_name":"$skill","path":"references/a.txt","content":"dG9wc2VjcmV0"}`))
	create("AgentFileService/CreateAgentFileSpace")
	p.must(t, "AgentFileService/WriteAgentFile", p.expand(t, `{"space_id":"$space","path":"notes/a.md","content":"$mark"}`))
	create("DaemonService/CreateDaemonRuntime")
	runtime := p.as(at(t, create("DaemonService/CreateDaemonRuntimeToken"), "secret"), "")
	runtime.must(t, "DaemonConnectorService/Register", `{"daemon":{"name":"`+mark+`"}}`)
	create("RemoteAgentService/CreateRemoteAgent")
	p.must(t, "MCPServerService/CreateMCPServer", p.expand(t, `{"mcp_server":{"id":"$mcp","name":"$mark","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"$nowhere","headers":{"Authorization":"$mark"}}}`))
	key := create("MCPGatewayService/CreateMCPGatewayKey")
	p.ids["gateway_key"] = at(t, key, "key", "id")
	if got := p.gateway(t, at(t, key, "secret"), p.ids["mcp"], `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"x","arguments":{"q":"`+mark+`"}}}`); !strings.Contains(got, "cannot be reached") {
		t.Fatalf("the gateway answers %s", got)
	}
	p.ids["box"] = at(t, create("ButterBoxService/CreateButterBox"), "butter_box", "id")
	p.must(t, "AgentService/CreateAgent", p.expand(t, `{"agent":{"name":"$agent","agent_id":"$agent","description":"$mark","type":"AGENT_TYPE_LLM","enable_a2a":true,"enable_openai_api":true,"enable_agui":true,"config":{"model":"model-a","instruction":"$mark","skills":["$skill"],"file_mounts":[{"space_id":"$space","mount_path":"/notes"}]}},"operation_id":"$operation"}`))
	p.ids["other agent"] = "agent-only-alice-has"
	p.must(t, "AgentService/CreateAgent", `{"agent":{"name":"agent-only-alice-has","agent_id":"agent-only-alice-has","type":"AGENT_TYPE_LLM","config":{"model":"model-a"}}}`)
	p.must(t, "AgentService/CreateAgent", p.expand(t, `{"agent":{"name":"$deleted","agent_id":"$deleted","description":"$mark","type":"AGENT_TYPE_LLM","config":{"model":"model-a"}}}`))
	p.must(t, "AgentService/DeleteAgent", p.expand(t, `{"agent_id":"$deleted"}`))
	admin.must(t, "QuotaAdminService/UpdateWorkspaceQuotaLimits", p.expand(t, `{"workspace_id":"$workspace","limits":[{"resource":"QUOTA_RESOURCE_AGENTS","max":9}]}`))
	p.ids["bark"] = at(t, create("BarkDestinationService/CreateBarkDestination"), "destination", "id")
	create("NotifyGroupService/CreateNotifyGroup")
	create("AutomationService/CreateAutomation")
	p.ids["run"] = at(t, p.must(t, "AutomationService/RunAutomationNow", p.expand(t, `{"name":"$automation"}`)), "run", "id")
	p.ids["token"] = at(t, create("APITokenService/CreateAPIToken"), "token", "id")
	p.must(t, "AgentService/InvokeAgent", p.expand(t, tenantRPCs["AgentService/InvokeAgent"]))
	p.ids["invocation"] = at(t, p.must(t, "AgentService/ListAgentInvocations", p.expand(t, `{"session_id":"$session"}`)), "invocations", "id")
	chat := tenantRoutes["POST /api/agui/:agent_id"]
	if got := p.send(t, http.MethodPost, p.expand(t, chat.path), p.expand(t, chat.body), "application/json"); !strings.Contains(got, "RUN_FINISHED") {
		t.Fatalf("the chat did not finish: %s", got)
	}
	image := strings.Repeat("a", 40<<10)
	if got := p.send(t, http.MethodPost, p.expand(t, chat.path), `{"threadId":"image-of-alice","runId":"r","tools":[],"context":[],"state":{},"forwardedProps":{},"messages":[{"id":"1","role":"user","content":[{"type":"text","text":"hi"},{"type":"image","source":{"type":"data","mimeType":"image/png","value":"`+image+`"}}]}]}`, "application/json"); !strings.Contains(got, "RUN_FINISHED") {
		t.Fatalf("the chat with an image did not finish: %s", got)
	}
	p.ids["image thread"] = "image-of-alice"
	p.mustAvatar(t, "/agent/the-agent")
	p.ids["memory"] = "memory-of-alice"
	create("WorkspaceMemoryConfigService/PutWorkspaceMemoryConfig")
	p.ids["linear"] = at(t, create("LinearAppService/CreateLinearApp"), "app", "id")
	p.ids["plane"] = at(t, create("PlaneAppService/CreatePlaneApp"), "app", "id")
	p.receive(t, db)
	for _, ref := range references {
		p.must(t, ref.name, p.expand(t, ref.body))
	}
	// From here on the agents' content is in Git, which is out of reach.
	create("WorkspaceRepoBindingService/PutWorkspaceRepoBinding")
	create("WorkspaceRepoBindingService/SetWorkspaceRepoBindingCredential")
	binding := sha256.Sum256([]byte(strings.Join([]string{p.ids["git_host"], "team/repository", "main", "", "1"}, "\x00")))
	check(t, repocachepostgres.New(postgres.NewClient(db)).PutSnapshot(t.Context(), p.workspace, repocache.SnapshotMetadata{BindingKey: hex.EncodeToString(binding[:]), CommitSHA: "c"},
		[]*agentsv1.RepoCacheEntry{{Path: "agents/README.md", Kind: agentsv1.RepoCacheEntryKind_REPO_CACHE_ENTRY_KIND_FILE}},
		[]repocache.CachedBlob{{Path: "agents/README.md", Content: []byte(mark)}}))
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(p.rpc(t, "AutomationService/GetAutomationRun", p.expand(t, `{"id":"$run"}`)), "finished_at"); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the automation run did not finish")
		}
	}
}

// receive writes what only other services cause: their channels, installations,
// deliveries and work items.
func (p *party) receive(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx, client := t.Context(), postgres.NewClient(db)
	now := time.Now().UTC().Truncate(time.Millisecond)

	check(t, client.PurgedAgentID.Create().SetWorkspaceID(p.workspace).SetAgentID("purged").Exec(ctx)) // takes 51 deletions otherwise
	check(t, agentoppostgres.New(client).Create(ctx, p.workspace, &agentsv1.AgentOperation{WorkspaceId: p.workspace, Id: p.ids["operation"], AgentId: p.ids["agent"], RequestJson: mark, Status: agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED}))
	_, err := configpostgres.New(client, nil).CreateChannel(ctx, p.workspace, &agentsv1.AgentChannel{Name: p.ids["channel"], AgentId: p.ids["agent"], Metadata: map[string]string{"note": mark}})
	check(t, err)

	telegram := telegrampostgres.New(client)
	channel, err := telegram.CreateChannel(ctx, p.workspace, &agentsv1.TelegramChannel{Id: "telegram-of-alice", Key: "bot", Name: mark, BotId: "42"}, telegramrepo.ChannelCredentials{BotToken: telegramrepo.Credential{Ciphertext: "x", KeyID: "x"}})
	check(t, err)
	destination, err := telegram.CreateDestination(ctx, p.workspace, &agentsv1.TelegramDestination{Id: "destination-of-alice", Key: "chat", Name: mark, ChannelId: channel.GetId(), ChatId: "7", OutboundEnabled: true})
	check(t, err)
	p.ids["telegram"], p.ids["destination"] = channel.GetId(), destination.GetId()
	telegramRecord, _, err := telegramprocessingpostgres.New(client).Claim(ctx, &agentsv1.TelegramProcessingRecord{WorkspaceId: p.workspace, ChannelId: channel.GetId(), DestinationId: destination.GetId(), UpdateId: 1, Output: mark, Status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED}, "lease", now.Add(-time.Hour), now.Add(-time.Minute))
	check(t, err)
	p.ids["telegram_record"] = telegramRecord.GetId()

	installation, err := linearpostgres.New(client).UpsertInstallation(ctx, p.workspace, &agentsv1.LinearInstallation{Id: "linear-installation-of-alice", AppId: p.ids["linear"], OrganizationId: "org", OrganizationName: mark}, linearrepo.InstallationTokens{AccessToken: linearrepo.Credential{Ciphertext: "x", KeyID: "x"}})
	check(t, err)
	p.ids["linear_installation"] = installation.GetId()
	linearRecord, _, err := linearprocessingpostgres.New(client).Claim(ctx, &agentsv1.LinearProcessingRecord{WorkspaceId: p.workspace, AppId: p.ids["linear"], DeliveryId: "d", AgentSessionId: "s", InstallationId: installation.GetId(), Output: mark, Status: agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_FAILED}, "lease", now.Add(-time.Hour), now.Add(-time.Minute))
	check(t, err)
	p.ids["linear_record"] = linearRecord.GetId()

	planeInstallation, err := planeinstallationpostgres.New(client, secretbox.NewKeyring(cryptokeypostgres.New(client))).Upsert(ctx, p.workspace, p.ids["plane"], &agentsv1.PlaneInstallation{Id: "plane-installation-of-alice", AppId: p.ids["plane"], PlaneWorkspaceId: "pw", AppInstallationId: "external", AppBotName: mark}, planeinstallation.Tokens{})
	check(t, err)
	p.ids["plane_installation"] = planeInstallation.GetId()
	planeRecord, err := planeprocessingpostgres.New(client).Create(ctx, &agentsv1.PlaneProcessingRecord{WorkspaceId: p.workspace, AppId: p.ids["plane"], InstallationId: planeInstallation.GetId(), RunId: "run", ActivityId: "activity", EventAction: "prompted", FailureReason: mark, Status: agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED})
	check(t, err)
	p.ids["plane_record"] = planeRecord.GetId()
	p.ids["plane_delivery"] = "plane-delivery-of-alice"
	check(t, planedeliverypostgres.New(client).Create(ctx, &plane.DeliveryAttempt{Key: p.ids["plane_delivery"], WorkspaceID: p.workspace, AppID: p.ids["plane"], Reply: mark, LastError: mark, Status: plane.DeliveryDelivered, Attempts: 1, UpdatedAt: now, Event: &plane.Event{BotUserID: "bot"}}))

	check(t, planediagnosticpostgres.New(client).Put(ctx, &plane.DiagnosticRecord{Key: "k", WorkspaceID: p.workspace, AppID: p.ids["plane"], Summary: mark, CreatedAt: now}))
	check(t, planeprogresspostgres.New(client).EmitProgress(ctx, &plane.Event{WorkspaceID: p.workspace, AppID: p.ids["plane"]}, plane.ProgressEvent{Key: "k", Sequence: 1, Error: mark}))
	check(t, mcpoauthpostgres.New(client).Save(ctx, &mcpoauth.Connection{WorkspaceID: p.workspace, ServerID: "another", LastError: mark}))
	check(t, agentcontentpostgres.New(client).PutSnapshot(ctx, p.workspace, agentcontent.Snapshot{CommitSHA: "sha"}))

	station := repotest.NewService(workstationpostgres.New(client), &repotest.Provider{})
	connection, err := station.Create(ctx, p.workspace, mark, p.ids["github"], mark)
	check(t, err)
	connection, err = station.Select(ctx, p.workspace, connection.ID, connection.Revision, []string{"42"})
	check(t, err)
	claim, err := station.Claim(ctx, p.workspace, connection.ID, "42")
	check(t, err)
	check(t, station.Publish(ctx, claim, workstation.Scan{Coverage: "COMPLETE", Items: []*agentsv1.WorkStationItem{repotest.Item("1", mark, now)}}))
	items, _, err := station.List(ctx, p.workspace, workstation.Query{}, "")
	check(t, err)
	p.ids["station_source"] = connection.SourceIdentity().ID()
	_, err = station.SetAccount(ctx, p.workspace, workstation.Viewer{ID: p.user}, workstation.Account{SourceID: p.ids["station_source"], ExternalID: "1", Name: mark})
	check(t, err)
	p.ids["connection"], p.ids["item"], p.ids["connection_revision"] = connection.ID, items[0].GetId(), fmt.Sprint(connection.Revision)
}

// memoryServer is a mem0 server that several workspaces share. It has one
// memory, of the owner.
func memoryServer(t *testing.T, owner string) (url string, deleted func() bool) {
	gone := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		one := object{"id": "memory-of-alice", "memory": mark, "user_id": "ws:" + owner}
		all := object{"results": []any{}}
		switch {
		case r.Method == http.MethodDelete:
			gone = true
			_ = json.NewEncoder(w).Encode(object{})
			return
		case strings.HasPrefix(r.URL.Path, "/memories/"):
			_ = json.NewEncoder(w).Encode(one)
			return
		}
		asked := r.URL.Query().Get("user_id")
		if r.Method == http.MethodPost {
			var body struct {
				Filters map[string]string `json:"filters"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			asked = body.Filters["user_id"]
		}
		if asked == "ws:"+owner {
			all["results"] = []any{one}
		}
		_ = json.NewEncoder(w).Encode(all)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() bool { return gone }
}

var volatile = regexp.MustCompile(`,?"(checked_at|last_used_at|last_reconciled_at|latency_ms|uptime|webhook_state)":\s*("[^"]*"|\d+)`)

// view is everything the owner can read, by request.
func (p *party) view(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for name, body := range tenantRPCs {
		_, method, _ := strings.Cut(name, "/")
		if strings.HasPrefix(method, "Get") || strings.HasPrefix(method, "List") || strings.HasPrefix(method, "Search") {
			var compact bytes.Buffer
			text := p.rpc(t, name, p.expand(t, body))
			if json.Compact(&compact, []byte(text[4:])) == nil { // protojson varies its spacing on purpose
				text = text[:4] + compact.String()
			}
			out[name] = volatile.ReplaceAllString(text, "")
		}
	}
	return out
}

// scene is the program with alice, who has something of every kind in her
// workspace, and bob, who has nothing in his.
type scene struct {
	alice, bob    *party
	model         *openaifake.Backend
	objects       *s3fake.Server
	db            *sql.DB
	memoryDeleted func() bool
}

func newScene(t *testing.T) *scene {
	t.Helper()
	objects, model := s3fake.New(t), openaifake.New(t)
	cfg := configure(t, objects.URL(), object{
		"outbound":  object{"allow": []string{"127.0.0.1"}},
		"git":       object{"encryption_key": "0123456789abcdef0123456789abcdef", "reconcile_interval": "24h"},
		"mcp_oauth": object{"encryption_key": "0123456789abcdef0123456789abcdef"},
		"static":    object{"s3_bucket": "main", "key_prefix": "static"},
	})
	admin := launch(t, cfg)
	admin.ready(t)
	admin.login(t)
	answer(model, mark)
	db := openPostgres(t, cfg)

	alice, bob := newParty(t, admin, "alice"), newParty(t, admin, "bob")
	mem0, memoryDeleted := memoryServer(t, alice.workspace)
	for _, p := range []*party{alice, bob} {
		p.ids["nowhere"], p.ids["model"], p.ids["mem0"] = nowhere, model.URL(), mem0
	}
	alice.furnish(t, admin, db)
	answer(model, "fine") // so that the mark in an answer is alice's
	return &scene{alice: alice, bob: bob, model: model, objects: objects, db: db, memoryDeleted: memoryDeleted}
}

func TestWorkspaceIsolation(t *testing.T) {
	allCovered(t)
	scene := newScene(t)
	alice, bob := scene.alice, scene.bob
	bob.ids["mark"] = "bobs-own"
	secret := at(t, bob.must(t, "APITokenService/CreateAPIToken", `{"name":"bobs"}`), "secret")
	i := &intruder{party: bob, owner: alice, seen: alice.view(t), answers: map[string]string{}}
	for name, got := range i.seen {
		if _, ok := alike[name]; !ok && !strings.HasPrefix(got, "200 ") && !strings.Contains(got, mark) {
			t.Errorf("%s does not answer the owner: %.300s", name, got)
		}
	}
	token := bob.as(secret, "")
	t.Run("bob", func(t *testing.T) { i.attack(t, &bob.server, false) }) // first, for control
	t.Run("bob without a workspace", func(t *testing.T) { i.attack(t, bob.as(bob.token, ""), false) })
	t.Run("bob with alice's workspace", func(t *testing.T) { i.attack(t, bob.as(bob.token, alice.workspace), false) })
	t.Run("bob's API token", func(t *testing.T) { i.attack(t, token, false) })
	t.Run("bob's API token, alice's workspace", func(t *testing.T) { i.attack(t, bob.as(secret, alice.workspace), false) })
	bob.must(t, "ModelProviderService/CreateModelProvider", i.request(t, tenantRPCs["ModelProviderService/CreateModelProvider"]))
	for who, s := range map[string]*server{"bob, with references": &bob.server, "bob's API token, with references": token} {
		t.Run(who, func(t *testing.T) {
			for _, ref := range references {
				if got := s.rpc(t, ref.name, i.request(t, ref.body)); strings.HasPrefix(got, "200 ") {
					t.Errorf("%s %s: %.600s", ref.name, ref.body, got)
				}
			}
		})
	}
	// Anybody can say that they use alice's Git repository.
	t.Run("bob, with alice's repository", func(t *testing.T) {
		bob.must(t, "WorkspaceRepoBindingService/PutWorkspaceRepoBinding", i.request(t, tenantRPCs["WorkspaceRepoBindingService/PutWorkspaceRepoBinding"]))
		bob.must(t, "WorkspaceRepoBindingService/SetWorkspaceRepoBindingCredential", `{"pat":"bobs-own"}`)
		i.attack(t, &bob.server, false)
	})
	// Bob names his things as alice names hers, and works with those.
	for who, s := range map[string]*server{"bob, with namesakes": &bob.server, "bob's API token, with namesakes": token} {
		t.Run(who, func(t *testing.T) {
			bob.rpc(t, "WorkspaceRepoBindingService/DeleteWorkspaceRepoBinding", `{"recovery":"REPO_BINDING_DETACH_RECOVERY_KEEP_DATABASE"}`)
			for range 2 { // an agent needs the model provider, which comes later
				for _, name := range slices.Sorted(maps.Keys(tenantRPCs)) {
					if creates(name) && !strings.HasPrefix(name, "WorkspaceRepoBinding") {
						s.rpc(t, name, i.request(t, tenantRPCs[name]))
					}
				}
			}
			if got := s.rpc(t, "AgentService/GetAgent", i.request(t, tenantRPCs["AgentService/GetAgent"])); !strings.HasPrefix(got, "200 ") {
				t.Fatalf("bob has no agent of that name: %s", got)
			}
			if got := s.rpc(t, "AgentService/InvokeAgent", i.request(t, `{"agent_id":"$agent","input":"hi","user_id":"$user","session_id":"of-alice"}`)); strings.HasPrefix(got, "200 ") {
				t.Errorf("a turn ran in the name of alice: %.300s", got)
			}
			i.attack(t, s, true)
		})
	}
	if scene.memoryDeleted() {
		t.Error("alice's memory was deleted")
	}
	t.Run("alice", i.control)
}

// intruder has nothing to do with the owner, but knows the ID of everything
// the owner has.
type intruder struct {
	*party
	owner   *party
	seen    map[string]string // what the owner sees
	answers map[string]string // the first ones, by name of the request
}

// request is a request about the owner's things, with texts of the intruder's.
func (i *intruder) request(t *testing.T, text string) string {
	t.Helper()
	return i.owner.expand(t, strings.ReplaceAll(text, "$mark", i.ids["mark"]))
}

func creates(name string) bool {
	_, method, _ := strings.Cut(name, "/")
	return strings.HasPrefix(method, "Create") && name != "SessionService/CreateSession" || strings.HasPrefix(method, "Put") && method != "PutPlaneAppCredentials" && method != "PutLinearAppCredentials" && method != "PutSkillResource"
}

// attack sends every request there is. Nothing of the owner's may come back,
// and nothing of theirs may change.
func (i *intruder) attack(t *testing.T, s *server, all bool) {
	try := func(name, method, path, sent, contentType string) string {
		got := s.send(t, method, path, sent, contentType)
		if strings.Contains(got, mark) {
			t.Errorf("%s gave the owner's data away: %.600s", name, got)
		}
		for what, id := range i.owner.ids {
			// What the owner named, the intruder may have named alike.
			given := strings.HasPrefix(id, "the-") || slices.Contains([]string{"mark", "thread", "nowhere", "model", "mem0", "git_host", "github", "connection_revision"}, what)
			if !given && !strings.Contains(path+sent, id) && strings.Contains(got, id) {
				t.Errorf("%s gave the ID of the owner's %s away: %.600s", name, what, got)
			}
		}
		if _, ok := i.answers[name]; !ok {
			i.answers[name] = got
		}
		return got
	}
	for _, table := range []map[string]string{tenantRPCs, offlineRPCs, adminRPCs} {
		for _, name := range slices.Sorted(maps.Keys(table)) {
			if creates(name) && !all {
				continue
			}
			body, contentType := encode(name, i.request(t, table[name]))
			got := try(name, http.MethodPost, "/api/agents.v1."+name, body, contentType)
			if _, ok := adminRPCs[name]; ok && !strings.HasPrefix(got, "403 ") && !strings.HasPrefix(got, "401 ") {
				t.Errorf("%s is not only for admins: %.300s", name, got)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(tenantRoutes)) {
		r := tenantRoutes[name]
		try(name, r.method(name), i.request(t, r.path), i.request(t, r.body), "application/json")
	}
	for _, name := range slices.Sorted(maps.Keys(tenantTools)) {
		answer := i.tool(t, name, i.request(t, tenantTools[name]))
		if strings.Contains(answer, mark) || strings.Contains(answer, i.owner.ids["other agent"]) {
			t.Errorf("the tool %s gave the owner's data away: %.600s", name, answer)
		}
		if _, ok := i.answers[name]; !ok {
			i.answers[name] = answer
		}
	}
	now := i.owner.view(t)
	for name, want := range i.seen {
		if now[name] != want {
			t.Errorf("%s now answers the owner\n%.700s\nand before\n%.700s", name, now[name], want)
		}
	}
	i.seen = now
}

// alike are the requests to which the owner gets no better answer.
var alike = map[string]string{
	"DaemonService/CancelDaemonTask": "no task is running",
	"DaemonService/ListDaemonTasks":  "no task is running",
}

// control sends the same requests as the owner. They have to mean something to
// the owner, or what the intruder got proves nothing. That those that create
// something do, furnish has shown.
func (i *intruder) control(t *testing.T) {
	compare := func(name, got string) {
		theirs := strings.NewReplacer(i.workspace, i.owner.workspace, i.user, i.owner.user).Replace(i.answers[name])
		if _, ok := alike[name]; !ok && !creates(name) && got == theirs {
			t.Errorf("%s answers the owner like anybody: %.300s", name, got)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(tenantRoutes)) {
		r := tenantRoutes[name]
		compare(name, i.owner.send(t, r.method(name), i.owner.expand(t, r.path), i.owner.expand(t, r.body), "application/json"))
	}
	for _, name := range slices.Sorted(maps.Keys(tenantTools)) {
		compare(name, i.owner.tool(t, name, i.owner.expand(t, tenantTools[name])))
	}
	// What removes things comes after what needs them.
	order := func(name string) int {
		_, method, _ := strings.Cut(name, "/")
		switch {
		case method == "DeleteWorkspace":
			return 3
		case slices.Contains([]string{"DeleteLinearInstallation", "DeleteSkillResource", "DeleteWorkspaceMemory"}, method):
			return 1
		case strings.HasPrefix(method, "Delete"), strings.HasPrefix(method, "Remove"), strings.HasPrefix(method, "Revoke"):
			return 2
		}
		return 0
	}
	names := slices.Collect(maps.Keys(tenantRPCs))
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(order(a)-order(b), strings.Compare(a, b)) })
	for _, name := range names {
		body := tenantRPCs[name]
		if name == "WorkspaceService/RemoveWorkspaceMember" { // the owner still has a workspace to delete
			body = strings.ReplaceAll(body, "$user", i.user)
		}
		compare(name, i.owner.rpc(t, name, i.owner.expand(t, body)))
	}
}

// allCovered checks that no RPC and no route is missing from the tables.
func allCovered(t *testing.T) {
	t.Helper()
	protoregistry.GlobalFiles.RangeFilesByPackage("agents.v1", func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			service := file.Services().Get(i)
			for j := range service.Methods().Len() {
				name := string(service.Name()) + "/" + string(service.Methods().Get(j).Name())
				n := 0
				for _, table := range []map[string]string{tenantRPCs, offlineRPCs, adminRPCs, openRPCs} {
					if _, ok := table[name]; ok {
						n++
					}
				}
				if n != 1 {
					t.Errorf("%s is in %d of the tables, not in one: whose data can its caller reach?", name, n)
				}
			}
		}
		return true
	})
	gin.SetMode(gin.ReleaseMode)
	router, _ := app.SetupRoutes(&config.AppConfig{}, daemon.NewRegistry())
	engine := gin.New()
	router(engine)
	for _, r := range engine.Routes() {
		name := r.Method + " " + r.Path
		if r.Path == "/api/workspaces/:workspace_id/mcp" || r.Path == "/api/workspaces/:workspace_id/mcp-gateway/:server_id" {
			name = "ANY " + r.Path
		}
		_, tenant := tenantRoutes[name]
		if _, open := openRoutes[name]; !tenant && !open && !strings.HasPrefix(r.Path, "/api/agents.v1.") {
			t.Errorf("%s is in no table: whose data can its caller reach?", name)
		}
	}
}
