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
          ..barkDeviceKey = 'key';

    test('requires a device key', () {
      final t = NotifyTargetDraft(
        type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK,
      )..barkDeviceKey = '  ';
      expect(draftWith(t).validate(), contains('device key'));
    });

    test('validates optional fields', () {
      expect(draftWith(bark()).validate(), isNull);
      expect(
        draftWith(bark()..barkServerUrl = 'ftp://x.test').validate(),
        contains('server URL'),
      );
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
            ..barkServerUrl = 'https://example.com/bark'
            ..barkLevel = 'timeSensitive'
            ..barkIcon = 'https://example.com/i.png'
            ..barkUrl = 'myapp://open',
        ).validate(),
        isNull,
      );
    });

    test('round-trips through the proto', () {
      final t = bark()
        ..name = 'phone'
        ..barkServerUrl = ' https://example.com/bark '
        ..barkGroup = 'ops'
        ..barkLevel = 'critical'
        ..barkSound = 'alarm'
        ..barkIcon = 'https://example.com/i.png'
        ..barkUrl = 'myapp://open';
      final proto = draftWith(t).build().targets.single;
      expect(proto.type, NotifyTargetType.NOTIFY_TARGET_TYPE_BARK);
      expect(proto.bark.serverUrl, 'https://example.com/bark');
      expect(proto.bark.deviceKey, 'key');
      expect(proto.bark.group, 'ops');
      expect(proto.bark.level, 'critical');
      expect(proto.bark.sound, 'alarm');
      expect(proto.bark.icon, 'https://example.com/i.png');
      expect(proto.bark.url, 'myapp://open');

      final back = NotifyTargetDraft.fromProto(proto);
      expect(back.barkDeviceKey, 'key');
      expect(back.barkServerUrl, 'https://example.com/bark');
      expect(back.barkLevel, 'critical');
      expect(back.barkUrl, 'myapp://open');
      expect(notifyTargetTypeLabel(back.type), 'Bark');
    });

    test('dirty detection covers every bark field', () {
      final group = NotifyGroup(
        name: 'ops',
        enabled: true,
        targets: [
          NotifyTarget(
            type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK,
            bark: BarkNotifyTarget(deviceKey: 'key'),
          ),
        ],
      );
      final edits = <String, void Function(NotifyTargetDraft)>{
        'serverUrl': (t) => t.barkServerUrl = 'https://x.test',
        'deviceKey': (t) => t.barkDeviceKey = 'other',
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
