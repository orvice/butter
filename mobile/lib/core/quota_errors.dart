import 'package:connectrpc/connect.dart';
import 'package:protobuf/protobuf.dart';

import '../gen/agents/v1/quota.pb.dart';
import 'agui_api.dart';
import 'format_bytes.dart';

/// The code of a run that a limit refused, in a RUN_ERROR and in the body of a
/// refused AG-UI request.
const quotaExceededCode = 'quota_exceeded';

/// What to show for a request that a limit of the server refused (ADR-0024), or
/// null when none did. Other refusals have the same status code, such as that of
/// a ButterBox at its session capacity, so only the error detail counts.
String? describeQuotaFailure(Object failure) {
  if (failure is AguiHttpError && failure.code == quotaExceededCode) {
    return describeQuotaText(failure.message);
  }
  if (failure is! ConnectException) return null;
  for (final detail in failure.details) {
    if (detail.type != 'agents.v1.QuotaExceeded') continue;
    try {
      final exceeded = QuotaExceeded.fromBuffer(detail.value);
      return _describe(
        exceeded.resource,
        exceeded.resource == QuotaResource.QUOTA_RESOURCE_STORAGE_BYTES
            ? _storage(
                formatBytes(exceeded.max.toInt()),
                formatBytes(exceeded.used.toInt()),
                formatBytes(exceeded.requested.toInt()),
              )
            : '${exceeded.max}',
      );
    } on InvalidProtocolBufferException {
      return _unknownLimit;
    }
  }
  return null;
}

/// [describeQuotaFailure] for a refused run. Chat has only the server's text to
/// tell which limit it was. Of that, only the numbers are shown.
String describeQuotaText(String? serverText) {
  final text = serverText ?? '';
  for (final (resource, phrase) in _runLimits) {
    final numbers = phrase.firstMatch(text);
    if (numbers == null) continue;
    return _describe(
      resource,
      numbers.groupCount == 1
          ? numbers[1]!
          : _storage(numbers[1]!, numbers[2]!, numbers[3]!),
    );
  }
  return _unknownLimit;
}

const _size = r'(\d+(?:\.\d+)? (?:bytes|[KMGT]iB))';

/// The server's words for the limits that can refuse a run. quota_test.go of the
/// contract server fails when they change.
final _runLimits = [
  (
    QuotaResource.QUOTA_RESOURCE_CONCURRENT_RUNS,
    RegExp(r'at most (\d+) agent runs at the same time'),
  ),
  (
    QuotaResource.QUOTA_RESOURCE_RUNS_PER_DAY,
    RegExp(r'at most (\d+) agent runs in 24 hours'),
  ),
  (
    QuotaResource.QUOTA_RESOURCE_STORAGE_BYTES,
    RegExp('at most $_size of storage.*; $_size are .*needs $_size'),
  ),
];

String _storage(String max, String used, String requested) =>
    '$max, in use: $used, needed: $requested';

String _describe(QuotaResource resource, String limit) => switch (resource) {
  QuotaResource.QUOTA_RESOURCE_WORKSPACES_PER_USER =>
    'You cannot have another Workspace (limit per user: $limit). Delete one you created and wait 24 hours, $_orAsk',
  QuotaResource.QUOTA_RESOURCE_AGENTS =>
    'This Workspace has no room for another Agent (limit: $limit). Delete one, $_orAsk',
  QuotaResource.QUOTA_RESOURCE_AUTOMATIONS =>
    'This Workspace has no room for another automation (limit: $limit). Delete one, $_orAsk',
  QuotaResource.QUOTA_RESOURCE_SKILLS =>
    'This Workspace has no room for another Skill (limit: $limit). Delete one in the web dashboard, $_orAsk',
  QuotaResource.QUOTA_RESOURCE_CONCURRENT_RUNS =>
    'This Workspace cannot run more Agents at the same time (limit: $limit). Wait until a run ends, $_orAsk',
  QuotaResource.QUOTA_RESOURCE_RUNS_PER_DAY =>
    'This Workspace has used up its Agent runs for 24 hours (limit: $limit). Wait until earlier runs are 24 hours old, $_orAsk',
  QuotaResource.QUOTA_RESOURCE_STORAGE_BYTES =>
    'This does not fit into the storage of this Workspace (limit: $limit). Delete files or sessions with images, $_orAsk',
  _ => _unknownLimit,
};

const _orAsk =
    'or ask an administrator to raise the limit. Trying again does not help until then.';

/// For a limit that this version of the App does not know.
const _unknownLimit =
    'A limit for this Workspace or your account is reached. Delete what is no longer needed, $_orAsk';
