import 'dart:io';

import 'package:butter_mobile/app/client_context.dart';
import 'package:butter_mobile/core/cells.dart';
import 'package:butter_mobile/core/management_page.dart';
import 'package:butter_mobile/features/agents/agent_lifecycle_pages.dart';
import 'package:butter_mobile/features/agents/agent_pages.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:butter_mobile/gen/agents/v1/agent_operation.pb.dart';
import 'package:butter_mobile/gen/agents/v1/agent_service.pb.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/agent_server.dart';
import 'support/memory_storage.dart';

Future<({ClientContext client, AgentServer server})> editor(
  WidgetTester tester, {
  Agent? base,
  void Function(AgentServer)? seed,
}) async {
  final old = HttpOverrides.current;
  HttpOverrides.global = null;
  final server = AgentServer();
  seed?.call(server);
  late ClientContext client;
  addTearDown(() async {
    client.dispose();
    await server.close();
    HttpOverrides.global = old;
  });
  await tester.pumpWidget(const MaterialApp(home: SizedBox()));
  await tester.runAsync(() async {
    await server.start();
    client = ClientContext(storage: MemoryStorage(), allowHttp: true);
    await client.setServer(server.url);
    await client.login('alice', 'password');
    await client.selectWorkspace('alpha');
    await client.prepareAgentEditor();
  });
  expect(client.error, isNull);
  await tester.pumpWidget(
    MaterialApp(
      home: AgentFormPage(client: client, base: base),
    ),
  );
  return (client: client, server: server);
}

Future<void> visible(WidgetTester tester, Finder finder) async {
  FocusManager.instance.primaryFocus?.unfocus();
  await tester.pumpAndSettle();
  await tester.scrollUntilVisible(
    finder,
    300,
    scrollable: find.byType(Scrollable).first,
  );
  await tester.pumpAndSettle();
}

Future<void> saveForm(WidgetTester tester, ClientContext client) async {
  final save = find.byKey(const Key('save-agent'));
  await visible(tester, save);
  await tester.runAsync(() async {
    await tester.tap(save);
    for (var i = 0; i < 200 && client.busy; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
  });
  expect(client.busy, isFalse);
  await tester.pumpAndSettle();
}

Agent workflowAgent() => Agent(
  agentId: 'flow',
  name: 'flow-runtime',
  displayName: 'Release flow',
  description: 'Prepares a release and asks before it ships.',
  type: AgentType.AGENT_TYPE_WORKFLOW,
  lifecycleStatus: AgentLifecycleStatus.AGENT_LIFECYCLE_STATUS_ACTIVE,
  childAgentIds: ['child-a'],
  labels: {'team': 'platform'}.entries,
  metadata: {'owner': 'private value'}.entries,
  enableA2a: true,
  config: AgentConfig(
    workflow: WorkflowConfig(
      nodes: [
        WorkflowNode(
          name: 'prepare',
          kind: WorkflowNodeKind.WORKFLOW_NODE_KIND_AGENT,
          agentId: 'child-a',
          retry: WorkflowRetryConfig(maxAttempts: 3),
        ),
        WorkflowNode(
          name: 'approve',
          kind: WorkflowNodeKind.WORKFLOW_NODE_KIND_HUMAN_INPUT,
          question: 'Ship it?',
          form: HumanInputForm(
            fields: [
              HumanInputFormField(
                name: 'answer',
                label: 'Answer',
                type: HumanInputFormFieldType
                    .HUMAN_INPUT_FORM_FIELD_TYPE_SINGLE_CHOICE,
                options: [
                  HumanInputFormOption(value: 'yes', label: 'Yes'),
                  HumanInputFormOption(value: 'no', label: 'No'),
                ],
              ),
            ],
          ),
        ),
      ],
      edges: [
        WorkflowEdge(from: 'START', to: 'prepare'),
        WorkflowEdge(from: 'prepare', to: 'approve'),
      ],
    ),
  ),
);

/// The smallest phone that the App is made for, with the largest text.
void smallPhone(WidgetTester tester) {
  tester.view.physicalSize = const Size(360, 640);
  tester.view.devicePixelRatio = 1;
  tester.platformDispatcher.textScaleFactorTestValue = 2;
  addTearDown(() {
    tester.view.reset();
    tester.platformDispatcher.clearTextScaleFactorTestValue();
  });
}

void main() {
  testWidgets(
    'Agent can associate existing Skills without standalone Skill management',
    (tester) async {
      final base = Agent(
        agentId: 'stable',
        name: 'runtime',
        type: AgentType.AGENT_TYPE_LLM,
        config: AgentConfig(skills: ['missing-but-retained']),
      );
      final h = await editor(tester, base: base);
      final skill = find.byKey(const ValueKey('skill-writing'));
      await visible(tester, skill);
      await tester.tap(skill);
      await tester.pumpAndSettle();
      await saveForm(tester, h.client);
      final sent = UpdateAgentRequest.fromBuffer(
        h.server.calls.lastWhere((c) => c.method == 'UpdateAgent').body,
      ).agent;
      expect(sent.config.skills, ['missing-but-retained', 'writing']);
      expect(
        h.server.requests
            .where((r) => r.path.contains('SkillService'))
            .map((r) => r.path.split('/').last),
        ['ListSkills'],
      );
    },
  );

  testWidgets(
    'editing a label keeps unknown include/guard enum and unedited nested configuration',
    (tester) async {
      final base = Agent(
        agentId: 'stable',
        name: 'runtime',
        type: AgentType.AGENT_TYPE_LLM,
        config: AgentConfig(
          skills: ['existing'],
          outputSchemaJson: '{"type":"object"}',
          contextGuard: ContextGuardConfig()..mergeFromBuffer([8, 99]),
        )..mergeFromBuffer([0xc8, 0x01, 98]),
      );
      final h = await editor(tester, base: base);
      final display = find.byKey(const Key('display-name'));
      await visible(tester, display);
      await tester.enterText(display, 'Renamed');
      expect(
        find.text('Include contents: unknown value 98 retained unchanged'),
        findsOneWidget,
      );
      expect(
        find.text('ContextGuard: unknown strategy 99 retained unchanged'),
        findsOneWidget,
      );
      await saveForm(tester, h.client);
      final sent = UpdateAgentRequest.fromBuffer(
        h.server.calls.lastWhere((c) => c.method == 'UpdateAgent').body,
      ).agent;
      expect(sent.displayName, 'Renamed');
      expect(sent.config.writeToBuffer(), base.config.writeToBuffer());
    },
  );

  for (final reused in [true, false]) {
    testWidgets(
      'creating an Agent ${reused ? 'tells' : 'does not tell'} that its ID was used before',
      (tester) async {
        final h = await editor(
          tester,
          seed: (server) => server.purgedIds.add('writer'),
        );
        await tester.enterText(
          find.byKey(const Key('agent-id')),
          reused ? 'writer' : 'reader',
        );
        await tester.enterText(find.byKey(const Key('agent-name')), 'Writer');
        await saveForm(tester, h.client);
        expect(h.server.agents['alpha'], hasLength(1));
        expect(
          find.textContaining('A deleted Agent had the ID "writer".'),
          reused ? findsOneWidget : findsNothing,
        );
      },
    );
  }

  testWidgets(
    'Loop edits reorder child IDs without editing independent children',
    (tester) async {
      final base = Agent(
        agentId: 'loop',
        name: 'runtime',
        type: AgentType.AGENT_TYPE_LOOP,
        childAgentIds: ['child-b', 'child-a'],
        config: AgentConfig(maxIterations: 3),
      );
      final h = await editor(
        tester,
        base: base,
        seed: (s) {
          for (final id in ['child-a', 'child-b']) {
            s.agents['alpha']![id] = Agent(
              agentId: id,
              name: id,
              displayName: 'Same label',
              type: AgentType.AGENT_TYPE_LLM,
            );
          }
        },
      );
      expect(find.byKey(const Key('instruction')), findsNothing);
      expect(find.byKey(const Key('guard-mode')), findsNothing);
      final iterations = find.byKey(const Key('max-iterations'));
      await visible(tester, iterations);
      await tester.enterText(iterations, '5');
      final move = find.byTooltip('Move child-a up');
      await visible(tester, move);
      await tester.tap(move);
      await tester.pumpAndSettle();
      await saveForm(tester, h.client);
      final sent = UpdateAgentRequest.fromBuffer(
        h.server.calls.lastWhere((c) => c.method == 'UpdateAgent').body,
      ).agent;
      expect(sent.childAgentIds, ['child-a', 'child-b']);
      expect(sent.config.maxIterations, 5);
      expect(h.server.agents['alpha']!['child-a']!.displayName, 'Same label');
    },
  );

  testWidgets('Workspace change unmounts the old Agent draft route', (
    tester,
  ) async {
    final h = await editor(tester);
    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              onPressed: () => openManagementPage(
                context,
                h.client,
                AgentFormPage(client: h.client),
              ),
              child: const Text('Open editor'),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('Open editor'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('agent-id')), 'private-draft');
    await tester.runAsync(() => h.client.selectWorkspace('beta'));
    await tester.pumpAndSettle();
    expect(
      find.text('Context changed. Return to the home screen.'),
      findsOneWidget,
    );
    expect(find.byKey(const Key('agent-id')), findsNothing);
  });

  testWidgets(
    'phone layout scrolls all structured fields at twice system text size',
    (tester) async {
      tester.view.physicalSize = const Size(390, 844);
      tester.view.devicePixelRatio = 1;
      tester.platformDispatcher.textScaleFactorTestValue = 2;
      addTearDown(() {
        tester.view.resetPhysicalSize();
        tester.view.resetDevicePixelRatio();
        tester.platformDispatcher.clearTextScaleFactorTestValue();
      });
      final h = await editor(tester);
      await visible(tester, find.byKey(const Key('save-agent')));
      expect(tester.takeException(), isNull);
      expect(h.client.agentEditorReady, isTrue);
    },
  );

  testWidgets(
    'model choices update the visible model field and invalid off-screen fields prevent writes',
    (tester) async {
      tester.view.physicalSize = const Size(800, 3000);
      tester.view.devicePixelRatio = 1;
      addTearDown(() {
        tester.view.resetPhysicalSize();
        tester.view.resetDevicePixelRatio();
      });
      final h = await editor(tester);
      await tester.enterText(find.byKey(const Key('agent-id')), 'new-llm');
      await tester.enterText(find.byKey(const Key('agent-name')), 'runtime');
      final choice = find.byKey(const ValueKey('model-choice-'));
      await visible(tester, choice);
      await tester.tap(choice);
      await tester.pumpAndSettle();
      await tester.tap(find.text('fast').last);
      await tester.pumpAndSettle();
      final model = find.byKey(const Key('model'));
      await visible(tester, model);
      expect(
        tester
            .widget<EditableText>(
              find.descendant(of: model, matching: find.byType(EditableText)),
            )
            .controller
            .text,
        'fast',
      );
      final schema = find.byKey(const Key('output-schema'));
      await visible(tester, schema);
      await tester.enterText(schema, '{bad json');
      final save = find.byKey(const Key('save-agent'));
      await visible(tester, save);
      await tester.runAsync(() => tester.tap(save));
      await tester.pumpAndSettle();
      expect(
        h.server.calls.where((c) => c.method.startsWith('Create')),
        isEmpty,
      );
      expect(
        find.text('Enter a JSON schema object, or leave this empty.'),
        findsOneWidget,
      );
    },
  );

  testWidgets(
    'LLM editor saves instructions and uses only the Threshold override',
    (tester) async {
      final oldOverrides = HttpOverrides.current;
      HttpOverrides.global = null;
      addTearDown(() => HttpOverrides.global = oldOverrides);
      final server = AgentServer();
      await tester.runAsync(server.start);
      addTearDown(server.close);
      final client = ClientContext(storage: MemoryStorage(), allowHttp: true);
      addTearDown(client.dispose);
      await tester.runAsync(() async {
        await client.setServer(server.url);
        await client.login('alice', 'password');
        await client.selectWorkspace('alpha');
        await client.prepareAgentEditor();
      });
      expect(client.error, isNull);
      expect(client.agentEditorReady, isTrue);
      await tester.pumpWidget(MaterialApp(home: AgentFormPage(client: client)));
      await tester.enterText(find.byKey(const Key('agent-id')), 'new-llm');
      await tester.enterText(
        find.byKey(const Key('agent-name')),
        'runtime-name',
      );
      final instruction = find.byKey(const Key('instruction'));
      await tester.scrollUntilVisible(
        instruction,
        250,
        scrollable: find.byType(Scrollable).first,
      );
      await tester.enterText(instruction, 'Follow my instruction');
      final guard = find.byKey(const Key('guard-mode'));
      await tester.scrollUntilVisible(
        guard,
        250,
        scrollable: find.byType(Scrollable).first,
      );
      await tester.tap(guard);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Threshold').last);
      await tester.pumpAndSettle();
      final override = find.byKey(const Key('guard-tokens'));
      await tester.ensureVisible(override);
      await tester.enterText(override, '64000');
      expect(find.byKey(const Key('guard-turns')), findsNothing);
      FocusManager.instance.primaryFocus?.unfocus();
      await tester.pumpAndSettle();
      final save = find.byKey(const Key('save-agent'));
      await tester.scrollUntilVisible(
        save,
        300,
        scrollable: find.byType(Scrollable).first,
      );
      await tester.pumpAndSettle();
      await tester.runAsync(() async {
        await tester.tap(save);
        for (var i = 0; i < 100 && client.busy; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 10));
        }
      });
      await tester.pumpAndSettle();
      final call = server.calls.lastWhere((c) => c.method == 'CreateAgent');
      final saved = CreateAgentRequest.fromBuffer(call.body).agent;
      expect(saved.agentId, 'new-llm');
      expect(saved.config.instruction, 'Follow my instruction');
      expect(saved.config.contextGuard.maxTokens, 64000);
      expect(saved.config.contextGuard.hasMaxTurns(), isFalse);
      expect(saved.type, AgentType.AGENT_TYPE_LLM);
    },
  );

  testWidgets('Agent details say state, configuration and reach in words, and '
      'never a metadata value', (tester) async {
    smallPhone(tester);
    final long = List.filled(60, 'Answer briefly.').join(' ');
    final h = await editor(
      tester,
      seed: (s) => s.agents['alpha']!['helper'] = Agent(
        agentId: 'helper',
        name: 'helper-runtime',
        displayName: 'Helper',
        type: AgentType.AGENT_TYPE_LLM,
        lifecycleStatus: AgentLifecycleStatus.AGENT_LIFECYCLE_STATUS_ACTIVE,
        enableAgui: true,
        metadata: {'owner': 'private value'}.entries,
        config: AgentConfig(model: 'fast', instruction: long),
      ),
    );
    await tester.runAsync(() => h.client.loadAgent('helper'));
    await tester.pumpWidget(
      MaterialApp(
        home: AgentDetailPage(client: h.client, id: 'helper'),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Helper'), findsOneWidget);
    expect(find.textContaining('Active · Runtime'), findsOneWidget);
    expect(find.text('Edit Agent'), findsOneWidget);
    // A long instruction is complete and can be copied.
    final instruction = find.widgetWithText(SelectableText, long);
    await visible(tester, instruction);
    await visible(tester, find.widgetWithText(Cell, 'AG-UI'));
    expect(
      find.descendant(
        of: find.widgetWithText(Cell, 'AG-UI'),
        matching: find.text('On'),
      ),
      findsOneWidget,
    );
    final tombstone = find.text('Tombstone Agent');
    await visible(tester, find.widgetWithText(SelectableText, 'owner'));
    expect(find.textContaining('private value'), findsNothing);
    await visible(tester, tombstone);
    expect(find.text('Lifecycle operations'), findsOneWidget);
    await tester.tap(tombstone);
    await tester.pumpAndSettle();
    expect(find.text('Tombstone Agent?'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
  });

  testWidgets('a Workflow shows its graph, nodes and edges as text, also on a '
      'small phone with large text', (tester) async {
    smallPhone(tester);
    final h = await editor(
      tester,
      seed: (s) => s.agents['alpha']!['flow'] = workflowAgent(),
    );
    await tester.runAsync(() => h.client.loadAgent('flow'));
    await tester.pumpWidget(
      MaterialApp(
        home: AgentDetailPage(client: h.client, id: 'flow'),
      ),
    );
    await tester.pumpAndSettle();
    await visible(tester, find.byKey(const Key('workflow-graph')));
    await visible(
      tester,
      find.text('Agent · Agent child-a · up to 3 attempts'),
    );
    await visible(tester, find.text('prepare → approve'));
    await visible(tester, find.widgetWithText(Cell, 'child-a'));
    expect(tester.takeException(), isNull);
  });

  testWidgets('the Workflow editor adds a node, and lists what to fix before '
      'anything is sent', (tester) async {
    smallPhone(tester);
    final h = await editor(tester, base: workflowAgent());
    final header = find.byKey(const Key('node-header-1'));
    await visible(tester, header);
    await tester.tap(header);
    await tester.pumpAndSettle();
    expect(find.text('Field 1 · answer'), findsOneWidget);
    await visible(tester, find.byTooltip('Move option 1 down'));
    await tester.tap(find.byTooltip('Move option 1 down'));
    await tester.pumpAndSettle();
    final add = find.byKey(const Key('add-node-join'));
    await visible(tester, add);
    await tester.tap(add);
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('node-header-2')), findsOneWidget);
    final edge = find.byKey(const Key('add-edge'));
    await visible(tester, edge);
    await tester.tap(edge);
    await tester.pumpAndSettle();
    expect(find.textContaining('Edge 3: '), findsOneWidget);
    await visible(tester, find.byKey(const Key('save-agent')));
    await tester.tap(find.byKey(const Key('save-agent')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('workflow-issues')), findsOneWidget);
    expect(h.server.calls.where((c) => c.method == 'UpdateAgent'), isEmpty);
    final remove = find.byKey(const Key('remove-edge-2'));
    await visible(tester, remove);
    await tester.tap(remove);
    await tester.pumpAndSettle();
    expect(find.textContaining('Edge 3: '), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('an Agent operation shows its status, its whole error and its '
      'steps, and no retry to who may not manage', (tester) async {
    smallPhone(tester);
    final error = List.filled(20, 'The record is locked.').join(' ');
    final h = await editor(
      tester,
      seed: (s) => s.operations.add(
        AgentOperation(
          id: 'op-1',
          agentId: 'helper',
          type: AgentOperationType.AGENT_OPERATION_TYPE_DELETE,
          status: AgentOperationStatus.AGENT_OPERATION_STATUS_FAILED,
          error: error,
          steps: [
            AgentOperationStep(
              kind: AgentOperationStepKind.AGENT_OPERATION_STEP_KIND_TOMBSTONE,
              status:
                  AgentOperationStepStatus.AGENT_OPERATION_STEP_STATUS_FAILED,
            ),
          ],
        ),
      ),
    );
    final lifecycle = h.client.agentLifecycle!;
    await tester.runAsync(() async {
      await lifecycle.loadOperations();
      await lifecycle.loadOperation('op-1');
    });
    await tester.pumpWidget(
      MaterialApp(home: AgentOperationsPage(client: h.client)),
    );
    await tester.pumpAndSettle();
    await visible(tester, find.text('Failed · op-1'));
    expect(find.byTooltip('Refresh'), findsOneWidget);
    await tester.pumpWidget(
      MaterialApp(
        home: AgentOperationDetailPage(client: h.client, operationId: 'op-1'),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Delete (tombstone)'), findsOneWidget);
    expect(find.text('Failed'), findsOneWidget);
    // Only who manages the Workspace may retry it.
    expect(h.client.canManageWorkspaceResources, isFalse);
    expect(find.text('Retry lifecycle operation'), findsNothing);
    await visible(tester, find.widgetWithText(SelectableText, error));
    await visible(tester, find.text('Tombstone agent'));
    expect(tester.takeException(), isNull);
  });
}
