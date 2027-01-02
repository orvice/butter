import 'package:butter_mobile/features/agents/agent_lifecycle_controller.dart';
import 'package:butter_mobile/features/agents/agent_lifecycle_pages.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/config_rig.dart';
import 'support/mcp_server.dart';

void main() {
  testWidgets('tombstone dialog says that the Agent can be restored', (
    tester,
  ) async {
    final lifecycle = AgentLifecycleController(
      newApi: () => throw UnimplementedError(),
      token: 't',
      workspaceId: 'ws',
      canManage: () => true,
      onUnauthenticated: () {},
    );
    addTearDown(lifecycle.dispose);

    await tester.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => TextButton(
            onPressed: () =>
                confirmDeleteAgent(context, lifecycle, 'agent-1', 'Helper'),
            child: const Text('open'),
          ),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    expect(find.text('Tombstone Agent?'), findsOneWidget);
    expect(find.textContaining('can restore the Agent'), findsOneWidget);
    expect(find.text('Tombstone'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
  });

  testWidgets('a refused tombstone says why, and a cancelled one nothing', (
    tester,
  ) async {
    final server = McpServerFake();
    final inherited = server.authorizedReply!;
    server.authorizedReply = (r, bytes) async {
      if (!r.uri.path.endsWith('/DeleteAgent')) return inherited(r, bytes);
      server.error(r, 403, 'permission_denied');
      return true;
    };
    final rig = await signedIn(tester, using: server);
    final lifecycle = rig.client.agentLifecycle!;
    bool? result;
    await openPage(
      tester,
      Builder(
        builder: (context) => TextButton(
          onPressed: () async => result = await confirmDeleteAgent(
            context,
            lifecycle,
            'agent-1',
            'Helper',
          ),
          child: const Text('open'),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tapDialogReal(tester, find.text('Tombstone'));
    await waitFor(tester, () => !lifecycle.writing);
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsOneWidget);
    expect(find.text(lifecycle.writeError!), findsOneWidget);
    await tapDialogReal(tester, find.text('Close'));
    await tester.pumpAndSettle();
    expect(result, isFalse);

    // The error of before must not come back when nothing was asked for.
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsNothing);
    await tester.pump(const Duration(minutes: 2)); // the request's deadline
  });
}
