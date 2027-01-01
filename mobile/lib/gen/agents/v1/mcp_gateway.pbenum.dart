// This is a generated file - do not edit.
//
// Generated from agents/v1/mcp_gateway.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:core' as $core;

import 'package:protobuf/protobuf.dart' as $pb;

class MCPGatewayCallResult extends $pb.ProtobufEnum {
  static const MCPGatewayCallResult MCP_GATEWAY_CALL_RESULT_UNSPECIFIED =
      MCPGatewayCallResult._(
          0, _omitEnumNames ? '' : 'MCP_GATEWAY_CALL_RESULT_UNSPECIFIED');
  static const MCPGatewayCallResult MCP_GATEWAY_CALL_RESULT_SUCCESS =
      MCPGatewayCallResult._(
          1, _omitEnumNames ? '' : 'MCP_GATEWAY_CALL_RESULT_SUCCESS');

  /// The server answered with isError or a JSON-RPC error.
  static const MCPGatewayCallResult MCP_GATEWAY_CALL_RESULT_TOOL_ERROR =
      MCPGatewayCallResult._(
          2, _omitEnumNames ? '' : 'MCP_GATEWAY_CALL_RESULT_TOOL_ERROR');

  /// The server could not be reached, timed out or refused its credentials.
  static const MCPGatewayCallResult MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE =
      MCPGatewayCallResult._(
          3, _omitEnumNames ? '' : 'MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE');

  /// The key may not use the tool or the server, or there is no such server.
  static const MCPGatewayCallResult MCP_GATEWAY_CALL_RESULT_DENIED =
      MCPGatewayCallResult._(
          4, _omitEnumNames ? '' : 'MCP_GATEWAY_CALL_RESULT_DENIED');

  /// The server asked for more input. The client's next attempt is a call of
  /// its own.
  static const MCPGatewayCallResult MCP_GATEWAY_CALL_RESULT_INPUT_REQUIRED =
      MCPGatewayCallResult._(
          5, _omitEnumNames ? '' : 'MCP_GATEWAY_CALL_RESULT_INPUT_REQUIRED');

  /// The client went away, or Butter stopped, before the call ended.
  static const MCPGatewayCallResult MCP_GATEWAY_CALL_RESULT_INTERRUPTED =
      MCPGatewayCallResult._(
          6, _omitEnumNames ? '' : 'MCP_GATEWAY_CALL_RESULT_INTERRUPTED');

  static const $core.List<MCPGatewayCallResult> values = <MCPGatewayCallResult>[
    MCP_GATEWAY_CALL_RESULT_UNSPECIFIED,
    MCP_GATEWAY_CALL_RESULT_SUCCESS,
    MCP_GATEWAY_CALL_RESULT_TOOL_ERROR,
    MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE,
    MCP_GATEWAY_CALL_RESULT_DENIED,
    MCP_GATEWAY_CALL_RESULT_INPUT_REQUIRED,
    MCP_GATEWAY_CALL_RESULT_INTERRUPTED,
  ];

  static final $core.List<MCPGatewayCallResult?> _byValue =
      $pb.ProtobufEnum.$_initByValueList(values, 6);
  static MCPGatewayCallResult? valueOf($core.int value) =>
      value < 0 || value >= _byValue.length ? null : _byValue[value];

  const MCPGatewayCallResult._(super.value, super.name);
}

const $core.bool _omitEnumNames =
    $core.bool.fromEnvironment('protobuf.omit_enum_names');
