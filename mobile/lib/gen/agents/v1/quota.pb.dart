// This is a generated file - do not edit.
//
// Generated from agents/v1/quota.proto.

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

import 'quota.pbenum.dart';

export 'package:protobuf/protobuf.dart' show GeneratedMessageGenericExtensions;

export 'quota.pbenum.dart';

enum QuotaLimit_Limit { max, unlimited, notSet }

/// QuotaLimit is the limit on one resource.
class QuotaLimit extends $pb.GeneratedMessage {
  factory QuotaLimit({
    QuotaResource? resource,
    $fixnum.Int64? max,
    $core.bool? unlimited,
  }) {
    final result = QuotaLimit._();
    if (resource != null) result.resource = resource;
    if (max != null) result.max = max;
    if (unlimited != null) result.unlimited = unlimited;
    return result;
  }

  QuotaLimit._();

  factory QuotaLimit.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      QuotaLimit()..mergeFromBuffer(data, registry);
  factory QuotaLimit.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      QuotaLimit()..mergeFromJson(json, registry);

  static const $core.Map<$core.int, QuotaLimit_Limit> _QuotaLimit_LimitByTag = {
    2: QuotaLimit_Limit.max,
    3: QuotaLimit_Limit.unlimited,
    0: QuotaLimit_Limit.notSet
  };
  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'QuotaLimit',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: QuotaLimit.$_createMessage)
    ..oo(0, [2, 3])
    ..aE<QuotaResource>(1, _omitFieldNames ? '' : 'resource',
        enumValues: QuotaResource.values)
    ..aInt64(2, _omitFieldNames ? '' : 'max')
    ..aOB(3, _omitFieldNames ? '' : 'unlimited')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  QuotaLimit clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  QuotaLimit copyWith(void Function(QuotaLimit) updates) =>
      super.copyWith((message) => updates(message as QuotaLimit)) as QuotaLimit;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use QuotaLimit() / QuotaLimit.new instead')
  static QuotaLimit create() => QuotaLimit._();
  static $pb.GeneratedMessage $_createMessage() => QuotaLimit._();
  @$core.override
  QuotaLimit createEmptyInstance() => QuotaLimit._();
  @$core.pragma('dart2js:noInline')
  static QuotaLimit getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<QuotaLimit>(QuotaLimit.$_createMessage);
  static QuotaLimit? _defaultInstance;

  @$pb.TagNumber(2)
  @$pb.TagNumber(3)
  QuotaLimit_Limit whichLimit() => _QuotaLimit_LimitByTag[$_whichOneof(0)]!;
  @$pb.TagNumber(2)
  @$pb.TagNumber(3)
  void clearLimit() => $_clearField($_whichOneof(0));

  @$pb.TagNumber(1)
  QuotaResource get resource => $_getN(0);
  @$pb.TagNumber(1)
  set resource(QuotaResource value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasResource() => $_has(0);
  @$pb.TagNumber(1)
  void clearResource() => $_clearField(1);

  /// 0 or more. With 0 nothing can be added at all.
  @$pb.TagNumber(2)
  $fixnum.Int64 get max => $_getI64(1);
  @$pb.TagNumber(2)
  set max($fixnum.Int64 value) => $_setInt64(1, value);
  @$pb.TagNumber(2)
  $core.bool hasMax() => $_has(1);
  @$pb.TagNumber(2)
  void clearMax() => $_clearField(2);

  /// Only true is valid.
  @$pb.TagNumber(3)
  $core.bool get unlimited => $_getBF(2);
  @$pb.TagNumber(3)
  set unlimited($core.bool value) => $_setBool(2, value);
  @$pb.TagNumber(3)
  $core.bool hasUnlimited() => $_has(2);
  @$pb.TagNumber(3)
  void clearUnlimited() => $_clearField(3);
}

/// QuotaUsage is how much of one resource is in use.
class QuotaUsage extends $pb.GeneratedMessage {
  factory QuotaUsage({
    QuotaLimit? limit,
    QuotaLimitSource? source,
    $fixnum.Int64? used,
    $core.bool? usedUnknown,
  }) {
    final result = QuotaUsage._();
    if (limit != null) result.limit = limit;
    if (source != null) result.source = source;
    if (used != null) result.used = used;
    if (usedUnknown != null) result.usedUnknown = usedUnknown;
    return result;
  }

  QuotaUsage._();

  factory QuotaUsage.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      QuotaUsage()..mergeFromBuffer(data, registry);
  factory QuotaUsage.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      QuotaUsage()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'QuotaUsage',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: QuotaUsage.$_createMessage)
    ..aOM<QuotaLimit>(1, _omitFieldNames ? '' : 'limit',
        subBuilder: QuotaLimit.$_createMessage)
    ..aE<QuotaLimitSource>(2, _omitFieldNames ? '' : 'source',
        enumValues: QuotaLimitSource.values)
    ..aInt64(3, _omitFieldNames ? '' : 'used')
    ..aOB(4, _omitFieldNames ? '' : 'usedUnknown')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  QuotaUsage clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  QuotaUsage copyWith(void Function(QuotaUsage) updates) =>
      super.copyWith((message) => updates(message as QuotaUsage)) as QuotaUsage;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use QuotaUsage() / QuotaUsage.new instead')
  static QuotaUsage create() => QuotaUsage._();
  static $pb.GeneratedMessage $_createMessage() => QuotaUsage._();
  @$core.override
  QuotaUsage createEmptyInstance() => QuotaUsage._();
  @$core.pragma('dart2js:noInline')
  static QuotaUsage getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<QuotaUsage>(QuotaUsage.$_createMessage);
  static QuotaUsage? _defaultInstance;

  /// The limit that holds, and for what.
  @$pb.TagNumber(1)
  QuotaLimit get limit => $_getN(0);
  @$pb.TagNumber(1)
  set limit(QuotaLimit value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasLimit() => $_has(0);
  @$pb.TagNumber(1)
  void clearLimit() => $_clearField(1);
  @$pb.TagNumber(1)
  QuotaLimit ensureLimit() => $_ensure(0);

  @$pb.TagNumber(2)
  QuotaLimitSource get source => $_getN(1);
  @$pb.TagNumber(2)
  set source(QuotaLimitSource value) => $_setField(2, value);
  @$pb.TagNumber(2)
  $core.bool hasSource() => $_has(1);
  @$pb.TagNumber(2)
  void clearSource() => $_clearField(2);

  /// Can be more than the limit, if that was lowered.
  @$pb.TagNumber(3)
  $fixnum.Int64 get used => $_getI64(2);
  @$pb.TagNumber(3)
  set used($fixnum.Int64 value) => $_setInt64(2, value);
  @$pb.TagNumber(3)
  $core.bool hasUsed() => $_has(2);
  @$pb.TagNumber(3)
  void clearUsed() => $_clearField(3);

  /// It cannot be found out at the moment how much is used. Then used is 0. Only
  /// QUOTA_RESOURCE_CONCURRENT_RUNS can be unknown, while Redis is out of reach.
  @$pb.TagNumber(4)
  $core.bool get usedUnknown => $_getBF(3);
  @$pb.TagNumber(4)
  set usedUnknown($core.bool value) => $_setBool(3, value);
  @$pb.TagNumber(4)
  $core.bool hasUsedUnknown() => $_has(3);
  @$pb.TagNumber(4)
  void clearUsedUnknown() => $_clearField(4);
}

/// QuotaExceeded is the error detail of a request that a limit refused, with the
/// code resource_exhausted. Other refusals have the same code, such as that of a
/// ButterBox that is full, so clients have to look for this detail.
class QuotaExceeded extends $pb.GeneratedMessage {
  factory QuotaExceeded({
    QuotaResource? resource,
    $fixnum.Int64? used,
    $fixnum.Int64? max,
    $fixnum.Int64? requested,
  }) {
    final result = QuotaExceeded._();
    if (resource != null) result.resource = resource;
    if (used != null) result.used = used;
    if (max != null) result.max = max;
    if (requested != null) result.requested = requested;
    return result;
  }

  QuotaExceeded._();

  factory QuotaExceeded.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      QuotaExceeded()..mergeFromBuffer(data, registry);
  factory QuotaExceeded.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      QuotaExceeded()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'QuotaExceeded',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: QuotaExceeded.$_createMessage)
    ..aE<QuotaResource>(1, _omitFieldNames ? '' : 'resource',
        enumValues: QuotaResource.values)
    ..aInt64(2, _omitFieldNames ? '' : 'used')
    ..aInt64(3, _omitFieldNames ? '' : 'max')
    ..aInt64(4, _omitFieldNames ? '' : 'requested')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  QuotaExceeded clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  QuotaExceeded copyWith(void Function(QuotaExceeded) updates) =>
      super.copyWith((message) => updates(message as QuotaExceeded))
          as QuotaExceeded;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use QuotaExceeded() / QuotaExceeded.new instead')
  static QuotaExceeded create() => QuotaExceeded._();
  static $pb.GeneratedMessage $_createMessage() => QuotaExceeded._();
  @$core.override
  QuotaExceeded createEmptyInstance() => QuotaExceeded._();
  @$core.pragma('dart2js:noInline')
  static QuotaExceeded getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<QuotaExceeded>(
          QuotaExceeded.$_createMessage);
  static QuotaExceeded? _defaultInstance;

  @$pb.TagNumber(1)
  QuotaResource get resource => $_getN(0);
  @$pb.TagNumber(1)
  set resource(QuotaResource value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasResource() => $_has(0);
  @$pb.TagNumber(1)
  void clearResource() => $_clearField(1);

  /// How much was in use.
  @$pb.TagNumber(2)
  $fixnum.Int64 get used => $_getI64(1);
  @$pb.TagNumber(2)
  set used($fixnum.Int64 value) => $_setInt64(1, value);
  @$pb.TagNumber(2)
  $core.bool hasUsed() => $_has(1);
  @$pb.TagNumber(2)
  void clearUsed() => $_clearField(2);

  @$pb.TagNumber(3)
  $fixnum.Int64 get max => $_getI64(2);
  @$pb.TagNumber(3)
  set max($fixnum.Int64 value) => $_setInt64(2, value);
  @$pb.TagNumber(3)
  $core.bool hasMax() => $_has(2);
  @$pb.TagNumber(3)
  void clearMax() => $_clearField(3);

  /// For QUOTA_RESOURCE_STORAGE_BYTES, how much more the request needs, so used can
  /// be less than max. 0 for the others, which need one.
  @$pb.TagNumber(4)
  $fixnum.Int64 get requested => $_getI64(3);
  @$pb.TagNumber(4)
  set requested($fixnum.Int64 value) => $_setInt64(3, value);
  @$pb.TagNumber(4)
  $core.bool hasRequested() => $_has(3);
  @$pb.TagNumber(4)
  void clearRequested() => $_clearField(4);
}

class GetWorkspaceUsageRequest extends $pb.GeneratedMessage {
  factory GetWorkspaceUsageRequest() => GetWorkspaceUsageRequest._();

  GetWorkspaceUsageRequest._();

  factory GetWorkspaceUsageRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetWorkspaceUsageRequest()..mergeFromBuffer(data, registry);
  factory GetWorkspaceUsageRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetWorkspaceUsageRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetWorkspaceUsageRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetWorkspaceUsageRequest.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetWorkspaceUsageRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetWorkspaceUsageRequest copyWith(
          void Function(GetWorkspaceUsageRequest) updates) =>
      super.copyWith((message) => updates(message as GetWorkspaceUsageRequest))
          as GetWorkspaceUsageRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use GetWorkspaceUsageRequest() / GetWorkspaceUsageRequest.new instead')
  static GetWorkspaceUsageRequest create() => GetWorkspaceUsageRequest._();
  static $pb.GeneratedMessage $_createMessage() => GetWorkspaceUsageRequest._();
  @$core.override
  GetWorkspaceUsageRequest createEmptyInstance() =>
      GetWorkspaceUsageRequest._();
  @$core.pragma('dart2js:noInline')
  static GetWorkspaceUsageRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetWorkspaceUsageRequest>(
          GetWorkspaceUsageRequest.$_createMessage);
  static GetWorkspaceUsageRequest? _defaultInstance;
}

class GetWorkspaceUsageResponse extends $pb.GeneratedMessage {
  factory GetWorkspaceUsageResponse({
    $core.Iterable<QuotaUsage>? usage,
  }) {
    final result = GetWorkspaceUsageResponse._();
    if (usage != null) result.usage.addAll(usage);
    return result;
  }

  GetWorkspaceUsageResponse._();

  factory GetWorkspaceUsageResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetWorkspaceUsageResponse()..mergeFromBuffer(data, registry);
  factory GetWorkspaceUsageResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetWorkspaceUsageResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetWorkspaceUsageResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetWorkspaceUsageResponse.$_createMessage)
    ..pPM<QuotaUsage>(1, _omitFieldNames ? '' : 'usage',
        subBuilder: QuotaUsage.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetWorkspaceUsageResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetWorkspaceUsageResponse copyWith(
          void Function(GetWorkspaceUsageResponse) updates) =>
      super.copyWith((message) => updates(message as GetWorkspaceUsageResponse))
          as GetWorkspaceUsageResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use GetWorkspaceUsageResponse() / GetWorkspaceUsageResponse.new instead')
  static GetWorkspaceUsageResponse create() => GetWorkspaceUsageResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      GetWorkspaceUsageResponse._();
  @$core.override
  GetWorkspaceUsageResponse createEmptyInstance() =>
      GetWorkspaceUsageResponse._();
  @$core.pragma('dart2js:noInline')
  static GetWorkspaceUsageResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetWorkspaceUsageResponse>(
          GetWorkspaceUsageResponse.$_createMessage);
  static GetWorkspaceUsageResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $pb.PbList<QuotaUsage> get usage => $_getList(0);
}

class GetWorkspaceStorageRequest extends $pb.GeneratedMessage {
  factory GetWorkspaceStorageRequest() => GetWorkspaceStorageRequest._();

  GetWorkspaceStorageRequest._();

  factory GetWorkspaceStorageRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetWorkspaceStorageRequest()..mergeFromBuffer(data, registry);
  factory GetWorkspaceStorageRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetWorkspaceStorageRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetWorkspaceStorageRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetWorkspaceStorageRequest.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetWorkspaceStorageRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetWorkspaceStorageRequest copyWith(
          void Function(GetWorkspaceStorageRequest) updates) =>
      super.copyWith(
              (message) => updates(message as GetWorkspaceStorageRequest))
          as GetWorkspaceStorageRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use GetWorkspaceStorageRequest() / GetWorkspaceStorageRequest.new instead')
  static GetWorkspaceStorageRequest create() => GetWorkspaceStorageRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      GetWorkspaceStorageRequest._();
  @$core.override
  GetWorkspaceStorageRequest createEmptyInstance() =>
      GetWorkspaceStorageRequest._();
  @$core.pragma('dart2js:noInline')
  static GetWorkspaceStorageRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetWorkspaceStorageRequest>(
          GetWorkspaceStorageRequest.$_createMessage);
  static GetWorkspaceStorageRequest? _defaultInstance;
}

class GetWorkspaceStorageResponse extends $pb.GeneratedMessage {
  factory GetWorkspaceStorageResponse({
    StorageBreakdown? breakdown,
    $core.Iterable<SessionStorage>? sessions,
    $core.Iterable<FileSpaceStorage>? fileSpaces,
    $core.Iterable<SkillStorage>? skills,
  }) {
    final result = GetWorkspaceStorageResponse._();
    if (breakdown != null) result.breakdown = breakdown;
    if (sessions != null) result.sessions.addAll(sessions);
    if (fileSpaces != null) result.fileSpaces.addAll(fileSpaces);
    if (skills != null) result.skills.addAll(skills);
    return result;
  }

  GetWorkspaceStorageResponse._();

  factory GetWorkspaceStorageResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetWorkspaceStorageResponse()..mergeFromBuffer(data, registry);
  factory GetWorkspaceStorageResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetWorkspaceStorageResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetWorkspaceStorageResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetWorkspaceStorageResponse.$_createMessage)
    ..aOM<StorageBreakdown>(1, _omitFieldNames ? '' : 'breakdown',
        subBuilder: StorageBreakdown.$_createMessage)
    ..pPM<SessionStorage>(2, _omitFieldNames ? '' : 'sessions',
        subBuilder: SessionStorage.$_createMessage)
    ..pPM<FileSpaceStorage>(3, _omitFieldNames ? '' : 'fileSpaces',
        subBuilder: FileSpaceStorage.$_createMessage)
    ..pPM<SkillStorage>(4, _omitFieldNames ? '' : 'skills',
        subBuilder: SkillStorage.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetWorkspaceStorageResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetWorkspaceStorageResponse copyWith(
          void Function(GetWorkspaceStorageResponse) updates) =>
      super.copyWith(
              (message) => updates(message as GetWorkspaceStorageResponse))
          as GetWorkspaceStorageResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use GetWorkspaceStorageResponse() / GetWorkspaceStorageResponse.new instead')
  static GetWorkspaceStorageResponse create() =>
      GetWorkspaceStorageResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      GetWorkspaceStorageResponse._();
  @$core.override
  GetWorkspaceStorageResponse createEmptyInstance() =>
      GetWorkspaceStorageResponse._();
  @$core.pragma('dart2js:noInline')
  static GetWorkspaceStorageResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetWorkspaceStorageResponse>(
          GetWorkspaceStorageResponse.$_createMessage);
  static GetWorkspaceStorageResponse? _defaultInstance;

  @$pb.TagNumber(1)
  StorageBreakdown get breakdown => $_getN(0);
  @$pb.TagNumber(1)
  set breakdown(StorageBreakdown value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasBreakdown() => $_has(0);
  @$pb.TagNumber(1)
  void clearBreakdown() => $_clearField(1);
  @$pb.TagNumber(1)
  StorageBreakdown ensureBreakdown() => $_ensure(0);

  /// The 20 sessions with the most image bytes, the largest first. Only those that
  /// the caller may read: owners and admins see all, members their own.
  @$pb.TagNumber(2)
  $pb.PbList<SessionStorage> get sessions => $_getList(1);

  /// The 20 file spaces with the most bytes, the largest first.
  @$pb.TagNumber(3)
  $pb.PbList<FileSpaceStorage> get fileSpaces => $_getList(2);

  /// All Skills, the largest first.
  @$pb.TagNumber(4)
  $pb.PbList<SkillStorage> get skills => $_getList(3);
}

/// StorageBreakdown has the bytes of a workspace by what they are. Together they are
/// the usage of QUOTA_RESOURCE_STORAGE_BYTES.
class StorageBreakdown extends $pb.GeneratedMessage {
  factory StorageBreakdown({
    $fixnum.Int64? agentFiles,
    $fixnum.Int64? agentFileVersions,
    $fixnum.Int64? skills,
    $fixnum.Int64? sessionImages,
  }) {
    final result = StorageBreakdown._();
    if (agentFiles != null) result.agentFiles = agentFiles;
    if (agentFileVersions != null) result.agentFileVersions = agentFileVersions;
    if (skills != null) result.skills = skills;
    if (sessionImages != null) result.sessionImages = sessionImages;
    return result;
  }

  StorageBreakdown._();

  factory StorageBreakdown.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      StorageBreakdown()..mergeFromBuffer(data, registry);
  factory StorageBreakdown.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      StorageBreakdown()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'StorageBreakdown',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: StorageBreakdown.$_createMessage)
    ..aInt64(1, _omitFieldNames ? '' : 'agentFiles')
    ..aInt64(2, _omitFieldNames ? '' : 'agentFileVersions')
    ..aInt64(3, _omitFieldNames ? '' : 'skills')
    ..aInt64(4, _omitFieldNames ? '' : 'sessionImages')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  StorageBreakdown clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  StorageBreakdown copyWith(void Function(StorageBreakdown) updates) =>
      super.copyWith((message) => updates(message as StorageBreakdown))
          as StorageBreakdown;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use StorageBreakdown() / StorageBreakdown.new instead')
  static StorageBreakdown create() => StorageBreakdown._();
  static $pb.GeneratedMessage $_createMessage() => StorageBreakdown._();
  @$core.override
  StorageBreakdown createEmptyInstance() => StorageBreakdown._();
  @$core.pragma('dart2js:noInline')
  static StorageBreakdown getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<StorageBreakdown>(
          StorageBreakdown.$_createMessage);
  static StorageBreakdown? _defaultInstance;

  /// The current versions of agent files.
  @$pb.TagNumber(1)
  $fixnum.Int64 get agentFiles => $_getI64(0);
  @$pb.TagNumber(1)
  set agentFiles($fixnum.Int64 value) => $_setInt64(0, value);
  @$pb.TagNumber(1)
  $core.bool hasAgentFiles() => $_has(0);
  @$pb.TagNumber(1)
  void clearAgentFiles() => $_clearField(1);

  /// The older versions that are kept.
  @$pb.TagNumber(2)
  $fixnum.Int64 get agentFileVersions => $_getI64(1);
  @$pb.TagNumber(2)
  set agentFileVersions($fixnum.Int64 value) => $_setInt64(1, value);
  @$pb.TagNumber(2)
  $core.bool hasAgentFileVersions() => $_has(1);
  @$pb.TagNumber(2)
  void clearAgentFileVersions() => $_clearField(2);

  @$pb.TagNumber(3)
  $fixnum.Int64 get skills => $_getI64(2);
  @$pb.TagNumber(3)
  set skills($fixnum.Int64 value) => $_setInt64(2, value);
  @$pb.TagNumber(3)
  $core.bool hasSkills() => $_has(2);
  @$pb.TagNumber(3)
  void clearSkills() => $_clearField(3);

  @$pb.TagNumber(4)
  $fixnum.Int64 get sessionImages => $_getI64(3);
  @$pb.TagNumber(4)
  set sessionImages($fixnum.Int64 value) => $_setInt64(3, value);
  @$pb.TagNumber(4)
  $core.bool hasSessionImages() => $_has(3);
  @$pb.TagNumber(4)
  void clearSessionImages() => $_clearField(4);
}

class SessionStorage extends $pb.GeneratedMessage {
  factory SessionStorage({
    $core.String? appName,
    $core.String? userId,
    $core.String? sessionId,
    $core.String? title,
    $fixnum.Int64? bytes,
  }) {
    final result = SessionStorage._();
    if (appName != null) result.appName = appName;
    if (userId != null) result.userId = userId;
    if (sessionId != null) result.sessionId = sessionId;
    if (title != null) result.title = title;
    if (bytes != null) result.bytes = bytes;
    return result;
  }

  SessionStorage._();

  factory SessionStorage.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SessionStorage()..mergeFromBuffer(data, registry);
  factory SessionStorage.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SessionStorage()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SessionStorage',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: SessionStorage.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'appName')
    ..aOS(2, _omitFieldNames ? '' : 'userId')
    ..aOS(3, _omitFieldNames ? '' : 'sessionId')
    ..aOS(4, _omitFieldNames ? '' : 'title')
    ..aInt64(5, _omitFieldNames ? '' : 'bytes')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SessionStorage clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SessionStorage copyWith(void Function(SessionStorage) updates) =>
      super.copyWith((message) => updates(message as SessionStorage))
          as SessionStorage;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use SessionStorage() / SessionStorage.new instead')
  static SessionStorage create() => SessionStorage._();
  static $pb.GeneratedMessage $_createMessage() => SessionStorage._();
  @$core.override
  SessionStorage createEmptyInstance() => SessionStorage._();
  @$core.pragma('dart2js:noInline')
  static SessionStorage getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<SessionStorage>(
          SessionStorage.$_createMessage);
  static SessionStorage? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get appName => $_getSZ(0);
  @$pb.TagNumber(1)
  set appName($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasAppName() => $_has(0);
  @$pb.TagNumber(1)
  void clearAppName() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get userId => $_getSZ(1);
  @$pb.TagNumber(2)
  set userId($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasUserId() => $_has(1);
  @$pb.TagNumber(2)
  void clearUserId() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get sessionId => $_getSZ(2);
  @$pb.TagNumber(3)
  set sessionId($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasSessionId() => $_has(2);
  @$pb.TagNumber(3)
  void clearSessionId() => $_clearField(3);

  @$pb.TagNumber(4)
  $core.String get title => $_getSZ(3);
  @$pb.TagNumber(4)
  set title($core.String value) => $_setString(3, value);
  @$pb.TagNumber(4)
  $core.bool hasTitle() => $_has(3);
  @$pb.TagNumber(4)
  void clearTitle() => $_clearField(4);

  @$pb.TagNumber(5)
  $fixnum.Int64 get bytes => $_getI64(4);
  @$pb.TagNumber(5)
  set bytes($fixnum.Int64 value) => $_setInt64(4, value);
  @$pb.TagNumber(5)
  $core.bool hasBytes() => $_has(4);
  @$pb.TagNumber(5)
  void clearBytes() => $_clearField(5);
}

class FileSpaceStorage extends $pb.GeneratedMessage {
  factory FileSpaceStorage({
    $core.String? spaceId,
    $core.String? name,
    $fixnum.Int64? bytes,
    $fixnum.Int64? versionBytes,
  }) {
    final result = FileSpaceStorage._();
    if (spaceId != null) result.spaceId = spaceId;
    if (name != null) result.name = name;
    if (bytes != null) result.bytes = bytes;
    if (versionBytes != null) result.versionBytes = versionBytes;
    return result;
  }

  FileSpaceStorage._();

  factory FileSpaceStorage.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileSpaceStorage()..mergeFromBuffer(data, registry);
  factory FileSpaceStorage.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      FileSpaceStorage()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'FileSpaceStorage',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: FileSpaceStorage.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'spaceId')
    ..aOS(2, _omitFieldNames ? '' : 'name')
    ..aInt64(3, _omitFieldNames ? '' : 'bytes')
    ..aInt64(4, _omitFieldNames ? '' : 'versionBytes')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileSpaceStorage clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  FileSpaceStorage copyWith(void Function(FileSpaceStorage) updates) =>
      super.copyWith((message) => updates(message as FileSpaceStorage))
          as FileSpaceStorage;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use FileSpaceStorage() / FileSpaceStorage.new instead')
  static FileSpaceStorage create() => FileSpaceStorage._();
  static $pb.GeneratedMessage $_createMessage() => FileSpaceStorage._();
  @$core.override
  FileSpaceStorage createEmptyInstance() => FileSpaceStorage._();
  @$core.pragma('dart2js:noInline')
  static FileSpaceStorage getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<FileSpaceStorage>(
          FileSpaceStorage.$_createMessage);
  static FileSpaceStorage? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get spaceId => $_getSZ(0);
  @$pb.TagNumber(1)
  set spaceId($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasSpaceId() => $_has(0);
  @$pb.TagNumber(1)
  void clearSpaceId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get name => $_getSZ(1);
  @$pb.TagNumber(2)
  set name($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasName() => $_has(1);
  @$pb.TagNumber(2)
  void clearName() => $_clearField(2);

  /// With the older versions.
  @$pb.TagNumber(3)
  $fixnum.Int64 get bytes => $_getI64(2);
  @$pb.TagNumber(3)
  set bytes($fixnum.Int64 value) => $_setInt64(2, value);
  @$pb.TagNumber(3)
  $core.bool hasBytes() => $_has(2);
  @$pb.TagNumber(3)
  void clearBytes() => $_clearField(3);

  /// Of these, those of older versions.
  @$pb.TagNumber(4)
  $fixnum.Int64 get versionBytes => $_getI64(3);
  @$pb.TagNumber(4)
  set versionBytes($fixnum.Int64 value) => $_setInt64(3, value);
  @$pb.TagNumber(4)
  $core.bool hasVersionBytes() => $_has(3);
  @$pb.TagNumber(4)
  void clearVersionBytes() => $_clearField(4);
}

class SkillStorage extends $pb.GeneratedMessage {
  factory SkillStorage({
    $core.String? name,
    $fixnum.Int64? bytes,
  }) {
    final result = SkillStorage._();
    if (name != null) result.name = name;
    if (bytes != null) result.bytes = bytes;
    return result;
  }

  SkillStorage._();

  factory SkillStorage.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SkillStorage()..mergeFromBuffer(data, registry);
  factory SkillStorage.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      SkillStorage()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'SkillStorage',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: SkillStorage.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'name')
    ..aInt64(2, _omitFieldNames ? '' : 'bytes')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SkillStorage clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  SkillStorage copyWith(void Function(SkillStorage) updates) =>
      super.copyWith((message) => updates(message as SkillStorage))
          as SkillStorage;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use SkillStorage() / SkillStorage.new instead')
  static SkillStorage create() => SkillStorage._();
  static $pb.GeneratedMessage $_createMessage() => SkillStorage._();
  @$core.override
  SkillStorage createEmptyInstance() => SkillStorage._();
  @$core.pragma('dart2js:noInline')
  static SkillStorage getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<SkillStorage>(
          SkillStorage.$_createMessage);
  static SkillStorage? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get name => $_getSZ(0);
  @$pb.TagNumber(1)
  set name($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasName() => $_has(0);
  @$pb.TagNumber(1)
  void clearName() => $_clearField(1);

  @$pb.TagNumber(2)
  $fixnum.Int64 get bytes => $_getI64(1);
  @$pb.TagNumber(2)
  set bytes($fixnum.Int64 value) => $_setInt64(1, value);
  @$pb.TagNumber(2)
  $core.bool hasBytes() => $_has(1);
  @$pb.TagNumber(2)
  void clearBytes() => $_clearField(2);
}

class GetMyUsageRequest extends $pb.GeneratedMessage {
  factory GetMyUsageRequest() => GetMyUsageRequest._();

  GetMyUsageRequest._();

  factory GetMyUsageRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetMyUsageRequest()..mergeFromBuffer(data, registry);
  factory GetMyUsageRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetMyUsageRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetMyUsageRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetMyUsageRequest.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetMyUsageRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetMyUsageRequest copyWith(void Function(GetMyUsageRequest) updates) =>
      super.copyWith((message) => updates(message as GetMyUsageRequest))
          as GetMyUsageRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use GetMyUsageRequest() / GetMyUsageRequest.new instead')
  static GetMyUsageRequest create() => GetMyUsageRequest._();
  static $pb.GeneratedMessage $_createMessage() => GetMyUsageRequest._();
  @$core.override
  GetMyUsageRequest createEmptyInstance() => GetMyUsageRequest._();
  @$core.pragma('dart2js:noInline')
  static GetMyUsageRequest getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<GetMyUsageRequest>(
          GetMyUsageRequest.$_createMessage);
  static GetMyUsageRequest? _defaultInstance;
}

class GetMyUsageResponse extends $pb.GeneratedMessage {
  factory GetMyUsageResponse({
    $core.Iterable<QuotaUsage>? usage,
  }) {
    final result = GetMyUsageResponse._();
    if (usage != null) result.usage.addAll(usage);
    return result;
  }

  GetMyUsageResponse._();

  factory GetMyUsageResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetMyUsageResponse()..mergeFromBuffer(data, registry);
  factory GetMyUsageResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetMyUsageResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetMyUsageResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetMyUsageResponse.$_createMessage)
    ..pPM<QuotaUsage>(1, _omitFieldNames ? '' : 'usage',
        subBuilder: QuotaUsage.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetMyUsageResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetMyUsageResponse copyWith(void Function(GetMyUsageResponse) updates) =>
      super.copyWith((message) => updates(message as GetMyUsageResponse))
          as GetMyUsageResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use GetMyUsageResponse() / GetMyUsageResponse.new instead')
  static GetMyUsageResponse create() => GetMyUsageResponse._();
  static $pb.GeneratedMessage $_createMessage() => GetMyUsageResponse._();
  @$core.override
  GetMyUsageResponse createEmptyInstance() => GetMyUsageResponse._();
  @$core.pragma('dart2js:noInline')
  static GetMyUsageResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetMyUsageResponse>(
          GetMyUsageResponse.$_createMessage);
  static GetMyUsageResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $pb.PbList<QuotaUsage> get usage => $_getList(0);
}

class GetQuotaLimitsRequest extends $pb.GeneratedMessage {
  factory GetQuotaLimitsRequest() => GetQuotaLimitsRequest._();

  GetQuotaLimitsRequest._();

  factory GetQuotaLimitsRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetQuotaLimitsRequest()..mergeFromBuffer(data, registry);
  factory GetQuotaLimitsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetQuotaLimitsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetQuotaLimitsRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetQuotaLimitsRequest.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetQuotaLimitsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetQuotaLimitsRequest copyWith(
          void Function(GetQuotaLimitsRequest) updates) =>
      super.copyWith((message) => updates(message as GetQuotaLimitsRequest))
          as GetQuotaLimitsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use GetQuotaLimitsRequest() / GetQuotaLimitsRequest.new instead')
  static GetQuotaLimitsRequest create() => GetQuotaLimitsRequest._();
  static $pb.GeneratedMessage $_createMessage() => GetQuotaLimitsRequest._();
  @$core.override
  GetQuotaLimitsRequest createEmptyInstance() => GetQuotaLimitsRequest._();
  @$core.pragma('dart2js:noInline')
  static GetQuotaLimitsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetQuotaLimitsRequest>(
          GetQuotaLimitsRequest.$_createMessage);
  static GetQuotaLimitsRequest? _defaultInstance;
}

class GetQuotaLimitsResponse extends $pb.GeneratedMessage {
  factory GetQuotaLimitsResponse({
    $core.Iterable<QuotaLimit>? limits,
  }) {
    final result = GetQuotaLimitsResponse._();
    if (limits != null) result.limits.addAll(limits);
    return result;
  }

  GetQuotaLimitsResponse._();

  factory GetQuotaLimitsResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetQuotaLimitsResponse()..mergeFromBuffer(data, registry);
  factory GetQuotaLimitsResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      GetQuotaLimitsResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'GetQuotaLimitsResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: GetQuotaLimitsResponse.$_createMessage)
    ..pPM<QuotaLimit>(1, _omitFieldNames ? '' : 'limits',
        subBuilder: QuotaLimit.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetQuotaLimitsResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  GetQuotaLimitsResponse copyWith(
          void Function(GetQuotaLimitsResponse) updates) =>
      super.copyWith((message) => updates(message as GetQuotaLimitsResponse))
          as GetQuotaLimitsResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use GetQuotaLimitsResponse() / GetQuotaLimitsResponse.new instead')
  static GetQuotaLimitsResponse create() => GetQuotaLimitsResponse._();
  static $pb.GeneratedMessage $_createMessage() => GetQuotaLimitsResponse._();
  @$core.override
  GetQuotaLimitsResponse createEmptyInstance() => GetQuotaLimitsResponse._();
  @$core.pragma('dart2js:noInline')
  static GetQuotaLimitsResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<GetQuotaLimitsResponse>(
          GetQuotaLimitsResponse.$_createMessage);
  static GetQuotaLimitsResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $pb.PbList<QuotaLimit> get limits => $_getList(0);
}

class UpdateQuotaLimitsRequest extends $pb.GeneratedMessage {
  factory UpdateQuotaLimitsRequest({
    $core.Iterable<QuotaLimit>? limits,
  }) {
    final result = UpdateQuotaLimitsRequest._();
    if (limits != null) result.limits.addAll(limits);
    return result;
  }

  UpdateQuotaLimitsRequest._();

  factory UpdateQuotaLimitsRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateQuotaLimitsRequest()..mergeFromBuffer(data, registry);
  factory UpdateQuotaLimitsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateQuotaLimitsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'UpdateQuotaLimitsRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: UpdateQuotaLimitsRequest.$_createMessage)
    ..pPM<QuotaLimit>(1, _omitFieldNames ? '' : 'limits',
        subBuilder: QuotaLimit.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateQuotaLimitsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateQuotaLimitsRequest copyWith(
          void Function(UpdateQuotaLimitsRequest) updates) =>
      super.copyWith((message) => updates(message as UpdateQuotaLimitsRequest))
          as UpdateQuotaLimitsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use UpdateQuotaLimitsRequest() / UpdateQuotaLimitsRequest.new instead')
  static UpdateQuotaLimitsRequest create() => UpdateQuotaLimitsRequest._();
  static $pb.GeneratedMessage $_createMessage() => UpdateQuotaLimitsRequest._();
  @$core.override
  UpdateQuotaLimitsRequest createEmptyInstance() =>
      UpdateQuotaLimitsRequest._();
  @$core.pragma('dart2js:noInline')
  static UpdateQuotaLimitsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<UpdateQuotaLimitsRequest>(
          UpdateQuotaLimitsRequest.$_createMessage);
  static UpdateQuotaLimitsRequest? _defaultInstance;

  /// The limits to change, each resource once. The others stay as they are.
  @$pb.TagNumber(1)
  $pb.PbList<QuotaLimit> get limits => $_getList(0);
}

class UpdateQuotaLimitsResponse extends $pb.GeneratedMessage {
  factory UpdateQuotaLimitsResponse({
    $core.Iterable<QuotaLimit>? limits,
  }) {
    final result = UpdateQuotaLimitsResponse._();
    if (limits != null) result.limits.addAll(limits);
    return result;
  }

  UpdateQuotaLimitsResponse._();

  factory UpdateQuotaLimitsResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateQuotaLimitsResponse()..mergeFromBuffer(data, registry);
  factory UpdateQuotaLimitsResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateQuotaLimitsResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'UpdateQuotaLimitsResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: UpdateQuotaLimitsResponse.$_createMessage)
    ..pPM<QuotaLimit>(1, _omitFieldNames ? '' : 'limits',
        subBuilder: QuotaLimit.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateQuotaLimitsResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateQuotaLimitsResponse copyWith(
          void Function(UpdateQuotaLimitsResponse) updates) =>
      super.copyWith((message) => updates(message as UpdateQuotaLimitsResponse))
          as UpdateQuotaLimitsResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use UpdateQuotaLimitsResponse() / UpdateQuotaLimitsResponse.new instead')
  static UpdateQuotaLimitsResponse create() => UpdateQuotaLimitsResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      UpdateQuotaLimitsResponse._();
  @$core.override
  UpdateQuotaLimitsResponse createEmptyInstance() =>
      UpdateQuotaLimitsResponse._();
  @$core.pragma('dart2js:noInline')
  static UpdateQuotaLimitsResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<UpdateQuotaLimitsResponse>(
          UpdateQuotaLimitsResponse.$_createMessage);
  static UpdateQuotaLimitsResponse? _defaultInstance;

  /// All global limits.
  @$pb.TagNumber(1)
  $pb.PbList<QuotaLimit> get limits => $_getList(0);
}

class UpdateWorkspaceQuotaLimitsRequest extends $pb.GeneratedMessage {
  factory UpdateWorkspaceQuotaLimitsRequest({
    $core.String? workspaceId,
    $core.Iterable<QuotaLimit>? limits,
    $core.Iterable<QuotaResource>? followGlobal,
  }) {
    final result = UpdateWorkspaceQuotaLimitsRequest._();
    if (workspaceId != null) result.workspaceId = workspaceId;
    if (limits != null) result.limits.addAll(limits);
    if (followGlobal != null) result.followGlobal.addAll(followGlobal);
    return result;
  }

  UpdateWorkspaceQuotaLimitsRequest._();

  factory UpdateWorkspaceQuotaLimitsRequest.fromBuffer(
          $core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateWorkspaceQuotaLimitsRequest()..mergeFromBuffer(data, registry);
  factory UpdateWorkspaceQuotaLimitsRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateWorkspaceQuotaLimitsRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'UpdateWorkspaceQuotaLimitsRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: UpdateWorkspaceQuotaLimitsRequest.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'workspaceId')
    ..pPM<QuotaLimit>(2, _omitFieldNames ? '' : 'limits',
        subBuilder: QuotaLimit.$_createMessage)
    ..pc<QuotaResource>(
        3, _omitFieldNames ? '' : 'followGlobal', $pb.PbFieldType.KE,
        valueOf: QuotaResource.valueOf,
        enumValues: QuotaResource.values,
        defaultEnumValue: QuotaResource.QUOTA_RESOURCE_UNSPECIFIED)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateWorkspaceQuotaLimitsRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateWorkspaceQuotaLimitsRequest copyWith(
          void Function(UpdateWorkspaceQuotaLimitsRequest) updates) =>
      super.copyWith((message) =>
              updates(message as UpdateWorkspaceQuotaLimitsRequest))
          as UpdateWorkspaceQuotaLimitsRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use UpdateWorkspaceQuotaLimitsRequest() / UpdateWorkspaceQuotaLimitsRequest.new instead')
  static UpdateWorkspaceQuotaLimitsRequest create() =>
      UpdateWorkspaceQuotaLimitsRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      UpdateWorkspaceQuotaLimitsRequest._();
  @$core.override
  UpdateWorkspaceQuotaLimitsRequest createEmptyInstance() =>
      UpdateWorkspaceQuotaLimitsRequest._();
  @$core.pragma('dart2js:noInline')
  static UpdateWorkspaceQuotaLimitsRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<UpdateWorkspaceQuotaLimitsRequest>(
          UpdateWorkspaceQuotaLimitsRequest.$_createMessage);
  static UpdateWorkspaceQuotaLimitsRequest? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get workspaceId => $_getSZ(0);
  @$pb.TagNumber(1)
  set workspaceId($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasWorkspaceId() => $_has(0);
  @$pb.TagNumber(1)
  void clearWorkspaceId() => $_clearField(1);

  /// The limits to change, each resource once. The others stay as they are.
  @$pb.TagNumber(2)
  $pb.PbList<QuotaLimit> get limits => $_getList(1);

  /// These follow the global limit again.
  @$pb.TagNumber(3)
  $pb.PbList<QuotaResource> get followGlobal => $_getList(2);
}

class UpdateWorkspaceQuotaLimitsResponse extends $pb.GeneratedMessage {
  factory UpdateWorkspaceQuotaLimitsResponse({
    WorkspaceUsage? workspace,
  }) {
    final result = UpdateWorkspaceQuotaLimitsResponse._();
    if (workspace != null) result.workspace = workspace;
    return result;
  }

  UpdateWorkspaceQuotaLimitsResponse._();

  factory UpdateWorkspaceQuotaLimitsResponse.fromBuffer(
          $core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateWorkspaceQuotaLimitsResponse()..mergeFromBuffer(data, registry);
  factory UpdateWorkspaceQuotaLimitsResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      UpdateWorkspaceQuotaLimitsResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'UpdateWorkspaceQuotaLimitsResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: UpdateWorkspaceQuotaLimitsResponse.$_createMessage)
    ..aOM<WorkspaceUsage>(1, _omitFieldNames ? '' : 'workspace',
        subBuilder: WorkspaceUsage.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateWorkspaceQuotaLimitsResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  UpdateWorkspaceQuotaLimitsResponse copyWith(
          void Function(UpdateWorkspaceQuotaLimitsResponse) updates) =>
      super.copyWith((message) =>
              updates(message as UpdateWorkspaceQuotaLimitsResponse))
          as UpdateWorkspaceQuotaLimitsResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use UpdateWorkspaceQuotaLimitsResponse() / UpdateWorkspaceQuotaLimitsResponse.new instead')
  static UpdateWorkspaceQuotaLimitsResponse create() =>
      UpdateWorkspaceQuotaLimitsResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      UpdateWorkspaceQuotaLimitsResponse._();
  @$core.override
  UpdateWorkspaceQuotaLimitsResponse createEmptyInstance() =>
      UpdateWorkspaceQuotaLimitsResponse._();
  @$core.pragma('dart2js:noInline')
  static UpdateWorkspaceQuotaLimitsResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<UpdateWorkspaceQuotaLimitsResponse>(
          UpdateWorkspaceQuotaLimitsResponse.$_createMessage);
  static UpdateWorkspaceQuotaLimitsResponse? _defaultInstance;

  @$pb.TagNumber(1)
  WorkspaceUsage get workspace => $_getN(0);
  @$pb.TagNumber(1)
  set workspace(WorkspaceUsage value) => $_setField(1, value);
  @$pb.TagNumber(1)
  $core.bool hasWorkspace() => $_has(0);
  @$pb.TagNumber(1)
  void clearWorkspace() => $_clearField(1);
  @$pb.TagNumber(1)
  WorkspaceUsage ensureWorkspace() => $_ensure(0);
}

/// WorkspaceUsage is what one workspace uses.
class WorkspaceUsage extends $pb.GeneratedMessage {
  factory WorkspaceUsage({
    $core.String? workspaceId,
    $core.String? workspaceName,
    $core.String? workspaceSlug,
    $core.Iterable<QuotaUsage>? usage,
  }) {
    final result = WorkspaceUsage._();
    if (workspaceId != null) result.workspaceId = workspaceId;
    if (workspaceName != null) result.workspaceName = workspaceName;
    if (workspaceSlug != null) result.workspaceSlug = workspaceSlug;
    if (usage != null) result.usage.addAll(usage);
    return result;
  }

  WorkspaceUsage._();

  factory WorkspaceUsage.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      WorkspaceUsage()..mergeFromBuffer(data, registry);
  factory WorkspaceUsage.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      WorkspaceUsage()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'WorkspaceUsage',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: WorkspaceUsage.$_createMessage)
    ..aOS(1, _omitFieldNames ? '' : 'workspaceId')
    ..aOS(2, _omitFieldNames ? '' : 'workspaceName')
    ..aOS(3, _omitFieldNames ? '' : 'workspaceSlug')
    ..pPM<QuotaUsage>(4, _omitFieldNames ? '' : 'usage',
        subBuilder: QuotaUsage.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  WorkspaceUsage clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  WorkspaceUsage copyWith(void Function(WorkspaceUsage) updates) =>
      super.copyWith((message) => updates(message as WorkspaceUsage))
          as WorkspaceUsage;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated('Use WorkspaceUsage() / WorkspaceUsage.new instead')
  static WorkspaceUsage create() => WorkspaceUsage._();
  static $pb.GeneratedMessage $_createMessage() => WorkspaceUsage._();
  @$core.override
  WorkspaceUsage createEmptyInstance() => WorkspaceUsage._();
  @$core.pragma('dart2js:noInline')
  static WorkspaceUsage getDefault() =>
      _defaultInstance ??= $pb.GeneratedMessage.$_defaultFor<WorkspaceUsage>(
          WorkspaceUsage.$_createMessage);
  static WorkspaceUsage? _defaultInstance;

  @$pb.TagNumber(1)
  $core.String get workspaceId => $_getSZ(0);
  @$pb.TagNumber(1)
  set workspaceId($core.String value) => $_setString(0, value);
  @$pb.TagNumber(1)
  $core.bool hasWorkspaceId() => $_has(0);
  @$pb.TagNumber(1)
  void clearWorkspaceId() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get workspaceName => $_getSZ(1);
  @$pb.TagNumber(2)
  set workspaceName($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasWorkspaceName() => $_has(1);
  @$pb.TagNumber(2)
  void clearWorkspaceName() => $_clearField(2);

  @$pb.TagNumber(3)
  $core.String get workspaceSlug => $_getSZ(2);
  @$pb.TagNumber(3)
  set workspaceSlug($core.String value) => $_setString(2, value);
  @$pb.TagNumber(3)
  $core.bool hasWorkspaceSlug() => $_has(2);
  @$pb.TagNumber(3)
  void clearWorkspaceSlug() => $_clearField(3);

  @$pb.TagNumber(4)
  $pb.PbList<QuotaUsage> get usage => $_getList(3);
}

class ListWorkspaceUsageRequest extends $pb.GeneratedMessage {
  factory ListWorkspaceUsageRequest({
    $core.int? pageSize,
    $core.String? pageToken,
    $core.Iterable<QuotaLimit>? proposedLimits,
  }) {
    final result = ListWorkspaceUsageRequest._();
    if (pageSize != null) result.pageSize = pageSize;
    if (pageToken != null) result.pageToken = pageToken;
    if (proposedLimits != null) result.proposedLimits.addAll(proposedLimits);
    return result;
  }

  ListWorkspaceUsageRequest._();

  factory ListWorkspaceUsageRequest.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListWorkspaceUsageRequest()..mergeFromBuffer(data, registry);
  factory ListWorkspaceUsageRequest.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListWorkspaceUsageRequest()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListWorkspaceUsageRequest',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: ListWorkspaceUsageRequest.$_createMessage)
    ..aI(1, _omitFieldNames ? '' : 'pageSize')
    ..aOS(2, _omitFieldNames ? '' : 'pageToken')
    ..pPM<QuotaLimit>(3, _omitFieldNames ? '' : 'proposedLimits',
        subBuilder: QuotaLimit.$_createMessage)
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListWorkspaceUsageRequest clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListWorkspaceUsageRequest copyWith(
          void Function(ListWorkspaceUsageRequest) updates) =>
      super.copyWith((message) => updates(message as ListWorkspaceUsageRequest))
          as ListWorkspaceUsageRequest;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ListWorkspaceUsageRequest() / ListWorkspaceUsageRequest.new instead')
  static ListWorkspaceUsageRequest create() => ListWorkspaceUsageRequest._();
  static $pb.GeneratedMessage $_createMessage() =>
      ListWorkspaceUsageRequest._();
  @$core.override
  ListWorkspaceUsageRequest createEmptyInstance() =>
      ListWorkspaceUsageRequest._();
  @$core.pragma('dart2js:noInline')
  static ListWorkspaceUsageRequest getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ListWorkspaceUsageRequest>(
          ListWorkspaceUsageRequest.$_createMessage);
  static ListWorkspaceUsageRequest? _defaultInstance;

  /// 1 to 200, 0 = 50.
  @$pb.TagNumber(1)
  $core.int get pageSize => $_getIZ(0);
  @$pb.TagNumber(1)
  set pageSize($core.int value) => $_setSignedInt32(0, value);
  @$pb.TagNumber(1)
  $core.bool hasPageSize() => $_has(0);
  @$pb.TagNumber(1)
  void clearPageSize() => $_clearField(1);

  @$pb.TagNumber(2)
  $core.String get pageToken => $_getSZ(1);
  @$pb.TagNumber(2)
  set pageToken($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasPageToken() => $_has(1);
  @$pb.TagNumber(2)
  void clearPageToken() => $_clearField(2);

  /// Global limits that are not set yet. The answer then is what it would be with
  /// them, and has only the workspaces that use more than one of them allows.
  /// Workspaces with a limit of their own are not affected by the global one, and
  /// none is by QUOTA_RESOURCE_WORKSPACES_PER_USER.
  @$pb.TagNumber(3)
  $pb.PbList<QuotaLimit> get proposedLimits => $_getList(2);
}

class ListWorkspaceUsageResponse extends $pb.GeneratedMessage {
  factory ListWorkspaceUsageResponse({
    $core.Iterable<WorkspaceUsage>? workspaces,
    $core.String? nextPageToken,
  }) {
    final result = ListWorkspaceUsageResponse._();
    if (workspaces != null) result.workspaces.addAll(workspaces);
    if (nextPageToken != null) result.nextPageToken = nextPageToken;
    return result;
  }

  ListWorkspaceUsageResponse._();

  factory ListWorkspaceUsageResponse.fromBuffer($core.List<$core.int> data,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListWorkspaceUsageResponse()..mergeFromBuffer(data, registry);
  factory ListWorkspaceUsageResponse.fromJson($core.String json,
          [$pb.ExtensionRegistry registry = $pb.ExtensionRegistry.EMPTY]) =>
      ListWorkspaceUsageResponse()..mergeFromJson(json, registry);

  static final $pb.BuilderInfo _i = $pb.BuilderInfo(
      _omitMessageNames ? '' : 'ListWorkspaceUsageResponse',
      package: const $pb.PackageName(_omitMessageNames ? '' : 'agents.v1'),
      createEmptyInstance: ListWorkspaceUsageResponse.$_createMessage)
    ..pPM<WorkspaceUsage>(1, _omitFieldNames ? '' : 'workspaces',
        subBuilder: WorkspaceUsage.$_createMessage)
    ..aOS(2, _omitFieldNames ? '' : 'nextPageToken')
    ..hasRequiredFields = false;

  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListWorkspaceUsageResponse clone() => deepCopy();
  @$core.Deprecated('See https://github.com/google/protobuf.dart/issues/998.')
  ListWorkspaceUsageResponse copyWith(
          void Function(ListWorkspaceUsageResponse) updates) =>
      super.copyWith(
              (message) => updates(message as ListWorkspaceUsageResponse))
          as ListWorkspaceUsageResponse;

  @$core.override
  $pb.BuilderInfo get info_ => _i;

  @$core.pragma('dart2js:noInline')
  @$core.Deprecated(
      'Use ListWorkspaceUsageResponse() / ListWorkspaceUsageResponse.new instead')
  static ListWorkspaceUsageResponse create() => ListWorkspaceUsageResponse._();
  static $pb.GeneratedMessage $_createMessage() =>
      ListWorkspaceUsageResponse._();
  @$core.override
  ListWorkspaceUsageResponse createEmptyInstance() =>
      ListWorkspaceUsageResponse._();
  @$core.pragma('dart2js:noInline')
  static ListWorkspaceUsageResponse getDefault() => _defaultInstance ??=
      $pb.GeneratedMessage.$_defaultFor<ListWorkspaceUsageResponse>(
          ListWorkspaceUsageResponse.$_createMessage);
  static ListWorkspaceUsageResponse? _defaultInstance;

  @$pb.TagNumber(1)
  $pb.PbList<WorkspaceUsage> get workspaces => $_getList(0);

  @$pb.TagNumber(2)
  $core.String get nextPageToken => $_getSZ(1);
  @$pb.TagNumber(2)
  set nextPageToken($core.String value) => $_setString(1, value);
  @$pb.TagNumber(2)
  $core.bool hasNextPageToken() => $_has(1);
  @$pb.TagNumber(2)
  void clearNextPageToken() => $_clearField(2);
}

/// QuotaService shows a workspace, and a user, what they use.
class QuotaServiceApi {
  final $pb.RpcClient _client;

  QuotaServiceApi(this._client);

  /// GetWorkspaceUsage returns every resource of the workspace in X-Workspace-ID.
  /// Every member may see it.
  $async.Future<GetWorkspaceUsageResponse> getWorkspaceUsage(
          $pb.ClientContext? ctx, GetWorkspaceUsageRequest request) =>
      _client.invoke<GetWorkspaceUsageResponse>(ctx, 'QuotaService',
          'GetWorkspaceUsage', request, GetWorkspaceUsageResponse());

  /// GetWorkspaceStorage returns what takes the storage of the workspace in
  /// X-Workspace-ID.
  $async.Future<GetWorkspaceStorageResponse> getWorkspaceStorage(
          $pb.ClientContext? ctx, GetWorkspaceStorageRequest request) =>
      _client.invoke<GetWorkspaceStorageResponse>(ctx, 'QuotaService',
          'GetWorkspaceStorage', request, GetWorkspaceStorageResponse());

  /// GetMyUsage returns what is limited per user, for the signed-in user. It
  /// needs no workspace.
  $async.Future<GetMyUsageResponse> getMyUsage(
          $pb.ClientContext? ctx, GetMyUsageRequest request) =>
      _client.invoke<GetMyUsageResponse>(
          ctx, 'QuotaService', 'GetMyUsage', request, GetMyUsageResponse());
}

/// QuotaAdminService sets the limits. Only global admins can call it. A change
/// holds from the next request on, on every Pod.
class QuotaAdminServiceApi {
  final $pb.RpcClient _client;

  QuotaAdminServiceApi(this._client);

  /// GetQuotaLimits returns the global limits, one for every resource.
  $async.Future<GetQuotaLimitsResponse> getQuotaLimits(
          $pb.ClientContext? ctx, GetQuotaLimitsRequest request) =>
      _client.invoke<GetQuotaLimitsResponse>(ctx, 'QuotaAdminService',
          'GetQuotaLimits', request, GetQuotaLimitsResponse());

  /// UpdateQuotaLimits changes global limits.
  $async.Future<UpdateQuotaLimitsResponse> updateQuotaLimits(
          $pb.ClientContext? ctx, UpdateQuotaLimitsRequest request) =>
      _client.invoke<UpdateQuotaLimitsResponse>(ctx, 'QuotaAdminService',
          'UpdateQuotaLimits', request, UpdateQuotaLimitsResponse());

  /// UpdateWorkspaceQuotaLimits changes the limits a workspace has of its own.
  $async.Future<UpdateWorkspaceQuotaLimitsResponse> updateWorkspaceQuotaLimits(
          $pb.ClientContext? ctx, UpdateWorkspaceQuotaLimitsRequest request) =>
      _client.invoke<UpdateWorkspaceQuotaLimitsResponse>(
          ctx,
          'QuotaAdminService',
          'UpdateWorkspaceQuotaLimits',
          request,
          UpdateWorkspaceQuotaLimitsResponse());

  /// ListWorkspaceUsage returns the usage of all workspaces, ordered by slug.
  $async.Future<ListWorkspaceUsageResponse> listWorkspaceUsage(
          $pb.ClientContext? ctx, ListWorkspaceUsageRequest request) =>
      _client.invoke<ListWorkspaceUsageResponse>(ctx, 'QuotaAdminService',
          'ListWorkspaceUsage', request, ListWorkspaceUsageResponse());
}

const $core.bool _omitFieldNames =
    $core.bool.fromEnvironment('protobuf.omit_field_names');
const $core.bool _omitMessageNames =
    $core.bool.fromEnvironment('protobuf.omit_message_names');
