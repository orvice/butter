import 'package:butter_mobile/core/butter_api.dart';
import 'package:butter_mobile/core/server_address.dart';
import 'package:butter_mobile/features/notify_groups/notify_group_controller.dart';
import 'package:butter_mobile/features/notify_groups/notify_group_draft.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:butter_mobile/gen/agents/v1/bark.pb.dart';
import 'package:flutter_test/flutter_test.dart';

const workspace = 'automation';

void main() {
  const server = String.fromEnvironment('BUTTER_TEST_SERVER');
  group(
    'Notify Group production contract',
    skip: server.isEmpty ? 'Run tool/contract.sh.' : false,
    () {
      final base = server;
      late ButterApi api;
      late String token;

      setUp(() async {
        api = ButterApi(ServerAddress.parse(base, allowHttp: true));
        addTearDown(api.close);
        token = (await api.login(
          'mobile-test',
          'contract-test-password',
        )).token;
      });

      test('lists seeded group and creates discord target', () async {
        final c = NotifyGroupController(
          newApi: () => ButterApi(ServerAddress.parse(base, allowHttp: true)),
          token: token,
          workspaceId: workspace,
          onUnauthenticated: () {},
        );
        addTearDown(c.dispose);
        await c.load();
        expect(c.items.any((g) => g.name == 'alerts'), isTrue);

        final name = 'contract-ng-${DateTime.now().millisecondsSinceEpoch}';
        final draft = NotifyGroupDraft.create()
          ..name = name
          ..targets.add(
            NotifyTargetDraft(
              type: NotifyTargetType.NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK,
            )..discordWebhookUrl = 'https://discord.test/hook',
          );
        expect(await c.create(draft.build()), isTrue, reason: c.writeError);
        expect(await c.delete(name), isTrue);
      });

      test('creates and reads back a bark target', () async {
        final c = NotifyGroupController(
          newApi: () => ButterApi(ServerAddress.parse(base, allowHttp: true)),
          token: token,
          workspaceId: workspace,
          onUnauthenticated: () {},
        );
        addTearDown(c.dispose);
        final name = 'contract-bark-${DateTime.now().millisecondsSinceEpoch}';
        final draft = NotifyGroupDraft.create()
          ..name = name
          ..targets.add(
            NotifyTargetDraft(type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK)
              ..barkDestinationId = 'contract-bark-destination'
              ..barkLevel = 'timeSensitive'
              ..barkUrl = 'myapp://open',
          );
        expect(await c.create(draft.build()), isTrue, reason: c.writeError);
        final saved = c.items.firstWhere((g) => g.name == name).targets.single;
        expect(saved.type, NotifyTargetType.NOTIFY_TARGET_TYPE_BARK);
        expect(saved.bark.destinationId, 'contract-bark-destination');
        // The device key lives encrypted on the Destination and never comes
        // back on the group.
        // ignore: deprecated_member_use_from_same_package
        expect(saved.bark.deviceKey, isEmpty);
        expect(saved.bark.level, 'timeSensitive');
        expect(await c.delete(name), isTrue);
      });

      test('lists the workspace bark destinations without secrets', () async {
        final c = NotifyGroupController(
          newApi: () => ButterApi(ServerAddress.parse(base, allowHttp: true)),
          token: token,
          workspaceId: workspace,
          onUnauthenticated: () {},
        );
        addTearDown(c.dispose);
        await c.loadReferences();
        final dest = c.barkDestinations.firstWhere(
          (d) => d.id == 'contract-bark-destination',
        );
        expect(dest.outboundEnabled, isTrue);
        expect(
          dest.credentialState,
          BarkCredentialState.BARK_CREDENTIAL_STATE_SET,
        );
        expect(
          dest.toProto3Json().toString(),
          isNot(contains('contract-device-key')),
        );
      });

      test('rejects an unknown bark destination', () async {
        final c = NotifyGroupController(
          newApi: () => ButterApi(ServerAddress.parse(base, allowHttp: true)),
          token: token,
          workspaceId: workspace,
          onUnauthenticated: () {},
        );
        addTearDown(c.dispose);
        final draft = NotifyGroupDraft.create()
          ..name = 'bad-bark-dest'
          ..targets.add(
            NotifyTargetDraft(type: NotifyTargetType.NOTIFY_TARGET_TYPE_BARK)
              ..barkDestinationId = 'nope',
          );
        expect(await c.create(draft.build()), isFalse);
        expect(c.writeError, contains('Bark Destination'));
      });

      test('rejects legacy telegram bot_token on create', () async {
        final c = NotifyGroupController(
          newApi: () => ButterApi(ServerAddress.parse(base, allowHttp: true)),
          token: token,
          workspaceId: workspace,
          onUnauthenticated: () {},
        );
        addTearDown(c.dispose);
        final bad = NotifyGroup(
          name: 'bad-legacy',
          enabled: true,
          targets: [
            NotifyTarget(
              type: NotifyTargetType.NOTIFY_TARGET_TYPE_TELEGRAM,
              telegram: TelegramNotifyTarget(
                // ignore: deprecated_member_use_from_same_package
                botToken: 'secret',
              ),
            ),
          ],
        );
        expect(await c.create(bad), isFalse);
        expect(c.writeError, contains('Legacy raw Telegram'));
      });
    },
  );
}
