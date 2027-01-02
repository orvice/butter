// This is a generated file - do not edit.
//
// Generated from agents/v1/quota.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:core' as $core;

import 'package:protobuf/protobuf.dart' as $pb;

/// QuotaResource is what a limit is for.
class QuotaResource extends $pb.ProtobufEnum {
  static const QuotaResource QUOTA_RESOURCE_UNSPECIFIED =
      QuotaResource._(0, _omitEnumNames ? '' : 'QUOTA_RESOURCE_UNSPECIFIED');

  /// Workspaces a user created, also for 24 hours after their deletion, but not
  /// those that another owner took over by removing the creator or taking the role
  /// of owner from them. The only limit for a user: a workspace has none of its own.
  static const QuotaResource QUOTA_RESOURCE_WORKSPACES_PER_USER =
      QuotaResource._(
          1, _omitEnumNames ? '' : 'QUOTA_RESOURCE_WORKSPACES_PER_USER');

  /// Agents of a workspace. Deleted ones do not count.
  static const QuotaResource QUOTA_RESOURCE_AGENTS =
      QuotaResource._(2, _omitEnumNames ? '' : 'QUOTA_RESOURCE_AGENTS');

  /// Automations of a workspace, enabled or not.
  static const QuotaResource QUOTA_RESOURCE_AUTOMATIONS =
      QuotaResource._(3, _omitEnumNames ? '' : 'QUOTA_RESOURCE_AUTOMATIONS');

  /// Skills of a workspace.
  static const QuotaResource QUOTA_RESOURCE_SKILLS =
      QuotaResource._(4, _omitEnumNames ? '' : 'QUOTA_RESOURCE_SKILLS');

  /// Agent runs of a workspace at the same time, over all entry points.
  static const QuotaResource QUOTA_RESOURCE_CONCURRENT_RUNS = QuotaResource._(
      5, _omitEnumNames ? '' : 'QUOTA_RESOURCE_CONCURRENT_RUNS');

  /// Agent runs of a workspace that began in the last 24 hours. Each message, each
  /// answer to a paused workflow, each result of a frontend tool and each attempt of
  /// an automation's step is one; sub-agents are not. An answer to a paused workflow
  /// counts, but this limit does not refuse it. Requests at the same time can pass it
  /// together by as many as there are.
  static const QuotaResource QUOTA_RESOURCE_RUNS_PER_DAY =
      QuotaResource._(6, _omitEnumNames ? '' : 'QUOTA_RESOURCE_RUNS_PER_DAY');

  /// Bytes that a workspace stores: the kept versions of agent files, the files of
  /// Skills, and the images of sessions that are larger than 16 KiB. Images are
  /// checked before a run and stored during it, so this limit can be passed by up to
  /// 20 MiB for each run at the same time.
  static const QuotaResource QUOTA_RESOURCE_STORAGE_BYTES =
      QuotaResource._(7, _omitEnumNames ? '' : 'QUOTA_RESOURCE_STORAGE_BYTES');

  static const $core.List<QuotaResource> values = <QuotaResource>[
    QUOTA_RESOURCE_UNSPECIFIED,
    QUOTA_RESOURCE_WORKSPACES_PER_USER,
    QUOTA_RESOURCE_AGENTS,
    QUOTA_RESOURCE_AUTOMATIONS,
    QUOTA_RESOURCE_SKILLS,
    QUOTA_RESOURCE_CONCURRENT_RUNS,
    QUOTA_RESOURCE_RUNS_PER_DAY,
    QUOTA_RESOURCE_STORAGE_BYTES,
  ];

  static final $core.List<QuotaResource?> _byValue =
      $pb.ProtobufEnum.$_initByValueList(values, 7);
  static QuotaResource? valueOf($core.int value) =>
      value < 0 || value >= _byValue.length ? null : _byValue[value];

  const QuotaResource._(super.value, super.name);
}

/// QuotaLimitSource is where the limit of a workspace comes from.
class QuotaLimitSource extends $pb.ProtobufEnum {
  static const QuotaLimitSource QUOTA_LIMIT_SOURCE_UNSPECIFIED =
      QuotaLimitSource._(
          0, _omitEnumNames ? '' : 'QUOTA_LIMIT_SOURCE_UNSPECIFIED');

  /// The limit for every workspace, or for every user.
  static const QuotaLimitSource QUOTA_LIMIT_SOURCE_GLOBAL =
      QuotaLimitSource._(1, _omitEnumNames ? '' : 'QUOTA_LIMIT_SOURCE_GLOBAL');

  /// The workspace has one of its own, which comes before the global one.
  static const QuotaLimitSource QUOTA_LIMIT_SOURCE_WORKSPACE =
      QuotaLimitSource._(
          2, _omitEnumNames ? '' : 'QUOTA_LIMIT_SOURCE_WORKSPACE');

  static const $core.List<QuotaLimitSource> values = <QuotaLimitSource>[
    QUOTA_LIMIT_SOURCE_UNSPECIFIED,
    QUOTA_LIMIT_SOURCE_GLOBAL,
    QUOTA_LIMIT_SOURCE_WORKSPACE,
  ];

  static final $core.List<QuotaLimitSource?> _byValue =
      $pb.ProtobufEnum.$_initByValueList(values, 2);
  static QuotaLimitSource? valueOf($core.int value) =>
      value < 0 || value >= _byValue.length ? null : _byValue[value];

  const QuotaLimitSource._(super.value, super.name);
}

const $core.bool _omitEnumNames =
    $core.bool.fromEnvironment('protobuf.omit_enum_names');
