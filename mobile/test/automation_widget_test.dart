import 'package:butter_mobile/app/client_context.dart';
import 'package:butter_mobile/core/config_resource_controller.dart';
import 'package:butter_mobile/features/automation/automation_pages.dart';
import 'package:butter_mobile/gen/agents/v1/automation.pb.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/config_rig.dart';
import 'support/memory_storage.dart';

void main() {
  testWidgets('lists seeded automation on contract fixture', (tester) async {
    const server = String.fromEnvironment('BUTTER_TEST_SERVER');
    if (server.isEmpty) return;

    late ClientContext client;
    addTearDown(() => client.dispose());
    await tester.runAsync(() async {
      client = ClientContext(storage: MemoryStorage(), allowHttp: true);
      await client.setServer(server);
      await client.login('mobile-test', 'contract-test-password');
      await client.selectWorkspace('automation');
    });

    await openPage(tester, AutomationListPage(client: client));
    await tester.runAsync(() => client.automations!.load());
    await waitFor(
      tester,
      () => client.automations!.listState == ConfigLoad.ready,
    );
    expect(find.text('seeded-manual'), findsOneWidget);
  });

  testWidgets('a run that waits shows its question and the reply first', (
    tester,
  ) async {
    final h = await signedIn(tester);
    final auto = h.client.automations!;
    await tester.runAsync(
      () => tester.pumpWidget(
        MaterialApp(
          home: AutomationRunPage(
            client: h.client,
            runId: 'run-1',
            automationName: 'nightly',
          ),
        ),
      ),
    );
    // The fake has no automations, so the page's own reads fail first.
    for (var i = 0; i < 300 && auto.stepState != ConfigLoad.failed; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 10)),
      );
      await tester.pump();
    }
    auto
      ..selectedRun = AutomationRun(
        id: 'run-1',
        automationName: 'nightly',
        status: AutomationRunStatus.AUTOMATION_RUN_STATUS_WAITING_INPUT,
      )
      ..selectedRunError = null
      ..stepError = null
      ..stepRuns = [
        AutomationStepRun(
          stepName: 'ask',
          order: 1,
          stepType: AutomationStepType.AUTOMATION_STEP_TYPE_INVOKE_AGENT,
          status: AutomationStepRunStatus.AUTOMATION_STEP_RUN_STATUS_SUCCEEDED,
          outputJson: '{"invocation_id":"i","response":"Publish it?"}',
        ),
      ]
      // ignore: invalid_use_of_protected_member
      ..emit();
    await tester.pump();

    expect(
      tester.widget<Text>(find.byKey(const Key('run-status'))).data,
      'Waiting for input',
    );
    double top(Finder finder) => tester.getTopLeft(finder).dy;
    final question = top(find.text('Publish it?'));
    final reply = top(find.byKey(const Key('run-reply')));
    expect(question, lessThan(reply));
    expect(reply, lessThan(top(find.text('Started'))));
    expect(reply, lessThan(top(find.text('1. ask'))));
    expect(find.byKey(const Key('run-reply-send')), findsOneWidget);

    // The page reads the run again every two seconds while it is open.
    await tester.pumpWidget(const SizedBox());
  });
}
