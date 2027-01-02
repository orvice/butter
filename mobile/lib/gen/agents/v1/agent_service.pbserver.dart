// This is a generated file - do not edit.
//
// Generated from agents/v1/agent_service.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:async' as $async;
import 'dart:core' as $core;

import 'package:protobuf/protobuf.dart' as $pb;

import 'agent_service.pb.dart' as $9;
import 'agent_service.pbjson.dart';
import 'dashboard.pb.dart' as $7;

export 'agent_service.pb.dart';

abstract class AgentServiceBase extends $pb.GeneratedService {
  $async.Future<$9.ListAgentsResponse> listAgents(
      $pb.ServerContext ctx, $9.ListAgentsRequest request);
  $async.Future<$9.GetAgentResponse> getAgent(
      $pb.ServerContext ctx, $9.GetAgentRequest request);
  $async.Future<$9.CreateAgentResponse> createAgent(
      $pb.ServerContext ctx, $9.CreateAgentRequest request);
  $async.Future<$9.UpdateAgentResponse> updateAgent(
      $pb.ServerContext ctx, $9.UpdateAgentRequest request);
  $async.Future<$9.DeleteAgentResponse> deleteAgent(
      $pb.ServerContext ctx, $9.DeleteAgentRequest request);
  $async.Future<$9.InvokeAgentResponse> invokeAgent(
      $pb.ServerContext ctx, $9.InvokeAgentRequest request);
  $async.Future<$9.ListAgentInvocationsResponse> listAgentInvocations(
      $pb.ServerContext ctx, $9.ListAgentInvocationsRequest request);
  $async.Future<$9.ReloadAgentsResponse> reloadAgents(
      $pb.ServerContext ctx, $9.ReloadAgentsRequest request);
  $async.Future<$9.GetAgentRuntimeStatusResponse> getAgentRuntimeStatus(
      $pb.ServerContext ctx, $9.GetAgentRuntimeStatusRequest request);
  $async.Future<$9.ListAgentRuntimeStatusesResponse> listAgentRuntimeStatuses(
      $pb.ServerContext ctx, $9.ListAgentRuntimeStatusesRequest request);
  $async.Future<$9.CancelAgentInvocationResponse> cancelAgentInvocation(
      $pb.ServerContext ctx, $9.CancelAgentInvocationRequest request);
  $async.Future<$9.StreamAgentResponse> streamAgent(
      $pb.ServerContext ctx, $9.StreamAgentRequest request);
  $async.Future<$9.AssignAgentIDResponse> assignAgentID(
      $pb.ServerContext ctx, $9.AssignAgentIDRequest request);
  $async.Future<$9.GetMigrationReadinessResponse> getMigrationReadiness(
      $pb.ServerContext ctx, $9.GetMigrationReadinessRequest request);
  $async.Future<$9.MigrateAgentsV2Response> migrateAgentsV2(
      $pb.ServerContext ctx, $9.MigrateAgentsV2Request request);
  $async.Future<$9.VerifyAgentIDCutoverResponse> verifyAgentIDCutover(
      $pb.ServerContext ctx, $9.VerifyAgentIDCutoverRequest request);
  $async.Future<$9.RestoreAgentResponse> restoreAgent(
      $pb.ServerContext ctx, $9.RestoreAgentRequest request);
  $async.Future<$9.GetAgentInvocationResponse> getAgentInvocation(
      $pb.ServerContext ctx, $9.GetAgentInvocationRequest request);
  $async.Future<$9.GetAgentOperationResponse> getAgentOperation(
      $pb.ServerContext ctx, $9.GetAgentOperationRequest request);
  $async.Future<$9.ListAgentOperationsResponse> listAgentOperations(
      $pb.ServerContext ctx, $9.ListAgentOperationsRequest request);
  $async.Future<$9.RetryAgentOperationResponse> retryAgentOperation(
      $pb.ServerContext ctx, $9.RetryAgentOperationRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListAgents':
        return $9.ListAgentsRequest();
      case 'GetAgent':
        return $9.GetAgentRequest();
      case 'CreateAgent':
        return $9.CreateAgentRequest();
      case 'UpdateAgent':
        return $9.UpdateAgentRequest();
      case 'DeleteAgent':
        return $9.DeleteAgentRequest();
      case 'InvokeAgent':
        return $9.InvokeAgentRequest();
      case 'ListAgentInvocations':
        return $9.ListAgentInvocationsRequest();
      case 'ReloadAgents':
        return $9.ReloadAgentsRequest();
      case 'GetAgentRuntimeStatus':
        return $9.GetAgentRuntimeStatusRequest();
      case 'ListAgentRuntimeStatuses':
        return $9.ListAgentRuntimeStatusesRequest();
      case 'CancelAgentInvocation':
        return $9.CancelAgentInvocationRequest();
      case 'StreamAgent':
        return $9.StreamAgentRequest();
      case 'AssignAgentID':
        return $9.AssignAgentIDRequest();
      case 'GetMigrationReadiness':
        return $9.GetMigrationReadinessRequest();
      case 'MigrateAgentsV2':
        return $9.MigrateAgentsV2Request();
      case 'VerifyAgentIDCutover':
        return $9.VerifyAgentIDCutoverRequest();
      case 'RestoreAgent':
        return $9.RestoreAgentRequest();
      case 'GetAgentInvocation':
        return $9.GetAgentInvocationRequest();
      case 'GetAgentOperation':
        return $9.GetAgentOperationRequest();
      case 'ListAgentOperations':
        return $9.ListAgentOperationsRequest();
      case 'RetryAgentOperation':
        return $9.RetryAgentOperationRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListAgents':
        return listAgents(ctx, request as $9.ListAgentsRequest);
      case 'GetAgent':
        return getAgent(ctx, request as $9.GetAgentRequest);
      case 'CreateAgent':
        return createAgent(ctx, request as $9.CreateAgentRequest);
      case 'UpdateAgent':
        return updateAgent(ctx, request as $9.UpdateAgentRequest);
      case 'DeleteAgent':
        return deleteAgent(ctx, request as $9.DeleteAgentRequest);
      case 'InvokeAgent':
        return invokeAgent(ctx, request as $9.InvokeAgentRequest);
      case 'ListAgentInvocations':
        return listAgentInvocations(
            ctx, request as $9.ListAgentInvocationsRequest);
      case 'ReloadAgents':
        return reloadAgents(ctx, request as $9.ReloadAgentsRequest);
      case 'GetAgentRuntimeStatus':
        return getAgentRuntimeStatus(
            ctx, request as $9.GetAgentRuntimeStatusRequest);
      case 'ListAgentRuntimeStatuses':
        return listAgentRuntimeStatuses(
            ctx, request as $9.ListAgentRuntimeStatusesRequest);
      case 'CancelAgentInvocation':
        return cancelAgentInvocation(
            ctx, request as $9.CancelAgentInvocationRequest);
      case 'StreamAgent':
        return streamAgent(ctx, request as $9.StreamAgentRequest);
      case 'AssignAgentID':
        return assignAgentID(ctx, request as $9.AssignAgentIDRequest);
      case 'GetMigrationReadiness':
        return getMigrationReadiness(
            ctx, request as $9.GetMigrationReadinessRequest);
      case 'MigrateAgentsV2':
        return migrateAgentsV2(ctx, request as $9.MigrateAgentsV2Request);
      case 'VerifyAgentIDCutover':
        return verifyAgentIDCutover(
            ctx, request as $9.VerifyAgentIDCutoverRequest);
      case 'RestoreAgent':
        return restoreAgent(ctx, request as $9.RestoreAgentRequest);
      case 'GetAgentInvocation':
        return getAgentInvocation(ctx, request as $9.GetAgentInvocationRequest);
      case 'GetAgentOperation':
        return getAgentOperation(ctx, request as $9.GetAgentOperationRequest);
      case 'ListAgentOperations':
        return listAgentOperations(
            ctx, request as $9.ListAgentOperationsRequest);
      case 'RetryAgentOperation':
        return retryAgentOperation(
            ctx, request as $9.RetryAgentOperationRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json => AgentServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => AgentServiceBase$messageJson;
}

abstract class MCPServerServiceBase extends $pb.GeneratedService {
  $async.Future<$9.ListMCPServersResponse> listMCPServers(
      $pb.ServerContext ctx, $9.ListMCPServersRequest request);
  $async.Future<$9.GetMCPServerResponse> getMCPServer(
      $pb.ServerContext ctx, $9.GetMCPServerRequest request);
  $async.Future<$9.CreateMCPServerResponse> createMCPServer(
      $pb.ServerContext ctx, $9.CreateMCPServerRequest request);
  $async.Future<$9.UpdateMCPServerResponse> updateMCPServer(
      $pb.ServerContext ctx, $9.UpdateMCPServerRequest request);
  $async.Future<$9.UpdateMCPServerKeepingCredentialsResponse>
      updateMCPServerKeepingCredentials($pb.ServerContext ctx,
          $9.UpdateMCPServerKeepingCredentialsRequest request);
  $async.Future<$9.DeleteMCPServerResponse> deleteMCPServer(
      $pb.ServerContext ctx, $9.DeleteMCPServerRequest request);
  $async.Future<$7.GetMCPServerStatusResponse> getMCPServerStatus(
      $pb.ServerContext ctx, $7.GetMCPServerStatusRequest request);
  $async.Future<$7.ListMCPToolsResponse> listMCPTools(
      $pb.ServerContext ctx, $7.ListMCPToolsRequest request);
  $async.Future<$9.StartMCPServerOAuthResponse> startMCPServerOAuth(
      $pb.ServerContext ctx, $9.StartMCPServerOAuthRequest request);
  $async.Future<$9.CompleteMCPServerOAuthResponse> completeMCPServerOAuth(
      $pb.ServerContext ctx, $9.CompleteMCPServerOAuthRequest request);
  $async.Future<$9.GetMCPServerOAuthStatusResponse> getMCPServerOAuthStatus(
      $pb.ServerContext ctx, $9.GetMCPServerOAuthStatusRequest request);
  $async.Future<$9.DisconnectMCPServerOAuthResponse> disconnectMCPServerOAuth(
      $pb.ServerContext ctx, $9.DisconnectMCPServerOAuthRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListMCPServers':
        return $9.ListMCPServersRequest();
      case 'GetMCPServer':
        return $9.GetMCPServerRequest();
      case 'CreateMCPServer':
        return $9.CreateMCPServerRequest();
      case 'UpdateMCPServer':
        return $9.UpdateMCPServerRequest();
      case 'UpdateMCPServerKeepingCredentials':
        return $9.UpdateMCPServerKeepingCredentialsRequest();
      case 'DeleteMCPServer':
        return $9.DeleteMCPServerRequest();
      case 'GetMCPServerStatus':
        return $7.GetMCPServerStatusRequest();
      case 'ListMCPTools':
        return $7.ListMCPToolsRequest();
      case 'StartMCPServerOAuth':
        return $9.StartMCPServerOAuthRequest();
      case 'CompleteMCPServerOAuth':
        return $9.CompleteMCPServerOAuthRequest();
      case 'GetMCPServerOAuthStatus':
        return $9.GetMCPServerOAuthStatusRequest();
      case 'DisconnectMCPServerOAuth':
        return $9.DisconnectMCPServerOAuthRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListMCPServers':
        return listMCPServers(ctx, request as $9.ListMCPServersRequest);
      case 'GetMCPServer':
        return getMCPServer(ctx, request as $9.GetMCPServerRequest);
      case 'CreateMCPServer':
        return createMCPServer(ctx, request as $9.CreateMCPServerRequest);
      case 'UpdateMCPServer':
        return updateMCPServer(ctx, request as $9.UpdateMCPServerRequest);
      case 'UpdateMCPServerKeepingCredentials':
        return updateMCPServerKeepingCredentials(
            ctx, request as $9.UpdateMCPServerKeepingCredentialsRequest);
      case 'DeleteMCPServer':
        return deleteMCPServer(ctx, request as $9.DeleteMCPServerRequest);
      case 'GetMCPServerStatus':
        return getMCPServerStatus(ctx, request as $7.GetMCPServerStatusRequest);
      case 'ListMCPTools':
        return listMCPTools(ctx, request as $7.ListMCPToolsRequest);
      case 'StartMCPServerOAuth':
        return startMCPServerOAuth(
            ctx, request as $9.StartMCPServerOAuthRequest);
      case 'CompleteMCPServerOAuth':
        return completeMCPServerOAuth(
            ctx, request as $9.CompleteMCPServerOAuthRequest);
      case 'GetMCPServerOAuthStatus':
        return getMCPServerOAuthStatus(
            ctx, request as $9.GetMCPServerOAuthStatusRequest);
      case 'DisconnectMCPServerOAuth':
        return disconnectMCPServerOAuth(
            ctx, request as $9.DisconnectMCPServerOAuthRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json => MCPServerServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => MCPServerServiceBase$messageJson;
}

abstract class GlobalMCPServerServiceBase extends $pb.GeneratedService {
  $async.Future<$9.ListGlobalMCPServersResponse> listGlobalMCPServers(
      $pb.ServerContext ctx, $9.ListGlobalMCPServersRequest request);
  $async.Future<$9.CreateGlobalMCPServerResponse> createGlobalMCPServer(
      $pb.ServerContext ctx, $9.CreateGlobalMCPServerRequest request);
  $async.Future<$9.UpdateGlobalMCPServerResponse> updateGlobalMCPServer(
      $pb.ServerContext ctx, $9.UpdateGlobalMCPServerRequest request);
  $async.Future<$9.DeleteGlobalMCPServerResponse> deleteGlobalMCPServer(
      $pb.ServerContext ctx, $9.DeleteGlobalMCPServerRequest request);
  $async.Future<$9.InstallGlobalMCPServerResponse> installGlobalMCPServer(
      $pb.ServerContext ctx, $9.InstallGlobalMCPServerRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListGlobalMCPServers':
        return $9.ListGlobalMCPServersRequest();
      case 'CreateGlobalMCPServer':
        return $9.CreateGlobalMCPServerRequest();
      case 'UpdateGlobalMCPServer':
        return $9.UpdateGlobalMCPServerRequest();
      case 'DeleteGlobalMCPServer':
        return $9.DeleteGlobalMCPServerRequest();
      case 'InstallGlobalMCPServer':
        return $9.InstallGlobalMCPServerRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListGlobalMCPServers':
        return listGlobalMCPServers(
            ctx, request as $9.ListGlobalMCPServersRequest);
      case 'CreateGlobalMCPServer':
        return createGlobalMCPServer(
            ctx, request as $9.CreateGlobalMCPServerRequest);
      case 'UpdateGlobalMCPServer':
        return updateGlobalMCPServer(
            ctx, request as $9.UpdateGlobalMCPServerRequest);
      case 'DeleteGlobalMCPServer':
        return deleteGlobalMCPServer(
            ctx, request as $9.DeleteGlobalMCPServerRequest);
      case 'InstallGlobalMCPServer':
        return installGlobalMCPServer(
            ctx, request as $9.InstallGlobalMCPServerRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json =>
      GlobalMCPServerServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => GlobalMCPServerServiceBase$messageJson;
}

abstract class ModelProviderServiceBase extends $pb.GeneratedService {
  $async.Future<$9.ListModelProvidersResponse> listModelProviders(
      $pb.ServerContext ctx, $9.ListModelProvidersRequest request);
  $async.Future<$9.GetModelProviderResponse> getModelProvider(
      $pb.ServerContext ctx, $9.GetModelProviderRequest request);
  $async.Future<$9.CreateModelProviderResponse> createModelProvider(
      $pb.ServerContext ctx, $9.CreateModelProviderRequest request);
  $async.Future<$9.UpdateModelProviderResponse> updateModelProvider(
      $pb.ServerContext ctx, $9.UpdateModelProviderRequest request);
  $async.Future<$9.DeleteModelProviderResponse> deleteModelProvider(
      $pb.ServerContext ctx, $9.DeleteModelProviderRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListModelProviders':
        return $9.ListModelProvidersRequest();
      case 'GetModelProvider':
        return $9.GetModelProviderRequest();
      case 'CreateModelProvider':
        return $9.CreateModelProviderRequest();
      case 'UpdateModelProvider':
        return $9.UpdateModelProviderRequest();
      case 'DeleteModelProvider':
        return $9.DeleteModelProviderRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListModelProviders':
        return listModelProviders(ctx, request as $9.ListModelProvidersRequest);
      case 'GetModelProvider':
        return getModelProvider(ctx, request as $9.GetModelProviderRequest);
      case 'CreateModelProvider':
        return createModelProvider(
            ctx, request as $9.CreateModelProviderRequest);
      case 'UpdateModelProvider':
        return updateModelProvider(
            ctx, request as $9.UpdateModelProviderRequest);
      case 'DeleteModelProvider':
        return deleteModelProvider(
            ctx, request as $9.DeleteModelProviderRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json =>
      ModelProviderServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => ModelProviderServiceBase$messageJson;
}

abstract class ModelGroupServiceBase extends $pb.GeneratedService {
  $async.Future<$9.ListModelGroupsResponse> listModelGroups(
      $pb.ServerContext ctx, $9.ListModelGroupsRequest request);
  $async.Future<$9.GetModelGroupResponse> getModelGroup(
      $pb.ServerContext ctx, $9.GetModelGroupRequest request);
  $async.Future<$9.CreateModelGroupResponse> createModelGroup(
      $pb.ServerContext ctx, $9.CreateModelGroupRequest request);
  $async.Future<$9.UpdateModelGroupResponse> updateModelGroup(
      $pb.ServerContext ctx, $9.UpdateModelGroupRequest request);
  $async.Future<$9.DeleteModelGroupResponse> deleteModelGroup(
      $pb.ServerContext ctx, $9.DeleteModelGroupRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListModelGroups':
        return $9.ListModelGroupsRequest();
      case 'GetModelGroup':
        return $9.GetModelGroupRequest();
      case 'CreateModelGroup':
        return $9.CreateModelGroupRequest();
      case 'UpdateModelGroup':
        return $9.UpdateModelGroupRequest();
      case 'DeleteModelGroup':
        return $9.DeleteModelGroupRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListModelGroups':
        return listModelGroups(ctx, request as $9.ListModelGroupsRequest);
      case 'GetModelGroup':
        return getModelGroup(ctx, request as $9.GetModelGroupRequest);
      case 'CreateModelGroup':
        return createModelGroup(ctx, request as $9.CreateModelGroupRequest);
      case 'UpdateModelGroup':
        return updateModelGroup(ctx, request as $9.UpdateModelGroupRequest);
      case 'DeleteModelGroup':
        return deleteModelGroup(ctx, request as $9.DeleteModelGroupRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json =>
      ModelGroupServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => ModelGroupServiceBase$messageJson;
}

abstract class NotifyGroupServiceBase extends $pb.GeneratedService {
  $async.Future<$9.ListNotifyGroupsResponse> listNotifyGroups(
      $pb.ServerContext ctx, $9.ListNotifyGroupsRequest request);
  $async.Future<$9.GetNotifyGroupResponse> getNotifyGroup(
      $pb.ServerContext ctx, $9.GetNotifyGroupRequest request);
  $async.Future<$9.CreateNotifyGroupResponse> createNotifyGroup(
      $pb.ServerContext ctx, $9.CreateNotifyGroupRequest request);
  $async.Future<$9.UpdateNotifyGroupResponse> updateNotifyGroup(
      $pb.ServerContext ctx, $9.UpdateNotifyGroupRequest request);
  $async.Future<$9.DeleteNotifyGroupResponse> deleteNotifyGroup(
      $pb.ServerContext ctx, $9.DeleteNotifyGroupRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListNotifyGroups':
        return $9.ListNotifyGroupsRequest();
      case 'GetNotifyGroup':
        return $9.GetNotifyGroupRequest();
      case 'CreateNotifyGroup':
        return $9.CreateNotifyGroupRequest();
      case 'UpdateNotifyGroup':
        return $9.UpdateNotifyGroupRequest();
      case 'DeleteNotifyGroup':
        return $9.DeleteNotifyGroupRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListNotifyGroups':
        return listNotifyGroups(ctx, request as $9.ListNotifyGroupsRequest);
      case 'GetNotifyGroup':
        return getNotifyGroup(ctx, request as $9.GetNotifyGroupRequest);
      case 'CreateNotifyGroup':
        return createNotifyGroup(ctx, request as $9.CreateNotifyGroupRequest);
      case 'UpdateNotifyGroup':
        return updateNotifyGroup(ctx, request as $9.UpdateNotifyGroupRequest);
      case 'DeleteNotifyGroup':
        return deleteNotifyGroup(ctx, request as $9.DeleteNotifyGroupRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json =>
      NotifyGroupServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => NotifyGroupServiceBase$messageJson;
}

abstract class RemoteAgentServiceBase extends $pb.GeneratedService {
  $async.Future<$9.ListRemoteAgentsResponse> listRemoteAgents(
      $pb.ServerContext ctx, $9.ListRemoteAgentsRequest request);
  $async.Future<$9.GetRemoteAgentResponse> getRemoteAgent(
      $pb.ServerContext ctx, $9.GetRemoteAgentRequest request);
  $async.Future<$9.CreateRemoteAgentResponse> createRemoteAgent(
      $pb.ServerContext ctx, $9.CreateRemoteAgentRequest request);
  $async.Future<$9.UpdateRemoteAgentResponse> updateRemoteAgent(
      $pb.ServerContext ctx, $9.UpdateRemoteAgentRequest request);
  $async.Future<$9.DeleteRemoteAgentResponse> deleteRemoteAgent(
      $pb.ServerContext ctx, $9.DeleteRemoteAgentRequest request);
  $async.Future<$7.GetRemoteAgentStatusResponse> getRemoteAgentStatus(
      $pb.ServerContext ctx, $7.GetRemoteAgentStatusRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListRemoteAgents':
        return $9.ListRemoteAgentsRequest();
      case 'GetRemoteAgent':
        return $9.GetRemoteAgentRequest();
      case 'CreateRemoteAgent':
        return $9.CreateRemoteAgentRequest();
      case 'UpdateRemoteAgent':
        return $9.UpdateRemoteAgentRequest();
      case 'DeleteRemoteAgent':
        return $9.DeleteRemoteAgentRequest();
      case 'GetRemoteAgentStatus':
        return $7.GetRemoteAgentStatusRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListRemoteAgents':
        return listRemoteAgents(ctx, request as $9.ListRemoteAgentsRequest);
      case 'GetRemoteAgent':
        return getRemoteAgent(ctx, request as $9.GetRemoteAgentRequest);
      case 'CreateRemoteAgent':
        return createRemoteAgent(ctx, request as $9.CreateRemoteAgentRequest);
      case 'UpdateRemoteAgent':
        return updateRemoteAgent(ctx, request as $9.UpdateRemoteAgentRequest);
      case 'DeleteRemoteAgent':
        return deleteRemoteAgent(ctx, request as $9.DeleteRemoteAgentRequest);
      case 'GetRemoteAgentStatus':
        return getRemoteAgentStatus(
            ctx, request as $7.GetRemoteAgentStatusRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json =>
      RemoteAgentServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => RemoteAgentServiceBase$messageJson;
}

abstract class ChannelServiceBase extends $pb.GeneratedService {
  $async.Future<$9.ListChannelsResponse> listChannels(
      $pb.ServerContext ctx, $9.ListChannelsRequest request);
  $async.Future<$9.GetChannelResponse> getChannel(
      $pb.ServerContext ctx, $9.GetChannelRequest request);
  $async.Future<$9.CreateChannelResponse> createChannel(
      $pb.ServerContext ctx, $9.CreateChannelRequest request);
  $async.Future<$9.UpdateChannelResponse> updateChannel(
      $pb.ServerContext ctx, $9.UpdateChannelRequest request);
  $async.Future<$9.DeleteChannelResponse> deleteChannel(
      $pb.ServerContext ctx, $9.DeleteChannelRequest request);
  $async.Future<$7.GetChannelStatusResponse> getChannelStatus(
      $pb.ServerContext ctx, $7.GetChannelStatusRequest request);
  $async.Future<$9.RestartChannelResponse> restartChannel(
      $pb.ServerContext ctx, $9.RestartChannelRequest request);
  $async.Future<$9.PauseChannelResponse> pauseChannel(
      $pb.ServerContext ctx, $9.PauseChannelRequest request);
  $async.Future<$9.ResumeChannelResponse> resumeChannel(
      $pb.ServerContext ctx, $9.ResumeChannelRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListChannels':
        return $9.ListChannelsRequest();
      case 'GetChannel':
        return $9.GetChannelRequest();
      case 'CreateChannel':
        return $9.CreateChannelRequest();
      case 'UpdateChannel':
        return $9.UpdateChannelRequest();
      case 'DeleteChannel':
        return $9.DeleteChannelRequest();
      case 'GetChannelStatus':
        return $7.GetChannelStatusRequest();
      case 'RestartChannel':
        return $9.RestartChannelRequest();
      case 'PauseChannel':
        return $9.PauseChannelRequest();
      case 'ResumeChannel':
        return $9.ResumeChannelRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListChannels':
        return listChannels(ctx, request as $9.ListChannelsRequest);
      case 'GetChannel':
        return getChannel(ctx, request as $9.GetChannelRequest);
      case 'CreateChannel':
        return createChannel(ctx, request as $9.CreateChannelRequest);
      case 'UpdateChannel':
        return updateChannel(ctx, request as $9.UpdateChannelRequest);
      case 'DeleteChannel':
        return deleteChannel(ctx, request as $9.DeleteChannelRequest);
      case 'GetChannelStatus':
        return getChannelStatus(ctx, request as $7.GetChannelStatusRequest);
      case 'RestartChannel':
        return restartChannel(ctx, request as $9.RestartChannelRequest);
      case 'PauseChannel':
        return pauseChannel(ctx, request as $9.PauseChannelRequest);
      case 'ResumeChannel':
        return resumeChannel(ctx, request as $9.ResumeChannelRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json => ChannelServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => ChannelServiceBase$messageJson;
}

abstract class SessionServiceBase extends $pb.GeneratedService {
  $async.Future<$9.CreateSessionResponse> createSession(
      $pb.ServerContext ctx, $9.CreateSessionRequest request);
  $async.Future<$9.GetSessionResponse> getSession(
      $pb.ServerContext ctx, $9.GetSessionRequest request);
  $async.Future<$9.ListSessionsResponse> listSessions(
      $pb.ServerContext ctx, $9.ListSessionsRequest request);
  $async.Future<$9.DeleteSessionResponse> deleteSession(
      $pb.ServerContext ctx, $9.DeleteSessionRequest request);
  $async.Future<$9.ReplySessionResponse> replySession(
      $pb.ServerContext ctx, $9.ReplySessionRequest request);
  $async.Future<$9.UpdateSessionTitleResponse> updateSessionTitle(
      $pb.ServerContext ctx, $9.UpdateSessionTitleRequest request);
  $async.Future<$9.GenerateSessionTitleResponse> generateSessionTitle(
      $pb.ServerContext ctx, $9.GenerateSessionTitleRequest request);
  $async.Future<$9.MarkSessionReadResponse> markSessionRead(
      $pb.ServerContext ctx, $9.MarkSessionReadRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'CreateSession':
        return $9.CreateSessionRequest();
      case 'GetSession':
        return $9.GetSessionRequest();
      case 'ListSessions':
        return $9.ListSessionsRequest();
      case 'DeleteSession':
        return $9.DeleteSessionRequest();
      case 'ReplySession':
        return $9.ReplySessionRequest();
      case 'UpdateSessionTitle':
        return $9.UpdateSessionTitleRequest();
      case 'GenerateSessionTitle':
        return $9.GenerateSessionTitleRequest();
      case 'MarkSessionRead':
        return $9.MarkSessionReadRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'CreateSession':
        return createSession(ctx, request as $9.CreateSessionRequest);
      case 'GetSession':
        return getSession(ctx, request as $9.GetSessionRequest);
      case 'ListSessions':
        return listSessions(ctx, request as $9.ListSessionsRequest);
      case 'DeleteSession':
        return deleteSession(ctx, request as $9.DeleteSessionRequest);
      case 'ReplySession':
        return replySession(ctx, request as $9.ReplySessionRequest);
      case 'UpdateSessionTitle':
        return updateSessionTitle(ctx, request as $9.UpdateSessionTitleRequest);
      case 'GenerateSessionTitle':
        return generateSessionTitle(
            ctx, request as $9.GenerateSessionTitleRequest);
      case 'MarkSessionRead':
        return markSessionRead(ctx, request as $9.MarkSessionReadRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json => SessionServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => SessionServiceBase$messageJson;
}
