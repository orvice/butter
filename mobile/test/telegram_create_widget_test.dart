import 'package:butter_mobile/features/telegram/telegram_pages.dart';
import 'package:butter_mobile/gen/agents/v1/telegram.pb.dart';
import 'package:butter_mobile/gen/agents/v1/workspace.pb.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/config_rig.dart';
import 'support/mcp_server.dart';

void main() {
  testWidgets('a channel is created with the token that was typed', (
    tester,
  ) async {
    final created = <CreateTelegramChannelRequest>[];
    final server = McpServerFake();
    final inherited = server.authorizedReply!;
    server.authorizedReply = (r, bytes) async {
      final method = r.uri.path.split('/').last;
      if (method == 'CreateTelegramChannel') {
        final input = CreateTelegramChannelRequest.fromBuffer(bytes);
        created.add(input);
        server.write(
          r,
          CreateTelegramChannelResponse(
            channel: input.channel.deepCopy()..id = 'ch-1',
          ),
        );
        return true;
      }
      if (method == 'GetTelegramChannel') {
        server.write(
          r,
          GetTelegramChannelResponse(
            channel: TelegramChannel(id: 'ch-1', key: 'support', name: 'Bot'),
          ),
        );
        return true;
      }
      return inherited(r, bytes);
    };
    final rig = await signedIn(tester, using: server);
    await openPage(tester, TelegramChannelCreatePage(client: rig.client));

    await tester.tap(find.text('Create channel'));
    await tester.pumpAndSettle();
    expect(find.text('Required.'), findsNWidgets(2), reason: 'key and token');

    await tester.enterText(
      find.widgetWithText(TextFormField, 'Key'),
      'support',
    );
    await tester.enterText(
      find.widgetWithText(TextFormField, 'Bot token'),
      '123:typed-token',
    );
    await tapReal(tester, find.text('Create channel'));
    await waitFor(
      tester,
      () => find.byType(TelegramChannelDetailPage).evaluate().isNotEmpty,
    );

    expect(created.single.botToken, '123:typed-token');
    expect(created.single.channel.key, 'support');
    expect(
      find.byType(TelegramChannelDetailPage),
      findsOneWidget,
      reason: 'the new channel opens',
    );
    expect(find.textContaining('typed-token'), findsNothing);
    await tester.pump(const Duration(minutes: 2)); // the requests' deadlines
  });

  testWidgets('an owner can add a channel, also when the role comes late', (
    tester,
  ) async {
    var reachable = false;
    final server = McpServerFake();
    final inherited = server.authorizedReply!;
    server.authorizedReply = (r, bytes) async {
      if (!r.uri.path.endsWith('/ListWorkspaceMembers')) {
        return inherited(r, bytes);
      }
      if (!reachable) {
        server.error(r, 503, 'unavailable');
      } else {
        server.write(
          r,
          ListWorkspaceMembersResponse(
            members: [WorkspaceMember(userId: 'alice', role: 'owner')],
          ),
        );
      }
      return true;
    };
    final rig = await signedIn(tester, using: server);
    await openPage(tester, TelegramChannelListPage(client: rig.client));
    expect(find.text('Add channel'), findsNothing);
    expect(rig.client.error, isNull, reason: 'nobody asked for the role');

    reachable = true;
    await tester.runAsync(() => rig.client.refreshAgents());
    await waitFor(tester, () => rig.client.workspaceRole != null);
    expect(find.text('Add channel'), findsOneWidget);
  });
}
