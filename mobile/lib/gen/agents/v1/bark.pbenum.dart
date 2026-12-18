// This is a generated file - do not edit.
//
// Generated from agents/v1/bark.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:core' as $core;

import 'package:protobuf/protobuf.dart' as $pb;

/// BarkCredentialState reports whether a Destination has a device key without
/// ever revealing it.
class BarkCredentialState extends $pb.ProtobufEnum {
  static const BarkCredentialState BARK_CREDENTIAL_STATE_UNSPECIFIED =
      BarkCredentialState._(
          0, _omitEnumNames ? '' : 'BARK_CREDENTIAL_STATE_UNSPECIFIED');

  /// No device key is stored.
  static const BarkCredentialState BARK_CREDENTIAL_STATE_MISSING =
      BarkCredentialState._(
          1, _omitEnumNames ? '' : 'BARK_CREDENTIAL_STATE_MISSING');

  /// A device key is stored (encrypted).
  static const BarkCredentialState BARK_CREDENTIAL_STATE_SET =
      BarkCredentialState._(
          2, _omitEnumNames ? '' : 'BARK_CREDENTIAL_STATE_SET');

  static const $core.List<BarkCredentialState> values = <BarkCredentialState>[
    BARK_CREDENTIAL_STATE_UNSPECIFIED,
    BARK_CREDENTIAL_STATE_MISSING,
    BARK_CREDENTIAL_STATE_SET,
  ];

  static final $core.List<BarkCredentialState?> _byValue =
      $pb.ProtobufEnum.$_initByValueList(values, 2);
  static BarkCredentialState? valueOf($core.int value) =>
      value < 0 || value >= _byValue.length ? null : _byValue[value];

  const BarkCredentialState._(super.value, super.name);
}

const $core.bool _omitEnumNames =
    $core.bool.fromEnvironment('protobuf.omit_enum_names');
