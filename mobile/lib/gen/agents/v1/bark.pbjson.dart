// This is a generated file - do not edit.
//
// Generated from agents/v1/bark.proto.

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

@$core.Deprecated('Use barkCredentialStateDescriptor instead')
const BarkCredentialState$json = {
  '1': 'BarkCredentialState',
  '2': [
    {'1': 'BARK_CREDENTIAL_STATE_UNSPECIFIED', '2': 0},
    {'1': 'BARK_CREDENTIAL_STATE_MISSING', '2': 1},
    {'1': 'BARK_CREDENTIAL_STATE_SET', '2': 2},
  ],
};

/// Descriptor for `BarkCredentialState`. Decode as a `google.protobuf.EnumDescriptorProto`.
final $typed_data.Uint8List barkCredentialStateDescriptor = $convert.base64Decode(
    'ChNCYXJrQ3JlZGVudGlhbFN0YXRlEiUKIUJBUktfQ1JFREVOVElBTF9TVEFURV9VTlNQRUNJRk'
    'lFRBAAEiEKHUJBUktfQ1JFREVOVElBTF9TVEFURV9NSVNTSU5HEAESHQoZQkFSS19DUkVERU5U'
    'SUFMX1NUQVRFX1NFVBAC');

@$core.Deprecated('Use barkDestinationDescriptor instead')
const BarkDestination$json = {
  '1': 'BarkDestination',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '10': 'id'},
    {'1': 'key', '3': 2, '4': 1, '5': 9, '8': {}, '10': 'key'},
    {'1': 'name', '3': 3, '4': 1, '5': 9, '10': 'name'},
    {'1': 'server_url', '3': 4, '4': 1, '5': 9, '10': 'serverUrl'},
    {'1': 'outbound_enabled', '3': 5, '4': 1, '5': 8, '10': 'outboundEnabled'},
    {'1': 'group', '3': 6, '4': 1, '5': 9, '10': 'group'},
    {'1': 'level', '3': 7, '4': 1, '5': 9, '10': 'level'},
    {'1': 'sound', '3': 8, '4': 1, '5': 9, '10': 'sound'},
    {'1': 'icon', '3': 9, '4': 1, '5': 9, '10': 'icon'},
    {'1': 'url', '3': 10, '4': 1, '5': 9, '10': 'url'},
    {
      '1': 'credential_state',
      '3': 11,
      '4': 1,
      '5': 14,
      '6': '.agents.v1.BarkCredentialState',
      '10': 'credentialState'
    },
    {
      '1': 'credential_updated_at',
      '3': 12,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'credentialUpdatedAt'
    },
    {
      '1': 'created_at',
      '3': 13,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'createdAt'
    },
    {
      '1': 'updated_at',
      '3': 14,
      '4': 1,
      '5': 11,
      '6': '.google.protobuf.Timestamp',
      '10': 'updatedAt'
    },
    {
      '1': 'metadata',
      '3': 15,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.BarkDestination.MetadataEntry',
      '10': 'metadata'
    },
    {'1': 'workspace_id', '3': 100, '4': 1, '5': 9, '10': 'workspaceId'},
  ],
  '3': [BarkDestination_MetadataEntry$json],
};

@$core.Deprecated('Use barkDestinationDescriptor instead')
const BarkDestination_MetadataEntry$json = {
  '1': 'MetadataEntry',
  '2': [
    {'1': 'key', '3': 1, '4': 1, '5': 9, '10': 'key'},
    {'1': 'value', '3': 2, '4': 1, '5': 9, '10': 'value'},
  ],
  '7': {'7': true},
};

/// Descriptor for `BarkDestination`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List barkDestinationDescriptor = $convert.base64Decode(
    'Cg9CYXJrRGVzdGluYXRpb24SDgoCaWQYASABKAlSAmlkEhkKA2tleRgCIAEoCUIH+kIEcgIQAV'
    'IDa2V5EhIKBG5hbWUYAyABKAlSBG5hbWUSHQoKc2VydmVyX3VybBgEIAEoCVIJc2VydmVyVXJs'
    'EikKEG91dGJvdW5kX2VuYWJsZWQYBSABKAhSD291dGJvdW5kRW5hYmxlZBIUCgVncm91cBgGIA'
    'EoCVIFZ3JvdXASFAoFbGV2ZWwYByABKAlSBWxldmVsEhQKBXNvdW5kGAggASgJUgVzb3VuZBIS'
    'CgRpY29uGAkgASgJUgRpY29uEhAKA3VybBgKIAEoCVIDdXJsEkkKEGNyZWRlbnRpYWxfc3RhdG'
    'UYCyABKA4yHi5hZ2VudHMudjEuQmFya0NyZWRlbnRpYWxTdGF0ZVIPY3JlZGVudGlhbFN0YXRl'
    'Ek4KFWNyZWRlbnRpYWxfdXBkYXRlZF9hdBgMIAEoCzIaLmdvb2dsZS5wcm90b2J1Zi5UaW1lc3'
    'RhbXBSE2NyZWRlbnRpYWxVcGRhdGVkQXQSOQoKY3JlYXRlZF9hdBgNIAEoCzIaLmdvb2dsZS5w'
    'cm90b2J1Zi5UaW1lc3RhbXBSCWNyZWF0ZWRBdBI5Cgp1cGRhdGVkX2F0GA4gASgLMhouZ29vZ2'
    'xlLnByb3RvYnVmLlRpbWVzdGFtcFIJdXBkYXRlZEF0EkQKCG1ldGFkYXRhGA8gAygLMiguYWdl'
    'bnRzLnYxLkJhcmtEZXN0aW5hdGlvbi5NZXRhZGF0YUVudHJ5UghtZXRhZGF0YRIhCgx3b3Jrc3'
    'BhY2VfaWQYZCABKAlSC3dvcmtzcGFjZUlkGjsKDU1ldGFkYXRhRW50cnkSEAoDa2V5GAEgASgJ'
    'UgNrZXkSFAoFdmFsdWUYAiABKAlSBXZhbHVlOgI4AQ==');

@$core.Deprecated('Use listBarkDestinationsRequestDescriptor instead')
const ListBarkDestinationsRequest$json = {
  '1': 'ListBarkDestinationsRequest',
};

/// Descriptor for `ListBarkDestinationsRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listBarkDestinationsRequestDescriptor =
    $convert.base64Decode('ChtMaXN0QmFya0Rlc3RpbmF0aW9uc1JlcXVlc3Q=');

@$core.Deprecated('Use listBarkDestinationsResponseDescriptor instead')
const ListBarkDestinationsResponse$json = {
  '1': 'ListBarkDestinationsResponse',
  '2': [
    {
      '1': 'destinations',
      '3': 1,
      '4': 3,
      '5': 11,
      '6': '.agents.v1.BarkDestination',
      '10': 'destinations'
    },
  ],
};

/// Descriptor for `ListBarkDestinationsResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List listBarkDestinationsResponseDescriptor =
    $convert.base64Decode(
        'ChxMaXN0QmFya0Rlc3RpbmF0aW9uc1Jlc3BvbnNlEj4KDGRlc3RpbmF0aW9ucxgBIAMoCzIaLm'
        'FnZW50cy52MS5CYXJrRGVzdGluYXRpb25SDGRlc3RpbmF0aW9ucw==');

@$core.Deprecated('Use getBarkDestinationRequestDescriptor instead')
const GetBarkDestinationRequest$json = {
  '1': 'GetBarkDestinationRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'id'},
  ],
};

/// Descriptor for `GetBarkDestinationRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getBarkDestinationRequestDescriptor =
    $convert.base64Decode(
        'ChlHZXRCYXJrRGVzdGluYXRpb25SZXF1ZXN0EhcKAmlkGAEgASgJQgf6QgRyAhABUgJpZA==');

@$core.Deprecated('Use getBarkDestinationResponseDescriptor instead')
const GetBarkDestinationResponse$json = {
  '1': 'GetBarkDestinationResponse',
  '2': [
    {
      '1': 'destination',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.BarkDestination',
      '10': 'destination'
    },
  ],
};

/// Descriptor for `GetBarkDestinationResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List getBarkDestinationResponseDescriptor =
    $convert.base64Decode(
        'ChpHZXRCYXJrRGVzdGluYXRpb25SZXNwb25zZRI8CgtkZXN0aW5hdGlvbhgBIAEoCzIaLmFnZW'
        '50cy52MS5CYXJrRGVzdGluYXRpb25SC2Rlc3RpbmF0aW9u');

@$core.Deprecated('Use createBarkDestinationRequestDescriptor instead')
const CreateBarkDestinationRequest$json = {
  '1': 'CreateBarkDestinationRequest',
  '2': [
    {
      '1': 'destination',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.BarkDestination',
      '10': 'destination'
    },
    {'1': 'device_key', '3': 2, '4': 1, '5': 9, '10': 'deviceKey'},
  ],
};

/// Descriptor for `CreateBarkDestinationRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List createBarkDestinationRequestDescriptor =
    $convert.base64Decode(
        'ChxDcmVhdGVCYXJrRGVzdGluYXRpb25SZXF1ZXN0EjwKC2Rlc3RpbmF0aW9uGAEgASgLMhouYW'
        'dlbnRzLnYxLkJhcmtEZXN0aW5hdGlvblILZGVzdGluYXRpb24SHQoKZGV2aWNlX2tleRgCIAEo'
        'CVIJZGV2aWNlS2V5');

@$core.Deprecated('Use createBarkDestinationResponseDescriptor instead')
const CreateBarkDestinationResponse$json = {
  '1': 'CreateBarkDestinationResponse',
  '2': [
    {
      '1': 'destination',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.BarkDestination',
      '10': 'destination'
    },
  ],
};

/// Descriptor for `CreateBarkDestinationResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List createBarkDestinationResponseDescriptor =
    $convert.base64Decode(
        'Ch1DcmVhdGVCYXJrRGVzdGluYXRpb25SZXNwb25zZRI8CgtkZXN0aW5hdGlvbhgBIAEoCzIaLm'
        'FnZW50cy52MS5CYXJrRGVzdGluYXRpb25SC2Rlc3RpbmF0aW9u');

@$core.Deprecated('Use updateBarkDestinationRequestDescriptor instead')
const UpdateBarkDestinationRequest$json = {
  '1': 'UpdateBarkDestinationRequest',
  '2': [
    {
      '1': 'destination',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.BarkDestination',
      '10': 'destination'
    },
  ],
};

/// Descriptor for `UpdateBarkDestinationRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List updateBarkDestinationRequestDescriptor =
    $convert.base64Decode(
        'ChxVcGRhdGVCYXJrRGVzdGluYXRpb25SZXF1ZXN0EjwKC2Rlc3RpbmF0aW9uGAEgASgLMhouYW'
        'dlbnRzLnYxLkJhcmtEZXN0aW5hdGlvblILZGVzdGluYXRpb24=');

@$core.Deprecated('Use updateBarkDestinationResponseDescriptor instead')
const UpdateBarkDestinationResponse$json = {
  '1': 'UpdateBarkDestinationResponse',
  '2': [
    {
      '1': 'destination',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.BarkDestination',
      '10': 'destination'
    },
  ],
};

/// Descriptor for `UpdateBarkDestinationResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List updateBarkDestinationResponseDescriptor =
    $convert.base64Decode(
        'Ch1VcGRhdGVCYXJrRGVzdGluYXRpb25SZXNwb25zZRI8CgtkZXN0aW5hdGlvbhgBIAEoCzIaLm'
        'FnZW50cy52MS5CYXJrRGVzdGluYXRpb25SC2Rlc3RpbmF0aW9u');

@$core.Deprecated('Use deleteBarkDestinationRequestDescriptor instead')
const DeleteBarkDestinationRequest$json = {
  '1': 'DeleteBarkDestinationRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'id'},
  ],
};

/// Descriptor for `DeleteBarkDestinationRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List deleteBarkDestinationRequestDescriptor =
    $convert.base64Decode(
        'ChxEZWxldGVCYXJrRGVzdGluYXRpb25SZXF1ZXN0EhcKAmlkGAEgASgJQgf6QgRyAhABUgJpZA'
        '==');

@$core.Deprecated('Use deleteBarkDestinationResponseDescriptor instead')
const DeleteBarkDestinationResponse$json = {
  '1': 'DeleteBarkDestinationResponse',
};

/// Descriptor for `DeleteBarkDestinationResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List deleteBarkDestinationResponseDescriptor =
    $convert.base64Decode('Ch1EZWxldGVCYXJrRGVzdGluYXRpb25SZXNwb25zZQ==');

@$core
    .Deprecated('Use rotateBarkDestinationCredentialRequestDescriptor instead')
const RotateBarkDestinationCredentialRequest$json = {
  '1': 'RotateBarkDestinationCredentialRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'id'},
    {'1': 'device_key', '3': 2, '4': 1, '5': 9, '10': 'deviceKey'},
  ],
};

/// Descriptor for `RotateBarkDestinationCredentialRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List rotateBarkDestinationCredentialRequestDescriptor =
    $convert.base64Decode(
        'CiZSb3RhdGVCYXJrRGVzdGluYXRpb25DcmVkZW50aWFsUmVxdWVzdBIXCgJpZBgBIAEoCUIH+k'
        'IEcgIQAVICaWQSHQoKZGV2aWNlX2tleRgCIAEoCVIJZGV2aWNlS2V5');

@$core
    .Deprecated('Use rotateBarkDestinationCredentialResponseDescriptor instead')
const RotateBarkDestinationCredentialResponse$json = {
  '1': 'RotateBarkDestinationCredentialResponse',
  '2': [
    {
      '1': 'destination',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.BarkDestination',
      '10': 'destination'
    },
  ],
};

/// Descriptor for `RotateBarkDestinationCredentialResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List rotateBarkDestinationCredentialResponseDescriptor =
    $convert.base64Decode(
        'CidSb3RhdGVCYXJrRGVzdGluYXRpb25DcmVkZW50aWFsUmVzcG9uc2USPAoLZGVzdGluYXRpb2'
        '4YASABKAsyGi5hZ2VudHMudjEuQmFya0Rlc3RpbmF0aW9uUgtkZXN0aW5hdGlvbg==');

@$core.Deprecated('Use sendBarkTestMessageRequestDescriptor instead')
const SendBarkTestMessageRequest$json = {
  '1': 'SendBarkTestMessageRequest',
  '2': [
    {'1': 'id', '3': 1, '4': 1, '5': 9, '8': {}, '10': 'id'},
    {'1': 'text', '3': 2, '4': 1, '5': 9, '10': 'text'},
  ],
};

/// Descriptor for `SendBarkTestMessageRequest`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List sendBarkTestMessageRequestDescriptor =
    $convert.base64Decode(
        'ChpTZW5kQmFya1Rlc3RNZXNzYWdlUmVxdWVzdBIXCgJpZBgBIAEoCUIH+kIEcgIQAVICaWQSEg'
        'oEdGV4dBgCIAEoCVIEdGV4dA==');

@$core.Deprecated('Use sendBarkTestMessageResponseDescriptor instead')
const SendBarkTestMessageResponse$json = {
  '1': 'SendBarkTestMessageResponse',
  '2': [
    {
      '1': 'destination',
      '3': 1,
      '4': 1,
      '5': 11,
      '6': '.agents.v1.BarkDestination',
      '10': 'destination'
    },
  ],
};

/// Descriptor for `SendBarkTestMessageResponse`. Decode as a `google.protobuf.DescriptorProto`.
final $typed_data.Uint8List sendBarkTestMessageResponseDescriptor =
    $convert.base64Decode(
        'ChtTZW5kQmFya1Rlc3RNZXNzYWdlUmVzcG9uc2USPAoLZGVzdGluYXRpb24YASABKAsyGi5hZ2'
        'VudHMudjEuQmFya0Rlc3RpbmF0aW9uUgtkZXN0aW5hdGlvbg==');

const $core.Map<$core.String, $core.dynamic> BarkDestinationServiceBase$json = {
  '1': 'BarkDestinationService',
  '2': [
    {
      '1': 'ListBarkDestinations',
      '2': '.agents.v1.ListBarkDestinationsRequest',
      '3': '.agents.v1.ListBarkDestinationsResponse'
    },
    {
      '1': 'GetBarkDestination',
      '2': '.agents.v1.GetBarkDestinationRequest',
      '3': '.agents.v1.GetBarkDestinationResponse'
    },
    {
      '1': 'CreateBarkDestination',
      '2': '.agents.v1.CreateBarkDestinationRequest',
      '3': '.agents.v1.CreateBarkDestinationResponse'
    },
    {
      '1': 'UpdateBarkDestination',
      '2': '.agents.v1.UpdateBarkDestinationRequest',
      '3': '.agents.v1.UpdateBarkDestinationResponse'
    },
    {
      '1': 'DeleteBarkDestination',
      '2': '.agents.v1.DeleteBarkDestinationRequest',
      '3': '.agents.v1.DeleteBarkDestinationResponse'
    },
    {
      '1': 'RotateBarkDestinationCredential',
      '2': '.agents.v1.RotateBarkDestinationCredentialRequest',
      '3': '.agents.v1.RotateBarkDestinationCredentialResponse'
    },
    {
      '1': 'SendBarkTestMessage',
      '2': '.agents.v1.SendBarkTestMessageRequest',
      '3': '.agents.v1.SendBarkTestMessageResponse'
    },
  ],
};

@$core.Deprecated('Use barkDestinationServiceDescriptor instead')
const $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
    BarkDestinationServiceBase$messageJson = {
  '.agents.v1.ListBarkDestinationsRequest': ListBarkDestinationsRequest$json,
  '.agents.v1.ListBarkDestinationsResponse': ListBarkDestinationsResponse$json,
  '.agents.v1.BarkDestination': BarkDestination$json,
  '.google.protobuf.Timestamp': $0.Timestamp$json,
  '.agents.v1.BarkDestination.MetadataEntry':
      BarkDestination_MetadataEntry$json,
  '.agents.v1.GetBarkDestinationRequest': GetBarkDestinationRequest$json,
  '.agents.v1.GetBarkDestinationResponse': GetBarkDestinationResponse$json,
  '.agents.v1.CreateBarkDestinationRequest': CreateBarkDestinationRequest$json,
  '.agents.v1.CreateBarkDestinationResponse':
      CreateBarkDestinationResponse$json,
  '.agents.v1.UpdateBarkDestinationRequest': UpdateBarkDestinationRequest$json,
  '.agents.v1.UpdateBarkDestinationResponse':
      UpdateBarkDestinationResponse$json,
  '.agents.v1.DeleteBarkDestinationRequest': DeleteBarkDestinationRequest$json,
  '.agents.v1.DeleteBarkDestinationResponse':
      DeleteBarkDestinationResponse$json,
  '.agents.v1.RotateBarkDestinationCredentialRequest':
      RotateBarkDestinationCredentialRequest$json,
  '.agents.v1.RotateBarkDestinationCredentialResponse':
      RotateBarkDestinationCredentialResponse$json,
  '.agents.v1.SendBarkTestMessageRequest': SendBarkTestMessageRequest$json,
  '.agents.v1.SendBarkTestMessageResponse': SendBarkTestMessageResponse$json,
};

/// Descriptor for `BarkDestinationService`. Decode as a `google.protobuf.ServiceDescriptorProto`.
final $typed_data.Uint8List barkDestinationServiceDescriptor = $convert.base64Decode(
    'ChZCYXJrRGVzdGluYXRpb25TZXJ2aWNlEmcKFExpc3RCYXJrRGVzdGluYXRpb25zEiYuYWdlbn'
    'RzLnYxLkxpc3RCYXJrRGVzdGluYXRpb25zUmVxdWVzdBonLmFnZW50cy52MS5MaXN0QmFya0Rl'
    'c3RpbmF0aW9uc1Jlc3BvbnNlEmEKEkdldEJhcmtEZXN0aW5hdGlvbhIkLmFnZW50cy52MS5HZX'
    'RCYXJrRGVzdGluYXRpb25SZXF1ZXN0GiUuYWdlbnRzLnYxLkdldEJhcmtEZXN0aW5hdGlvblJl'
    'c3BvbnNlEmoKFUNyZWF0ZUJhcmtEZXN0aW5hdGlvbhInLmFnZW50cy52MS5DcmVhdGVCYXJrRG'
    'VzdGluYXRpb25SZXF1ZXN0GiguYWdlbnRzLnYxLkNyZWF0ZUJhcmtEZXN0aW5hdGlvblJlc3Bv'
    'bnNlEmoKFVVwZGF0ZUJhcmtEZXN0aW5hdGlvbhInLmFnZW50cy52MS5VcGRhdGVCYXJrRGVzdG'
    'luYXRpb25SZXF1ZXN0GiguYWdlbnRzLnYxLlVwZGF0ZUJhcmtEZXN0aW5hdGlvblJlc3BvbnNl'
    'EmoKFURlbGV0ZUJhcmtEZXN0aW5hdGlvbhInLmFnZW50cy52MS5EZWxldGVCYXJrRGVzdGluYX'
    'Rpb25SZXF1ZXN0GiguYWdlbnRzLnYxLkRlbGV0ZUJhcmtEZXN0aW5hdGlvblJlc3BvbnNlEogB'
    'Ch9Sb3RhdGVCYXJrRGVzdGluYXRpb25DcmVkZW50aWFsEjEuYWdlbnRzLnYxLlJvdGF0ZUJhcm'
    'tEZXN0aW5hdGlvbkNyZWRlbnRpYWxSZXF1ZXN0GjIuYWdlbnRzLnYxLlJvdGF0ZUJhcmtEZXN0'
    'aW5hdGlvbkNyZWRlbnRpYWxSZXNwb25zZRJkChNTZW5kQmFya1Rlc3RNZXNzYWdlEiUuYWdlbn'
    'RzLnYxLlNlbmRCYXJrVGVzdE1lc3NhZ2VSZXF1ZXN0GiYuYWdlbnRzLnYxLlNlbmRCYXJrVGVz'
    'dE1lc3NhZ2VSZXNwb25zZQ==');
