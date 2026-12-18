// This is a generated file - do not edit.
//
// Generated from agents/v1/bark.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:async' as $async;
import 'dart:core' as $core;

import 'package:protobuf/protobuf.dart' as $pb;
import 'package:protobuf/well_known_types/google/protobuf/timestamp.pb.dart'
    as $0;

import 'bark.pbenum.dart';

export 'package:protobuf/protobuf.dart' show GeneratedMessageGenericExtensions;

export 'bark.pbenum.dart';

/// BarkDestination is one Bark push endpoint in a workspace.
class BarkDestination extends $pb.GeneratedMessage {
  factory BarkDestination({
    $core.String? id,
    $core.String? key,
    $core.String? name,
    $core.String? serverUrl,
    $core.bool? outboundEnabled,
    $core.String? group,
    $core.String? level,
    $core.String? sound,
    $core.String? icon,
    $core.String? url,
    BarkCredentialState? credentialState,
    $0.Timestamp? credentialUpdatedAt,
    $0.Timestamp? createdAt,
    $0.Timestamp? updatedAt,
    $core.Iterable<$core.MapEntry<$core.String, $core.String>>? metadata,
    $core.String? workspaceId,
  }) {
    final result = BarkDestination._();
    if (id != null) result.id = id;
    if (key != null) result.key = key;
    if (name != null) result.name = name;
    if (serverUrl != null) result.serverUrl = serverUrl;
    if (outboundEnabled != null) result.outboundEnabled = outboundEnabled;
    if (group != null) result.group = group;
    if (level != null) result.level = level;
    if (sound != null) result.sound = sound;
    if (icon != null) result.icon = icon;
    if (url != null) result.url = url;
    if (credentialState != null) result.credentialState = credentialState;
    if (credentialUpdatedAt != null)
      result.credentialUpdatedAt = credentialUpdatedAt;
    if (createdAt != null) result.createdAt = createdAt;
    if (updatedAt != null) result.updatedAt = updatedAt;
    if (metadata != null) result.metadata.addEntries(metadata);
    if (workspaceId != null) result.workspaceId = workspaceId;
    return result;
  }

  BarkDestination._();

  factory BarkDestination.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      BarkDestination()..mergeFromBuffer(data, registry);
  factory BarkDestination.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      BarkDestination()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'BarkDestination',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: BarkDestination.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'key')
    ..aOS(3, _omitFieldNames ? '' : 'name')
    ..aOS(4, _omitFieldNames ? '' : 'serverUrl')
    ..aOB(5, _omitFieldNames ? '' : 'outboundEnabled')
    ..aOS(6, _omitFieldNames ? '' : 'group')
    ..aOS(7, _omitFieldNames ? '' : 'level')
    ..aOS(8, _omitFieldNames ? '' : 'sound')
    ..aOS(9, _omitFieldNames ? '' : 'icon')
    ..aOS(10, _omitFieldNames ? '' : 'url')
    ..aE<BarkCredentialState>(11, _omitFieldNames ? '' : 'credentialState',
        enumValues: BarkCredentialState.values)
    ..aOM<$0.Timestamp>(12, _omitFieldNames ? '' : 'credentialUpdatedAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOM<$0.Timestamp>(13, _omitFieldNames ? '' : 'createdAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOM<$0.Timestamp>(14, _omitFieldNames ? '' : 'updatedAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..m<$core.String, $core.String>(15, _omitFieldNames ? '' : 'metadata',
        entryClassName: 'BarkDestination.MetadataEntry',
        keyFieldType: $pb.PbFieldType.OS,
        valueFieldType: $pb.PbFieldType.OS,
        packageName: const $pb.PackageName('agents.v1'))
    ..aOS(100, _omitFieldNames ? '' : 'workspaceId')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  BarkDestination clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  BarkDestination copyWith(void Function(BarkDestination) updates) =>
      super.copyWith((message) => updates(message as BarkDestination))
          as BarkDestination;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use BarkDestination() / BarkDestination.new instead')
  static BarkDestination create() => BarkDestination._();
  static $pb.GeneratedMessage $_createMessage() => BarkDestination._();
  @$core.override
  BarkDestination createEmptyInstance() => BarkDestination._();
  @$core.pragma('dart2js:noInline')
  static BarkDestination getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<BarkDestination>(
          BarkDestination.$_createMessage);
  static BarkDestination? _defaultInstance;

  /// Service-generated immutable identifier.
  /// @gotags: json:"id,omitempty" bson:"id,omitempty"
  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  /// Workspace-unique immutable key chosen by the operator. Stable handle for
  /// configuration and logs.
  /// @gotags: json:"key,omitempty" bson:"key,omitempty"
  @$pb.TagNumber(2)
  $core.String get key => $_getSZ(1);
  @$pb.TagNumber(2)
  set key($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasKey() => $_has(1);
  @$pb.TagNumber(2)
  void clearKey() => $_clearField(2);

  /// Mutable display name. Defaults to the key.
  /// @gotags: json:"name,omitempty" bson:"name,omitempty"
  @$pb.TagNumber(3)
  $core.String get name => $_getSZ(2);
  @$pb.TagNumber(3)
  set name($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasName() => $_has(2);
  @$pb.TagNumber(3)
  void clearName() => $_clearField(3);

  /// Optional Bark server base URL (http/https, path prefixes allowed). Empty
  /// means https://api.day.app.
  /// @gotags: json:"server_url,omitempty" bson:"server_url,omitempty"
  @$pb.TagNumber(4)
  $core.String get serverUrl => $_getSZ(3);
  @$pb.TagNumber(4)
  set serverUrl($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasServerUrl() => $_has(3);
  @$pb.TagNumber(4)
  void clearServerUrl() => $_clearField(4);

  /// Whether this Destination may send. A disabled Destination cannot be newly
  /// bound by a Notify Group and fails delivery explicitly.
  /// @gotags: json:"outbound_enabled,omitempty" bson:"outbound_enabled,omitempty"
  @$pb.TagNumber(5)
  $core.bool get outboundEnabled => $_getBF(4);
  @$pb.TagNumber(5)
  set outboundEnabled($core.bool value) => $_setBool(4, value);
  @$pb.TagNumber(5)
  $core.bool hasOutboundEnabled() => $_has(4);
  @$pb.TagNumber(5)
  void clearOutboundEnabled() => $_clearField(5);

  /// Default notification group. A Notify Group target may override it.
  /// @gotags: json:"group,omitempty" bson:"group,omitempty"
  @$pb.TagNumber(6)
  $core.String get group => $_getSZ(5);
  @$pb.TagNumber(6)
  set group($core.String value) => $_setString(5, value);
  @$pb.TagNumber(6)
  $core.bool hasGroup() => $_has(5);
  @$pb.TagNumber(6)
  void clearGroup() => $_clearField(6);

  /// Default interruption level: active, timeSensitive, passive or critical.
  /// @gotags: json:"level,omitempty" bson:"level,omitempty"
  @$pb.TagNumber(7)
  $core.String get level => $_getSZ(6);
  @$pb.TagNumber(7)
  set level($core.String value) => $_setString(6, value);
  @$pb.TagNumber(7)
  $core.bool hasLevel() => $_has(6);
  @$pb.TagNumber(7)
  void clearLevel() => $_clearField(7);

  /// Default sound name (e.g. minuet, alarm).
  /// @gotags: json:"sound,omitempty" bson:"sound,omitempty"
  @$pb.TagNumber(8)
  $core.String get sound => $_getSZ(7);
  @$pb.TagNumber(8)
  set sound($core.String value) => $_setString(7, value);
  @$pb.TagNumber(8)
  $core.bool hasSound() => $_has(7);
  @$pb.TagNumber(8)
  void clearSound() => $_clearField(8);

  /// Default custom icon URL (iOS 15+).
  /// @gotags: json:"icon,omitempty" bson:"icon,omitempty"
  @$pb.TagNumber(9)
  $core.String get icon => $_getSZ(8);
  @$pb.TagNumber(9)
  set icon($core.String value) => $_setString(8, value);
  @$pb.TagNumber(9)
  $core.bool hasIcon() => $_has(8);
  @$pb.TagNumber(9)
  void clearIcon() => $_clearField(9);

  /// Default URL or deep link opened when the notification is tapped.
  /// @gotags: json:"url,omitempty" bson:"url,omitempty"
  @$pb.TagNumber(10)
  $core.String get url => $_getSZ(9);
  @$pb.TagNumber(10)
  set url($core.String value) => $_setString(9, value);
  @$pb.TagNumber(10)
  $core.bool hasUrl() => $_has(9);
  @$pb.TagNumber(10)
  void clearUrl() => $_clearField(10);

  /// Server-owned. Never carries credential material.
  /// @gotags: json:"credential_state,omitempty" bson:"credential_state,omitempty"
  @$pb.TagNumber(11)
  BarkCredentialState get credentialState => $_getN(10);
  @$pb.TagNumber(11)
  set credentialState(BarkCredentialState value) => $_setField(11, value);
  @$pb.TagNumber(11)
  $core.bool hasCredentialState() => $_has(10);
  @$pb.TagNumber(11)
  void clearCredentialState() => $_clearField(11);

  /// When the device key was last set or rotated. Server-owned.
  /// @gotags: json:"credential_updated_at,omitempty" bson:"credential_updated_at,omitempty"
  @$pb.TagNumber(12)
  $0.Timestamp get credentialUpdatedAt => $_getN(11);
  @$pb.TagNumber(12)
  set credentialUpdatedAt($0.Timestamp value) => $_setField(12, value);
  @$pb.TagNumber(12)
  $core.bool hasCredentialUpdatedAt() => $_has(11);
  @$pb.TagNumber(12)
  void clearCredentialUpdatedAt() => $_clearField(12);
  @$pb.TagNumber(12)
  $0.Timestamp ensureCredentialUpdatedAt() => $_ensure(11);

  /// @gotags: json:"created_at,omitempty" bson:"created_at,omitempty"
  @$pb.TagNumber(13)
  $0.Timestamp get createdAt => $_getN(12);
  @$pb.TagNumber(13)
  set createdAt($0.Timestamp value) => $_setField(13, value);
  @$pb.TagNumber(13)
  $core.bool hasCreatedAt() => $_has(12);
  @$pb.TagNumber(13)
  void clearCreatedAt() => $_clearField(13);
  @$pb.TagNumber(13)
  $0.Timestamp ensureCreatedAt() => $_ensure(12);

  /// @gotags: json:"updated_at,omitempty" bson:"updated_at,omitempty"
  @$pb.TagNumber(14)
  $0.Timestamp get updatedAt => $_getN(13);
  @$pb.TagNumber(14)
  set updatedAt($0.Timestamp value) => $_setField(14, value);
  @$pb.TagNumber(14)
  $core.bool hasUpdatedAt() => $_has(13);
  @$pb.TagNumber(14)
  void clearUpdatedAt() => $_clearField(14);
  @$pb.TagNumber(14)
  $0.Timestamp ensureUpdatedAt() => $_ensure(13);

  /// @gotags: json:"metadata,omitempty" bson:"metadata,omitempty"
  @$pb.TagNumber(15)
  $pb.PbMap<$core.String, $core.String> get metadata => $_getMap(14);

  /// @gotags: json:"workspace_id,omitempty" bson:"workspace_id,omitempty"
  @$pb.TagNumber(100)
  $core.String get workspaceId => $_getSZ(15);
  @$pb.TagNumber(100)
  set workspaceId($core.String value) => $_setString(15, value);
  @$pb.TagNumber(100)
  $core.bool hasWorkspaceId() => $_has(15);
  @$pb.TagNumber(100)
  void clearWorkspaceId() => $_clearField(100);
}

class ListBarkDestinationsRequest extends $pb.GeneratedMessage {
  factory ListBarkDestinationsRequest() => ListBarkDestinationsRequest._();

  ListBarkDestinationsRequest._();

  factory ListBarkDestinationsRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListBarkDestinationsRequest()..mergeFromBuffer(data, registry);
  factory ListBarkDestinationsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListBarkDestinationsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListBarkDestinationsRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: ListBarkDestinationsRequest.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListBarkDestinationsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListBarkDestinationsRequest copyWith(
          void Function(ListBarkDestinationsRequest) updates) =>
      super.copyWith(
              (message) => updates(message as ListBarkDestinationsRequest))
          as ListBarkDestinationsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ListBarkDestinationsRequest() / ListBarkDestinationsRequest.new instead')
  static ListBarkDestinationsRequest create() =>
      ListBarkDestinationsRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      ListBarkDestinationsRequest._();
  @$core.override
  ListBarkDestinationsRequest createEmptyInstance() =>
      ListBarkDestinationsRequest._();
  @$core.pragma('dart2js:noInline')
  static ListBarkDestinationsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ListBarkDestinationsRequest>(
          ListBarkDestinationsRequest.$_createMessage);
  static ListBarkDestinationsRequest? _defaultInstance;
}

class ListBarkDestinationsResponse extends $pb.GeneratedMessage {
  factory ListBarkDestinationsResponse({
    $core.Iterable<BarkDestination>? destinations,
  }) {
    final result = ListBarkDestinationsResponse._();
    if (destinations != null) result.destinations.addAll(destinations);
    return result;
  }

  ListBarkDestinationsResponse._();

  factory ListBarkDestinationsResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListBarkDestinationsResponse()..mergeFromBuffer(data, registry);
  factory ListBarkDestinationsResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListBarkDestinationsResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListBarkDestinationsResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: ListBarkDestinationsResponse.$_createMessage)
    ..pPM<BarkDestination>(1, _omitFieldNames ? '' : 'destinations',
        subBuilder: BarkDestination.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListBarkDestinationsResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListBarkDestinationsResponse copyWith(
          void Function(ListBarkDestinationsResponse) updates) =>
      super.copyWith(
              (message) => updates(message as ListBarkDestinationsResponse))
          as ListBarkDestinationsResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ListBarkDestinationsResponse() / ListBarkDestinationsResponse.new instead')
  static ListBarkDestinationsResponse create() =>
      ListBarkDestinationsResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      ListBarkDestinationsResponse._();
  @$core.override
  ListBarkDestinationsResponse createEmptyInstance() =>
      ListBarkDestinationsResponse._();
  @$core.pragma('dart2js:noInline')
  static ListBarkDestinationsResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ListBarkDestinationsResponse>(
          ListBarkDestinationsResponse.$_createMessage);
  static ListBarkDestinationsResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $pb.PbList<BarkDestination> get destinations => $_getList(0);
}

class GetBarkDestinationRequest extends $pb.GeneratedMessage {
  factory GetBarkDestinationRequest({
    $core.String? id,
  }) {
    final result = GetBarkDestinationRequest._();
    if (id != null) result.id = id;
    return result;
  }

  GetBarkDestinationRequest._();

  factory GetBarkDestinationRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetBarkDestinationRequest()..mergeFromBuffer(data, registry);
  factory GetBarkDestinationRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetBarkDestinationRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetBarkDestinationRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetBarkDestinationRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetBarkDestinationRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetBarkDestinationRequest copyWith(
          void Function(GetBarkDestinationRequest) updates) =>
      super.copyWith((message) => updates(message as GetBarkDestinationRequest))
          as GetBarkDestinationRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use GetBarkDestinationRequest() / GetBarkDestinationRequest.new instead')
  static GetBarkDestinationRequest create() => GetBarkDestinationRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      GetBarkDestinationRequest._();
  @$core.override
  GetBarkDestinationRequest createEmptyInstance() =>
      GetBarkDestinationRequest._();
  @$core.pragma('dart2js:noInline')
  static GetBarkDestinationRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetBarkDestinationRequest>(
          GetBarkDestinationRequest.$_createMessage);
  static GetBarkDestinationRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);
}

class GetBarkDestinationResponse extends $pb.GeneratedMessage {
  factory GetBarkDestinationResponse({
    BarkDestination? destination,
  }) {
    final result = GetBarkDestinationResponse._();
    if (destination != null) result.destination = destination;
    return result;
  }

  GetBarkDestinationResponse._();

  factory GetBarkDestinationResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetBarkDestinationResponse()..mergeFromBuffer(data, registry);
  factory GetBarkDestinationResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetBarkDestinationResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetBarkDestinationResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetBarkDestinationResponse.$_createMessage)
    ..aOM<BarkDestination>(1, _omitFieldNames ? '' : 'destination',
        subBuilder: BarkDestination.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetBarkDestinationResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetBarkDestinationResponse copyWith(
          void Function(GetBarkDestinationResponse) updates) =>
      super.copyWith(
              (message) => updates(message as GetBarkDestinationResponse))
          as GetBarkDestinationResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use GetBarkDestinationResponse() / GetBarkDestinationResponse.new instead')
  static GetBarkDestinationResponse create() => GetBarkDestinationResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      GetBarkDestinationResponse._();
  @$core.override
  GetBarkDestinationResponse createEmptyInstance() =>
      GetBarkDestinationResponse._();
  @$core.pragma('dart2js:noInline')
  static GetBarkDestinationResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetBarkDestinationResponse>(
          GetBarkDestinationResponse.$_createMessage);
  static GetBarkDestinationResponse? _defaultInstance;

  @$pb.TagNumber(1)
  BarkDestination get destination => $_getN(0);
  @$pb.TagNumber(1)
  set destination(BarkDestination value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasDestination() => $_has(0);
  @$pb.TagNumber(1)
  void clearDestination() => $_clearField(1);
  @$pb.TagNumber(1)
  BarkDestination ensureDestination() => $_ensure(0);
}

class CreateBarkDestinationRequest extends $pb.GeneratedMessage {
  factory CreateBarkDestinationRequest({
    BarkDestination? destination,
    $core.String? deviceKey,
  }) {
    final result = CreateBarkDestinationRequest._();
    if (destination != null) result.destination = destination;
    if (deviceKey != null) result.deviceKey = deviceKey;
    return result;
  }

  CreateBarkDestinationRequest._();

  factory CreateBarkDestinationRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateBarkDestinationRequest()..mergeFromBuffer(data, registry);
  factory CreateBarkDestinationRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateBarkDestinationRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'CreateBarkDestinationRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: CreateBarkDestinationRequest.$_createMessage)
    ..aOM<BarkDestination>(1, _omitFieldNames ? '' : 'destination',
        subBuilder: BarkDestination.$_createMessage)
    ..aOS(2, _omitFieldNames ? '' : 'deviceKey')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateBarkDestinationRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateBarkDestinationRequest copyWith(
          void Function(CreateBarkDestinationRequest) updates) =>
      super.copyWith(
              (message) => updates(message as CreateBarkDestinationRequest))
          as CreateBarkDestinationRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use CreateBarkDestinationRequest() / CreateBarkDestinationRequest.new instead')
  static CreateBarkDestinationRequest create() =>
      CreateBarkDestinationRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      CreateBarkDestinationRequest._();
  @$core.override
  CreateBarkDestinationRequest createEmptyInstance() =>
      CreateBarkDestinationRequest._();
  @$core.pragma('dart2js:noInline')
  static CreateBarkDestinationRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<CreateBarkDestinationRequest>(
          CreateBarkDestinationRequest.$_createMessage);
  static CreateBarkDestinationRequest? _defaultInstance;

  /// `id`, credential fields, timestamps and `workspace_id` are server-owned.
  @$pb.TagNumber(1)
  BarkDestination get destination => $_getN(0);
  @$pb.TagNumber(1)
  set destination(BarkDestination value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasDestination() => $_has(0);
  @$pb.TagNumber(1)
  void clearDestination() => $_clearField(1);
  @$pb.TagNumber(1)
  BarkDestination ensureDestination() => $_ensure(0);

  /// Required Bark device key. Write-only: encrypted at rest, never read back.
  @$pb.TagNumber(2)
  $core.String get deviceKey => $_getSZ(1);
  @$pb.TagNumber(2)
  set deviceKey($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasDeviceKey() => $_has(1);
  @$pb.TagNumber(2)
  void clearDeviceKey() => $_clearField(2);
}

class CreateBarkDestinationResponse extends $pb.GeneratedMessage {
  factory CreateBarkDestinationResponse({
    BarkDestination? destination,
  }) {
    final result = CreateBarkDestinationResponse._();
    if (destination != null) result.destination = destination;
    return result;
  }

  CreateBarkDestinationResponse._();

  factory CreateBarkDestinationResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateBarkDestinationResponse()..mergeFromBuffer(data, registry);
  factory CreateBarkDestinationResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateBarkDestinationResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'CreateBarkDestinationResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: CreateBarkDestinationResponse.$_createMessage)
    ..aOM<BarkDestination>(1, _omitFieldNames ? '' : 'destination',
        subBuilder: BarkDestination.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateBarkDestinationResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateBarkDestinationResponse copyWith(
          void Function(CreateBarkDestinationResponse) updates) =>
      super.copyWith(
              (message) => updates(message as CreateBarkDestinationResponse))
          as CreateBarkDestinationResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use CreateBarkDestinationResponse() / CreateBarkDestinationResponse.new instead')
  static CreateBarkDestinationResponse create() =>
      CreateBarkDestinationResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      CreateBarkDestinationResponse._();
  @$core.override
  CreateBarkDestinationResponse createEmptyInstance() =>
      CreateBarkDestinationResponse._();
  @$core.pragma('dart2js:noInline')
  static CreateBarkDestinationResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<CreateBarkDestinationResponse>(
          CreateBarkDestinationResponse.$_createMessage);
  static CreateBarkDestinationResponse? _defaultInstance;

  @$pb.TagNumber(1)
  BarkDestination get destination => $_getN(0);
  @$pb.TagNumber(1)
  set destination(BarkDestination value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasDestination() => $_has(0);
  @$pb.TagNumber(1)
  void clearDestination() => $_clearField(1);
  @$pb.TagNumber(1)
  BarkDestination ensureDestination() => $_ensure(0);
}

class UpdateBarkDestinationRequest extends $pb.GeneratedMessage {
  factory UpdateBarkDestinationRequest({
    BarkDestination? destination,
  }) {
    final result = UpdateBarkDestinationRequest._();
    if (destination != null) result.destination = destination;
    return result;
  }

  UpdateBarkDestinationRequest._();

  factory UpdateBarkDestinationRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateBarkDestinationRequest()..mergeFromBuffer(data, registry);
  factory UpdateBarkDestinationRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateBarkDestinationRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'UpdateBarkDestinationRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: UpdateBarkDestinationRequest.$_createMessage)
    ..aOM<BarkDestination>(1, _omitFieldNames ? '' : 'destination',
        subBuilder: BarkDestination.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateBarkDestinationRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateBarkDestinationRequest copyWith(
          void Function(UpdateBarkDestinationRequest) updates) =>
      super.copyWith(
              (message) => updates(message as UpdateBarkDestinationRequest))
          as UpdateBarkDestinationRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use UpdateBarkDestinationRequest() / UpdateBarkDestinationRequest.new instead')
  static UpdateBarkDestinationRequest create() =>
      UpdateBarkDestinationRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      UpdateBarkDestinationRequest._();
  @$core.override
  UpdateBarkDestinationRequest createEmptyInstance() =>
      UpdateBarkDestinationRequest._();
  @$core.pragma('dart2js:noInline')
  static UpdateBarkDestinationRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<UpdateBarkDestinationRequest>(
          UpdateBarkDestinationRequest.$_createMessage);
  static UpdateBarkDestinationRequest? _defaultInstance;

  /// `id` selects the Destination. `key` and server-owned fields are ignored.
  @$pb.TagNumber(1)
  BarkDestination get destination => $_getN(0);
  @$pb.TagNumber(1)
  set destination(BarkDestination value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasDestination() => $_has(0);
  @$pb.TagNumber(1)
  void clearDestination() => $_clearField(1);
  @$pb.TagNumber(1)
  BarkDestination ensureDestination() => $_ensure(0);
}

class UpdateBarkDestinationResponse extends $pb.GeneratedMessage {
  factory UpdateBarkDestinationResponse({
    BarkDestination? destination,
  }) {
    final result = UpdateBarkDestinationResponse._();
    if (destination != null) result.destination = destination;
    return result;
  }

  UpdateBarkDestinationResponse._();

  factory UpdateBarkDestinationResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateBarkDestinationResponse()..mergeFromBuffer(data, registry);
  factory UpdateBarkDestinationResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateBarkDestinationResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'UpdateBarkDestinationResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: UpdateBarkDestinationResponse.$_createMessage)
    ..aOM<BarkDestination>(1, _omitFieldNames ? '' : 'destination',
        subBuilder: BarkDestination.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateBarkDestinationResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateBarkDestinationResponse copyWith(
          void Function(UpdateBarkDestinationResponse) updates) =>
      super.copyWith(
              (message) => updates(message as UpdateBarkDestinationResponse))
          as UpdateBarkDestinationResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use UpdateBarkDestinationResponse() / UpdateBarkDestinationResponse.new instead')
  static UpdateBarkDestinationResponse create() =>
      UpdateBarkDestinationResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      UpdateBarkDestinationResponse._();
  @$core.override
  UpdateBarkDestinationResponse createEmptyInstance() =>
      UpdateBarkDestinationResponse._();
  @$core.pragma('dart2js:noInline')
  static UpdateBarkDestinationResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<UpdateBarkDestinationResponse>(
          UpdateBarkDestinationResponse.$_createMessage);
  static UpdateBarkDestinationResponse? _defaultInstance;

  @$pb.TagNumber(1)
  BarkDestination get destination => $_getN(0);
  @$pb.TagNumber(1)
  set destination(BarkDestination value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasDestination() => $_has(0);
  @$pb.TagNumber(1)
  void clearDestination() => $_clearField(1);
  @$pb.TagNumber(1)
  BarkDestination ensureDestination() => $_ensure(0);
}

class DeleteBarkDestinationRequest extends $pb.GeneratedMessage {
  factory DeleteBarkDestinationRequest({
    $core.String? id,
  }) {
    final result = DeleteBarkDestinationRequest._();
    if (id != null) result.id = id;
    return result;
  }

  DeleteBarkDestinationRequest._();

  factory DeleteBarkDestinationRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      DeleteBarkDestinationRequest()..mergeFromBuffer(data, registry);
  factory DeleteBarkDestinationRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      DeleteBarkDestinationRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'DeleteBarkDestinationRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: DeleteBarkDestinationRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  DeleteBarkDestinationRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  DeleteBarkDestinationRequest copyWith(
          void Function(DeleteBarkDestinationRequest) updates) =>
      super.copyWith(
              (message) => updates(message as DeleteBarkDestinationRequest))
          as DeleteBarkDestinationRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use DeleteBarkDestinationRequest() / DeleteBarkDestinationRequest.new instead')
  static DeleteBarkDestinationRequest create() =>
      DeleteBarkDestinationRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      DeleteBarkDestinationRequest._();
  @$core.override
  DeleteBarkDestinationRequest createEmptyInstance() =>
      DeleteBarkDestinationRequest._();
  @$core.pragma('dart2js:noInline')
  static DeleteBarkDestinationRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<DeleteBarkDestinationRequest>(
          DeleteBarkDestinationRequest.$_createMessage);
  static DeleteBarkDestinationRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);
}

class DeleteBarkDestinationResponse extends $pb.GeneratedMessage {
  factory DeleteBarkDestinationResponse() => DeleteBarkDestinationResponse._();

  DeleteBarkDestinationResponse._();

  factory DeleteBarkDestinationResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      DeleteBarkDestinationResponse()..mergeFromBuffer(data, registry);
  factory DeleteBarkDestinationResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      DeleteBarkDestinationResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'DeleteBarkDestinationResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: DeleteBarkDestinationResponse.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  DeleteBarkDestinationResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  DeleteBarkDestinationResponse copyWith(
          void Function(DeleteBarkDestinationResponse) updates) =>
      super.copyWith(
              (message) => updates(message as DeleteBarkDestinationResponse))
          as DeleteBarkDestinationResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use DeleteBarkDestinationResponse() / DeleteBarkDestinationResponse.new instead')
  static DeleteBarkDestinationResponse create() =>
      DeleteBarkDestinationResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      DeleteBarkDestinationResponse._();
  @$core.override
  DeleteBarkDestinationResponse createEmptyInstance() =>
      DeleteBarkDestinationResponse._();
  @$core.pragma('dart2js:noInline')
  static DeleteBarkDestinationResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<DeleteBarkDestinationResponse>(
          DeleteBarkDestinationResponse.$_createMessage);
  static DeleteBarkDestinationResponse? _defaultInstance;
}

class RotateBarkDestinationCredentialRequest extends $pb.GeneratedMessage {
  factory RotateBarkDestinationCredentialRequest({
    $core.String? id,
    $core.String? deviceKey,
  }) {
    final result = RotateBarkDestinationCredentialRequest._();
    if (id != null) result.id = id;
    if (deviceKey != null) result.deviceKey = deviceKey;
    return result;
  }

  RotateBarkDestinationCredentialRequest._();

  factory RotateBarkDestinationCredentialRequest.fromBuffer(
          $core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      RotateBarkDestinationCredentialRequest()..mergeFromBuffer(data, registry);
  factory RotateBarkDestinationCredentialRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      RotateBarkDestinationCredentialRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'RotateBarkDestinationCredentialRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance:
          RotateBarkDestinationCredentialRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'deviceKey')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  RotateBarkDestinationCredentialRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  RotateBarkDestinationCredentialRequest copyWith(
          void Function(RotateBarkDestinationCredentialRequest) updates) =>
      super.copyWith((message) =>
              updates(message as RotateBarkDestinationCredentialRequest))
          as RotateBarkDestinationCredentialRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use RotateBarkDestinationCredentialRequest() / RotateBarkDestinationCredentialRequest.new instead')
  static RotateBarkDestinationCredentialRequest create() =>
      RotateBarkDestinationCredentialRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      RotateBarkDestinationCredentialRequest._();
  @$core.override
  RotateBarkDestinationCredentialRequest createEmptyInstance() =>
      RotateBarkDestinationCredentialRequest._();
  @$core.pragma('dart2js:noInline')
  static RotateBarkDestinationCredentialRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<
              RotateBarkDestinationCredentialRequest>(
          RotateBarkDestinationCredentialRequest.$_createMessage);
  static RotateBarkDestinationCredentialRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  /// New Bark device key. Required, write-only.
  @$pb.TagNumber(2)
  $core.String get deviceKey => $_getSZ(1);
  @$pb.TagNumber(2)
  set deviceKey($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasDeviceKey() => $_has(1);
  @$pb.TagNumber(2)
  void clearDeviceKey() => $_clearField(2);
}

class RotateBarkDestinationCredentialResponse extends $pb.GeneratedMessage {
  factory RotateBarkDestinationCredentialResponse({
    BarkDestination? destination,
  }) {
    final result = RotateBarkDestinationCredentialResponse._();
    if (destination != null) result.destination = destination;
    return result;
  }

  RotateBarkDestinationCredentialResponse._();

  factory RotateBarkDestinationCredentialResponse.fromBuffer(
          $core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      RotateBarkDestinationCredentialResponse()
        ..mergeFromBuffer(data, registry);
  factory RotateBarkDestinationCredentialResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      RotateBarkDestinationCredentialResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'RotateBarkDestinationCredentialResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance:
          RotateBarkDestinationCredentialResponse.$_createMessage)
    ..aOM<BarkDestination>(1, _omitFieldNames ? '' : 'destination',
        subBuilder: BarkDestination.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  RotateBarkDestinationCredentialResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  RotateBarkDestinationCredentialResponse copyWith(
          void Function(RotateBarkDestinationCredentialResponse) updates) =>
      super.copyWith((message) =>
              updates(message as RotateBarkDestinationCredentialResponse))
          as RotateBarkDestinationCredentialResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use RotateBarkDestinationCredentialResponse() / RotateBarkDestinationCredentialResponse.new instead')
  static RotateBarkDestinationCredentialResponse create() =>
      RotateBarkDestinationCredentialResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      RotateBarkDestinationCredentialResponse._();
  @$core.override
  RotateBarkDestinationCredentialResponse createEmptyInstance() =>
      RotateBarkDestinationCredentialResponse._();
  @$core.pragma('dart2js:noInline')
  static RotateBarkDestinationCredentialResponse getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<
              RotateBarkDestinationCredentialResponse>(
          RotateBarkDestinationCredentialResponse.$_createMessage);
  static RotateBarkDestinationCredentialResponse? _defaultInstance;

  @$pb.TagNumber(1)
  BarkDestination get destination => $_getN(0);
  @$pb.TagNumber(1)
  set destination(BarkDestination value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasDestination() => $_has(0);
  @$pb.TagNumber(1)
  void clearDestination() => $_clearField(1);
  @$pb.TagNumber(1)
  BarkDestination ensureDestination() => $_ensure(0);
}

class SendBarkTestMessageRequest extends $pb.GeneratedMessage {
  factory SendBarkTestMessageRequest({
    $core.String? id,
    $core.String? text,
  }) {
    final result = SendBarkTestMessageRequest._();
    if (id != null) result.id = id;
    if (text != null) result.text = text;
    return result;
  }

  SendBarkTestMessageRequest._();

  factory SendBarkTestMessageRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SendBarkTestMessageRequest()..mergeFromBuffer(data, registry);
  factory SendBarkTestMessageRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SendBarkTestMessageRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SendBarkTestMessageRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: SendBarkTestMessageRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'text')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SendBarkTestMessageRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SendBarkTestMessageRequest copyWith(
          void Function(SendBarkTestMessageRequest) updates) =>
      super.copyWith(
              (message) => updates(message as SendBarkTestMessageRequest))
          as SendBarkTestMessageRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use SendBarkTestMessageRequest() / SendBarkTestMessageRequest.new instead')
  static SendBarkTestMessageRequest create() => SendBarkTestMessageRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      SendBarkTestMessageRequest._();
  @$core.override
  SendBarkTestMessageRequest createEmptyInstance() =>
      SendBarkTestMessageRequest._();
  @$core.pragma('dart2js:noInline')
  static SendBarkTestMessageRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<SendBarkTestMessageRequest>(
          SendBarkTestMessageRequest.$_createMessage);
  static SendBarkTestMessageRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  /// Optional message body. Empty sends a default confirmation text.
  @$pb.TagNumber(2)
  $core.String get text => $_getSZ(1);
  @$pb.TagNumber(2)
  set text($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasText() => $_has(1);
  @$pb.TagNumber(2)
  void clearText() => $_clearField(2);
}

class SendBarkTestMessageResponse extends $pb.GeneratedMessage {
  factory SendBarkTestMessageResponse({
    BarkDestination? destination,
  }) {
    final result = SendBarkTestMessageResponse._();
    if (destination != null) result.destination = destination;
    return result;
  }

  SendBarkTestMessageResponse._();

  factory SendBarkTestMessageResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SendBarkTestMessageResponse()..mergeFromBuffer(data, registry);
  factory SendBarkTestMessageResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SendBarkTestMessageResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SendBarkTestMessageResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: SendBarkTestMessageResponse.$_createMessage)
    ..aOM<BarkDestination>(1, _omitFieldNames ? '' : 'destination',
        subBuilder: BarkDestination.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SendBarkTestMessageResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SendBarkTestMessageResponse copyWith(
          void Function(SendBarkTestMessageResponse) updates) =>
      super.copyWith(
              (message) => updates(message as SendBarkTestMessageResponse))
          as SendBarkTestMessageResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use SendBarkTestMessageResponse() / SendBarkTestMessageResponse.new instead')
  static SendBarkTestMessageResponse create() =>
      SendBarkTestMessageResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      SendBarkTestMessageResponse._();
  @$core.override
  SendBarkTestMessageResponse createEmptyInstance() =>
      SendBarkTestMessageResponse._();
  @$core.pragma('dart2js:noInline')
  static SendBarkTestMessageResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<SendBarkTestMessageResponse>(
          SendBarkTestMessageResponse.$_createMessage);
  static SendBarkTestMessageResponse? _defaultInstance;

  @$pb.TagNumber(1)
  BarkDestination get destination => $_getN(0);
  @$pb.TagNumber(1)
  set destination(BarkDestination value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasDestination() => $_has(0);
  @$pb.TagNumber(1)
  void clearDestination() => $_clearField(1);
  @$pb.TagNumber(1)
  BarkDestination ensureDestination() => $_ensure(0);
}

/// BarkDestinationService manages the workspace's Bark Destinations.
class BarkDestinationServiceApi {
  final $pb.RpcClient _client;

  BarkDestinationServiceApi(this._client);

  $async.Future<ListBarkDestinationsResponse> listBarkDestinations(
          $pb.ClientContext? ctx, ListBarkDestinationsRequest request) =>
      _client.invoke<ListBarkDestinationsResponse>(
          ctx,
          'BarkDestinationService',
          'ListBarkDestinations',
          request,
          ListBarkDestinationsResponse());
  $async.Future<GetBarkDestinationResponse> getBarkDestination(
          $pb.ClientContext? ctx, GetBarkDestinationRequest request) =>
      _client.invoke<GetBarkDestinationResponse>(ctx, 'BarkDestinationService',
          'GetBarkDestination', request, GetBarkDestinationResponse());

  /// CreateBarkDestination stores the Destination and its device key together.
  $async.Future<CreateBarkDestinationResponse> createBarkDestination(
          $pb.ClientContext? ctx, CreateBarkDestinationRequest request) =>
      _client.invoke<CreateBarkDestinationResponse>(
          ctx,
          'BarkDestinationService',
          'CreateBarkDestination',
          request,
          CreateBarkDestinationResponse());

  /// UpdateBarkDestination replaces the mutable fields (name, server URL,
  /// outbound switch, default push parameters). `key` is immutable and the
  /// device key is never touched; use RotateBarkDestinationCredential.
  $async.Future<UpdateBarkDestinationResponse> updateBarkDestination(
          $pb.ClientContext? ctx, UpdateBarkDestinationRequest request) =>
      _client.invoke<UpdateBarkDestinationResponse>(
          ctx,
          'BarkDestinationService',
          'UpdateBarkDestination',
          request,
          UpdateBarkDestinationResponse());

  /// DeleteBarkDestination refuses while any Notify Group in the workspace still
  /// references the Destination.
  $async.Future<DeleteBarkDestinationResponse> deleteBarkDestination(
          $pb.ClientContext? ctx, DeleteBarkDestinationRequest request) =>
      _client.invoke<DeleteBarkDestinationResponse>(
          ctx,
          'BarkDestinationService',
          'DeleteBarkDestination',
          request,
          DeleteBarkDestinationResponse());

  /// RotateBarkDestinationCredential replaces the stored device key. The new
  /// key is write-only.
  $async.Future<RotateBarkDestinationCredentialResponse>
      rotateBarkDestinationCredential($pb.ClientContext? ctx,
              RotateBarkDestinationCredentialRequest request) =>
          _client.invoke<RotateBarkDestinationCredentialResponse>(
              ctx,
              'BarkDestinationService',
              'RotateBarkDestinationCredential',
              request,
              RotateBarkDestinationCredentialResponse());

  /// SendBarkTestMessage pushes a test notification to the Destination. It is
  /// the explicit action that proves the endpoint works: creating a Destination
  /// never sends anything.
  $async.Future<SendBarkTestMessageResponse> sendBarkTestMessage(
          $pb.ClientContext? ctx, SendBarkTestMessageRequest request) =>
      _client.invoke<SendBarkTestMessageResponse>(ctx, 'BarkDestinationService',
          'SendBarkTestMessage', request, SendBarkTestMessageResponse());
}

const $core.bool _omitFieldNames =
    $core.bool.fromEnvironment('protobuf.omit_field_names');
const $core.bool _omitMessageNames =
    $core.bool.fromEnvironment('protobuf.omit_message_names');
