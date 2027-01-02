import 'dart:io' as io;
import 'dart:typed_data';

import 'package:butter_mobile/app/client_context.dart';
import 'package:butter_mobile/core/quota_errors.dart';
import 'package:butter_mobile/features/chat/chat_controller.dart';
import 'package:butter_mobile/features/chat/run_request.dart';
import 'package:butter_mobile/features/sessions/session_key.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:butter_mobile/gen/agents/v1/agent_file.pb.dart';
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

/// Has no Agent runs left for 24 hours, and stores at most 1 KiB.
const spent = 'quota-spent';
const noRuns =
    'This Workspace has used up its Agent runs for 24 hours (limit: 0).';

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

      /// A new thread in [spent], after [text] was refused in it.
      Future<ChatController> refusedChat(
        String text, [
        List<ChatImage> images = const [],
      ]) async {
        await client.selectWorkspace(spent);
        final chat = client.chat!;
        await chat.loadThreads();
        chat.startThread(chat.agents.single);
        await chat.send(text, images);
        for (var i = 0; i < 500 && chat.phase != ChatPhase.idle; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 20));
        }
        expect(chat.sendError, isNull);
        expect(chat.notice?.kind, NoticeKind.refused);
        expect(chat.messages, isEmpty);
        expect(chat.restorableInput?.text, text);
        return chat;
      }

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

      test('a Chat message without a run left', () async {
        final chat = await refusedChat('hi');
        expect(chat.notice?.text, startsWith(noRuns));
        await chat.loadThreads();
        expect(chat.threads, isEmpty, reason: 'nothing of it is kept');
      });

      test('a Chat message with an image that has no room', () async {
        final image = Uint8List(20 * 1024)
          ..setAll(0, const [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
        final chat = await refusedChat('look', [
          ChatImage.fromBytes('a.png', image),
        ]);
        expect(
          chat.notice?.text,
          allOf(
            startsWith('This does not fit into the storage of this Workspace'),
            contains('(limit: 1.0 KiB, in use: '),
            contains('needed: 20.0 KiB)'),
          ),
        );
        expect(chat.restorableInput?.images.single.bytes, image);
      });

      test('a reply to a session without a run left', () async {
        await client.selectWorkspace(spent);
        final sessions = client.sessions!;
        final reply = await sessions.reply(
          key: const SessionKey(
            appName: 'web-chat',
            userId: 'mobile-test',
            sessionId: 'sess-spent',
          ),
          agentId: 'spender',
          message: 'hello',
        );
        expect(reply.error, startsWith(noRuns));
        expect(reply.unconfirmed, isFalse);
        expect(sessions.replyBlocked, isFalse);
      });

      test('an automation run now without a run left', () async {
        await client.selectWorkspace(spent);
        final automations = client.automations!;
        expect(
          await automations.create(
            Automation(
              name: 'ask',
              enabled: true,
              trigger: AutomationTrigger(
                type: AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_MANUAL,
              ),
              steps: [
                AutomationStep(
                  name: 'run',
                  type: AutomationStepType.AUTOMATION_STEP_TYPE_INVOKE_AGENT,
                  invokeAgent: AutomationInvokeAgentStep(
                    agentId: 'spender',
                    input: 'hello',
                  ),
                ),
              ],
            ),
          ),
          isTrue,
          reason: automations.writeError,
        );
        expect(await automations.runNow('ask'), isFalse);
        expect(automations.runError, startsWith(noRuns));
        expect(automations.runBlocked, isFalse);
        await automations.loadRuns('ask');
        expect(automations.runs, isEmpty);
      });

      test('a file that has no room, and one that has', () async {
        await client.selectWorkspace(spent);
        final files = client.fileSpaces!;
        expect(
          await files.create(AgentFileSpace(id: 'docs', name: 'Docs')),
          isTrue,
          reason: files.writeError,
        );
        Future<AgentFile?> save(String content) => files.saveFile(
          space: 'docs',
          path: '/a.md',
          content: content,
          baseVersion: null,
        );

        expect(await save('x' * 2048), isNull);
        expect(
          files.writeError,
          startsWith(
            'This does not fit into the storage of this Workspace '
            '(limit: 1.0 KiB, in use: 0 B, needed: 2.0 KiB).',
          ),
        );
        expect(files.unconfirmed, isFalse);
        expect((await save('hello'))?.path, '/a.md', reason: files.writeError);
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
