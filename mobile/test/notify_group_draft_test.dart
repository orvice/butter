import 'package:butter_mobile/features/notify_groups/notify_group_draft.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('rejects telegram target without destination id', () {
    final d = NotifyGroupDraft.create()
      ..name = 'ops'
      ..targets.add(NotifyTargetDraft());
    expect(d.validate(), contains('Telegram Destination'));
  });

  test('preserves metadata on edit', () {
    final g = NotifyGroup(name: 'ops', enabled: true)
      ..metadata['note'] = 'keep';
    final built = NotifyGroupDraft.edit(g).build();
    expect(built.metadata['note'], 'keep');
  });

  group('bark target', () {
    NotifyGroupDraft draftWith(NotifyTargetDraft t) => NotifyGroupDraft.create()
      ..name = 'ops'
      ..targets.add(t);
    NotifyTargetDraft bark() =>
        NotifyTargetDraft(type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK)
          ..barkDestinationId = 'dest-1';

    test('requires a bark destination', () {
      final t = NotifyTargetDraft(
        type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK,
      )..barkDestinationId = '  ';
      expect(draftWith(t).validate(), contains('Bark Destination'));
    });

    test('validates optional overrides', () {
      expect(draftWith(bark()).validate(), isNull);
      expect(
        draftWith(bark()..barkLevel = 'loud').validate(),
        contains('level'),
      );
      expect(
        draftWith(bark()..barkIcon = 'icon.png').validate(),
        contains('icon'),
      );
      expect(
        draftWith(bark()..barkUrl = 'example.com/x').validate(),
        contains('click URL'),
      );
      expect(
        draftWith(
          bark()
            ..barkLevel = 'timeSensitive'
            ..barkIcon = 'https://example.com/i.png'
            ..barkUrl = 'myapp://open',
        ).validate(),
        isNull,
      );
    });

    test('round-trips through the proto without inline credentials', () {
      final t = bark()
        ..name = 'phone'
        ..barkGroup = 'ops'
        ..barkLevel = 'critical'
        ..barkSound = 'alarm'
        ..barkIcon = 'https://example.com/i.png'
        ..barkUrl = 'myapp://open';
      final proto = draftWith(t).build().targets.single;
      expect(proto.type, NotifyTargetType.NOTIFY_TARGET_TYPE_BARK);
      expect(proto.bark.destinationId, 'dest-1');
      expect(proto.bark.group, 'ops');
      expect(proto.bark.level, 'critical');
      expect(proto.bark.sound, 'alarm');
      expect(proto.bark.icon, 'https://example.com/i.png');
      expect(proto.bark.url, 'myapp://open');
      // The device key and server now live on the Destination.
      // ignore: deprecated_member_use_from_same_package
      expect(proto.bark.deviceKey, isEmpty);
      // ignore: deprecated_member_use_from_same_package
      expect(proto.bark.serverUrl, isEmpty);

      final back = NotifyTargetDraft.fromProto(proto);
      expect(back.barkDestinationId, 'dest-1');
      expect(back.barkLevel, 'critical');
      expect(back.barkUrl, 'myapp://open');
      expect(notifyTargetTypeLabel(back.type), 'Bark');
    });

    test('editing a legacy target drops its inline credentials', () {
      final group = NotifyGroup(
        name: 'ops',
        enabled: true,
        targets: [
          NotifyTarget(
            type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK,
            // ignore: deprecated_member_use_from_same_package
            bark: BarkNotifyTarget(deviceKey: 'legacy', serverUrl: 'https://x'),
          ),
        ],
      );
      final d = NotifyGroupDraft.edit(group);
      // No destination yet: the form must ask for one before saving.
      expect(d.validate(), contains('Bark Destination'));
      d.targets.single.barkDestinationId = 'dest-1';
      expect(d.validate(), isNull);
      final saved = d.build().targets.single.bark;
      // ignore: deprecated_member_use_from_same_package
      expect(saved.deviceKey, isEmpty);
      // ignore: deprecated_member_use_from_same_package
      expect(saved.serverUrl, isEmpty);
    });

    test('dirty detection covers every bark field', () {
      final group = NotifyGroup(
        name: 'ops',
        enabled: true,
        targets: [
          NotifyTarget(
            type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK,
            bark: BarkNotifyTarget(destinationId: 'dest-1'),
          ),
        ],
      );
      final edits = <String, void Function(NotifyTargetDraft)>{
        'destinationId': (t) => t.barkDestinationId = 'dest-2',
        'group': (t) => t.barkGroup = 'g',
        'level': (t) => t.barkLevel = 'passive',
        'sound': (t) => t.barkSound = 's',
        'icon': (t) => t.barkIcon = 'https://x.test/i.png',
        'url': (t) => t.barkUrl = 'app://x',
      };
      for (final e in edits.entries) {
        final d = NotifyGroupDraft.edit(group);
        expect(d.dirty, isFalse, reason: e.key);
        e.value(d.targets.single);
        expect(d.dirty, isTrue, reason: e.key);
      }
    });
  });
}
