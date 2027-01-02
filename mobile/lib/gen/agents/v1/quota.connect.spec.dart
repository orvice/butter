//
//  Generated code. Do not modify.
//  source: agents/v1/quota.proto
//

import "package:connectrpc/connect.dart" as connect;
import "quota.pb.dart" as agentsv1quota;

/// QuotaService shows a workspace, and a user, what they use.
abstract final class QuotaService {
  /// Fully-qualified name of the QuotaService service.
  static const name = 'agents.v1.QuotaService';

  /// GetWorkspaceUsage returns every resource of the workspace in X-Workspace-ID.
  /// Every member may see it.
  static const getWorkspaceUsage = connect.Spec(
    '/$name/GetWorkspaceUsage',
    connect.StreamType.unary,
    agentsv1quota.GetWorkspaceUsageRequest.new,
    agentsv1quota.GetWorkspaceUsageResponse.new,
  );

  /// GetWorkspaceStorage returns what takes the storage of the workspace in
  /// X-Workspace-ID.
  static const getWorkspaceStorage = connect.Spec(
    '/$name/GetWorkspaceStorage',
    connect.StreamType.unary,
    agentsv1quota.GetWorkspaceStorageRequest.new,
    agentsv1quota.GetWorkspaceStorageResponse.new,
  );

  /// GetMyUsage returns what is limited per user, for the signed-in user. It
  /// needs no workspace.
  static const getMyUsage = connect.Spec(
    '/$name/GetMyUsage',
    connect.StreamType.unary,
    agentsv1quota.GetMyUsageRequest.new,
    agentsv1quota.GetMyUsageResponse.new,
  );
}
/// QuotaAdminService sets the limits. Only global admins can call it. A change
/// holds from the next request on, on every Pod.
abstract final class QuotaAdminService {
  /// Fully-qualified name of the QuotaAdminService service.
  static const name = 'agents.v1.QuotaAdminService';

  /// GetQuotaLimits returns the global limits, one for every resource.
  static const getQuotaLimits = connect.Spec(
    '/$name/GetQuotaLimits',
    connect.StreamType.unary,
    agentsv1quota.GetQuotaLimitsRequest.new,
    agentsv1quota.GetQuotaLimitsResponse.new,
  );

  /// UpdateQuotaLimits changes global limits.
  static const updateQuotaLimits = connect.Spec(
    '/$name/UpdateQuotaLimits',
    connect.StreamType.unary,
    agentsv1quota.UpdateQuotaLimitsRequest.new,
    agentsv1quota.UpdateQuotaLimitsResponse.new,
  );

  /// UpdateWorkspaceQuotaLimits changes the limits a workspace has of its own.
  static const updateWorkspaceQuotaLimits = connect.Spec(
    '/$name/UpdateWorkspaceQuotaLimits',
    connect.StreamType.unary,
    agentsv1quota.UpdateWorkspaceQuotaLimitsRequest.new,
    agentsv1quota.UpdateWorkspaceQuotaLimitsResponse.new,
  );

  /// ListWorkspaceUsage returns the usage of all workspaces, ordered by slug.
  static const listWorkspaceUsage = connect.Spec(
    '/$name/ListWorkspaceUsage',
    connect.StreamType.unary,
    agentsv1quota.ListWorkspaceUsageRequest.new,
    agentsv1quota.ListWorkspaceUsageResponse.new,
  );
}
