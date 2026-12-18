import 'package:butter_mobile/core/config_resource_controller.dart';
import 'package:butter_mobile/features/notify_groups/notify_group_draft.dart';
import 'package:butter_mobile/features/notify_groups/notify_group_pages.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:butter_mobile/gen/agents/v1/bark.pb.dart';
import 'package:butter_mobile/gen/agents/v1/telegram.pb.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/config_rig.dart';
import 'support/mcp_server.dart';

/// The rig's server plus the one read this page needs: the workspace's Bark
/// Destinations. Their real semantics (encryption, reference guard, workspace
/// isolation) are proven against the production Go handlers in the contract
/// test.
McpServerFake serverWithBarkDestinations(List<BarkDestination> destinations) {
  final server = McpServerFake();
  final inherited = server.authorizedReply!;
  server.authorizedReply = (r, bytes) async {
    if (r.uri.path.endsWith('/ListTelegramDestinations')) {
      server.write(r, ListTelegramDestinationsResponse());
      return true;
    }
    if (r.uri.path.endsWith('/ListBarkDestinations')) {
      server.write(r, ListBarkDestinationsResponse(destinations: destinations));
      return true;
    }
    return inherited(r, bytes);
  };
  return server;
}

void main() {
  testWidgets('bark target editor picks a destination and edits overrides', (
    tester,
  ) async {
    final rig = await signedIn(
      tester,
      using: serverWithBarkDestinations([
        BarkDestination(
          id: 'dest-1',
          key: 'phone',
          name: 'My phone',
          outboundEnabled: true,
        ),
        BarkDestination(id: 'dest-2', key: 'old', outboundEnabled: false),
      ]),
    );
    final draft = NotifyGroupDraft.create()
      ..name = 'ops'
      ..targets.add(
        NotifyTargetDraft(type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK),
      );

    await openPage(
      tester,
      NotifyGroupFormPage(client: rig.client, draft: draft),
    );
    // The page loads the reference lists; let that settle so no request is
    // still on the wire at teardown.
    await waitFor(
      tester,
      () => rig.client.notifyGroups!.referenceState != ConfigLoad.loading,
    );

    // The device key and server now live on the Destination, never on the
    // Notify Group form.
    expect(find.text('Bark device key'), findsNothing);
    expect(find.text('Bark server URL (optional)'), findsNothing);
    for (final label in [
      'Bark Destination',
      'Group (optional)',
      'Level',
      'Sound (optional)',
      'Icon URL (optional)',
      'Click URL (optional)',
    ]) {
      expect(find.text(label), findsOneWidget, reason: label);
    }

    // The Destinations arrived after the first frame; the dropdown filled in.
    expect(rig.client.notifyGroups!.barkDestinations, hasLength(2));
    final target = draft.targets.single;
    expect(draft.validate(), contains('Bark Destination'));
    await tester.tap(find.text('Bark Destination'));
    await tester.pumpAndSettle();
    expect(find.text('My phone'), findsOneWidget);
    expect(find.text('old (disabled)'), findsOneWidget);
    await tester.tap(find.text('My phone').last);
    await tester.pumpAndSettle();
    expect(target.barkDestinationId, 'dest-1');

    await tester.enterText(
      find.widgetWithText(TextField, 'Group (optional)'),
      'ops',
    );
    await tester.enterText(
      find.widgetWithText(TextField, 'Sound (optional)'),
      'minuet',
    );
    await tester.enterText(
      find.widgetWithText(TextField, 'Icon URL (optional)'),
      'https://example.com/i.png',
    );
    await tester.enterText(
      find.widgetWithText(TextField, 'Click URL (optional)'),
      'myapp://open',
    );
    await tester.pump();

    expect(target.barkGroup, 'ops');
    expect(target.barkSound, 'minuet');
    expect(target.barkIcon, 'https://example.com/i.png');
    expect(target.barkUrl, 'myapp://open');

    await tester.ensureVisible(find.text('Default'));
    await tester.tap(find.text('Default'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('timeSensitive').last);
    await tester.pumpAndSettle();
    expect(target.barkLevel, 'timeSensitive');
    expect(draft.validate(), isNull);
  });

  testWidgets('a bound destination missing from the list stays visible', (
    tester,
  ) async {
    final rig = await signedIn(tester);
    final draft = NotifyGroupDraft.create()
      ..name = 'ops'
      ..targets.add(
        NotifyTargetDraft(type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK)
          ..barkDestinationId = 'gone-1',
      );
    await openPage(
      tester,
      NotifyGroupFormPage(client: rig.client, draft: draft),
    );
    await waitFor(
      tester,
      () => rig.client.notifyGroups!.referenceState != ConfigLoad.loading,
    );
    expect(find.text('Unknown (gone-1)'), findsOneWidget);
  });
}
