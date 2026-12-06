import 'package:butter_mobile/core/butter_api.dart';
import 'package:butter_mobile/core/config_resource_controller.dart';
import 'package:butter_mobile/core/server_address.dart';
import 'package:butter_mobile/features/automation/automation_controller.dart';
import 'package:butter_mobile/features/automation/automation_draft.dart';
import 'package:butter_mobile/features/sessions/session_controller.dart';
import 'package:butter_mobile/gen/agents/v1/automation.pb.dart';
import 'package:flutter_test/flutter_test.dart';

const workspace = 'automation';
const seededManual = 'seeded-manual';
const condFail = 'cond-fail';
const webhookFail = 'webhook-fail';
const seededDaily = 'seeded-daily';
const waitingRun = 'run-waiting';
const agentId = 'auto-agent';

void main() {
  const server = String.fromEnvironment('BUTTER_TEST_SERVER');
  group(
    'Automation production contract',
    skip: server.isEmpty ? 'Run tool/contract.sh.' : false,
    () {
      final base = server;
      late ButterApi api;
      late String token;

      setUp(() async {
        api = ButterApi(ServerAddress.parse(base, allowHttp: true));
        addTearDown(api.close);
        token = (await api.login(
          'mobile-test',
          'contract-test-password',
        )).token;
      });

      AutomationController auto({SessionController Function()? sessions}) {
        final c = AutomationController(
          newApi: () => ButterApi(ServerAddress.parse(base, allowHttp: true)),
          token: token,
          workspaceId: workspace,
          onUnauthenticated: () {},
          agents: () => const [],
          sessions: sessions ?? () => throw StateError('no sessions'),
        );
        addTearDown(c.dispose);
        return c;
      }

      test('lists seeded automations', () async {
        final c = auto();
        await c.load();
        expect(c.listState, ConfigLoad.ready);
        expect(c.items.any((a) => a.name == seededManual), isTrue);
      });

      test('manual run succeeds with notify step', () async {
        final c = auto();
        expect(await c.runNow(seededManual), isTrue, reason: c.runError);
        final settled = await c.pollRunUntilSettled(c.lastRun!.id);
        expect(
          settled?.status,
          AutomationRunStatus.AUTOMATION_RUN_STATUS_SUCCEEDED,
        );
        await c.loadStepRuns(settled!.id);
        expect(c.stepRuns.length, greaterThanOrEqualTo(2));
      });

      test('condition mismatch skips run', () async {
        final c = auto();
        expect(await c.runNow(condFail, triggerPayloadJson: '{}'), isTrue);
        final settled = await c.pollRunUntilSettled(c.lastRun!.id);
        expect(
          settled?.status,
          AutomationRunStatus.AUTOMATION_RUN_STATUS_SKIPPED,
        );
      });

      test('webhook failure fails run', () async {
        final c = auto();
        expect(await c.runNow(webhookFail), isTrue);
        final settled = await c.pollRunUntilSettled(c.lastRun!.id);
        expect(
          settled?.status,
          AutomationRunStatus.AUTOMATION_RUN_STATUS_FAILED,
        );
        await c.loadStepRuns(settled!.id);
        expect(
          c.stepRuns.first.status,
          AutomationStepRunStatus.AUTOMATION_STEP_RUN_STATUS_FAILED,
        );
      });

      test('lists scheduled job, runs and delivery references', () async {
        final c = auto();
        await c.load();
        expect(c.items.any((a) => a.name == seededDaily), isTrue);
        await c.loadReferences();
        expect(c.notifyGroups.any((g) => g.name == 'alerts'), isTrue);
        expect(
          c.telegramDestinations.any((d) => d.id == 'auto-destination'),
          isTrue,
        );
        await c.loadRuns(seededDaily);
        final waiting = c.runs.firstWhere((r) => r.id == waitingRun);
        expect(
          waiting.status,
          AutomationRunStatus.AUTOMATION_RUN_STATUS_WAITING_INPUT,
        );
      });

      test('toggle writes only enabled and keeps every other field', () async {
        final c = auto();
        await c.load();
        final before = c.items.firstWhere((a) => a.name == seededDaily);
        expect(await c.setEnabled(before, false), isTrue, reason: c.writeError);
        final after = c.item!;
        expect(after.enabled, isFalse);
        expect(after.version, isNot(before.version));
        expect(after.steps.single.invokeAgent.input, 'daily ping');
        expect(after.trigger.schedule.schedule, '@daily');
        expect(
          after.delivery.type,
          AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_LOG,
        );
        expect(await c.setEnabled(after, true), isTrue, reason: c.writeError);
      });

      test('a stale version is rejected with an explicit conflict', () async {
        final c = auto();
        await c.load();
        final stale = c.items.firstWhere((a) => a.name == seededManual);
        expect(await c.setEnabled(stale, false), isTrue, reason: c.writeError);
        // Writing again from the version read before the first write must not
        // silently overwrite.
        expect(await c.setEnabled(stale, true), isFalse);
        expect(c.writeError, contains('changed elsewhere'));
        final fresh = c.item!;
        expect(await c.setEnabled(fresh, true), isTrue, reason: c.writeError);
      });

      test('simple edit keeps fields the form does not show', () async {
        final c = auto();
        await c.load();
        final stored = c.items.firstWhere((a) => a.name == seededManual);
        final draft = AutomationDraft.edit(stored)..timeoutSeconds = '30';
        expect(await c.update(draft.build()), isTrue, reason: c.writeError);
        final saved = c.item!;
        expect(saved.policy.timeout.seconds.toInt(), 30);
        expect(saved.steps.length, stored.steps.length);
        expect(
          saved.steps.first.callWebhook.url,
          stored.steps.first.callWebhook.url,
        );
      });

      test('creates a scheduled job and deletes it', () async {
        final c = auto();
        final name = 'contract-${DateTime.now().millisecondsSinceEpoch}';
        final draft = AutomationDraft.create()
          ..name = name
          ..triggerType = AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_SCHEDULE
          ..schedule = '@every 1h'
          ..steps.add(
            StepDraft(
              name: 'run',
              type: AutomationStepType.AUTOMATION_STEP_TYPE_INVOKE_AGENT,
            )..agentId = agentId,
          );
        expect(await c.create(draft.build()), isTrue, reason: c.writeError);
        await c.load();
        expect(c.items.any((a) => a.name == name), isTrue);
        expect(await c.delete(name), isTrue);
      });

      test('run now returns a run that reads back by the same id', () async {
        final c = auto();
        expect(await c.runNow(seededManual), isTrue, reason: c.runError);
        final id = c.lastRun!.id;
        final run = await c.loadRun(id);
        expect(run?.id, id);
        expect(run?.automationName, seededManual);
        final settled = await c.pollRunUntilSettled(id);
        expect(settled, isNotNull);
        await c.loadStepRuns(id);
        expect(c.stepRuns.every((s) => s.runId == id), isTrue);
      });

      test('reply to a waiting run finishes it', () async {
        final sessions = SessionController(
          newApi: () => ButterApi(ServerAddress.parse(base, allowHttp: true)),
          token: token,
          workspaceId: workspace,
          onUnauthenticated: () {},
        );
        addTearDown(sessions.dispose);
        final c = auto(sessions: () => sessions);
        await c.loadRuns(seededDaily);
        final waiting = c.runs.firstWhere((r) => r.id == waitingRun);
        final reply = await c.replyToRun(run: waiting, message: 'approved');
        expect(reply.error, isNull);
        expect(reply.unconfirmed, isFalse);
        await c.loadRuns(seededDaily);
        final after = c.runs.firstWhere((r) => r.id == waitingRun);
        expect(
          after.status,
          AutomationRunStatus.AUTOMATION_RUN_STATUS_SUCCEEDED,
        );
      });
    },
  );
}
