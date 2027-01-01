//
//  Generated code. Do not modify.
//  source: agents/v1/mcp_gateway.proto
//

import "package:connectrpc/connect.dart" as connect;
import "mcp_gateway.pb.dart" as agentsv1mcp_gateway;

abstract final class MCPGatewayService {
  /// Fully-qualified name of the MCPGatewayService service.
  static const name = 'agents.v1.MCPGatewayService';

  /// Members may list keys. Only owners and admins may change them.
  static const listMCPGatewayKeys = connect.Spec(
    '/$name/ListMCPGatewayKeys',
    connect.StreamType.unary,
    agentsv1mcp_gateway.ListMCPGatewayKeysRequest.new,
    agentsv1mcp_gateway.ListMCPGatewayKeysResponse.new,
  );

  static const createMCPGatewayKey = connect.Spec(
    '/$name/CreateMCPGatewayKey',
    connect.StreamType.unary,
    agentsv1mcp_gateway.CreateMCPGatewayKeyRequest.new,
    agentsv1mcp_gateway.CreateMCPGatewayKeyResponse.new,
  );

  /// Replaces what a key may use. The next request with the key is held to it.
  static const updateMCPGatewayKey = connect.Spec(
    '/$name/UpdateMCPGatewayKey',
    connect.StreamType.unary,
    agentsv1mcp_gateway.UpdateMCPGatewayKeyRequest.new,
    agentsv1mcp_gateway.UpdateMCPGatewayKeyResponse.new,
  );

  /// Revoking cannot be undone.
  static const revokeMCPGatewayKey = connect.Spec(
    '/$name/RevokeMCPGatewayKey',
    connect.StreamType.unary,
    agentsv1mcp_gateway.RevokeMCPGatewayKeyRequest.new,
    agentsv1mcp_gateway.RevokeMCPGatewayKeyResponse.new,
  );

  /// Only for owners and admins.
  static const listMCPGatewayCalls = connect.Spec(
    '/$name/ListMCPGatewayCalls',
    connect.StreamType.unary,
    agentsv1mcp_gateway.ListMCPGatewayCallsRequest.new,
    agentsv1mcp_gateway.ListMCPGatewayCallsResponse.new,
  );
}
