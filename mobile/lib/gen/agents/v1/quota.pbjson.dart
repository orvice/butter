// This is a generated file - do not edit.
//
// Generated from agents/v1/quota.proto.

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

@$core.Deprecated('Use quotaResourceDescriptor instead')
const QuotaResource$json = {
  '1': 'QuotaResource',
  '2': [
    {'1': 'QUOTA_RESOURCE_UNSPECIFIED', '2': 0},
    {'1': 'QUOTA_RESOURCE_WORKSPACES_PER_USER', '2': 1},
    {'1': 'QUOTA_RESOURCE_AGENTS', '2': 2},
    {'1': 'QUOTA_RESOURCE_AUTOMATIONS', '2': 3},
    {'1': 'QUOTA_RESOURCE_SKILLS', '2': 4},
    {'1': 'QUOTA_RESOURCE_CONCURRENT_RUNS', '2': 5},
    {'1': 'QUOTA_RESOURCE_RUNS_PER_DAY', '2': 6},
    {'1': 'QUOTA_RESOURCE_STORAGE_BYTES', '2': 7},
  ],
};

/// Descriptor for `QuotaResource`. Decode as a `google.protobuf.EnumDescriptorProto`.
final $typed_data.Uint8List quotaResourceDescriptor = $convert.base64Decode(
    'Cg1RdW90YVJlc291cmNlEh4KGlFVT1RBX1JFU09VUkNFX1VOU1BFQ0lGSUVEEAASJgoiUVVPVE'
    'FfUkVTT1VSQ0VfV09SS1NQQUNFU19QRVJfVVNFUhABEhkKFVFVT1RBX1JFU09VUkNFX0FHRU5U'
    'UxACEh4KGlFVT1RBX1JFU09VUkNFX0FVVE9NQVRJT05TEAMSGQoVUVVPVEFfUkVTT1VSQ0VfU0'
    'tJTExTEAQSIgoeUVVPVEFfUkVTT1VSQ0VfQ09OQ1VSUkVOVF9SVU5TEAUSHwobUVVPVEFfUkVT'
    'T1VSQ0VfUlVOU19QRVJfREFZEAYSIAocUVVPVEFfUkVTT1VSQ0VfU1RPUkFHRV9CWVRFUxAH');

@$core.Deprecated('Use quotaLimitSourceDescriptor instead')
const QuotaLimitSource$json = {
  '1': 'QuotaLimitSource',
  '2': [
    {'1': 'QUOTA_LIMIT_SOURCE_UNSPECIFIED', '2': 0},
    {'1': 'QUOTA_LIMIT_SOURCE_GLOBAL', '2': 1},
    {'1': 'QUOTA_LIMIT_SOURCE_WORKSPACE', '2': 2},
  ],
};

/// Descriptor for `QuotaLimitSource`. Decode as a `google.protobuf.EnumDescriptorProto`.
final $typed_data.Uint8List quotaLimitSourceDescriptor = $convert.base64Decode(
    'ChBRdW90YUxpbWl0U291cmNlEiIKHlFVT1RBX0xJTUlUX1NPVVJDRV9VTlNQRUNJRklFRBAAEh'
    '0KGVFVT1RBX0xJTUlUX1NPVVJDRV9HTE9CQUwQARIgChxRVU9UQV9MSU1JVF9TT1VSQ0VfV09S'
    'S1NQQUNFEAI=');

@$core.Deprecated('Use quotaLimitDescriptor instead')
const QuotaLimit$json = {
  '1': 'QuotaLimit',
  '2': [
    {
      '1': 'resource',
      '3': 1,
      '4': 1,
      '5': 14,
      '6': '.agents.v1.QuotaResource',
      '10': 'resource'
    },
    {'1': 'max', '3': 2, '4': 1, '5': 3, '9': 0, '10': 'max'},
    {'1': 'unlimited', '3': 3, '4': 1, '5': 8, '9': 0, '10': 'unlimited'},
  ],
  '8': [
    {'1': 'limit'},
  ],
};

/// Descriptor for `QuotaLimit`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List quotaLimitDescriptor = $convert.base64Decode(
    'CgpRdW90YUxpbWl0EjQKCHJlc291cmNlGAEgASgOMhguYWdlbnRzLnYxLlF1b3RhUmVzb3VyY2'
    'VSCHJlc291cmNlEhIKA21heBgCIAEoA0gAUgNtYXgSHgoJdW5saW1pdGVkGAMgASgISABSCXVu'
    'bGltaXRlZEIHCgVsaW1pdA==');

@$core.Deprecated('Use quotaUsageDescriptor instead')
const QuotaUsage$json = {
  '1': 'QuotaUsage',
  '2': [
    {
      '1': 'limit',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.QuotaLimit',
      '10': 'limit'
    },
    {
      '1': 'source',
      '3': 2,
      '4': 1,
      '5': 14,
      '6': '.agents.v1.QuotaLimitSource',
      '10': 'source'
    },
    {'1': 'used', '3': 3, '4': 1, '5': 3, '10': 'used'},
    {'1': 'used_unknown', '3': 4, '4': 1, '5': 8, '10': 'usedUnknown'},
  ],
};

/// Descriptor for `QuotaUsage`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List quotaUsageDescriptor = $convert.base64Decode(
    'CgpRdW90YVVzYWdlEisKBWxpbWl0GAEgASgLMhUuYWdlbnRzLnYxLlF1b3RhTGltaXRSBWxpbW'
    'l0EjMKBnNvdXJjZRgCIAEoDjIbLmFnZW50cy52MS5RdW90YUxpbWl0U291cmNlUgZzb3VyY2US'
    'EgoEdXNlZBgDIAEoA1IEdXNlZBIhCgx1c2VkX3Vua25vd24YBCABKAhSC3VzZWRVbmtub3du');

@$core.Deprecated('Use quotaExceededDescriptor instead')
const QuotaExceeded$json = {
  '1': 'QuotaExceeded',
  '2': [
    {
      '1': 'resource',
      '3': 1,
      '4': 1,
      '5': 14,
      '6': '.agents.v1.QuotaResource',
      '10': 'resource'
    },
    {'1': 'used', '3': 2, '4': 1, '5': 3, '10': 'used'},
    {'1': 'max', '3': 3, '4': 1, '5': 3, '10': 'max'},
    {'1': 'requested', '3': 4, '4': 1, '5': 3, '10': 'requested'},
  ],
};

/// Descriptor for `QuotaExceeded`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List quotaExceededDescriptor = $convert.base64Decode(
    'Cg1RdW90YUV4Y2VlZGVkEjQKCHJlc291cmNlGAEgASgOMhguYWdlbnRzLnYxLlF1b3RhUmVzb3'
    'VyY2VSCHJlc291cmNlEhIKBHVzZWQYAiABKANSBHVzZWQSEAoDbWF4GAMgASgDUgNtYXgSHAoJ'
    'cmVxdWVzdGVkGAQgASgDUglyZXF1ZXN0ZWQ=');

@$core.Deprecated('Use getWorkspaceUsageRequestDescriptor instead')
const GetWorkspaceUsageRequest$json = {
  '1': 'GetWorkspaceUsageRequest',
};

/// Descriptor for `GetWorkspaceUsageRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getWorkspaceUsageRequestDescriptor =
    $convert.base64Decode('ChhHZXRXb3Jrc3BhY2VVc2FnZVJlcXVlc3Q=');

@$core.Deprecated('Use getWorkspaceUsageResponseDescriptor instead')
const GetWorkspaceUsageResponse$json = {
  '1': 'GetWorkspaceUsageResponse',
  '2': [
    {
      '1': 'usage',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.QuotaUsage',
      '10': 'usage'
    },
  ],
};

/// Descriptor for `GetWorkspaceUsageResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getWorkspaceUsageResponseDescriptor =
    $convert.base64Decode(
        'ChlHZXRXb3Jrc3BhY2VVc2FnZVJlc3BvbnNlEisKBXVzYWdlGAEgAygLMhUuYWdlbnRzLnYxLl'
        'F1b3RhVXNhZ2VSBXVzYWdl');

@$core.Deprecated('Use getWorkspaceStorageRequestDescriptor instead')
const GetWorkspaceStorageRequest$json = {
  '1': 'GetWorkspaceStorageRequest',
};

/// Descriptor for `GetWorkspaceStorageRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getWorkspaceStorageRequestDescriptor =
    $convert.base64Decode('ChpHZXRXb3Jrc3BhY2VTdG9yYWdlUmVxdWVzdA==');

@$core.Deprecated('Use getWorkspaceStorageResponseDescriptor instead')
const GetWorkspaceStorageResponse$json = {
  '1': 'GetWorkspaceStorageResponse',
  '2': [
    {
      '1': 'breakdown',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.StorageBreakdown',
      '10': 'breakdown'
    },
    {
      '1': 'sessions',
      '3': 2,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.SessionStorage',
      '10': 'sessions'
    },
    {
      '1': 'file_spaces',
      '3': 3,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.FileSpaceStorage',
      '10': 'fileSpaces'
    },
    {
      '1': 'skills',
      '3': 4,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.SkillStorage',
      '10': 'skills'
    },
  ],
};

/// Descriptor for `GetWorkspaceStorageResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getWorkspaceStorageResponseDescriptor = $convert.base64Decode(
    'ChtHZXRXb3Jrc3BhY2VTdG9yYWdlUmVzcG9uc2USOQoJYnJlYWtkb3duGAEgASgLMhsuYWdlbn'
    'RzLnYxLlN0b3JhZ2VCcmVha2Rvd25SCWJyZWFrZG93bhI1CghzZXNzaW9ucxgCIAMoCzIZLmFn'
    'ZW50cy52MS5TZXNzaW9uU3RvcmFnZVIIc2Vzc2lvbnMSPAoLZmlsZV9zcGFjZXMYAyADKAsyGy'
    '5hZ2VudHMudjEuRmlsZVNwYWNlU3RvcmFnZVIKZmlsZVNwYWNlcxIvCgZza2lsbHMYBCADKAsy'
    'Fy5hZ2VudHMudjEuU2tpbGxTdG9yYWdlUgZza2lsbHM=');

@$core.Deprecated('Use storageBreakdownDescriptor instead')
const StorageBreakdown$json = {
  '1': 'StorageBreakdown',
  '2': [
    {'1': 'agent_files', '3': 1, '4': 1, '5': 3, '10': 'agentFiles'},
    {
      '1': 'agent_file_versions',
      '3': 2,
      '4': 1,
      '5': 3,
      '10': 'agentFileVersions'
    },
    {'1': 'skills', '3': 3, '4': 1, '5': 3, '10': 'skills'},
    {'1': 'session_images', '3': 4, '4': 1, '5': 3, '10': 'sessionImages'},
  ],
};

/// Descriptor for `StorageBreakdown`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List storageBreakdownDescriptor = $convert.base64Decode(
    'ChBTdG9yYWdlQnJlYWtkb3duEh8KC2FnZW50X2ZpbGVzGAEgASgDUgphZ2VudEZpbGVzEi4KE2'
    'FnZW50X2ZpbGVfdmVyc2lvbnMYAiABKANSEWFnZW50RmlsZVZlcnNpb25zEhYKBnNraWxscxgD'
    'IAEoA1IGc2tpbGxzEiUKDnNlc3Npb25faW1hZ2VzGAQgASgDUg1zZXNzaW9uSW1hZ2Vz');

@$core.Deprecated('Use sessionStorageDescriptor instead')
const SessionStorage$json = {
  '1': 'SessionStorage',
  '2': [
    {'1': 'app_name', '3': 1, '4': 1, '5': 9, '10': 'appName'},
    {'1': 'user_id', '3': 2, '4': 1, '5': 9, '10': 'userId'},
    {'1': 'session_id', '3': 3, '4': 1, '5': 9, '10': 'sessionId'},
    {'1': 'title', '3': 4, '4': 1, '5': 9, '10': 'title'},
    {'1': 'bytes', '3': 5, '4': 1, '5': 3, '10': 'bytes'},
  ],
};

/// Descriptor for `SessionStorage`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List sessionStorageDescriptor = $convert.base64Decode(
    'Cg5TZXNzaW9uU3RvcmFnZRIZCghhcHBfbmFtZRgBIAEoCVIHYXBwTmFtZRIXCgd1c2VyX2lkGA'
    'IgASgJUgZ1c2VySWQSHQoKc2Vzc2lvbl9pZBgDIAEoCVIJc2Vzc2lvbklkEhQKBXRpdGxlGAQg'
    'ASgJUgV0aXRsZRIUCgVieXRlcxgFIAEoA1IFYnl0ZXM=');

@$core.Deprecated('Use fileSpaceStorageDescriptor instead')
const FileSpaceStorage$json = {
  '1': 'FileSpaceStorage',
  '2': [
    {'1': 'space_id', '3': 1, '4': 1, '5': 9, '10': 'spaceId'},
    {'1': 'name', '3': 2, '4': 1, '5': 9, '10': 'name'},
    {'1': 'bytes', '3': 3, '4': 1, '5': 3, '10': 'bytes'},
    {'1': 'version_bytes', '3': 4, '4': 1, '5': 3, '10': 'versionBytes'},
  ],
};

/// Descriptor for `FileSpaceStorage`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List fileSpaceStorageDescriptor = $convert.base64Decode(
    'ChBGaWxlU3BhY2VTdG9yYWdlEhkKCHNwYWNlX2lkGAEgASgJUgdzcGFjZUlkEhIKBG5hbWUYAi'
    'ABKAlSBG5hbWUSFAoFYnl0ZXMYAyABKANSBWJ5dGVzEiMKDXZlcnNpb25fYnl0ZXMYBCABKANS'
    'DHZlcnNpb25CeXRlcw==');

@$core.Deprecated('Use skillStorageDescriptor instead')
const SkillStorage$json = {
  '1': 'SkillStorage',
  '2': [
    {'1': 'name', '3': 1, '4': 1, '5': 9, '10': 'name'},
    {'1': 'bytes', '3': 2, '4': 1, '5': 3, '10': 'bytes'},
  ],
};

/// Descriptor for `SkillStorage`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List skillStorageDescriptor = $convert.base64Decode(
    'CgxTa2lsbFN0b3JhZ2USEgoEbmFtZRgBIAEoCVIEbmFtZRIUCgVieXRlcxgCIAEoA1IFYnl0ZX'
    'M=');

@$core.Deprecated('Use getMyUsageRequestDescriptor instead')
const GetMyUsageRequest$json = {
  '1': 'GetMyUsageRequest',
};

/// Descriptor for `GetMyUsageRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getMyUsageRequestDescriptor =
    $convert.base64Decode('ChFHZXRNeVVzYWdlUmVxdWVzdA==');

@$core.Deprecated('Use getMyUsageResponseDescriptor instead')
const GetMyUsageResponse$json = {
  '1': 'GetMyUsageResponse',
  '2': [
    {
      '1': 'usage',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.QuotaUsage',
      '10': 'usage'
    },
  ],
};

/// Descriptor for `GetMyUsageResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getMyUsageResponseDescriptor = $convert.base64Decode(
    'ChJHZXRNeVVzYWdlUmVzcG9uc2USKwoFdXNhZ2UYASADKAsyFS5hZ2VudHMudjEuUXVvdGFVc2'
    'FnZVIFdXNhZ2U=');

@$core.Deprecated('Use getQuotaLimitsRequestDescriptor instead')
const GetQuotaLimitsRequest$json = {
  '1': 'GetQuotaLimitsRequest',
};

/// Descriptor for `GetQuotaLimitsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getQuotaLimitsRequestDescriptor =
    $convert.base64Decode('ChVHZXRRdW90YUxpbWl0c1JlcXVlc3Q=');

@$core.Deprecated('Use getQuotaLimitsResponseDescriptor instead')
const GetQuotaLimitsResponse$json = {
  '1': 'GetQuotaLimitsResponse',
  '2': [
    {
      '1': 'limits',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.QuotaLimit',
      '10': 'limits'
    },
  ],
};

/// Descriptor for `GetQuotaLimitsResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getQuotaLimitsResponseDescriptor =
    $convert.base64Decode(
        'ChZHZXRRdW90YUxpbWl0c1Jlc3BvbnNlEi0KBmxpbWl0cxgBIAMoCzIVLmFnZW50cy52MS5RdW'
        '90YUxpbWl0UgZsaW1pdHM=');

@$core.Deprecated('Use updateQuotaLimitsRequestDescriptor instead')
const UpdateQuotaLimitsRequest$json = {
  '1': 'UpdateQuotaLimitsRequest',
  '2': [
    {
      '1': 'limits',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.QuotaLimit',
      '8': {},
      '10': 'limits'
    },
  ],
};

/// Descriptor for `UpdateQuotaLimitsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List updateQuotaLimitsRequestDescriptor =
    $convert.base64Decode(
        'ChhVcGRhdGVRdW90YUxpbWl0c1JlcXVlc3QSNwoGbGltaXRzGAEgAygLMhUuYWdlbnRzLnYxLl'
        'F1b3RhTGltaXRCCPpCBZIBAggBUgZsaW1pdHM=');

@$core.Deprecated('Use updateQuotaLimitsResponseDescriptor instead')
const UpdateQuotaLimitsResponse$json = {
  '1': 'UpdateQuotaLimitsResponse',
  '2': [
    {
      '1': 'limits',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.QuotaLimit',
      '10': 'limits'
    },
  ],
};

/// Descriptor for `UpdateQuotaLimitsResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List updateQuotaLimitsResponseDescriptor =
    $convert.base64Decode(
        'ChlVcGRhdGVRdW90YUxpbWl0c1Jlc3BvbnNlEi0KBmxpbWl0cxgBIAMoCzIVLmFnZW50cy52MS'
        '5RdW90YUxpbWl0UgZsaW1pdHM=');

@$core.Deprecated('Use updateWorkspaceQuotaLimitsRequestDescriptor instead')
const UpdateWorkspaceQuotaLimitsRequest$json = {
  '1': 'UpdateWorkspaceQuotaLimitsRequest',
  '2': [
    {'1': 'workspace_id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'workspaceId'},
    {
      '1': 'limits',
      '3': 2,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.QuotaLimit',
      '10': 'limits'
    },
    {
      '1': 'follow_global',
      '3': 3,
      '4': 3,
      '5': 14,
      '6': '.agents.v1.QuotaResource',
      '10': 'followGlobal'
    },
  ],
};

/// Descriptor for `UpdateWorkspaceQuotaLimitsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List updateWorkspaceQuotaLimitsRequestDescriptor =
    $convert.base64Decode(
        'CiFVcGRhdGVXb3Jrc3BhY2VRdW90YUxpbWl0c1JlcXVlc3QSKgoMd29ya3NwYWNlX2lkGAEgAS'
        'gJQgf6QgRyAhABUgt3b3Jrc3BhY2VJZBItCgZsaW1pdHMYAiADKAsyFS5hZ2VudHMudjEuUXVv'
        'dGFMaW1pdFIGbGltaXRzEj0KDWZvbGxvd19nbG9iYWwYAyADKA4yGC5hZ2VudHMudjEuUXVvdG'
        'FSZXNvdXJjZVIMZm9sbG93R2xvYmFs');

@$core.Deprecated('Use updateWorkspaceQuotaLimitsResponseDescriptor instead')
const UpdateWorkspaceQuotaLimitsResponse$json = {
  '1': 'UpdateWorkspaceQuotaLimitsResponse',
  '2': [
    {
      '1': 'workspace',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.WorkspaceUsage',
      '10': 'workspace'
    },
  ],
};

/// Descriptor for `UpdateWorkspaceQuotaLimitsResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List updateWorkspaceQuotaLimitsResponseDescriptor =
    $convert.base64Decode(
        'CiJVcGRhdGVXb3Jrc3BhY2VRdW90YUxpbWl0c1Jlc3BvbnNlEjcKCXdvcmtzcGFjZRgBIAEoCz'
        'IZLmFnZW50cy52MS5Xb3Jrc3BhY2VVc2FnZVIJd29ya3NwYWNl');

@$core.Deprecated('Use workspaceUsageDescriptor instead')
const WorkspaceUsage$json = {
  '1': 'WorkspaceUsage',
  '2': [
    {'1': 'workspace_id', '3': 1, '4': 1, '5': 9, '10': 'workspaceId'},
    {'1': 'workspace_name', '3': 2, '4': 1, '5': 9, '10': 'workspaceName'},
    {'1': 'workspace_slug', '3': 3, '4': 1, '5': 9, '10': 'workspaceSlug'},
    {
      '1': 'usage',
      '3': 4,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.QuotaUsage',
      '10': 'usage'
    },
  ],
};

/// Descriptor for `WorkspaceUsage`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List workspaceUsageDescriptor = $convert.base64Decode(
    'Cg5Xb3Jrc3BhY2VVc2FnZRIhCgx3b3Jrc3BhY2VfaWQYASABKAlSC3dvcmtzcGFjZUlkEiUKDn'
    'dvcmtzcGFjZV9uYW1lGAIgASgJUg13b3Jrc3BhY2VOYW1lEiUKDndvcmtzcGFjZV9zbHVnGAMg'
    'ASgJUg13b3Jrc3BhY2VTbHVnEisKBXVzYWdlGAQgAygLMhUuYWdlbnRzLnYxLlF1b3RhVXNhZ2'
    'VSBXVzYWdl');

@$core.Deprecated('Use listWorkspaceUsageRequestDescriptor instead')
const ListWorkspaceUsageRequest$json = {
  '1': 'ListWorkspaceUsageRequest',
  '2': [
    {'1': 'page_size', '3': 1, '4': 1, '5': 5, '10': 'pageSize'},
    {'1': 'page_token', '3': 2, '4': 1, '5': 9, '10': 'pageToken'},
    {
      '1': 'proposed_limits',
      '3': 3,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.QuotaLimit',
      '10': 'proposedLimits'
    },
  ],
};

/// Descriptor for `ListWorkspaceUsageRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listWorkspaceUsageRequestDescriptor = $convert.base64Decode(
    'ChlMaXN0V29ya3NwYWNlVXNhZ2VSZXF1ZXN0EhsKCXBhZ2Vfc2l6ZRgBIAEoBVIIcGFnZVNpem'
    'USHQoKcGFnZV90b2tlbhgCIAEoCVIJcGFnZVRva2VuEj4KD3Byb3Bvc2VkX2xpbWl0cxgDIAMo'
    'CzIVLmFnZW50cy52MS5RdW90YUxpbWl0Ug5wcm9wb3NlZExpbWl0cw==');

@$core.Deprecated('Use listWorkspaceUsageResponseDescriptor instead')
const ListWorkspaceUsageResponse$json = {
  '1': 'ListWorkspaceUsageResponse',
  '2': [
    {
      '1': 'workspaces',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.WorkspaceUsage',
      '10': 'workspaces'
    },
    {'1': 'next_page_token', '3': 2, '4': 1, '5': 9, '10': 'nextPageToken'},
  ],
};

/// Descriptor for `ListWorkspaceUsageResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listWorkspaceUsageResponseDescriptor =
    $convert.base64Decode(
        'ChpMaXN0V29ya3NwYWNlVXNhZ2VSZXNwb25zZRI5Cgp3b3Jrc3BhY2VzGAEgAygLMhkuYWdlbn'
        'RzLnYxLldvcmtzcGFjZVVzYWdlUgp3b3Jrc3BhY2VzEiYKD25leHRfcGFnZV90b2tlbhgCIAEo'
        'CVINbmV4dFBhZ2VUb2tlbg==');

const $core.Map<$core.String, $core.dynamic> QuotaServiceBase$json = {
  '1': 'QuotaService',
  '2': [
    {
      '1': 'GetWorkspaceUsage',
      '2': '.agents.v1.GetWorkspaceUsageRequest',
      '3': '.agents.v1.GetWorkspaceUsageResponse'
    },
    {
      '1': 'GetWorkspaceStorage',
      '2': '.agents.v1.GetWorkspaceStorageRequest',
      '3': '.agents.v1.GetWorkspaceStorageResponse'
    },
    {
      '1': 'GetMyUsage',
      '2': '.agents.v1.GetMyUsageRequest',
      '3': '.agents.v1.GetMyUsageResponse'
    },
  ],
};

@$core.Deprecated('Use quotaServiceDescriptor instead')
const $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
    QuotaServiceBase$messageJson = {
  '.agents.v1.GetWorkspaceUsageRequest': GetWorkspaceUsageRequest$json,
  '.agents.v1.GetWorkspaceUsageResponse': GetWorkspaceUsageResponse$json,
  '.agents.v1.QuotaUsage': QuotaUsage$json,
  '.agents.v1.QuotaLimit': QuotaLimit$json,
  '.agents.v1.GetWorkspaceStorageRequest': GetWorkspaceStorageRequest$json,
  '.agents.v1.GetWorkspaceStorageResponse': GetWorkspaceStorageResponse$json,
  '.agents.v1.StorageBreakdown': StorageBreakdown$json,
  '.agents.v1.SessionStorage': SessionStorage$json,
  '.agents.v1.FileSpaceStorage': FileSpaceStorage$json,
  '.agents.v1.SkillStorage': SkillStorage$json,
  '.agents.v1.GetMyUsageRequest': GetMyUsageRequest$json,
  '.agents.v1.GetMyUsageResponse': GetMyUsageResponse$json,
};

/// Descriptor for `QuotaService`. Decode as a `google.protobuf.ServiceDescriptorProto`.
final $typed_data.Uint8List quotaServiceDescriptor = $convert.base64Decode(
    'CgxRdW90YVNlcnZpY2USXgoRR2V0V29ya3NwYWNlVXNhZ2USIy5hZ2VudHMudjEuR2V0V29ya3'
    'NwYWNlVXNhZ2VSZXF1ZXN0GiQuYWdlbnRzLnYxLkdldFdvcmtzcGFjZVVzYWdlUmVzcG9uc2US'
    'ZAoTR2V0V29ya3NwYWNlU3RvcmFnZRIlLmFnZW50cy52MS5HZXRXb3Jrc3BhY2VTdG9yYWdlUm'
    'VxdWVzdBomLmFnZW50cy52MS5HZXRXb3Jrc3BhY2VTdG9yYWdlUmVzcG9uc2USSQoKR2V0TXlV'
    'c2FnZRIcLmFnZW50cy52MS5HZXRNeVVzYWdlUmVxdWVzdBodLmFnZW50cy52MS5HZXRNeVVzYW'
    'dlUmVzcG9uc2U=');

const $core.Map<$core.String, $core.dynamic> QuotaAdminServiceBase$json = {
  '1': 'QuotaAdminService',
  '2': [
    {
      '1': 'GetQuotaLimits',
      '2': '.agents.v1.GetQuotaLimitsRequest',
      '3': '.agents.v1.GetQuotaLimitsResponse'
    },
    {
      '1': 'UpdateQuotaLimits',
      '2': '.agents.v1.UpdateQuotaLimitsRequest',
      '3': '.agents.v1.UpdateQuotaLimitsResponse'
    },
    {
      '1': 'UpdateWorkspaceQuotaLimits',
      '2': '.agents.v1.UpdateWorkspaceQuotaLimitsRequest',
      '3': '.agents.v1.UpdateWorkspaceQuotaLimitsResponse'
    },
    {
      '1': 'ListWorkspaceUsage',
      '2': '.agents.v1.ListWorkspaceUsageRequest',
      '3': '.agents.v1.ListWorkspaceUsageResponse'
    },
  ],
};

@$core.Deprecated('Use quotaAdminServiceDescriptor instead')
const $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
    QuotaAdminServiceBase$messageJson = {
  '.agents.v1.GetQuotaLimitsRequest': GetQuotaLimitsRequest$json,
  '.agents.v1.GetQuotaLimitsResponse': GetQuotaLimitsResponse$json,
  '.agents.v1.QuotaLimit': QuotaLimit$json,
  '.agents.v1.UpdateQuotaLimitsRequest': UpdateQuotaLimitsRequest$json,
  '.agents.v1.UpdateQuotaLimitsResponse': UpdateQuotaLimitsResponse$json,
  '.agents.v1.UpdateWorkspaceQuotaLimitsRequest':
      UpdateWorkspaceQuotaLimitsRequest$json,
  '.agents.v1.UpdateWorkspaceQuotaLimitsResponse':
      UpdateWorkspaceQuotaLimitsResponse$json,
  '.agents.v1.WorkspaceUsage': WorkspaceUsage$json,
  '.agents.v1.QuotaUsage': QuotaUsage$json,
  '.agents.v1.ListWorkspaceUsageRequest': ListWorkspaceUsageRequest$json,
  '.agents.v1.ListWorkspaceUsageResponse': ListWorkspaceUsageResponse$json,
};

/// Descriptor for `QuotaAdminService`. Decode as a `google.protobuf.ServiceDescriptorProto`.
final $typed_data.Uint8List quotaAdminServiceDescriptor = $convert.base64Decode(
    'ChFRdW90YUFkbWluU2VydmljZRJVCg5HZXRRdW90YUxpbWl0cxIgLmFnZW50cy52MS5HZXRRdW'
    '90YUxpbWl0c1JlcXVlc3QaIS5hZ2VudHMudjEuR2V0UXVvdGFMaW1pdHNSZXNwb25zZRJeChFV'
    'cGRhdGVRdW90YUxpbWl0cxIjLmFnZW50cy52MS5VcGRhdGVRdW90YUxpbWl0c1JlcXVlc3QaJC'
    '5hZ2VudHMudjEuVXBkYXRlUXVvdGFMaW1pdHNSZXNwb25zZRJ5ChpVcGRhdGVXb3Jrc3BhY2VR'
    'dW90YUxpbWl0cxIsLmFnZW50cy52MS5VcGRhdGVXb3Jrc3BhY2VRdW90YUxpbWl0c1JlcXVlc3'
    'QaLS5hZ2VudHMudjEuVXBkYXRlV29ya3NwYWNlUXVvdGFMaW1pdHNSZXNwb25zZRJhChJMaXN0'
    'V29ya3NwYWNlVXNhZ2USJC5hZ2VudHMudjEuTGlzdFdvcmtzcGFjZVVzYWdlUmVxdWVzdBolLm'
    'FnZW50cy52MS5MaXN0V29ya3NwYWNlVXNhZ2VSZXNwb25zZQ==');
