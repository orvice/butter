import 'dart:io' as io;

import 'package:butter_mobile/app/client_context.dart';
import 'package:butter_mobile/core/quota_errors.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:butter_mobile/gen/agents/v1/agent_service.connect.client.dart';
import 'package:butter_mobile/gen/agents/v1/agent_service.pb.dart';
import 'package:butter_mobile/gen/agents/v1/automation.pb.dart';
import 'package:connectrpc/connect.dart';
import 'package:connectrpc/io.dart';
import 'package:connectrpc/protobuf.dart';
import 'package:connectrpc/protocol/connect.dart' as protocol;
import 'package:flutter_test/flutter_test.dart';

import 'support/memory_storage.dart';

/// Has room for the Agent `shared` and no other, and for no automation.
const workspace = 'quota';

void main() {
  const server = String.fromEnvironment('BUTTER_TEST_SERVER');
  group(
    'Quota production contract',
    skip: server.isEmpty ? 'Run tool/contract.sh.' : false,
    () {
      late MemoryStorage storage;
      late ClientContext client;

      setUp(() async {
        storage = MemoryStorage();
        client = ClientContext(storage: storage, allowHttp: true);
        addTearDown(client.dispose);
        await client.setServer(server);
        await client.login('mobile-test', 'contract-test-password');
        await client.selectWorkspace(workspace);
        await client.openWorkspace(workspace);
        expect(client.error, isNull);
      });

      Agent draft(String id) => Agent(
        agentId: id,
        name: 'quota-$id',
        type: AgentType.AGENT_TYPE_LLM,
        config: AgentConfig(model: 'fast', instruction: 'hi'),
      );

      test('a full Workspace takes no Agent until one is deleted', () async {
        const full = 'This Workspace has no room for another Agent (limit: 1).';
        final lifecycle = client.agentLifecycle!;

        expect(await client.saveAgent(draft('second'), create: true), isFalse);
        expect(client.error, startsWith(full));
        expect(client.writeNotice, isNull);

        expect(
          await lifecycle.deleteAgent('shared', displayName: 'shared'),
          isTrue,
          reason: lifecycle.writeError,
        );
        await client.refreshAgents();
        expect(
          await client.saveAgent(draft('second'), create: true),
          isTrue,
          reason: client.error,
        );

        // Bringing one back counts like a new one.
        expect(await lifecycle.restoreAgent('shared'), isFalse);
        expect(lifecycle.writeError, startsWith(full));
        expect(lifecycle.unconfirmed, isFalse);

        expect(
          await lifecycle.deleteAgent('second', displayName: 'second'),
          isTrue,
        );
        expect(
          await lifecycle.restoreAgent('shared'),
          isTrue,
          reason: lifecycle.writeError,
        );
      });

      test('a limit of 0 takes no automation at all', () async {
        final automations = client.automations!;
        expect(
          await automations.create(
            Automation(
              name: 'daily',
              enabled: true,
              trigger: AutomationTrigger(
                type: AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_MANUAL,
              ),
              steps: [
                AutomationStep(
                  name: 'hook',
                  type: AutomationStepType.AUTOMATION_STEP_TYPE_CALL_WEBHOOK,
                  callWebhook: AutomationCallWebhookStep(
                    url: 'https://contract.test/hook',
                  ),
                ),
              ],
            ),
          ),
          isFalse,
        );
        expect(
          automations.writeError,
          startsWith(
            'This Workspace has no room for another automation (limit: 0).',
          ),
        );
        expect(automations.unconfirmed, isFalse);
      });

      test('the limit is told with either codec', () async {
        final http = io.HttpClient();
        addTearDown(() => http.close(force: true));
        final token = (await storage.readSession())!.token;
        for (final codec in const [ProtoCodec(), JsonCodec()]) {
          final agents = AgentServiceClient(
            protocol.Transport(
              baseUrl: '$server/api',
              codec: codec,
              httpClient: createHttpClient(http),
            ),
          );
          await expectLater(
            agents.createAgent(
              CreateAgentRequest(agent: draft('third')),
              headers: Headers()
                ..add('Authorization', 'Bearer $token')
                ..add('X-Workspace-ID', workspace),
            ),
            throwsA(
              isA<ConnectException>()
                  .having((e) => e.code, 'code', Code.resourceExhausted)
                  .having(
                    describeQuotaFailure,
                    'text',
                    contains('another Agent (limit: 1)'),
                  ),
            ),
            reason: codec.toString(),
          );
        }
      });
    },
  );
}
