import 'package:butter_mobile/core/config_resource_controller.dart';
import 'package:butter_mobile/features/notify_groups/notify_group_draft.dart';
import 'package:butter_mobile/features/notify_groups/notify_group_pages.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/config_rig.dart';

void main() {
  testWidgets('bark target editor edits every bark field', (tester) async {
    final rig = await signedIn(tester);
    final draft = NotifyGroupDraft.create()
      ..name = 'ops'
      ..targets.add(
        NotifyTargetDraft(type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK),
      );

    await openPage(
      tester,
      NotifyGroupFormPage(client: rig.client, draft: draft),
    );
    // The page loads the Telegram Destinations; let that settle so no request
    // is still on the wire at teardown.
    await waitFor(
      tester,
      () => rig.client.notifyGroups!.referenceState != ConfigLoad.loading,
    );

    for (final label in [
      'Bark device key',
      'Bark server URL (optional)',
      'Group (optional)',
      'Level',
      'Sound (optional)',
      'Icon URL (optional)',
      'Click URL (optional)',
    ]) {
      expect(find.text(label), findsOneWidget, reason: label);
    }

    final target = draft.targets.single;
    await tester.enterText(
      find.widgetWithText(TextField, 'Bark device key'),
      'k1',
    );
    await tester.enterText(
      find.widgetWithText(TextField, 'Bark server URL (optional)'),
      'https://example.com/bark',
    );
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

    expect(target.barkDeviceKey, 'k1');
    expect(target.barkServerUrl, 'https://example.com/bark');
    expect(target.barkGroup, 'ops');
    expect(target.barkSound, 'minuet');
    expect(target.barkIcon, 'https://example.com/i.png');
    expect(target.barkUrl, 'myapp://open');

    // The device key is a credential: the field is obscured.
    final key = tester.widget<TextField>(
      find.widgetWithText(TextField, 'Bark device key'),
    );
    expect(key.obscureText, isTrue);

    await tester.ensureVisible(find.text('Default'));
    await tester.tap(find.text('Default'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('timeSensitive').last);
    await tester.pumpAndSettle();
    expect(target.barkLevel, 'timeSensitive');
    expect(draft.validate(), isNull);
  });
}
