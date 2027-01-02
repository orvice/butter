import 'dart:io';

import 'package:butter_mobile/app/butter_app.dart';
import 'package:butter_mobile/app/client_context.dart';
import 'package:butter_mobile/core/cells.dart';
import 'package:butter_mobile/features/ops/workspace_ops_controller.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:butter_mobile/gen/agents/v1/agent_service.pb.dart';
import 'package:butter_mobile/gen/agents/v1/automation.pb.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:protobuf/well_known_types/google/protobuf/timestamp.pb.dart';

import 'support/memory_storage.dart';
import 'support/server.dart';

const _waiting = AutomationRunStatus.AUTOMATION_RUN_STATUS_WAITING_INPUT;
const _failed = AutomationRunStatus.AUTOMATION_RUN_STATUS_FAILED;
const _ok = AutomationRunStatus.AUTOMATION_RUN_STATUS_SUCCEEDED;
const _running = AutomationRunStatus.AUTOMATION_RUN_STATUS_RUNNING;

final _now = DateTime.utc(2027, 1, 2, 12);

AutomationRun _run(
  String id,
  String automation,
  AutomationRunStatus status, {
  Duration ago = const Duration(hours: 1),
  DateTime? now,
}) => AutomationRun(
  id: id,
  automationName: automation,
  status: status,
  startedAt: Timestamp.fromDateTime((now ?? _now).subtract(ago)),
);

/// The whole app on a phone, in the Workspace `alpha`.
Future<({ClientContext client, TestServer server})> _open(
  WidgetTester tester, {
  List<AutomationRun> runs = const [],
  Size size = const Size(390, 844),
  double textScale = 1,
}) async {
  final old = HttpOverrides.current;
  HttpOverrides.global = null;
  tester.view.devicePixelRatio = 1;
  tester.view.physicalSize = size;
  tester.platformDispatcher.textScaleFactorTestValue = textScale;
  final server = TestServer();
  server.agentReply = (_, _) async => ListAgentsResponse(
    agents: [
      Agent(
        agentId: 'helper',
        name: 'helper',
        displayName: 'Release helper',
        description: 'Plans releases and keeps track of what is still open.',
      ),
    ],
  );
  server.authorizedReply = (request, _) async {
    if (!request.uri.path.endsWith('/ListAutomationRuns')) return false;
    server.write(request, ListAutomationRunsResponse(runs: runs));
    return true;
  };
  final client = ClientContext(storage: MemoryStorage(), allowHttp: true);
  addTearDown(() async {
    client.dispose();
    await server.close();
    HttpOverrides.global = old;
    tester.view.reset();
    tester.platformDispatcher.clearTextScaleFactorTestValue();
  });
  await tester.runAsync(server.start);
  await tester.pumpWidget(ButterApp(context: client));
  await tester.runAsync(() async {
    await client.setServer(server.url);
    await client.login('alice', 'password');
    await client.selectWorkspace('alpha');
    bool loaded() => client.ops!.attention.length >= runs.length;
    for (var i = 0; i < 200 && !loaded(); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
  });
  await tester.pumpAndSettle();
  return (client: client, server: server);
}

void main() {
  List<String> needs(List<AutomationRun> runs) => [
    for (final run in runsThatNeedAPerson(runs, _now)) run.id,
  ];

  test('what waits for an answer comes first, then what failed', () {
    expect(
      needs([
        _run('1', 'report', _failed),
        _run('2', 'publish', _waiting),
        _run('3', 'sync', _ok),
      ]),
      ['2', '1'],
    );
  });

  test('only the latest finished run of an automation tells how it stands', () {
    final before = _run('1', 'a', _failed);
    final fixed = needs([_run('2', 'a', _ok), before]);
    expect(fixed, isEmpty, reason: 'it works again');
    final trying = needs([_run('2', 'a', _running), before]);
    expect(trying, ['1'], reason: 'the new run has not ended');
    final again = needs([_run('2', 'a', _failed), before]);
    expect(again, ['2'], reason: 'once for each automation');
  });

  test('an old failure is history, an old question is not', () {
    const old = Duration(days: 3);
    expect(
      needs([
        _run('1', 'a', _failed, ago: old),
        _run('2', 'b', _waiting, ago: old),
      ]),
      ['2'],
    );
  });

  test('a time is the hour today and the day before that', () {
    final now = DateTime(2027, 1, 2, 15);
    expect(shortTime(DateTime(2027, 1, 2, 9, 5), now: now), '09:05');
    expect(shortTime(DateTime(2027, 1, 1, 23), now: now), '01-01');
    expect(shortTime(DateTime(2026, 12, 31), now: now), '2026-12-31');
  });

  testWidgets('a row that cannot be used now looks like it', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: PageList(
            children: [
              CellGroup(
                children: [
                  const Cell(title: 'Delete', danger: true),
                  const Cell(title: 'Test', icon: Icons.bolt),
                  const Cell(title: 'Just a fact'),
                  Cell(title: 'Open', icon: Icons.bolt, onTap: () {}),
                ],
              ),
            ],
          ),
        ),
      ),
    );
    bool enabled(String title) =>
        tester.widget<ListTile>(find.widgetWithText(ListTile, title)).enabled;
    expect(enabled('Delete'), isFalse);
    expect(enabled('Test'), isFalse);
    expect(enabled('Just a fact'), isTrue);
    expect(enabled('Open'), isTrue);
  });

  testWidgets('home shows what needs somebody before the Agents', (
    tester,
  ) async {
    await _open(
      tester,
      runs: [_run('r1', 'Publish to staging', _waiting, now: DateTime.now())],
    );
    expect(find.text('Alpha'), findsOneWidget, reason: 'the Workspace');
    final attention = find.byKey(const Key('attention-r1'));
    expect(attention, findsOneWidget);
    expect(find.text('Waiting for input'), findsOneWidget);
    expect(
      tester.getTopLeft(attention).dy,
      lessThan(tester.getTopLeft(find.text('Release helper')).dy),
    );
  });

  testWidgets('without such runs there is no empty group', (tester) async {
    await _open(tester);
    expect(find.text('Needs you'), findsNothing);
    expect(find.text('Release helper'), findsOneWidget);
  });

  testWidgets('the tabs lead everywhere, and back leads home', (tester) async {
    final app = await _open(tester);
    await tester.tap(find.byKey(const Key('open-manage')));
    await tester.pumpAndSettle();
    for (final name in [
      'Manage Workspace',
      'Memory',
      'API tokens',
      'Model providers',
      'MCP servers',
      'File spaces',
      'ButterBoxes',
      'Remote Agents',
      'Daemon execution',
      'Telegram',
      'Linear',
      'Notify Groups',
      'Integrations',
      'My profile',
      'Appearance and display',
      'Change server',
      'Sign out',
    ]) {
      await tester.scrollUntilVisible(
        find.text(name),
        200,
        scrollable: find.byType(Scrollable).first,
      );
    }
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(find.text('Release helper'), findsOneWidget);

    await tester.tap(find.byKey(const Key('change-workspace')));
    await tester.pump();
    await tester.runAsync(() async {
      for (var i = 0; i < 200 && app.client.busy; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
    });
    await tester.pumpAndSettle();
    expect(find.text('Choose Workspace'), findsOneWidget);
    await tester.pump(const Duration(minutes: 2)); // deadlines of requests
  });

  testWidgets('a small phone with 2x text cuts nothing off', (tester) async {
    await _open(
      tester,
      size: const Size(360, 640),
      textScale: 2,
      runs: [_run('r1', 'Publish to staging', _waiting, now: DateTime.now())],
    );
    expect(tester.takeException(), isNull);
    await tester.tap(find.byKey(const Key('open-manage')));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
  });
}
