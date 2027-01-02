import 'package:butter_mobile/features/memory/memory_pages.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:butter_mobile/features/memory/memory_controller.dart';
import 'package:butter_mobile/features/memory/memory_draft.dart';
import 'package:butter_mobile/gen/agents/v1/workspace.pb.dart';
import 'package:butter_mobile/gen/agents/v1/workspace_memory.pb.dart';

import 'support/config_rig.dart';
import 'support/mcp_server.dart';

void main() {
  testWidgets('memory settings shows connection form', (tester) async {
    final rig = await signedIn(
      tester,
      mcpPollInterval: const Duration(days: 1),
      daemonPollInterval: const Duration(days: 1),
    );
    await tester.pumpWidget(
      MaterialApp(home: MemorySettingsPage(client: rig.client)),
    );
    await tester.pump();
    expect(find.text('Memory'), findsWidgets);
    expect(find.byKey(const Key('memory-base-url')), findsOneWidget);
  });

  testWidgets('a refused save says why', (tester) async {
    final server = McpServerFake();
    final inherited = server.authorizedReply!;
    server.authorizedReply = (r, bytes) async {
      switch (r.uri.path.split('/').last) {
        case 'GetWorkspaceMemoryConfig':
          server.write(
            r,
            GetWorkspaceMemoryConfigResponse(
              config: WorkspaceMemoryConfig(
                baseUrl: 'https://mem0.example.com',
                enabled: true,
                credentialSet: true,
              ),
            ),
          );
        case 'PutWorkspaceMemoryConfig':
          server.error(r, 403, 'permission_denied');
        case 'ListWorkspaceMembers':
          server.write(
            r,
            ListWorkspaceMembersResponse(
              members: [WorkspaceMember(userId: 'alice', role: 'owner')],
            ),
          );
        default:
          return inherited(r, bytes);
      }
      return true;
    };
    final rig = await signedIn(tester, using: server);
    final memory = rig.client.memory!;
    await tester.runAsync(() => memory.loadConfig());
    await openPage(tester, MemorySettingsPage(client: rig.client));
    await waitFor(
      tester,
      () => memory.configState == MemoryLoad.ready && !memory.writing,
    );
    await tester.runAsync(
      () => memory.saveConfig(
        MemoryConfigDraft(base: memory.config)
          ..baseUrl = 'https://other.example.com',
      ),
    );
    await tester.pumpAndSettle();
    expect(memory.unconfirmed, isFalse, reason: 'the server did answer');
    expect(memory.writeError, isNotNull);
    expect(find.text(memory.writeError!), findsOneWidget);
  });
}
