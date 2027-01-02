import 'dart:typed_data';

import 'package:butter_mobile/app/client_context.dart' show errorMessage;
import 'package:butter_mobile/core/agent_lifecycle_errors.dart';
import 'package:butter_mobile/core/agui_api.dart';
import 'package:butter_mobile/core/automation_errors.dart';
import 'package:butter_mobile/core/box_errors.dart';
import 'package:butter_mobile/core/butter_api.dart';
import 'package:butter_mobile/core/chat_errors.dart';
import 'package:butter_mobile/core/config_errors.dart';
import 'package:butter_mobile/core/quota_errors.dart';
import 'package:butter_mobile/core/server_address.dart';
import 'package:butter_mobile/core/session_errors.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:butter_mobile/gen/agents/v1/automation.pb.dart';
import 'package:butter_mobile/gen/agents/v1/quota.pbenum.dart';
import 'package:connectrpc/connect.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/quota.dart';
import 'support/server.dart';

const _mib = 1024 * 1024;

void main() {
  group('each limit has its own text', () {
    const noRetry = 'Trying again does not help until then.';
    for (final (resource, max, full, help) in [
      (
        QuotaResource.QUOTA_RESOURCE_WORKSPACES_PER_USER,
        3,
        'You cannot have another Workspace (limit per user: 3).',
        'Delete one you created and wait 24 hours, or ask an administrator',
      ),
      (
        QuotaResource.QUOTA_RESOURCE_AGENTS,
        50,
        'This Workspace has no room for another Agent (limit: 50).',
        'Delete one, or ask an administrator',
      ),
      (
        QuotaResource.QUOTA_RESOURCE_AUTOMATIONS,
        20,
        'This Workspace has no room for another automation (limit: 20).',
        'Delete one, or ask an administrator',
      ),
      (
        QuotaResource.QUOTA_RESOURCE_SKILLS,
        50,
        'This Workspace has no room for another Skill (limit: 50).',
        'Delete one in the web dashboard, or ask an administrator',
      ),
      (
        QuotaResource.QUOTA_RESOURCE_CONCURRENT_RUNS,
        5,
        'This Workspace cannot run more Agents at the same time (limit: 5).',
        'Wait until a run ends, or ask an administrator',
      ),
      (
        QuotaResource.QUOTA_RESOURCE_RUNS_PER_DAY,
        500,
        'This Workspace has used up its Agent runs for 24 hours (limit: 500).',
        'Wait until earlier runs are 24 hours old, or ask an administrator',
      ),
    ]) {
      test(resource.name, () {
        final text = describeQuotaFailure(refusedByQuota(resource, max: max));
        expect(text, '$full $help to raise the limit. $noRetry');
      });
    }

    test('storage, with readable sizes', () {
      expect(
        describeQuotaFailure(
          refusedByQuota(
            QuotaResource.QUOTA_RESOURCE_STORAGE_BYTES,
            max: 1024 * _mib,
            used: 1020 * _mib,
            requested: 5 * _mib + _mib ~/ 2,
          ),
        ),
        'This does not fit into the storage of this Workspace '
        '(limit: 1.0 GiB, in use: 1020.0 MiB, needed: 5.5 MiB). '
        'Delete files or sessions with images, or ask an administrator '
        'to raise the limit. $noRetry',
      );
    });

    test('a limit this version does not know, or cannot read', () {
      for (final bytes in [
        // A resource with the number 99, and bytes that are no message.
        [8, 99, 24, 5],
        [255],
      ]) {
        final text = describeQuotaFailure(
          ConnectException(
            Code.resourceExhausted,
            'server text',
            details: [
              ErrorDetail('agents.v1.QuotaExceeded', Uint8List.fromList(bytes)),
            ],
          ),
        );
        expect(text, startsWith('A limit for this Workspace or your account'));
        expect(text, endsWith(noRetry));
      }
    });
  });

  test('a refusal is read from the bytes a real server sends', () async {
    final server = TestServer();
    await server.start();
    addTearDown(server.close);
    server.exhausted['CreateAgent'] = refusedAgentBody;
    server.exhausted['CreateAutomation'] = refusedAutomationBody;
    final api = ButterApi(ServerAddress.parse(server.url, allowHttp: true));
    addTearDown(api.close);

    Future<String?> told(Future<Object?> request) async {
      try {
        await request;
      } on ConnectException catch (failure) {
        return describeQuotaFailure(failure);
      }
      return null;
    }

    expect(
      await told(
        api.saveAgent(
          'alice',
          'alpha',
          Agent(agentId: 'second'),
          create: true,
          contentGitOwned: false,
        ),
      ),
      contains('another Agent (limit: 1)'),
    );
    expect(
      await told(api.createAutomation('alice', 'alpha', Automation())),
      contains('another automation (limit: 0)'),
    );
  });

  test('a run refused in Chat is told by its text, not with it', () {
    // As internal/repo/quota words them; see quota_test.go.
    for (final (text, wanted) in [
      (
        'limit reached: at most 5 agent runs at the same time per workspace, and 5 are in use',
        'at the same time (limit: 5)',
      ),
      (
        'limit reached: at most 500 agent runs in 24 hours per workspace, and 501 are in use',
        'for 24 hours (limit: 500)',
      ),
      (
        'limit reached: at most 1.0 GiB of storage per workspace; 1020.0 MiB are in use, and this needs 5.5 MiB',
        '(limit: 1.0 GiB, in use: 1020.0 MiB, needed: 5.5 MiB)',
      ),
      (
        'limit reached: at most 0 bytes of storage per workspace; 0 bytes are in use, and this needs 17.0 KiB',
        '(limit: 0 bytes, in use: 0 bytes, needed: 17.0 KiB)',
      ),
      ('words of a later version', 'A limit for this Workspace'),
      (null, 'A limit for this Workspace'),
    ]) {
      final shown = describeQuotaFailure(
        AguiHttpError(429, code: 'quota_exceeded', message: text),
      );
      expect(shown, contains(wanted));
      expect(shown, endsWith('Trying again does not help until then.'));
      if (text != null) expect(shown, isNot(contains(text)));
    }
  });

  test('every screen words a refusal by a limit the same way', () {
    final failure = refusedByQuota(
      QuotaResource.QUOTA_RESOURCE_RUNS_PER_DAY,
      max: 500,
    );
    final text = describeQuotaFailure(failure);
    expect(errorMessage(failure), text);
    expect(describeAgentLifecycleFailure(failure), text);
    expect(describeChatFailure(failure), text);
    for (final operation in AutomationOperation.values) {
      expect(automationFailureMessage(failure, operation), text);
    }
    for (final operation in SessionOperation.values) {
      expect(sessionFailureMessage(failure, operation), text);
    }
    expect(
      configFailureMessage(failure, ConfigKind.file, ConfigOperation.update),
      text,
    );
  });

  test('another exhausted resource is not taken for a limit', () {
    final failures = [
      // A ButterBox that is full, and a detail that is not ours.
      ConnectException(Code.resourceExhausted, 'session capacity reached'),
      ConnectException(
        Code.resourceExhausted,
        'limit reached: at most 5 agents per workspace',
        details: [ErrorDetail('google.rpc.ErrorInfo', Uint8List(0))],
      ),
    ];
    for (final failure in failures) {
      expect(describeQuotaFailure(failure), isNull);
      expect(errorMessage(failure), 'The request failed. Retry explicitly.');
      expect(
        boxFailureMessage(failure, BoxOperation.piModels),
        contains('at its session capacity'),
      );
    }
    const busy = AguiHttpError(429, message: 'at most 5 agent runs');
    expect(describeQuotaFailure(busy), isNull);
    expect(describeChatFailure(busy), 'The request failed. Retry explicitly.');
  });
}
