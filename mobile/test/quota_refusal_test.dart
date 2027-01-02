import 'package:butter_mobile/app/client_context.dart';
import 'package:butter_mobile/core/butter_api.dart';
import 'package:butter_mobile/core/server_address.dart';
import 'package:butter_mobile/features/a2ui/protocol.dart';
import 'package:butter_mobile/features/agents/agent_lifecycle_controller.dart';
import 'package:butter_mobile/features/chat/chat_controller.dart';
import 'package:butter_mobile/features/sessions/session_key.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:butter_mobile/gen/agents/v1/agent_file.pb.dart';
import 'package:butter_mobile/gen/agents/v1/automation.pb.dart';
import 'package:butter_mobile/gen/agents/v1/quota.pbenum.dart';
import 'package:butter_mobile/gen/agents/v1/workspace.pb.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/chat_rig.dart';
import 'support/chat_server.dart';
import 'support/memory_storage.dart';
import 'support/quota.dart';
import 'support/session_server.dart';

/// What the App shows where a limit of the server refuses something, and that
/// it takes the answer for a refusal: nothing is unconfirmed or sent again.
void main() {
  const noRetry = 'Trying again does not help until then.';

  Future<(SessionServerFake, ClientContext)> signedIn() async {
    final server = SessionServerFake();
    await server.start();
    addTearDown(server.close);
    final client = ClientContext(storage: MemoryStorage(), allowHttp: true);
    addTearDown(client.dispose);
    await client.setServer(server.url);
    await client.login('alice', 'password');
    await client.selectWorkspace('alpha');
    return (server, client);
  }

  int count(SessionServerFake server, String method) =>
      server.requests.where((r) => r.path.endsWith('/$method')).length;

  test('creating a Workspace', () async {
    final (server, client) = await signedIn();
    server.exhausted['CreateWorkspace'] = refusedBody(
      QuotaResource.QUOTA_RESOURCE_WORKSPACES_PER_USER,
      max: 3,
    );
    expect(await client.saveWorkspace(Workspace(name: 'Fourth')), isFalse);
    expect(
      client.error,
      allOf(
        contains('another Workspace (limit per user: 3)'),
        contains(noRetry),
      ),
    );
    expect(client.writeNotice, isNull);
    expect(count(server, 'CreateWorkspace'), 1);
  });

  test('creating an Agent', () async {
    final (server, client) = await signedIn();
    server.exhausted['CreateAgent'] = refusedAgentBody;
    expect(
      await client.saveAgent(Agent(agentId: 'second'), create: true),
      isFalse,
    );
    expect(
      client.error,
      allOf(contains('another Agent (limit: 1)'), contains(noRetry)),
    );
    expect(client.writeNotice, isNull);
    expect(count(server, 'CreateAgent'), 1);
  });

  test('restoring an Agent and retrying its operation', () async {
    final (server, _) = await signedIn();
    final lifecycle = AgentLifecycleController(
      newApi: () => ButterApi(ServerAddress.parse(server.url, allowHttp: true)),
      token: 'alice',
      workspaceId: 'alpha',
      canManage: () => true,
      onUnauthenticated: () {},
    );
    addTearDown(lifecycle.dispose);
    for (final (method, act) in [
      ('RestoreAgent', () => lifecycle.restoreAgent('gone')),
      ('RetryAgentOperation', () => lifecycle.retryOperation('op-1')),
    ]) {
      server.exhausted[method] = refusedAgentBody;
      expect(await act(), isFalse);
      expect(
        lifecycle.writeError,
        allOf(contains('another Agent (limit: 1)'), contains(noRetry)),
      );
      expect(lifecycle.unconfirmed, isFalse);
      expect(count(server, method), 1);
    }
  });

  test('creating an automation and running one now', () async {
    final (server, client) = await signedIn();
    final automations = client.automations!;
    server.exhausted['CreateAutomation'] = refusedAutomationBody;
    expect(await automations.create(Automation(name: 'daily')), isFalse);
    expect(
      automations.writeError,
      allOf(contains('another automation (limit: 0)'), contains(noRetry)),
    );
    expect(automations.unconfirmed, isFalse);

    // The only limit that refuses it: with too many runs at the same time the
    // server accepts the run, which then waits for a place.
    server.exhausted['RunAutomationNow'] = refusedBody(
      QuotaResource.QUOTA_RESOURCE_RUNS_PER_DAY,
      max: 500,
    );
    expect(await automations.runNow('daily'), isFalse);
    expect(
      automations.runError,
      allOf(contains('for 24 hours (limit: 500)'), contains(noRetry)),
    );
    expect(automations.runBlocked, isFalse);
    expect(count(server, 'RunAutomationNow'), 1);
  });

  test('saving a file, which can be saved again with room', () async {
    final (server, client) = await signedIn();
    server.seedSpace('alpha', 'docs', 'Docs');
    final files = client.fileSpaces!;
    Future<AgentFile?> save() => files.saveFile(
      space: 'docs',
      path: '/a.md',
      content: 'hello',
      baseVersion: null,
    );

    server.exhausted['WriteAgentFile'] = refusedBody(
      QuotaResource.QUOTA_RESOURCE_STORAGE_BYTES,
      max: 1024 * 1024,
      used: 1024 * 1024 - 2,
      requested: 5,
    );
    expect(await save(), isNull);
    expect(
      files.writeError,
      allOf(
        contains('limit: 1.0 MiB'),
        contains('needed: 5 B'),
        contains(noRetry),
      ),
    );
    expect(files.unconfirmed, isFalse);

    server.exhausted.clear();
    expect((await save())?.path, '/a.md');
  });

  test('a reply to a session, which can be sent again with room', () async {
    final (server, client) = await signedIn();
    server.seedSession(
      workspace: 'alpha',
      app: 'web-chat',
      user: 'alice',
      id: 's1',
    );
    final sessions = client.sessions!;
    reply() => sessions.reply(
      key: const SessionKey(
        appName: 'web-chat',
        userId: 'alice',
        sessionId: 's1',
      ),
      agentId: 'shared',
      message: 'hello',
    );

    server.exhausted['ReplySession'] = refusedBody(
      QuotaResource.QUOTA_RESOURCE_CONCURRENT_RUNS,
      max: 5,
    );
    final refused = await reply();
    expect(
      refused.error,
      allOf(contains('at the same time (limit: 5)'), contains(noRetry)),
    );
    expect(sessions.replyError, refused.error);
    expect(sessions.replyBlocked, isFalse);

    server.exhausted.clear();
    expect((await reply()).response, isNotNull);
  });

  group('Chat', () {
    const serverText =
        'limit reached: at most 5 agent runs at the same time per workspace, and 5 are in use';
    const shown =
        'This Workspace cannot run more Agents at the same time (limit: 5). '
        'Wait until a run ends, or ask an administrator to raise the limit. '
        '$noRetry';

    Future<void> refuse(RunPost post, RunResponse res) async {
      await res.event(runStarted(post.threadId, post.runId));
      await res.event({
        'type': 'RUN_ERROR',
        'code': 'quota_exceeded',
        'message': serverText,
      });
      await res.finish();
    }

    Future<(Rig, ChatController)> opened() async {
      final r = await rig();
      final chat = r.client.chat!;
      await chat.loadThreads();
      chat.startThread(chat.agents.single);
      return (r, chat);
    }

    Future<void> idle(ChatController chat) async {
      for (var i = 0; i < 500 && chat.phase != ChatPhase.idle; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      expect(chat.phase, ChatPhase.idle);
    }

    test(
      'a refusal before the stream keeps the turn in the composer',
      () async {
        final (r, chat) = await opened();
        r.chat.script = (post, res) =>
            res.fail(429, {'code': 'quota_exceeded', 'error': serverText});
        expect(await chat.send('hi'), isFalse);
        expect(chat.sendError, shown);
        expect(chat.messages, isEmpty);
        expect(r.chat.posts, hasLength(1));
      },
    );

    test('a refusal in the stream gives the turn back to restore', () async {
      final (r, chat) = await opened();
      r.chat.script = refuse;
      await chat.send('hi');
      await idle(chat);
      expect(chat.notice?.kind, NoticeKind.refused);
      expect(chat.notice?.text, shown);
      expect(chat.restorableInput?.text, 'hi');
      expect(chat.messages, isEmpty, reason: 'the server kept nothing of it');
      expect(r.chat.posts, hasLength(1));

      r.chat.script = null;
      await chat.send('hi');
      await idle(chat);
      expect(chat.notice, isNull);
      expect(chat.messages.map((m) => m.text), ['hi', 'ok']);
    });

    test('a refused answer leaves the question of the agent open', () async {
      final (r, chat) = await opened();
      r.chat.script = (post, res) async {
        await res.event(runStarted(post.threadId, post.runId));
        await res.event({
          ...runFinished(post.threadId, post.runId),
          'outcome': {
            'type': 'interrupt',
            'interrupts': [
              {'id': 'i1', 'reason': 'human_input', 'message': 'Which one?'},
            ],
          },
        });
        await res.finish();
      };
      await chat.send('start');
      await idle(chat);

      r.chat.script = refuse;
      await chat.send('the first');
      await idle(chat);
      expect(chat.notice?.kind, NoticeKind.refused);
      expect(chat.restorableInput?.text, 'the first');
      expect(chat.interrupts.single.message, 'Which one?');

      r.chat.script = (post, res) =>
          res.fail(429, {'code': 'quota_exceeded', 'error': serverText});
      expect(await chat.send('the first'), isFalse);
      expect(chat.sendError, shown);
      expect(chat.notice?.kind, NoticeKind.waitingInput);
      expect(chat.interrupts.single.message, 'Which one?');

      r.chat.script = null;
      await chat.send('the first');
      await idle(chat);
      expect(chat.notice, isNull);
      expect(chat.interrupts, isEmpty);
      expect(chat.messages.map((m) => m.text), ['start', 'the first', 'ok']);
    });

    test('a refused answer stays in its form and can be sent again', () async {
      final (r, chat) = await opened();
      r.chat.script = (post, res) async {
        await res.event(runStarted(post.threadId, post.runId));
        await res.event({
          'type': 'CUSTOM',
          'name': a2uiEventName,
          'value': {
            'version': a2uiVersion,
            'surfaceId': 'form-1',
            'kind': 'form',
            'revision': 1,
            'seq': 0,
            'envelope': {'version': a2uiVersion},
            'form': {
              'interruptId': 'i1',
              'token': 'tok',
              'revision': 1,
              'title': 'Approve',
              'question': 'Go?',
              'fields': [
                {'name': 'reason', 'label': 'Reason', 'type': 'text'},
              ],
            },
          },
        });
        await res.event({
          ...runFinished(post.threadId, post.runId),
          'outcome': {
            'type': 'interrupt',
            'interrupts': [
              {'id': 'i1', 'reason': 'human_input', 'message': 'Go?'},
            ],
          },
        });
        await res.finish();
      };
      await chat.send('start');
      await idle(chat);
      chat.surfaces.setDraft('form-1', {'reason': 'because'});

      for (final script in <RunScript>[
        refuse,
        (post, res) =>
            res.fail(429, {'code': 'quota_exceeded', 'error': serverText}),
      ]) {
        r.chat.script = script;
        await chat.submitSurfaceForm('form-1');
        final form = chat.surfaces.entry('form-1')!;
        expect(form.formStatus, FormStatus.error);
        expect(form.formMessage, shown);
        expect(chat.surfaces.draftFor('form-1'), {'reason': 'because'});
        expect(chat.notice, isNull, reason: 'the form says it already');
      }

      r.chat.script = null;
      await chat.submitSurfaceForm('form-1');
      expect(chat.surfaces.entry('form-1')!.formStatus, FormStatus.answered);
      expect(r.chat.posts, hasLength(4));
    });
  });
}
