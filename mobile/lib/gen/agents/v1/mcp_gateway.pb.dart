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

import 'package:fixnum/fixnum.dart' as $fixnum;
import 'package:protobuf/protobuf.dart' as $pb;
import 'package:protobuf/well_known_types/google/protobuf/timestamp.pb.dart'
    as $0;

import 'mcp_gateway.pbenum.dart';

export 'package:protobuf/protobuf.dart' show GeneratedMessageGenericExtensions;

export 'mcp_gateway.pbenum.dart';

/// MCPGatewayKey is one key. Its secret is returned only when it is created.
class MCPGatewayKey extends $pb.GeneratedMessage {
  factory MCPGatewayKey({
    $core.String? id,
    $core.String? name,
    $core.String? prefix,
    $core.Iterable<MCPGatewayGrant>? grants,
    $core.String? createdBy,
    $0.Timestamp? createdAt,
    $0.Timestamp? expiresAt,
    $0.Timestamp? lastUsedAt,
    $core.bool? revoked,
    $core.String? workspaceId,
  }) {
    final result = MCPGatewayKey._();
    if (id != null) result.id = id;
    if (name != null) result.name = name;
    if (prefix != null) result.prefix = prefix;
    if (grants != null) result.grants.addAll(grants);
    if (createdBy != null) result.createdBy = createdBy;
    if (createdAt != null) result.createdAt = createdAt;
    if (expiresAt != null) result.expiresAt = expiresAt;
    if (lastUsedAt != null) result.lastUsedAt = lastUsedAt;
    if (revoked != null) result.revoked = revoked;
    if (workspaceId != null) result.workspaceId = workspaceId;
    return result;
  }

  MCPGatewayKey._();

  factory MCPGatewayKey.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      MCPGatewayKey()..mergeFromBuffer(data, registry);
  factory MCPGatewayKey.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      MCPGatewayKey()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'MCPGatewayKey',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: MCPGatewayKey.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOS(2, _omitFieldNames ? '' : 'name')
    ..aOS(3, _omitFieldNames ? '' : 'prefix')
    ..pPM<MCPGatewayGrant>(4, _omitFieldNames ? '' : 'grants',
        subBuilder: MCPGatewayGrant.$_createMessage)
    ..aOS(5, _omitFieldNames ? '' : 'createdBy')
    ..aOM<$0.Timestamp>(6, _omitFieldNames ? '' : 'createdAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOM<$0.Timestamp>(7, _omitFieldNames ? '' : 'expiresAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOM<$0.Timestamp>(8, _omitFieldNames ? '' : 'lastUsedAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOB(9, _omitFieldNames ? '' : 'revoked')
    ..aOS(100, _omitFieldNames ? '' : 'workspaceId')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  MCPGatewayKey clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  MCPGatewayKey copyWith(void Function(MCPGatewayKey) updates) =>
      super.copyWith((message) => updates(message as MCPGatewayKey))
          as MCPGatewayKey;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use MCPGatewayKey() / MCPGatewayKey.new instead')
  static MCPGatewayKey create() => MCPGatewayKey._();
  static $pb.GeneratedMessage $_createMessage() => MCPGatewayKey._();
  @$core.override
  MCPGatewayKey createEmptyInstance() => MCPGatewayKey._();
  @$core.pragma('dart2js:noInline')
  static MCPGatewayKey getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<MCPGatewayKey>(
          MCPGatewayKey.$_createMessage);
  static MCPGatewayKey? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get name => $_getSZ(1);
  @$pb.TagNumber(2)
  set name($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasName() => $_has(1);
  @$pb.TagNumber(2)
  void clearName() => $_clearField(2);

  /// The first characters of the secret, to tell keys apart.
  @$pb.TagNumber(3)
  $core.String get prefix => $_getSZ(2);
  @$pb.TagNumber(3)
  set prefix($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasPrefix() => $_has(2);
  @$pb.TagNumber(3)
  void clearPrefix() => $_clearField(3);

  /// What the key may use. Without grants it may use nothing.
  @$pb.TagNumber(4)
  $pb.PbList<MCPGatewayGrant> get grants => $_getList(3);

  /// User ID of who created the key. Empty for the root token.
  @$pb.TagNumber(5)
  $core.String get createdBy => $_getSZ(4);
  @$pb.TagNumber(5)
  set createdBy($core.String value) => $_setString(4, value);
  @$pb.TagNumber(5)
  $core.bool hasCreatedBy() => $_has(4);
  @$pb.TagNumber(5)
  void clearCreatedBy() => $_clearField(5);

  @$pb.TagNumber(6)
  $0.Timestamp get createdAt => $_getN(5);
  @$pb.TagNumber(6)
  set createdAt($0.Timestamp value) => $_setField(6, value);
  @$pb.TagNumber(6)
  $core.bool hasCreatedAt() => $_has(5);
  @$pb.TagNumber(6)
  void clearCreatedAt() => $_clearField(6);
  @$pb.TagNumber(6)
  $0.Timestamp ensureCreatedAt() => $_ensure(5);

  /// Empty means the key does not expire.
  @$pb.TagNumber(7)
  $0.Timestamp get expiresAt => $_getN(6);
  @$pb.TagNumber(7)
  set expiresAt($0.Timestamp value) => $_setField(7, value);
  @$pb.TagNumber(7)
  $core.bool hasExpiresAt() => $_has(6);
  @$pb.TagNumber(7)
  void clearExpiresAt() => $_clearField(7);
  @$pb.TagNumber(7)
  $0.Timestamp ensureExpiresAt() => $_ensure(6);

  /// When the key was last accepted. It can lag behind by a minute.
  @$pb.TagNumber(8)
  $0.Timestamp get lastUsedAt => $_getN(7);
  @$pb.TagNumber(8)
  set lastUsedAt($0.Timestamp value) => $_setField(8, value);
  @$pb.TagNumber(8)
  $core.bool hasLastUsedAt() => $_has(7);
  @$pb.TagNumber(8)
  void clearLastUsedAt() => $_clearField(8);
  @$pb.TagNumber(8)
  $0.Timestamp ensureLastUsedAt() => $_ensure(7);

  @$pb.TagNumber(9)
  $core.bool get revoked => $_getBF(8);
  @$pb.TagNumber(9)
  set revoked($core.bool value) => $_setBool(8, value);
  @$pb.TagNumber(9)
  $core.bool hasRevoked() => $_has(8);
  @$pb.TagNumber(9)
  void clearRevoked() => $_clearField(9);

  @$pb.TagNumber(100)
  $core.String get workspaceId => $_getSZ(9);
  @$pb.TagNumber(100)
  set workspaceId($core.String value) => $_setString(9, value);
  @$pb.TagNumber(100)
  $core.bool hasWorkspaceId() => $_has(9);
  @$pb.TagNumber(100)
  void clearWorkspaceId() => $_clearField(100);
}

/// MCPGatewayGrant lets a key use tools of one MCP server. The server's own
/// tool_filter still applies.
class MCPGatewayGrant extends $pb.GeneratedMessage {
  factory MCPGatewayGrant({
    $core.String? serverId,
    $core.bool? allTools,
    $core.Iterable<$core.String>? tools,
  }) {
    final result = MCPGatewayGrant._();
    if (serverId != null) result.serverId = serverId;
    if (allTools != null) result.allTools = allTools;
    if (tools != null) result.tools.addAll(tools);
    return result;
  }

  MCPGatewayGrant._();

  factory MCPGatewayGrant.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      MCPGatewayGrant()..mergeFromBuffer(data, registry);
  factory MCPGatewayGrant.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      MCPGatewayGrant()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'MCPGatewayGrant',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: MCPGatewayGrant.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'serverId')
    ..aOB(2, _omitFieldNames ? '' : 'allTools')
    ..pPS(3, _omitFieldNames ? '' : 'tools')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  MCPGatewayGrant clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  MCPGatewayGrant copyWith(void Function(MCPGatewayGrant) updates) =>
      super.copyWith((message) => updates(message as MCPGatewayGrant))
          as MCPGatewayGrant;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use MCPGatewayGrant() / MCPGatewayGrant.new instead')
  static MCPGatewayGrant create() => MCPGatewayGrant._();
  static $pb.GeneratedMessage $_createMessage() => MCPGatewayGrant._();
  @$core.override
  MCPGatewayGrant createEmptyInstance() => MCPGatewayGrant._();
  @$core.pragma('dart2js:noInline')
  static MCPGatewayGrant getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<MCPGatewayGrant>(
          MCPGatewayGrant.$_createMessage);
  static MCPGatewayGrant? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get serverId => $_getSZ(0);
  @$pb.TagNumber(1)
  set serverId($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasServerId() => $_has(0);
  @$pb.TagNumber(1)
  void clearServerId() => $_clearField(1);

  /// Every tool of the server, those it gets later included.
  @$pb.TagNumber(2)
  $core.bool get allTools => $_getBF(1);
  @$pb.TagNumber(2)
  set allTools($core.bool value) => $_setBool(1, value);
  @$pb.TagNumber(2)
  $core.bool hasAllTools() => $_has(1);
  @$pb.TagNumber(2)
  void clearAllTools() => $_clearField(2);

  /// The tools by the names the server gives them. Without all_tools, an empty
  /// list grants nothing, unlike an empty tool_filter.
  @$pb.TagNumber(3)
  $pb.PbList<$core.String> get tools => $_getList(2);
}

class ListMCPGatewayKeysRequest extends $pb.GeneratedMessage {
  factory ListMCPGatewayKeysRequest() => ListMCPGatewayKeysRequest._();

  ListMCPGatewayKeysRequest._();

  factory ListMCPGatewayKeysRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListMCPGatewayKeysRequest()..mergeFromBuffer(data, registry);
  factory ListMCPGatewayKeysRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListMCPGatewayKeysRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListMCPGatewayKeysRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: ListMCPGatewayKeysRequest.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListMCPGatewayKeysRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListMCPGatewayKeysRequest copyWith(
          void Function(ListMCPGatewayKeysRequest) updates) =>
      super.copyWith((message) => updates(message as ListMCPGatewayKeysRequest))
          as ListMCPGatewayKeysRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ListMCPGatewayKeysRequest() / ListMCPGatewayKeysRequest.new instead')
  static ListMCPGatewayKeysRequest create() => ListMCPGatewayKeysRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      ListMCPGatewayKeysRequest._();
  @$core.override
  ListMCPGatewayKeysRequest createEmptyInstance() =>
      ListMCPGatewayKeysRequest._();
  @$core.pragma('dart2js:noInline')
  static ListMCPGatewayKeysRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ListMCPGatewayKeysRequest>(
          ListMCPGatewayKeysRequest.$_createMessage);
  static ListMCPGatewayKeysRequest? _defaultInstance;
}

class ListMCPGatewayKeysResponse extends $pb.GeneratedMessage {
  factory ListMCPGatewayKeysResponse({
    $core.Iterable<MCPGatewayKey>? keys,
  }) {
    final result = ListMCPGatewayKeysResponse._();
    if (keys != null) result.keys.addAll(keys);
    return result;
  }

  ListMCPGatewayKeysResponse._();

  factory ListMCPGatewayKeysResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListMCPGatewayKeysResponse()..mergeFromBuffer(data, registry);
  factory ListMCPGatewayKeysResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListMCPGatewayKeysResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListMCPGatewayKeysResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: ListMCPGatewayKeysResponse.$_createMessage)
    ..pPM<MCPGatewayKey>(1, _omitFieldNames ? '' : 'keys',
        subBuilder: MCPGatewayKey.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListMCPGatewayKeysResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListMCPGatewayKeysResponse copyWith(
          void Function(ListMCPGatewayKeysResponse) updates) =>
      super.copyWith(
              (message) => updates(message as ListMCPGatewayKeysResponse))
          as ListMCPGatewayKeysResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ListMCPGatewayKeysResponse() / ListMCPGatewayKeysResponse.new instead')
  static ListMCPGatewayKeysResponse create() => ListMCPGatewayKeysResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      ListMCPGatewayKeysResponse._();
  @$core.override
  ListMCPGatewayKeysResponse createEmptyInstance() =>
      ListMCPGatewayKeysResponse._();
  @$core.pragma('dart2js:noInline')
  static ListMCPGatewayKeysResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ListMCPGatewayKeysResponse>(
          ListMCPGatewayKeysResponse.$_createMessage);
  static ListMCPGatewayKeysResponse? _defaultInstance;

  /// Newest first, revoked and expired ones included.
  @$pb.TagNumber(1)
  $pb.PbList<MCPGatewayKey> get keys => $_getList(0);
}

class CreateMCPGatewayKeyRequest extends $pb.GeneratedMessage {
  factory CreateMCPGatewayKeyRequest({
    $core.String? name,
    $core.Iterable<MCPGatewayGrant>? grants,
    $0.Timestamp? expiresAt,
  }) {
    final result = CreateMCPGatewayKeyRequest._();
    if (name != null) result.name = name;
    if (grants != null) result.grants.addAll(grants);
    if (expiresAt != null) result.expiresAt = expiresAt;
    return result;
  }

  CreateMCPGatewayKeyRequest._();

  factory CreateMCPGatewayKeyRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateMCPGatewayKeyRequest()..mergeFromBuffer(data, registry);
  factory CreateMCPGatewayKeyRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateMCPGatewayKeyRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'CreateMCPGatewayKeyRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: CreateMCPGatewayKeyRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'name')
    ..pPM<MCPGatewayGrant>(2, _omitFieldNames ? '' : 'grants',
        subBuilder: MCPGatewayGrant.$_createMessage)
    ..aOM<$0.Timestamp>(3, _omitFieldNames ? '' : 'expiresAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateMCPGatewayKeyRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateMCPGatewayKeyRequest copyWith(
          void Function(CreateMCPGatewayKeyRequest) updates) =>
      super.copyWith(
              (message) => updates(message as CreateMCPGatewayKeyRequest))
          as CreateMCPGatewayKeyRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use CreateMCPGatewayKeyRequest() / CreateMCPGatewayKeyRequest.new instead')
  static CreateMCPGatewayKeyRequest create() => CreateMCPGatewayKeyRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      CreateMCPGatewayKeyRequest._();
  @$core.override
  CreateMCPGatewayKeyRequest createEmptyInstance() =>
      CreateMCPGatewayKeyRequest._();
  @$core.pragma('dart2js:noInline')
  static CreateMCPGatewayKeyRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<CreateMCPGatewayKeyRequest>(
          CreateMCPGatewayKeyRequest.$_createMessage);
  static CreateMCPGatewayKeyRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get name => $_getSZ(0);
  @$pb.TagNumber(1)
  set name($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasName() => $_has(0);
  @$pb.TagNumber(1)
  void clearName() => $_clearField(1);

  @$pb.TagNumber(2)
  $pb.PbList<MCPGatewayGrant> get grants => $_getList(1);

  @$pb.TagNumber(3)
  $0.Timestamp get expiresAt => $_getN(2);
  @$pb.TagNumber(3)
  set expiresAt($0.Timestamp value) => $_setField(3, value);
  @$pb.TagNumber(3)
  $core.bool hasExpiresAt() => $_has(2);
  @$pb.TagNumber(3)
  void clearExpiresAt() => $_clearField(3);
  @$pb.TagNumber(3)
  $0.Timestamp ensureExpiresAt() => $_ensure(2);
}

class CreateMCPGatewayKeyResponse extends $pb.GeneratedMessage {
  factory CreateMCPGatewayKeyResponse({
    MCPGatewayKey? key,
    $core.String? secret,
  }) {
    final result = CreateMCPGatewayKeyResponse._();
    if (key != null) result.key = key;
    if (secret != null) result.secret = secret;
    return result;
  }

  CreateMCPGatewayKeyResponse._();

  factory CreateMCPGatewayKeyResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateMCPGatewayKeyResponse()..mergeFromBuffer(data, registry);
  factory CreateMCPGatewayKeyResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      CreateMCPGatewayKeyResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'CreateMCPGatewayKeyResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: CreateMCPGatewayKeyResponse.$_createMessage)
    ..aOM<MCPGatewayKey>(1, _omitFieldNames ? '' : 'key',
        subBuilder: MCPGatewayKey.$_createMessage)
    ..aOS(2, _omitFieldNames ? '' : 'secret')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateMCPGatewayKeyResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  CreateMCPGatewayKeyResponse copyWith(
          void Function(CreateMCPGatewayKeyResponse) updates) =>
      super.copyWith(
              (message) => updates(message as CreateMCPGatewayKeyResponse))
          as CreateMCPGatewayKeyResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use CreateMCPGatewayKeyResponse() / CreateMCPGatewayKeyResponse.new instead')
  static CreateMCPGatewayKeyResponse create() =>
      CreateMCPGatewayKeyResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      CreateMCPGatewayKeyResponse._();
  @$core.override
  CreateMCPGatewayKeyResponse createEmptyInstance() =>
      CreateMCPGatewayKeyResponse._();
  @$core.pragma('dart2js:noInline')
  static CreateMCPGatewayKeyResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<CreateMCPGatewayKeyResponse>(
          CreateMCPGatewayKeyResponse.$_createMessage);
  static CreateMCPGatewayKeyResponse? _defaultInstance;

  @$pb.TagNumber(1)
  MCPGatewayKey get key => $_getN(0);
  @$pb.TagNumber(1)
  set key(MCPGatewayKey value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasKey() => $_has(0);
  @$pb.TagNumber(1)
  void clearKey() => $_clearField(1);
  @$pb.TagNumber(1)
  MCPGatewayKey ensureKey() => $_ensure(0);

  /// The plaintext. It is never returned again.
  @$pb.TagNumber(2)
  $core.String get secret => $_getSZ(1);
  @$pb.TagNumber(2)
  set secret($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasSecret() => $_has(1);
  @$pb.TagNumber(2)
  void clearSecret() => $_clearField(2);
}

class UpdateMCPGatewayKeyRequest extends $pb.GeneratedMessage {
  factory UpdateMCPGatewayKeyRequest({
    $core.String? id,
    $core.Iterable<MCPGatewayGrant>? grants,
  }) {
    final result = UpdateMCPGatewayKeyRequest._();
    if (id != null) result.id = id;
    if (grants != null) result.grants.addAll(grants);
    return result;
  }

  UpdateMCPGatewayKeyRequest._();

  factory UpdateMCPGatewayKeyRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateMCPGatewayKeyRequest()..mergeFromBuffer(data, registry);
  factory UpdateMCPGatewayKeyRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateMCPGatewayKeyRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'UpdateMCPGatewayKeyRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: UpdateMCPGatewayKeyRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..pPM<MCPGatewayGrant>(2, _omitFieldNames ? '' : 'grants',
        subBuilder: MCPGatewayGrant.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateMCPGatewayKeyRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateMCPGatewayKeyRequest copyWith(
          void Function(UpdateMCPGatewayKeyRequest) updates) =>
      super.copyWith(
              (message) => updates(message as UpdateMCPGatewayKeyRequest))
          as UpdateMCPGatewayKeyRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use UpdateMCPGatewayKeyRequest() / UpdateMCPGatewayKeyRequest.new instead')
  static UpdateMCPGatewayKeyRequest create() => UpdateMCPGatewayKeyRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      UpdateMCPGatewayKeyRequest._();
  @$core.override
  UpdateMCPGatewayKeyRequest createEmptyInstance() =>
      UpdateMCPGatewayKeyRequest._();
  @$core.pragma('dart2js:noInline')
  static UpdateMCPGatewayKeyRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<UpdateMCPGatewayKeyRequest>(
          UpdateMCPGatewayKeyRequest.$_createMessage);
  static UpdateMCPGatewayKeyRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  /// Replaces all grants.
  @$pb.TagNumber(2)
  $pb.PbList<MCPGatewayGrant> get grants => $_getList(1);
}

class UpdateMCPGatewayKeyResponse extends $pb.GeneratedMessage {
  factory UpdateMCPGatewayKeyResponse({
    MCPGatewayKey? key,
  }) {
    final result = UpdateMCPGatewayKeyResponse._();
    if (key != null) result.key = key;
    return result;
  }

  UpdateMCPGatewayKeyResponse._();

  factory UpdateMCPGatewayKeyResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateMCPGatewayKeyResponse()..mergeFromBuffer(data, registry);
  factory UpdateMCPGatewayKeyResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateMCPGatewayKeyResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'UpdateMCPGatewayKeyResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: UpdateMCPGatewayKeyResponse.$_createMessage)
    ..aOM<MCPGatewayKey>(1, _omitFieldNames ? '' : 'key',
        subBuilder: MCPGatewayKey.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateMCPGatewayKeyResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateMCPGatewayKeyResponse copyWith(
          void Function(UpdateMCPGatewayKeyResponse) updates) =>
      super.copyWith(
              (message) => updates(message as UpdateMCPGatewayKeyResponse))
          as UpdateMCPGatewayKeyResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use UpdateMCPGatewayKeyResponse() / UpdateMCPGatewayKeyResponse.new instead')
  static UpdateMCPGatewayKeyResponse create() =>
      UpdateMCPGatewayKeyResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      UpdateMCPGatewayKeyResponse._();
  @$core.override
  UpdateMCPGatewayKeyResponse createEmptyInstance() =>
      UpdateMCPGatewayKeyResponse._();
  @$core.pragma('dart2js:noInline')
  static UpdateMCPGatewayKeyResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<UpdateMCPGatewayKeyResponse>(
          UpdateMCPGatewayKeyResponse.$_createMessage);
  static UpdateMCPGatewayKeyResponse? _defaultInstance;

  @$pb.TagNumber(1)
  MCPGatewayKey get key => $_getN(0);
  @$pb.TagNumber(1)
  set key(MCPGatewayKey value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasKey() => $_has(0);
  @$pb.TagNumber(1)
  void clearKey() => $_clearField(1);
  @$pb.TagNumber(1)
  MCPGatewayKey ensureKey() => $_ensure(0);
}

class RevokeMCPGatewayKeyRequest extends $pb.GeneratedMessage {
  factory RevokeMCPGatewayKeyRequest({
    $core.String? id,
  }) {
    final result = RevokeMCPGatewayKeyRequest._();
    if (id != null) result.id = id;
    return result;
  }

  RevokeMCPGatewayKeyRequest._();

  factory RevokeMCPGatewayKeyRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      RevokeMCPGatewayKeyRequest()..mergeFromBuffer(data, registry);
  factory RevokeMCPGatewayKeyRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      RevokeMCPGatewayKeyRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'RevokeMCPGatewayKeyRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: RevokeMCPGatewayKeyRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  RevokeMCPGatewayKeyRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  RevokeMCPGatewayKeyRequest copyWith(
          void Function(RevokeMCPGatewayKeyRequest) updates) =>
      super.copyWith(
              (message) => updates(message as RevokeMCPGatewayKeyRequest))
          as RevokeMCPGatewayKeyRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use RevokeMCPGatewayKeyRequest() / RevokeMCPGatewayKeyRequest.new instead')
  static RevokeMCPGatewayKeyRequest create() => RevokeMCPGatewayKeyRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      RevokeMCPGatewayKeyRequest._();
  @$core.override
  RevokeMCPGatewayKeyRequest createEmptyInstance() =>
      RevokeMCPGatewayKeyRequest._();
  @$core.pragma('dart2js:noInline')
  static RevokeMCPGatewayKeyRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<RevokeMCPGatewayKeyRequest>(
          RevokeMCPGatewayKeyRequest.$_createMessage);
  static RevokeMCPGatewayKeyRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);
}

class RevokeMCPGatewayKeyResponse extends $pb.GeneratedMessage {
  factory RevokeMCPGatewayKeyResponse({
    MCPGatewayKey? key,
  }) {
    final result = RevokeMCPGatewayKeyResponse._();
    if (key != null) result.key = key;
    return result;
  }

  RevokeMCPGatewayKeyResponse._();

  factory RevokeMCPGatewayKeyResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      RevokeMCPGatewayKeyResponse()..mergeFromBuffer(data, registry);
  factory RevokeMCPGatewayKeyResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      RevokeMCPGatewayKeyResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'RevokeMCPGatewayKeyResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: RevokeMCPGatewayKeyResponse.$_createMessage)
    ..aOM<MCPGatewayKey>(1, _omitFieldNames ? '' : 'key',
        subBuilder: MCPGatewayKey.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  RevokeMCPGatewayKeyResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  RevokeMCPGatewayKeyResponse copyWith(
          void Function(RevokeMCPGatewayKeyResponse) updates) =>
      super.copyWith(
              (message) => updates(message as RevokeMCPGatewayKeyResponse))
          as RevokeMCPGatewayKeyResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use RevokeMCPGatewayKeyResponse() / RevokeMCPGatewayKeyResponse.new instead')
  static RevokeMCPGatewayKeyResponse create() =>
      RevokeMCPGatewayKeyResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      RevokeMCPGatewayKeyResponse._();
  @$core.override
  RevokeMCPGatewayKeyResponse createEmptyInstance() =>
      RevokeMCPGatewayKeyResponse._();
  @$core.pragma('dart2js:noInline')
  static RevokeMCPGatewayKeyResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<RevokeMCPGatewayKeyResponse>(
          RevokeMCPGatewayKeyResponse.$_createMessage);
  static RevokeMCPGatewayKeyResponse? _defaultInstance;

  @$pb.TagNumber(1)
  MCPGatewayKey get key => $_getN(0);
  @$pb.TagNumber(1)
  set key(MCPGatewayKey value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasKey() => $_has(0);
  @$pb.TagNumber(1)
  void clearKey() => $_clearField(1);
  @$pb.TagNumber(1)
  MCPGatewayKey ensureKey() => $_ensure(0);
}

/// MCPGatewayCall is the record of one tools/call or tools/list. What the server
/// returned is not in it.
class MCPGatewayCall extends $pb.GeneratedMessage {
  factory MCPGatewayCall({
    $core.String? id,
    $0.Timestamp? startedAt,
    $fixnum.Int64? durationMs,
    $core.String? keyId,
    $core.String? keyName,
    $core.String? serverId,
    $core.String? method,
    $core.String? tool,
    MCPGatewayCallResult? result,
    $core.String? errorCode,
    $core.String? arguments,
    $fixnum.Int64? argumentsSize,
    $core.bool? argumentsTruncated,
    $0.Timestamp? expiresAt,
    $core.String? workspaceId,
  }) {
    final result$ = MCPGatewayCall._();
    if (id != null) result$.id = id;
    if (startedAt != null) result$.startedAt = startedAt;
    if (durationMs != null) result$.durationMs = durationMs;
    if (keyId != null) result$.keyId = keyId;
    if (keyName != null) result$.keyName = keyName;
    if (serverId != null) result$.serverId = serverId;
    if (method != null) result$.method = method;
    if (tool != null) result$.tool = tool;
    if (result != null) result$.result = result;
    if (errorCode != null) result$.errorCode = errorCode;
    if (arguments != null) result$.arguments = arguments;
    if (argumentsSize != null) result$.argumentsSize = argumentsSize;
    if (argumentsTruncated != null)
      result$.argumentsTruncated = argumentsTruncated;
    if (expiresAt != null) result$.expiresAt = expiresAt;
    if (workspaceId != null) result$.workspaceId = workspaceId;
    return result$;
  }

  MCPGatewayCall._();

  factory MCPGatewayCall.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      MCPGatewayCall()..mergeFromBuffer(data, registry);
  factory MCPGatewayCall.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      MCPGatewayCall()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'MCPGatewayCall',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: MCPGatewayCall.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'id')
    ..aOM<$0.Timestamp>(2, _omitFieldNames ? '' : 'startedAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aInt64(3, _omitFieldNames ? '' : 'durationMs')
    ..aOS(4, _omitFieldNames ? '' : 'keyId')
    ..aOS(5, _omitFieldNames ? '' : 'keyName')
    ..aOS(6, _omitFieldNames ? '' : 'serverId')
    ..aOS(7, _omitFieldNames ? '' : 'method')
    ..aOS(8, _omitFieldNames ? '' : 'tool')
    ..aE<MCPGatewayCallResult>(9, _omitFieldNames ? '' : 'result',
        enumValues: MCPGatewayCallResult.values)
    ..aOS(10, _omitFieldNames ? '' : 'errorCode')
    ..aOS(11, _omitFieldNames ? '' : 'arguments')
    ..aInt64(12, _omitFieldNames ? '' : 'argumentsSize')
    ..aOB(13, _omitFieldNames ? '' : 'argumentsTruncated')
    ..aOM<$0.Timestamp>(14, _omitFieldNames ? '' : 'expiresAt',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOS(100, _omitFieldNames ? '' : 'workspaceId')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  MCPGatewayCall clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  MCPGatewayCall copyWith(void Function(MCPGatewayCall) updates) =>
      super.copyWith((message) => updates(message as MCPGatewayCall))
          as MCPGatewayCall;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use MCPGatewayCall() / MCPGatewayCall.new instead')
  static MCPGatewayCall create() => MCPGatewayCall._();
  static $pb.GeneratedMessage $_createMessage() => MCPGatewayCall._();
  @$core.override
  MCPGatewayCall createEmptyInstance() => MCPGatewayCall._();
  @$core.pragma('dart2js:noInline')
  static MCPGatewayCall getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<MCPGatewayCall>(
          MCPGatewayCall.$_createMessage);
  static MCPGatewayCall? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get id => $_getSZ(0);
  @$pb.TagNumber(1)
  set id($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasId() => $_has(0);
  @$pb.TagNumber(1)
  void clearId() => $_clearField(1);

  @$pb.TagNumber(2)
  $0.Timestamp get startedAt => $_getN(1);
  @$pb.TagNumber(2)
  set startedAt($0.Timestamp value) => $_setField(2, value);
  @$pb.TagNumber(2)
  $core.bool hasStartedAt() => $_has(1);
  @$pb.TagNumber(2)
  void clearStartedAt() => $_clearField(2);
  @$pb.TagNumber(2)
  $0.Timestamp ensureStartedAt() => $_ensure(1);

  @$pb.TagNumber(3)
  $fixnum.Int64 get durationMs => $_getI64(2);
  @$pb.TagNumber(3)
  set durationMs($fixnum.Int64 value) => $_setInt64(2, value);
  @$pb.TagNumber(3)
  $core.bool hasDurationMs() => $_has(2);
  @$pb.TagNumber(3)
  void clearDurationMs() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get keyId => $_getSZ(3);
  @$pb.TagNumber(4)
  set keyId($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasKeyId() => $_has(3);
  @$pb.TagNumber(4)
  void clearKeyId() => $_clearField(4);

  /// As it was at the time of the call, like server_id: both outlive the key and
  /// the server.
  @$pb.TagNumber(5)
  $core.String get keyName => $_getSZ(4);
  @$pb.TagNumber(5)
  set keyName($core.String value) => $_setString(4, value);
  @$pb.TagNumber(5)
  $core.bool hasKeyName() => $_has(4);
  @$pb.TagNumber(5)
  void clearKeyName() => $_clearField(5);

  @$pb.TagNumber(6)
  $core.String get serverId => $_getSZ(5);
  @$pb.TagNumber(6)
  set serverId($core.String value) => $_setString(5, value);
  @$pb.TagNumber(6)
  $core.bool hasServerId() => $_has(5);
  @$pb.TagNumber(6)
  void clearServerId() => $_clearField(6);

  /// tools/call or tools/list.
  @$pb.TagNumber(7)
  $core.String get method => $_getSZ(6);
  @$pb.TagNumber(7)
  set method($core.String value) => $_setString(6, value);
  @$pb.TagNumber(7)
  $core.bool hasMethod() => $_has(6);
  @$pb.TagNumber(7)
  void clearMethod() => $_clearField(7);

  /// Empty for tools/list.
  @$pb.TagNumber(8)
  $core.String get tool => $_getSZ(7);
  @$pb.TagNumber(8)
  set tool($core.String value) => $_setString(7, value);
  @$pb.TagNumber(8)
  $core.bool hasTool() => $_has(7);
  @$pb.TagNumber(8)
  void clearTool() => $_clearField(8);

  @$pb.TagNumber(9)
  MCPGatewayCallResult get result => $_getN(8);
  @$pb.TagNumber(9)
  set result(MCPGatewayCallResult value) => $_setField(9, value);
  @$pb.TagNumber(9)
  $core.bool hasResult() => $_has(8);
  @$pb.TagNumber(9)
  void clearResult() => $_clearField(9);

  /// A short code for what went wrong, never the server's own words.
  @$pb.TagNumber(10)
  $core.String get errorCode => $_getSZ(9);
  @$pb.TagNumber(10)
  set errorCode($core.String value) => $_setString(9, value);
  @$pb.TagNumber(10)
  $core.bool hasErrorCode() => $_has(9);
  @$pb.TagNumber(10)
  void clearErrorCode() => $_clearField(10);

  /// The arguments as JSON with secrets removed, cut to 4096 bytes. What is
  /// secret is told by the names of the fields, so others can still hold one.
  @$pb.TagNumber(11)
  $core.String get arguments => $_getSZ(10);
  @$pb.TagNumber(11)
  set arguments($core.String value) => $_setString(10, value);
  @$pb.TagNumber(11)
  $core.bool hasArguments() => $_has(10);
  @$pb.TagNumber(11)
  void clearArguments() => $_clearField(11);

  /// How long the arguments were before.
  @$pb.TagNumber(12)
  $fixnum.Int64 get argumentsSize => $_getI64(11);
  @$pb.TagNumber(12)
  set argumentsSize($fixnum.Int64 value) => $_setInt64(11, value);
  @$pb.TagNumber(12)
  $core.bool hasArgumentsSize() => $_has(11);
  @$pb.TagNumber(12)
  void clearArgumentsSize() => $_clearField(12);

  @$pb.TagNumber(13)
  $core.bool get argumentsTruncated => $_getBF(12);
  @$pb.TagNumber(13)
  set argumentsTruncated($core.bool value) => $_setBool(12, value);
  @$pb.TagNumber(13)
  $core.bool hasArgumentsTruncated() => $_has(12);
  @$pb.TagNumber(13)
  void clearArgumentsTruncated() => $_clearField(13);

  /// When the record is deleted.
  @$pb.TagNumber(14)
  $0.Timestamp get expiresAt => $_getN(13);
  @$pb.TagNumber(14)
  set expiresAt($0.Timestamp value) => $_setField(14, value);
  @$pb.TagNumber(14)
  $core.bool hasExpiresAt() => $_has(13);
  @$pb.TagNumber(14)
  void clearExpiresAt() => $_clearField(14);
  @$pb.TagNumber(14)
  $0.Timestamp ensureExpiresAt() => $_ensure(13);

  @$pb.TagNumber(100)
  $core.String get workspaceId => $_getSZ(14);
  @$pb.TagNumber(100)
  set workspaceId($core.String value) => $_setString(14, value);
  @$pb.TagNumber(100)
  $core.bool hasWorkspaceId() => $_has(14);
  @$pb.TagNumber(100)
  void clearWorkspaceId() => $_clearField(100);
}

class ListMCPGatewayCallsRequest extends $pb.GeneratedMessage {
  factory ListMCPGatewayCallsRequest({
    $core.String? keyId,
    $core.String? serverId,
    $core.String? tool,
    MCPGatewayCallResult? result,
    $0.Timestamp? from,
    $0.Timestamp? to,
    $core.int? pageSize,
    $core.String? pageToken,
  }) {
    final result$ = ListMCPGatewayCallsRequest._();
    if (keyId != null) result$.keyId = keyId;
    if (serverId != null) result$.serverId = serverId;
    if (tool != null) result$.tool = tool;
    if (result != null) result$.result = result;
    if (from != null) result$.from = from;
    if (to != null) result$.to = to;
    if (pageSize != null) result$.pageSize = pageSize;
    if (pageToken != null) result$.pageToken = pageToken;
    return result$;
  }

  ListMCPGatewayCallsRequest._();

  factory ListMCPGatewayCallsRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListMCPGatewayCallsRequest()..mergeFromBuffer(data, registry);
  factory ListMCPGatewayCallsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListMCPGatewayCallsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListMCPGatewayCallsRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: ListMCPGatewayCallsRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'keyId')
    ..aOS(2, _omitFieldNames ? '' : 'serverId')
    ..aOS(3, _omitFieldNames ? '' : 'tool')
    ..aE<MCPGatewayCallResult>(4, _omitFieldNames ? '' : 'result',
        enumValues: MCPGatewayCallResult.values)
    ..aOM<$0.Timestamp>(5, _omitFieldNames ? '' : 'from',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aOM<$0.Timestamp>(6, _omitFieldNames ? '' : 'to',
        subBuilder: $0.Timestamp.$_createMessage)
    ..aI(7, _omitFieldNames ? '' : 'pageSize')
    ..aOS(8, _omitFieldNames ? '' : 'pageToken')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListMCPGatewayCallsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListMCPGatewayCallsRequest copyWith(
          void Function(ListMCPGatewayCallsRequest) updates) =>
      super.copyWith(
              (message) => updates(message as ListMCPGatewayCallsRequest))
          as ListMCPGatewayCallsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ListMCPGatewayCallsRequest() / ListMCPGatewayCallsRequest.new instead')
  static ListMCPGatewayCallsRequest create() => ListMCPGatewayCallsRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      ListMCPGatewayCallsRequest._();
  @$core.override
  ListMCPGatewayCallsRequest createEmptyInstance() =>
      ListMCPGatewayCallsRequest._();
  @$core.pragma('dart2js:noInline')
  static ListMCPGatewayCallsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ListMCPGatewayCallsRequest>(
          ListMCPGatewayCallsRequest.$_createMessage);
  static ListMCPGatewayCallsRequest? _defaultInstance;

  /// Each filter applies when it is set.
  @$pb.TagNumber(1)
  $core.String get keyId => $_getSZ(0);
  @$pb.TagNumber(1)
  set keyId($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasKeyId() => $_has(0);
  @$pb.TagNumber(1)
  void clearKeyId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get serverId => $_getSZ(1);
  @$pb.TagNumber(2)
  set serverId($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasServerId() => $_has(1);
  @$pb.TagNumber(2)
  void clearServerId() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get tool => $_getSZ(2);
  @$pb.TagNumber(3)
  set tool($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasTool() => $_has(2);
  @$pb.TagNumber(3)
  void clearTool() => $_clearField(3);

  @$pb.TagNumber(4)
  MCPGatewayCallResult get result => $_getN(3);
  @$pb.TagNumber(4)
  set result(MCPGatewayCallResult value) => $_setField(4, value);
  @$pb.TagNumber(4)
  $core.bool hasResult() => $_has(3);
  @$pb.TagNumber(4)
  void clearResult() => $_clearField(4);

  /// started_at from this time on.
  @$pb.TagNumber(5)
  $0.Timestamp get from => $_getN(4);
  @$pb.TagNumber(5)
  set from($0.Timestamp value) => $_setField(5, value);
  @$pb.TagNumber(5)
  $core.bool hasFrom() => $_has(4);
  @$pb.TagNumber(5)
  void clearFrom() => $_clearField(5);
  @$pb.TagNumber(5)
  $0.Timestamp ensureFrom() => $_ensure(4);

  /// started_at before this time.
  @$pb.TagNumber(6)
  $0.Timestamp get to => $_getN(5);
  @$pb.TagNumber(6)
  set to($0.Timestamp value) => $_setField(6, value);
  @$pb.TagNumber(6)
  $core.bool hasTo() => $_has(5);
  @$pb.TagNumber(6)
  void clearTo() => $_clearField(6);
  @$pb.TagNumber(6)
  $0.Timestamp ensureTo() => $_ensure(5);

  /// 50 when not set, at most 200.
  @$pb.TagNumber(7)
  $core.int get pageSize => $_getIZ(6);
  @$pb.TagNumber(7)
  set pageSize($core.int value) => $_setSignedInt32(6, value);
  @$pb.TagNumber(7)
  $core.bool hasPageSize() => $_has(6);
  @$pb.TagNumber(7)
  void clearPageSize() => $_clearField(7);

  @$pb.TagNumber(8)
  $core.String get pageToken => $_getSZ(7);
  @$pb.TagNumber(8)
  set pageToken($core.String value) => $_setString(7, value);
  @$pb.TagNumber(8)
  $core.bool hasPageToken() => $_has(7);
  @$pb.TagNumber(8)
  void clearPageToken() => $_clearField(8);
}

class ListMCPGatewayCallsResponse extends $pb.GeneratedMessage {
  factory ListMCPGatewayCallsResponse({
    $core.Iterable<MCPGatewayCall>? calls,
    $core.String? nextPageToken,
  }) {
    final result = ListMCPGatewayCallsResponse._();
    if (calls != null) result.calls.addAll(calls);
    if (nextPageToken != null) result.nextPageToken = nextPageToken;
    return result;
  }

  ListMCPGatewayCallsResponse._();

  factory ListMCPGatewayCallsResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListMCPGatewayCallsResponse()..mergeFromBuffer(data, registry);
  factory ListMCPGatewayCallsResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListMCPGatewayCallsResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListMCPGatewayCallsResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: ListMCPGatewayCallsResponse.$_createMessage)
    ..pPM<MCPGatewayCall>(1, _omitFieldNames ? '' : 'calls',
        subBuilder: MCPGatewayCall.$_createMessage)
    ..aOS(2, _omitFieldNames ? '' : 'nextPageToken')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListMCPGatewayCallsResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListMCPGatewayCallsResponse copyWith(
          void Function(ListMCPGatewayCallsResponse) updates) =>
      super.copyWith(
              (message) => updates(message as ListMCPGatewayCallsResponse))
          as ListMCPGatewayCallsResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ListMCPGatewayCallsResponse() / ListMCPGatewayCallsResponse.new instead')
  static ListMCPGatewayCallsResponse create() =>
      ListMCPGatewayCallsResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      ListMCPGatewayCallsResponse._();
  @$core.override
  ListMCPGatewayCallsResponse createEmptyInstance() =>
      ListMCPGatewayCallsResponse._();
  @$core.pragma('dart2js:noInline')
  static ListMCPGatewayCallsResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ListMCPGatewayCallsResponse>(
          ListMCPGatewayCallsResponse.$_createMessage);
  static ListMCPGatewayCallsResponse? _defaultInstance;

  /// Newest first.
  @$pb.TagNumber(1)
  $pb.PbList<MCPGatewayCall> get calls => $_getList(0);

  @$pb.TagNumber(2)
  $core.String get nextPageToken => $_getSZ(1);
  @$pb.TagNumber(2)
  set nextPageToken($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasNextPageToken() => $_has(1);
  @$pb.TagNumber(2)
  void clearNextPageToken() => $_clearField(2);
}

class MCPGatewayServiceApi {
  final $pb.RpcClient _client;

  MCPGatewayServiceApi(this._client);

  /// Members may list keys. Only owners and admins may change them.
  $async.Future<ListMCPGatewayKeysResponse> listMCPGatewayKeys(
          $pb.ClientContext? ctx, ListMCPGatewayKeysRequest request) =>
      _client.invoke<ListMCPGatewayKeysResponse>(ctx, 'MCPGatewayService',
          'ListMCPGatewayKeys', request, ListMCPGatewayKeysResponse());
  $async.Future<CreateMCPGatewayKeyResponse> createMCPGatewayKey(
          $pb.ClientContext? ctx, CreateMCPGatewayKeyRequest request) =>
      _client.invoke<CreateMCPGatewayKeyResponse>(ctx, 'MCPGatewayService',
          'CreateMCPGatewayKey', request, CreateMCPGatewayKeyResponse());

  /// Replaces what a key may use. The next request with the key is held to it.
  $async.Future<UpdateMCPGatewayKeyResponse> updateMCPGatewayKey(
          $pb.ClientContext? ctx, UpdateMCPGatewayKeyRequest request) =>
      _client.invoke<UpdateMCPGatewayKeyResponse>(ctx, 'MCPGatewayService',
          'UpdateMCPGatewayKey', request, UpdateMCPGatewayKeyResponse());

  /// Revoking cannot be undone.
  $async.Future<RevokeMCPGatewayKeyResponse> revokeMCPGatewayKey(
          $pb.ClientContext? ctx, RevokeMCPGatewayKeyRequest request) =>
      _client.invoke<RevokeMCPGatewayKeyResponse>(ctx, 'MCPGatewayService',
          'RevokeMCPGatewayKey', request, RevokeMCPGatewayKeyResponse());

  /// Only for owners and admins.
  $async.Future<ListMCPGatewayCallsResponse> listMCPGatewayCalls(
          $pb.ClientContext? ctx, ListMCPGatewayCallsRequest request) =>
      _client.invoke<ListMCPGatewayCallsResponse>(ctx, 'MCPGatewayService',
          'ListMCPGatewayCalls', request, ListMCPGatewayCallsResponse());
}

const $core.bool _omitFieldNames =
    $core.bool.fromEnvironment('protobuf.omit_field_names');
const $core.bool _omitMessageNames =
    $core.bool.fromEnvironment('protobuf.omit_message_names');
