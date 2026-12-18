import 'package:butter_mobile/core/notify_group_errors.dart';
import 'package:connectrpc/connect.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('maps legacy telegram field rejection', () {
    final msg = notifyGroupFailureMessage(
      ConnectException(
        Code.invalidArgument,
        'notify_group.targets[0].telegram.bot_token is no longer accepted',
      ),
      NotifyGroupOperation.create,
    );
    expect(msg, contains('Legacy raw Telegram'));
  });

  test('maps legacy inline bark field rejection', () {
    for (final field in ['device_key', 'server_url']) {
      final msg = notifyGroupFailureMessage(
        ConnectException(
          Code.invalidArgument,
          'notify_group.targets[0].bark.$field is no longer accepted',
        ),
        NotifyGroupOperation.update,
      );
      expect(msg, contains('Legacy inline Bark'), reason: field);
    }
  });

  test('maps an unusable bark destination', () {
    final msg = notifyGroupFailureMessage(
      ConnectException(
        Code.invalidArgument,
        'notify_group.targets[0].bark.destination_id references an unknown bark destination',
      ),
      NotifyGroupOperation.create,
    );
    expect(msg, contains('Bark Destination'));
    expect(msg, isNot(contains('Telegram')));
  });
}
