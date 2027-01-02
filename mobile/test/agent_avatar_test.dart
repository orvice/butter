import 'dart:convert';
import 'dart:io';

import 'package:butter_mobile/features/chat/agent_avatar.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

final _png = base64Decode(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==',
);

Agent _agent(Map<String, String> metadata) =>
    Agent(agentId: 'a', name: 'helper', metadata: metadata.entries);

/// A host of icons that is not the Butter server, and what it was asked.
Future<({String url, List<HttpHeaders> asked})> _iconHost(
  WidgetTester tester,
) async {
  final oldHttp = HttpOverrides.current;
  HttpOverrides.global = null;
  addTearDown(() => HttpOverrides.global = oldHttp);
  final asked = <HttpHeaders>[];
  final host = (await tester.runAsync(
    () => HttpServer.bind(InternetAddress.loopbackIPv4, 0),
  ))!;
  addTearDown(() => host.close(force: true));
  host.listen((request) async {
    asked.add(request.headers);
    if (request.uri.path == '/icon.png') {
      request.response.headers.contentType = ContentType('image', 'png');
      request.response.add(_png);
    } else {
      request.response.statusCode = 404;
    }
    await request.response.close();
  });
  return (url: 'http://127.0.0.1:${host.port}', asked: asked);
}

Future<void> _settle(WidgetTester tester, bool Function() done) async {
  for (var i = 0; i < 300 && !done(); i++) {
    await tester.runAsync(
      () => Future<void>.delayed(const Duration(milliseconds: 10)),
    );
    await tester.pump();
  }
  expect(done(), isTrue, reason: 'never settled');
}

/// Lets the timers of the sockets run out, which started in fake time.
Future<void> _runOut(WidgetTester tester) =>
    tester.pump(const Duration(minutes: 2));

Widget _app(Uri? icon) => MaterialApp(
  home: Scaffold(
    body: AgentAvatar(name: 'helper', icon: icon),
  ),
);

bool _drawn(WidgetTester tester) => tester
    .widgetList<RawImage>(find.byType(RawImage))
    .any((image) => image.image != null);

void main() {
  test('the icon comes from the keys the dashboard reads', () {
    expect(agentIconUri(null), isNull);
    expect(agentIconUri(_agent({})), isNull);
    expect(
      agentIconUri(
        _agent({
          'icon_url': 'https://cdn.test/i.png',
          'avatar_url': 'https://cdn.test/a.png',
        }),
      ),
      Uri.parse('https://cdn.test/i.png'),
    );
    expect(
      agentIconUri(
        _agent({'icon_url': ' ', 'avatar_url': 'https://cdn.test/a.png'}),
      ),
      Uri.parse('https://cdn.test/a.png'),
    );
  });

  test('only an absolute web address without credentials is an icon', () {
    for (final value in [
      '/static/i.png',
      'i.png',
      'https:///i.png',
      'https://user:secret@cdn.test/i.png',
      'file:///etc/hosts',
      'data:image/png;base64,AA==',
      'javascript:alert(1)',
      'https://[broken',
    ]) {
      expect(agentIconUri(_agent({'icon_url': value})), isNull, reason: value);
    }
  });

  testWidgets(
    'the initial shows until the icon is there, without credentials',
    (tester) async {
      final host = await _iconHost(tester);
      await tester.pumpWidget(_app(Uri.parse('${host.url}/icon.png')));
      expect(find.text('H'), findsOneWidget);

      await _settle(tester, () => _drawn(tester));
      expect(find.text('H'), findsNothing);
      final headers = host.asked.single;
      expect(headers.value('authorization'), isNull);
      expect(headers.value('x-workspace-id'), isNull);
      expect(headers.value('cookie'), isNull);
      await _runOut(tester);
    },
  );

  testWidgets('the initial stays when the icon cannot be loaded', (
    tester,
  ) async {
    final host = await _iconHost(tester);
    await tester.pumpWidget(_app(Uri.parse('${host.url}/gone.png')));
    await _settle(tester, () => host.asked.isNotEmpty);
    for (var i = 0; i < 10; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 10)),
      );
      await tester.pump();
    }
    expect(find.text('H'), findsOneWidget);
    expect(_drawn(tester), isFalse);
    expect(tester.takeException(), isNull);
    await _runOut(tester);
  });

  testWidgets('without an icon or a name there is still something to see', (
    tester,
  ) async {
    await tester.pumpWidget(_app(null));
    expect(find.text('H'), findsOneWidget);
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(body: AgentAvatar(name: ' ')),
      ),
    );
    expect(find.text('?'), findsOneWidget);
  });
}
