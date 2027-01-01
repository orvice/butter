// This is a generated file - do not edit.
//
// Generated from agents/v1/mcp_gateway.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:async' as $async;
import 'dart:core' as $core;

import 'package:protobuf/protobuf.dart' as $pb;

import 'mcp_gateway.pb.dart' as $1;
import 'mcp_gateway.pbjson.dart';

export 'mcp_gateway.pb.dart';

abstract class MCPGatewayServiceBase extends $pb.GeneratedService {
  $async.Future<$1.ListMCPGatewayKeysResponse> listMCPGatewayKeys(
      $pb.ServerContext ctx, $1.ListMCPGatewayKeysRequest request);
  $async.Future<$1.CreateMCPGatewayKeyResponse> createMCPGatewayKey(
      $pb.ServerContext ctx, $1.CreateMCPGatewayKeyRequest request);
  $async.Future<$1.UpdateMCPGatewayKeyResponse> updateMCPGatewayKey(
      $pb.ServerContext ctx, $1.UpdateMCPGatewayKeyRequest request);
  $async.Future<$1.RevokeMCPGatewayKeyResponse> revokeMCPGatewayKey(
      $pb.ServerContext ctx, $1.RevokeMCPGatewayKeyRequest request);
  $async.Future<$1.ListMCPGatewayCallsResponse> listMCPGatewayCalls(
      $pb.ServerContext ctx, $1.ListMCPGatewayCallsRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListMCPGatewayKeys':
        return $1.ListMCPGatewayKeysRequest();
      case 'CreateMCPGatewayKey':
        return $1.CreateMCPGatewayKeyRequest();
      case 'UpdateMCPGatewayKey':
        return $1.UpdateMCPGatewayKeyRequest();
      case 'RevokeMCPGatewayKey':
        return $1.RevokeMCPGatewayKeyRequest();
      case 'ListMCPGatewayCalls':
        return $1.ListMCPGatewayCallsRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListMCPGatewayKeys':
        return listMCPGatewayKeys(ctx, request as $1.ListMCPGatewayKeysRequest);
      case 'CreateMCPGatewayKey':
        return createMCPGatewayKey(
            ctx, request as $1.CreateMCPGatewayKeyRequest);
      case 'UpdateMCPGatewayKey':
        return updateMCPGatewayKey(
            ctx, request as $1.UpdateMCPGatewayKeyRequest);
      case 'RevokeMCPGatewayKey':
        return revokeMCPGatewayKey(
            ctx, request as $1.RevokeMCPGatewayKeyRequest);
      case 'ListMCPGatewayCalls':
        return listMCPGatewayCalls(
            ctx, request as $1.ListMCPGatewayCallsRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json =>
      MCPGatewayServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => MCPGatewayServiceBase$messageJson;
}
