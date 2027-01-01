// This is a generated file - do not edit.
//
// Generated from agents/v1/mcp_gateway.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports
// ignore_for_file: unused_import

import 'dart:convert' as $convert;
import 'dart:core' as $core;
import 'dart:typed_data' as $typed_data;

import 'package:protobuf/well_known_types/google/protobuf/timestamp.pbjson.dart'
    as $0;

@$core.Deprecated('Use mCPGatewayCallResultDescriptor instead')
const MCPGatewayCallResult$json = {
  '1': 'MCPGatewayCallResult',
  '2': [
    {'1': 'MCP_GATEWAY_CALL_RESULT_UNSPECIFIED', '2': 0},
    {'1': 'MCP_GATEWAY_CALL_RESULT_SUCCESS', '2': 1},
    {'1': 'MCP_GATEWAY_CALL_RESULT_TOOL_ERROR', '2': 2},
    {'1': 'MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE', '2': 3},
    {'1': 'MCP_GATEWAY_CALL_RESULT_DENIED', '2': 4},
    {'1': 'MCP_GATEWAY_CALL_RESULT_INPUT_REQUIRED', '2': 5},
    {'1': 'MCP_GATEWAY_CALL_RESULT_INTERRUPTED', '2': 6},
  ],
};

/// Descriptor for `MCPGatewayCallResult`. Decode as a `google.protobuf.EnumDescriptorProto`.
final $typed_data.Uint8List mCPGatewayCallResultDescriptor = $convert.base64Decode(
    'ChRNQ1BHYXRld2F5Q2FsbFJlc3VsdBInCiNNQ1BfR0FURVdBWV9DQUxMX1JFU1VMVF9VTlNQRU'
    'NJRklFRBAAEiMKH01DUF9HQVRFV0FZX0NBTExfUkVTVUxUX1NVQ0NFU1MQARImCiJNQ1BfR0FU'
    'RVdBWV9DQUxMX1JFU1VMVF9UT09MX0VSUk9SEAISLAooTUNQX0dBVEVXQVlfQ0FMTF9SRVNVTF'
    'RfVVBTVFJFQU1fRkFJTFVSRRADEiIKHk1DUF9HQVRFV0FZX0NBTExfUkVTVUxUX0RFTklFRBAE'
    'EioKJk1DUF9HQVRFV0FZX0NBTExfUkVTVUxUX0lOUFVUX1JFUVVJUkVEEAUSJwojTUNQX0dBVE'
    'VXQVlfQ0FMTF9SRVNVTFRfSU5URVJSVVBURUQQBg==');

@$core.Deprecated('Use mCPGatewayKeyDescriptor instead')
const MCPGatewayKey$json = {
  '1': 'MCPGatewayKey',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'name', '3': 2, '4': 1, '5': 9, '10': 'name'},
    {'1': 'prefix', '3': 3, '4': 1, '5': 9, '10': 'prefix'},
    {
      '1': 'grants',
      '3': 4,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.MCPGatewayGrant',
      '10': 'grants'
    },
    {'1': 'created_by', '3': 5, '4': 1, '5': 9, '10': 'createdBy'},
    {
      '1': 'created_at',
      '3': 6,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'createdAt'
    },
    {
      '1': 'expires_at',
      '3': 7,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'expiresAt'
    },
    {
      '1': 'last_used_at',
      '3': 8,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'lastUsedAt'
    },
    {'1': 'revoked', '3': 9, '4': 1, '5': 8, '10': 'revoked'},
    {'1': 'workspace_id', '3': 100, '4': 1, '5': 9, '10': 'workspaceId'},
  ],
};

/// Descriptor for `MCPGatewayKey`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List mCPGatewayKeyDescriptor = $convert.base64Decode(
    'Cg1NQ1BHYXRld2F5S2V5Eg4KAmlkGAEgASgJUgJpZBISCgRuYW1lGAIgASgJUgRuYW1lEhYKBn'
    'ByZWZpeBgDIAEoCVIGcHJlZml4EjIKBmdyYW50cxgEIAMoCzIaLmFnZW50cy52MS5NQ1BHYXRl'
    'd2F5R3JhbnRSBmdyYW50cxIdCgpjcmVhdGVkX2J5GAUgASgJUgljcmVhdGVkQnkSOQoKY3JlYX'
    'RlZF9hdBgGIAEoCzIaLmdvb2dsZS5wcm90b2J1Zi5UaW1lc3RhbXBSCWNyZWF0ZWRBdBI5Cgpl'
    'eHBpcmVzX2F0GAcgASgLMhouZ29vZ2xlLnByb3RvYnVmLlRpbWVzdGFtcFIJZXhwaXJlc0F0Ej'
    'wKDGxhc3RfdXNlZF9hdBgIIAEoCzIaLmdvb2dsZS5wcm90b2J1Zi5UaW1lc3RhbXBSCmxhc3RV'
    'c2VkQXQSGAoHcmV2b2tlZBgJIAEoCFIHcmV2b2tlZBIhCgx3b3Jrc3BhY2VfaWQYZCABKAlSC3'
    'dvcmtzcGFjZUlk');

@$core.Deprecated('Use mCPGatewayGrantDescriptor instead')
const MCPGatewayGrant$json = {
  '1': 'MCPGatewayGrant',
  '2': [
    {'1': 'server_id', '3': 1, '4': 1, '5': 9, '10': 'serverId'},
    {'1': 'all_tools', '3': 2, '4': 1, '5': 8, '10': 'allTools'},
    {'1': 'tools', '3': 3, '4': 3, '5': 9, '10': 'tools'},
  ],
};

/// Descriptor for `MCPGatewayGrant`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List mCPGatewayGrantDescriptor = $convert.base64Decode(
    'Cg9NQ1BHYXRld2F5R3JhbnQSGwoJc2VydmVyX2lkGAEgASgJUghzZXJ2ZXJJZBIbCglhbGxfdG'
    '9vbHMYAiABKAhSCGFsbFRvb2xzEhQKBXRvb2xzGAMgAygJUgV0b29scw==');

@$core.Deprecated('Use listMCPGatewayKeysRequestDescriptor instead')
const ListMCPGatewayKeysRequest$json = {
  '1': 'ListMCPGatewayKeysRequest',
};

/// Descriptor for `ListMCPGatewayKeysRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listMCPGatewayKeysRequestDescriptor =
    $convert.base64Decode('ChlMaXN0TUNQR2F0ZXdheUtleXNSZXF1ZXN0');

@$core.Deprecated('Use listMCPGatewayKeysResponseDescriptor instead')
const ListMCPGatewayKeysResponse$json = {
  '1': 'ListMCPGatewayKeysResponse',
  '2': [
    {
      '1': 'keys',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.MCPGatewayKey',
      '10': 'keys'
    },
  ],
};

/// Descriptor for `ListMCPGatewayKeysResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listMCPGatewayKeysResponseDescriptor =
    $convert.base64Decode(
        'ChpMaXN0TUNQR2F0ZXdheUtleXNSZXNwb25zZRIsCgRrZXlzGAEgAygLMhguYWdlbnRzLnYxLk'
        '1DUEdhdGV3YXlLZXlSBGtleXM=');

@$core.Deprecated('Use createMCPGatewayKeyRequestDescriptor instead')
const CreateMCPGatewayKeyRequest$json = {
  '1': 'CreateMCPGatewayKeyRequest',
  '2': [
    {'1': 'name', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'name'},
    {
      '1': 'grants',
      '3': 2,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.MCPGatewayGrant',
      '10': 'grants'
    },
    {
      '1': 'expires_at',
      '3': 3,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'expiresAt'
    },
  ],
};

/// Descriptor for `CreateMCPGatewayKeyRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List createMCPGatewayKeyRequestDescriptor = $convert.base64Decode(
    'ChpDcmVhdGVNQ1BHYXRld2F5S2V5UmVxdWVzdBIbCgRuYW1lGAEgASgJQgf6QgRyAhABUgRuYW'
    '1lEjIKBmdyYW50cxgCIAMoCzIaLmFnZW50cy52MS5NQ1BHYXRld2F5R3JhbnRSBmdyYW50cxI5'
    'CgpleHBpcmVzX2F0GAMgASgLMhouZ29vZ2xlLnByb3RvYnVmLlRpbWVzdGFtcFIJZXhwaXJlc0'
    'F0');

@$core.Deprecated('Use createMCPGatewayKeyResponseDescriptor instead')
const CreateMCPGatewayKeyResponse$json = {
  '1': 'CreateMCPGatewayKeyResponse',
  '2': [
    {
      '1': 'key',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.MCPGatewayKey',
      '10': 'key'
    },
    {'1': 'secret', '3': 2, '4': 1, '5': 9, '10': 'secret'},
  ],
};

/// Descriptor for `CreateMCPGatewayKeyResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List createMCPGatewayKeyResponseDescriptor =
    $convert.base64Decode(
        'ChtDcmVhdGVNQ1BHYXRld2F5S2V5UmVzcG9uc2USKgoDa2V5GAEgASgLMhguYWdlbnRzLnYxLk'
        '1DUEdhdGV3YXlLZXlSA2tleRIWCgZzZWNyZXQYAiABKAlSBnNlY3JldA==');

@$core.Deprecated('Use updateMCPGatewayKeyRequestDescriptor instead')
const UpdateMCPGatewayKeyRequest$json = {
  '1': 'UpdateMCPGatewayKeyRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'id'},
    {
      '1': 'grants',
      '3': 2,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.MCPGatewayGrant',
      '10': 'grants'
    },
  ],
};

/// Descriptor for `UpdateMCPGatewayKeyRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List updateMCPGatewayKeyRequestDescriptor =
    $convert.base64Decode(
        'ChpVcGRhdGVNQ1BHYXRld2F5S2V5UmVxdWVzdBIXCgJpZBgBIAEoCUIH+kIEcgIQAVICaWQSMg'
        'oGZ3JhbnRzGAIgAygLMhouYWdlbnRzLnYxLk1DUEdhdGV3YXlHcmFudFIGZ3JhbnRz');

@$core.Deprecated('Use updateMCPGatewayKeyResponseDescriptor instead')
const UpdateMCPGatewayKeyResponse$json = {
  '1': 'UpdateMCPGatewayKeyResponse',
  '2': [
    {
      '1': 'key',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.MCPGatewayKey',
      '10': 'key'
    },
  ],
};

/// Descriptor for `UpdateMCPGatewayKeyResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List updateMCPGatewayKeyResponseDescriptor =
    $convert.base64Decode(
        'ChtVcGRhdGVNQ1BHYXRld2F5S2V5UmVzcG9uc2USKgoDa2V5GAEgASgLMhguYWdlbnRzLnYxLk'
        '1DUEdhdGV3YXlLZXlSA2tleQ==');

@$core.Deprecated('Use revokeMCPGatewayKeyRequestDescriptor instead')
const RevokeMCPGatewayKeyRequest$json = {
  '1': 'RevokeMCPGatewayKeyRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'id'},
  ],
};

/// Descriptor for `RevokeMCPGatewayKeyRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List revokeMCPGatewayKeyRequestDescriptor =
    $convert.base64Decode(
        'ChpSZXZva2VNQ1BHYXRld2F5S2V5UmVxdWVzdBIXCgJpZBgBIAEoCUIH+kIEcgIQAVICaWQ=');

@$core.Deprecated('Use revokeMCPGatewayKeyResponseDescriptor instead')
const RevokeMCPGatewayKeyResponse$json = {
  '1': 'RevokeMCPGatewayKeyResponse',
  '2': [
    {
      '1': 'key',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.MCPGatewayKey',
      '10': 'key'
    },
  ],
};

/// Descriptor for `RevokeMCPGatewayKeyResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List revokeMCPGatewayKeyResponseDescriptor =
    $convert.base64Decode(
        'ChtSZXZva2VNQ1BHYXRld2F5S2V5UmVzcG9uc2USKgoDa2V5GAEgASgLMhguYWdlbnRzLnYxLk'
        '1DUEdhdGV3YXlLZXlSA2tleQ==');

@$core.Deprecated('Use mCPGatewayCallDescriptor instead')
const MCPGatewayCall$json = {
  '1': 'MCPGatewayCall',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {
      '1': 'started_at',
      '3': 2,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'startedAt'
    },
    {'1': 'duration_ms', '3': 3, '4': 1, '5': 3, '10': 'durationMs'},
    {'1': 'key_id', '3': 4, '4': 1, '5': 9, '10': 'keyId'},
    {'1': 'key_name', '3': 5, '4': 1, '5': 9, '10': 'keyName'},
    {'1': 'server_id', '3': 6, '4': 1, '5': 9, '10': 'serverId'},
    {'1': 'method', '3': 7, '4': 1, '5': 9, '10': 'method'},
    {'1': 'tool', '3': 8, '4': 1, '5': 9, '10': 'tool'},
    {
      '1': 'result',
      '3': 9,
      '4': 1,
      '5': 14,
      '6': '.agents.v1.MCPGatewayCallResult',
      '10': 'result'
    },
    {'1': 'error_code', '3': 10, '4': 1, '5': 9, '10': 'errorCode'},
    {'1': 'arguments', '3': 11, '4': 1, '5': 9, '10': 'arguments'},
    {'1': 'arguments_size', '3': 12, '4': 1, '5': 3, '10': 'argumentsSize'},
    {
      '1': 'arguments_truncated',
      '3': 13,
      '4': 1,
      '5': 8,
      '10': 'argumentsTruncated'
    },
    {
      '1': 'expires_at',
      '3': 14,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'expiresAt'
    },
    {'1': 'workspace_id', '3': 100, '4': 1, '5': 9, '10': 'workspaceId'},
  ],
};

/// Descriptor for `MCPGatewayCall`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List mCPGatewayCallDescriptor = $convert.base64Decode(
    'Cg5NQ1BHYXRld2F5Q2FsbBIOCgJpZBgBIAEoCVICaWQSOQoKc3RhcnRlZF9hdBgCIAEoCzIaLm'
    'dvb2dsZS5wcm90b2J1Zi5UaW1lc3RhbXBSCXN0YXJ0ZWRBdBIfCgtkdXJhdGlvbl9tcxgDIAEo'
    'A1IKZHVyYXRpb25NcxIVCgZrZXlfaWQYBCABKAlSBWtleUlkEhkKCGtleV9uYW1lGAUgASgJUg'
    'drZXlOYW1lEhsKCXNlcnZlcl9pZBgGIAEoCVIIc2VydmVySWQSFgoGbWV0aG9kGAcgASgJUgZt'
    'ZXRob2QSEgoEdG9vbBgIIAEoCVIEdG9vbBI3CgZyZXN1bHQYCSABKA4yHy5hZ2VudHMudjEuTU'
    'NQR2F0ZXdheUNhbGxSZXN1bHRSBnJlc3VsdBIdCgplcnJvcl9jb2RlGAogASgJUgllcnJvckNv'
    'ZGUSHAoJYXJndW1lbnRzGAsgASgJUglhcmd1bWVudHMSJQoOYXJndW1lbnRzX3NpemUYDCABKA'
    'NSDWFyZ3VtZW50c1NpemUSLwoTYXJndW1lbnRzX3RydW5jYXRlZBgNIAEoCFISYXJndW1lbnRz'
    'VHJ1bmNhdGVkEjkKCmV4cGlyZXNfYXQYDiABKAsyGi5nb29nbGUucHJvdG9idWYuVGltZXN0YW'
    '1wUglleHBpcmVzQXQSIQoMd29ya3NwYWNlX2lkGGQgASgJUgt3b3Jrc3BhY2VJZA==');

@$core.Deprecated('Use listMCPGatewayCallsRequestDescriptor instead')
const ListMCPGatewayCallsRequest$json = {
  '1': 'ListMCPGatewayCallsRequest',
  '2': [
    {'1': 'key_id', '3': 1, '4': 1, '5': 9, '10': 'keyId'},
    {'1': 'server_id', '3': 2, '4': 1, '5': 9, '10': 'serverId'},
    {'1': 'tool', '3': 3, '4': 1, '5': 9, '10': 'tool'},
    {
      '1': 'result',
      '3': 4,
      '4': 1,
      '5': 14,
      '6': '.agents.v1.MCPGatewayCallResult',
      '10': 'result'
    },
    {
      '1': 'from',
      '3': 5,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'from'
    },
    {
      '1': 'to',
      '3': 6,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'to'
    },
    {'1': 'page_size', '3': 7, '4': 1, '5': 5, '10': 'pageSize'},
    {'1': 'page_token', '3': 8, '4': 1, '5': 9, '10': 'pageToken'},
  ],
};

/// Descriptor for `ListMCPGatewayCallsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listMCPGatewayCallsRequestDescriptor = $convert.base64Decode(
    'ChpMaXN0TUNQR2F0ZXdheUNhbGxzUmVxdWVzdBIVCgZrZXlfaWQYASABKAlSBWtleUlkEhsKCX'
    'NlcnZlcl9pZBgCIAEoCVIIc2VydmVySWQSEgoEdG9vbBgDIAEoCVIEdG9vbBI3CgZyZXN1bHQY'
    'BCABKA4yHy5hZ2VudHMudjEuTUNQR2F0ZXdheUNhbGxSZXN1bHRSBnJlc3VsdBIuCgRmcm9tGA'
    'UgASgLMhouZ29vZ2xlLnByb3RvYnVmLlRpbWVzdGFtcFIEZnJvbRIqCgJ0bxgGIAEoCzIaLmdv'
    'b2dsZS5wcm90b2J1Zi5UaW1lc3RhbXBSAnRvEhsKCXBhZ2Vfc2l6ZRgHIAEoBVIIcGFnZVNpem'
    'USHQoKcGFnZV90b2tlbhgIIAEoCVIJcGFnZVRva2Vu');

@$core.Deprecated('Use listMCPGatewayCallsResponseDescriptor instead')
const ListMCPGatewayCallsResponse$json = {
  '1': 'ListMCPGatewayCallsResponse',
  '2': [
    {
      '1': 'calls',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.MCPGatewayCall',
      '10': 'calls'
    },
    {'1': 'next_page_token', '3': 2, '4': 1, '5': 9, '10': 'nextPageToken'},
  ],
};

/// Descriptor for `ListMCPGatewayCallsResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listMCPGatewayCallsResponseDescriptor =
    $convert.base64Decode(
        'ChtMaXN0TUNQR2F0ZXdheUNhbGxzUmVzcG9uc2USLwoFY2FsbHMYASADKAsyGS5hZ2VudHMudj'
        'EuTUNQR2F0ZXdheUNhbGxSBWNhbGxzEiYKD25leHRfcGFnZV90b2tlbhgCIAEoCVINbmV4dFBh'
        'Z2VUb2tlbg==');

const $core.Map<$core.String, $core.dynamic> MCPGatewayServiceBase$json = {
  '1': 'MCPGatewayService',
  '2': [
    {
      '1': 'ListMCPGatewayKeys',
      '2': '.agents.v1.ListMCPGatewayKeysRequest',
      '3': '.agents.v1.ListMCPGatewayKeysResponse'
    },
    {
      '1': 'CreateMCPGatewayKey',
      '2': '.agents.v1.CreateMCPGatewayKeyRequest',
      '3': '.agents.v1.CreateMCPGatewayKeyResponse'
    },
    {
      '1': 'UpdateMCPGatewayKey',
      '2': '.agents.v1.UpdateMCPGatewayKeyRequest',
      '3': '.agents.v1.UpdateMCPGatewayKeyResponse'
    },
    {
      '1': 'RevokeMCPGatewayKey',
      '2': '.agents.v1.RevokeMCPGatewayKeyRequest',
      '3': '.agents.v1.RevokeMCPGatewayKeyResponse'
    },
    {
      '1': 'ListMCPGatewayCalls',
      '2': '.agents.v1.ListMCPGatewayCallsRequest',
      '3': '.agents.v1.ListMCPGatewayCallsResponse'
    },
  ],
};

@$core.Deprecated('Use mCPGatewayServiceDescriptor instead')
const $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
    MCPGatewayServiceBase$messageJson = {
  '.agents.v1.ListMCPGatewayKeysRequest': ListMCPGatewayKeysRequest$json,
  '.agents.v1.ListMCPGatewayKeysResponse': ListMCPGatewayKeysResponse$json,
  '.agents.v1.MCPGatewayKey': MCPGatewayKey$json,
  '.agents.v1.MCPGatewayGrant': MCPGatewayGrant$json,
  '.google.protobuf.Timestamp': $0.Timestamp$json,
  '.agents.v1.CreateMCPGatewayKeyRequest': CreateMCPGatewayKeyRequest$json,
  '.agents.v1.CreateMCPGatewayKeyResponse': CreateMCPGatewayKeyResponse$json,
  '.agents.v1.UpdateMCPGatewayKeyRequest': UpdateMCPGatewayKeyRequest$json,
  '.agents.v1.UpdateMCPGatewayKeyResponse': UpdateMCPGatewayKeyResponse$json,
  '.agents.v1.RevokeMCPGatewayKeyRequest': RevokeMCPGatewayKeyRequest$json,
  '.agents.v1.RevokeMCPGatewayKeyResponse': RevokeMCPGatewayKeyResponse$json,
  '.agents.v1.ListMCPGatewayCallsRequest': ListMCPGatewayCallsRequest$json,
  '.agents.v1.ListMCPGatewayCallsResponse': ListMCPGatewayCallsResponse$json,
  '.agents.v1.MCPGatewayCall': MCPGatewayCall$json,
};

/// Descriptor for `MCPGatewayService`. Decode as a `google.protobuf.ServiceDescriptorProto`.
final $typed_data.Uint8List mCPGatewayServiceDescriptor = $convert.base64Decode(
    'ChFNQ1BHYXRld2F5U2VydmljZRJhChJMaXN0TUNQR2F0ZXdheUtleXMSJC5hZ2VudHMudjEuTG'
    'lzdE1DUEdhdGV3YXlLZXlzUmVxdWVzdBolLmFnZW50cy52MS5MaXN0TUNQR2F0ZXdheUtleXNS'
    'ZXNwb25zZRJkChNDcmVhdGVNQ1BHYXRld2F5S2V5EiUuYWdlbnRzLnYxLkNyZWF0ZU1DUEdhdG'
    'V3YXlLZXlSZXF1ZXN0GiYuYWdlbnRzLnYxLkNyZWF0ZU1DUEdhdGV3YXlLZXlSZXNwb25zZRJk'
    'ChNVcGRhdGVNQ1BHYXRld2F5S2V5EiUuYWdlbnRzLnYxLlVwZGF0ZU1DUEdhdGV3YXlLZXlSZX'
    'F1ZXN0GiYuYWdlbnRzLnYxLlVwZGF0ZU1DUEdhdGV3YXlLZXlSZXNwb25zZRJkChNSZXZva2VN'
    'Q1BHYXRld2F5S2V5EiUuYWdlbnRzLnYxLlJldm9rZU1DUEdhdGV3YXlLZXlSZXF1ZXN0GiYuYW'
    'dlbnRzLnYxLlJldm9rZU1DUEdhdGV3YXlLZXlSZXNwb25zZRJkChNMaXN0TUNQR2F0ZXdheUNh'
    'bGxzEiUuYWdlbnRzLnYxLkxpc3RNQ1BHYXRld2F5Q2FsbHNSZXF1ZXN0GiYuYWdlbnRzLnYxLk'
    'xpc3RNQ1BHYXRld2F5Q2FsbHNSZXNwb25zZQ==');
