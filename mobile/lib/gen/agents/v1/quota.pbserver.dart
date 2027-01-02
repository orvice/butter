// This is a generated file - do not edit.
//
// Generated from agents/v1/quota.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:async' as $async;
import 'dart:core' as $core;

import 'package:protobuf/protobuf.dart' as $pb;

import 'quota.pb.dart' as $0;
import 'quota.pbjson.dart';

export 'quota.pb.dart';

abstract class QuotaServiceBase extends $pb.GeneratedService {
  $async.Future<$0.GetWorkspaceUsageResponse> getWorkspaceUsage(
      $pb.ServerContext ctx, $0.GetWorkspaceUsageRequest request);
  $async.Future<$0.GetWorkspaceStorageResponse> getWorkspaceStorage(
      $pb.ServerContext ctx, $0.GetWorkspaceStorageRequest request);
  $async.Future<$0.GetMyUsageResponse> getMyUsage(
      $pb.ServerContext ctx, $0.GetMyUsageRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'GetWorkspaceUsage':
        return $0.GetWorkspaceUsageRequest();
      case 'GetWorkspaceStorage':
        return $0.GetWorkspaceStorageRequest();
      case 'GetMyUsage':
        return $0.GetMyUsageRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'GetWorkspaceUsage':
        return getWorkspaceUsage(ctx, request as $0.GetWorkspaceUsageRequest);
      case 'GetWorkspaceStorage':
        return getWorkspaceStorage(
            ctx, request as $0.GetWorkspaceStorageRequest);
      case 'GetMyUsage':
        return getMyUsage(ctx, request as $0.GetMyUsageRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json => QuotaServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => QuotaServiceBase$messageJson;
}

abstract class QuotaAdminServiceBase extends $pb.GeneratedService {
  $async.Future<$0.GetQuotaLimitsResponse> getQuotaLimits(
      $pb.ServerContext ctx, $0.GetQuotaLimitsRequest request);
  $async.Future<$0.UpdateQuotaLimitsResponse> updateQuotaLimits(
      $pb.ServerContext ctx, $0.UpdateQuotaLimitsRequest request);
  $async.Future<$0.UpdateWorkspaceQuotaLimitsResponse>
      updateWorkspaceQuotaLimits(
          $pb.ServerContext ctx, $0.UpdateWorkspaceQuotaLimitsRequest request);
  $async.Future<$0.ListWorkspaceUsageResponse> listWorkspaceUsage(
      $pb.ServerContext ctx, $0.ListWorkspaceUsageRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'GetQuotaLimits':
        return $0.GetQuotaLimitsRequest();
      case 'UpdateQuotaLimits':
        return $0.UpdateQuotaLimitsRequest();
      case 'UpdateWorkspaceQuotaLimits':
        return $0.UpdateWorkspaceQuotaLimitsRequest();
      case 'ListWorkspaceUsage':
        return $0.ListWorkspaceUsageRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'GetQuotaLimits':
        return getQuotaLimits(ctx, request as $0.GetQuotaLimitsRequest);
      case 'UpdateQuotaLimits':
        return updateQuotaLimits(ctx, request as $0.UpdateQuotaLimitsRequest);
      case 'UpdateWorkspaceQuotaLimits':
        return updateWorkspaceQuotaLimits(
            ctx, request as $0.UpdateWorkspaceQuotaLimitsRequest);
      case 'ListWorkspaceUsage':
        return listWorkspaceUsage(ctx, request as $0.ListWorkspaceUsageRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json =>
      QuotaAdminServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => QuotaAdminServiceBase$messageJson;
}
