//
//  Generated code. Do not modify.
//  source: agents/v1/mcp_gateway.proto
//

import "package:connectrpc/connect.dart" as connect;
import "mcp_gateway.pb.dart" as agentsv1mcp_gateway;
import "mcp_gateway.connect.spec.dart" as specs;

extension type MCPGatewayServiceClient (connect.Transport _transport) {
  /// Members may list keys. Only owners and admins may change them.
  Future<agentsv1mcp_gateway.ListMCPGatewayKeysResponse> listMCPGatewayKeys(
    agentsv1mcp_gateway.ListMCPGatewayKeysRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.MCPGatewayService.listMCPGatewayKeys,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  Future<agentsv1mcp_gateway.CreateMCPGatewayKeyResponse> createMCPGatewayKey(
    agentsv1mcp_gateway.CreateMCPGatewayKeyRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.MCPGatewayService.createMCPGatewayKey,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Replaces what a key may use. The next request with the key is held to it.
  Future<agentsv1mcp_gateway.UpdateMCPGatewayKeyResponse> updateMCPGatewayKey(
    agentsv1mcp_gateway.UpdateMCPGatewayKeyRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.MCPGatewayService.updateMCPGatewayKey,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Revoking cannot be undone.
  Future<agentsv1mcp_gateway.RevokeMCPGatewayKeyResponse> revokeMCPGatewayKey(
    agentsv1mcp_gateway.RevokeMCPGatewayKeyRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.MCPGatewayService.revokeMCPGatewayKey,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// Only for owners and admins.
  Future<agentsv1mcp_gateway.ListMCPGatewayCallsResponse> listMCPGatewayCalls(
    agentsv1mcp_gateway.ListMCPGatewayCallsRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.MCPGatewayService.listMCPGatewayCalls,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }
}
