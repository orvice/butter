//
//  Generated code. Do not modify.
//  source: agents/v1/quota.proto
//

import "package:connectrpc/connect.dart" as connect;
import "quota.pb.dart" as agentsv1quota;
import "quota.connect.spec.dart" as specs;

/// QuotaService shows a workspace, and a user, what they use.
extension type QuotaServiceClient (connect.Transport _transport) {
  /// GetWorkspaceUsage returns every resource of the workspace in X-Workspace-ID.
  /// Every member may see it.
  Future<agentsv1quota.GetWorkspaceUsageResponse> getWorkspaceUsage(
    agentsv1quota.GetWorkspaceUsageRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.QuotaService.getWorkspaceUsage,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// GetWorkspaceStorage returns what takes the storage of the workspace in
  /// X-Workspace-ID.
  Future<agentsv1quota.GetWorkspaceStorageResponse> getWorkspaceStorage(
    agentsv1quota.GetWorkspaceStorageRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.QuotaService.getWorkspaceStorage,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// GetMyUsage returns what is limited per user, for the signed-in user. It
  /// needs no workspace.
  Future<agentsv1quota.GetMyUsageResponse> getMyUsage(
    agentsv1quota.GetMyUsageRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.QuotaService.getMyUsage,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }
}
/// QuotaAdminService sets the limits. Only global admins can call it. A change
/// holds from the next request on, on every Pod.
extension type QuotaAdminServiceClient (connect.Transport _transport) {
  /// GetQuotaLimits returns the global limits, one for every resource.
  Future<agentsv1quota.GetQuotaLimitsResponse> getQuotaLimits(
    agentsv1quota.GetQuotaLimitsRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.QuotaAdminService.getQuotaLimits,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// UpdateQuotaLimits changes global limits.
  Future<agentsv1quota.UpdateQuotaLimitsResponse> updateQuotaLimits(
    agentsv1quota.UpdateQuotaLimitsRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.QuotaAdminService.updateQuotaLimits,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// UpdateWorkspaceQuotaLimits changes the limits a workspace has of its own.
  Future<agentsv1quota.UpdateWorkspaceQuotaLimitsResponse> updateWorkspaceQuotaLimits(
    agentsv1quota.UpdateWorkspaceQuotaLimitsRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.QuotaAdminService.updateWorkspaceQuotaLimits,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// ListWorkspaceUsage returns the usage of all workspaces, ordered by slug.
  Future<agentsv1quota.ListWorkspaceUsageResponse> listWorkspaceUsage(
    agentsv1quota.ListWorkspaceUsageRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.QuotaAdminService.listWorkspaceUsage,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }
}
