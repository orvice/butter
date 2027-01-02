import 'dart:convert';
import 'dart:typed_data';

import 'package:butter_mobile/gen/agents/v1/quota.pb.dart';
import 'package:connectrpc/connect.dart';
import 'package:fixnum/fixnum.dart';

/// The answer of a real server to CreateAgent in a Workspace with room for one,
/// byte for byte. The status is 429.
const refusedAgentBody =
    '{"code":"resource_exhausted","message":"limit reached: at most 1 agents per workspace, and 1 are in use","details":[{"type":"agents.v1.QuotaExceeded","value":"CAIQARgB","debug":{"resource":"QUOTA_RESOURCE_AGENTS","used":"1","max":"1"}}]}';

/// The same for CreateAutomation and a limit of 0. The base64 has no padding.
const refusedAutomationBody =
    '{"code":"resource_exhausted","message":"limit reached: at most 0 automations per workspace, and 0 are in use","details":[{"type":"agents.v1.QuotaExceeded","value":"CAM","debug":{"resource":"QUOTA_RESOURCE_AUTOMATIONS"}}]}';

/// What a server answers when a limit on [resource] refuses a request.
String refusedBody(
  QuotaResource resource, {
  required int max,
  int? used,
  int requested = 0,
}) => jsonEncode({
  'code': 'resource_exhausted',
  'message': 'limit reached: server text',
  'details': [
    {
      'type': 'agents.v1.QuotaExceeded',
      'value': base64Encode(
        _exceeded(resource, max, used, requested),
      ).replaceAll('=', ''),
    },
  ],
});

ConnectException refusedByQuota(
  QuotaResource resource, {
  required int max,
  int? used,
  int requested = 0,
}) => ConnectException(
  Code.resourceExhausted,
  'limit reached: server text',
  details: [
    ErrorDetail(
      'agents.v1.QuotaExceeded',
      _exceeded(resource, max, used, requested),
    ),
  ],
);

Uint8List _exceeded(
  QuotaResource resource,
  int max,
  int? used,
  int requested,
) => QuotaExceeded(
  resource: resource,
  used: Int64(used ?? max),
  max: Int64(max),
  requested: Int64(requested),
).writeToBuffer();
