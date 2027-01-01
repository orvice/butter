import 'package:butter_mobile/features/mcp/mcp_draft.dart';
import 'package:butter_mobile/gen/agents/v1/agent.pb.dart';
import 'package:butter_mobile/core/url_validation.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:fixnum/fixnum.dart';

MCPServer _stored({
  MCPServerAuthType type = MCPServerAuthType.MCP_SERVER_AUTH_TYPE_NONE,
}) {
  final s = MCPServer(
    id: 'srv',
    name: 'Docs',
    url: 'https://mcp.example.com/mcp',
    transport: MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
    workspaceId: 'w1',
  );
  s.metadata['owner'] = 'platform';
  s.auth = MCPServerAuth(type: type);
  return s;
}

void main() {
  group('create', () {
    test('a minimal server needs an ID, a name and an absolute URL', () {
      final d = McpDraft.create();
      expect(d.firstError(), isNotNull);
      d.id = 'docs';
      d.name = 'Docs';
      expect(d.firstError(), contains('URL'));
      d.url = 'mcp.example.com';
      expect(d.firstError(), contains('absolute'));
      d.url = 'https://mcp.example.com/mcp';
      expect(d.firstError(), isNull);
      final s = d.build();
      expect(s.id, 'docs');
      expect(
        s.transport,
        MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
      );
      expect(s.auth.type, MCPServerAuthType.MCP_SERVER_AUTH_TYPE_NONE);
      expect(s.headers, isEmpty);
    });

    test('a new ID fits the address of the MCP Gateway and is trimmed', () {
      final d = McpDraft.create()
        ..name = 'n'
        ..url = 'https://x.example';
      for (final bad in ['a b', 'Docs', 'a_b', 'a.b', 'é', 'a/b', 'a' * 65]) {
        d.id = bad;
        expect(d.validateId(), contains('lower-case'), reason: bad);
      }
      for (final good in ['a', 'docs-2', '-', 'a' * 64]) {
        d.id = good;
        expect(d.validateId(), isNull, reason: good);
      }
      d.id = '  ok  ';
      expect(d.validateId(), isNull);
      expect(d.build().id, 'ok');
    });

    test('a server with an ID from before that rule stays editable', () {
      final d = McpDraft.edit(_stored()..id = 'Old ID_1')..name = 'Renamed';
      expect(d.firstError(), isNull);
      expect(d.build().id, 'Old ID_1');
    });

    test('is dirty only once something is entered', () {
      final d = McpDraft.create();
      expect(d.dirty, isFalse);
      d.name = 'x';
      expect(d.dirty, isTrue);
    });

    test('timeout is whole seconds, empty meaning the default', () {
      final d = McpDraft.create()
        ..id = 'a'
        ..name = 'n'
        ..url = 'https://x.example';
      d.timeout = '-1';
      expect(d.validateTimeout(), isNotNull);
      d.timeout = '1.5';
      expect(d.validateTimeout(), isNotNull);
      d.timeout = '45';
      expect(d.build().timeoutSeconds, 45);
      d.timeout = '';
      expect(d.build().timeoutSeconds, 0);
    });

    test(
      'tool filter splits on lines, commas and spaces and drops repeats',
      () {
        final d = McpDraft.create()
          ..id = 'a'
          ..name = 'n'
          ..url = 'https://x.example'
          ..toolFilter = 'echo, search\nfetch  echo';
        expect(d.build().toolFilter, ['echo', 'search', 'fetch']);
      },
    );
  });

  group('static headers', () {
    McpDraft draft() => McpDraft.create()
      ..id = 'a'
      ..name = 'n'
      ..url = 'https://x.example'
      ..authKind = McpAuthKind.staticHeaders;

    test('need at least one valid, unique header', () {
      final d = draft();
      expect(d.firstError(), contains('header'));
      d.headers.add(McpHeaderRow.added(key: 'Authorization', replacement: ''));
      expect(d.firstError(), contains('value'));
      d.headers.single.replacement = 'Bearer abc';
      expect(d.firstError(), isNull);
      d.headers.add(McpHeaderRow.added(key: 'authorization', replacement: 'x'));
      expect(d.firstError(), contains('twice'));
      d.headers.last.key = 'Bad Name';
      expect(d.firstError(), contains('valid header name'));
      d.headers.last.key = 'X-Api';
      d.headers.last.replacement = 'a\r\nInjected: 1';
      expect(d.firstError(), contains('line breaks'));
    });

    test('are sent as the map, trimmed of key padding', () {
      final d = draft();
      d.headers.add(McpHeaderRow.added(key: ' X-Key ', replacement: 'v'));
      final s = d.build();
      expect(
        s.auth.type,
        MCPServerAuthType.MCP_SERVER_AUTH_TYPE_STATIC_HEADERS,
      );
      expect(s.headers, {'X-Key': 'v'});
    });

    test('keep, replace and remove a stored header', () {
      final stored =
          _stored(type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_STATIC_HEADERS)
            ..headers['Authorization'] = '***'
            ..headers['X-Keep'] = '***'
            ..headers['X-Drop'] = '***';
      final d = McpDraft.edit(stored);
      expect(d.authKind, McpAuthKind.staticHeaders);
      final byKey = {for (final h in d.headers) h.key: h};
      byKey['Authorization']!.replacement = 'Bearer new';
      byKey['X-Drop']!.removed = true;
      expect(d.firstError(), isNull);
      final save = d.buildSave();
      expect(save.server.headers, {'Authorization': 'Bearer new'});
      expect(save.keepHeaderKeys, ['X-Keep']);
    });

    test('an unchanged edit keeps every stored value and is not dirty', () {
      final stored = _stored(
        type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_STATIC_HEADERS,
      )..headers['Authorization'] = '***';
      final d = McpDraft.edit(stored);
      expect(d.dirty, isFalse);
      final save = d.buildSave();
      expect(save.keepHeaderKeys, ['Authorization']);
      expect(save.server, stored.deepCopy()..headers.clear());
    });

    test('cleartext transport with credentials is flagged', () {
      final d = draft()..url = 'http://x.example';
      expect(d.sendsCredentialsInClear, isTrue);
      d.url = 'https://x.example';
      expect(d.sendsCredentialsInClear, isFalse);
    });
  });

  group('OAuth 2.0', () {
    MCPServer oauthStored() {
      final s = _stored(type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2);
      s.auth.ensureOauth2()
        ..clientId = 'cid'
        ..clientSecret = '***'
        ..scopes.addAll(['read', 'write'])
        ..tokenUrl = 'https://as.example/token';
      return s;
    }

    test('dynamic registration sends no client', () {
      final d = McpDraft.edit(oauthStored())..dynamicRegistration = true;
      final o = d.build().auth.oauth2;
      expect(o.clientId, '');
      expect(o.clientSecret, '');
      expect(o.scopes, ['read', 'write']);
    });

    test(
      'the client secret is kept, replaced or cleared, never blanked by accident',
      () {
        final d = McpDraft.edit(oauthStored());
        expect(d.dynamicRegistration, isFalse);
        expect(d.hasStoredSecret, isTrue);
        expect(d.buildSave().keepClientSecret, isTrue);
        expect(d.build().auth.oauth2.clientSecret, '');
        d.secretEdit = SecretEdit.replace;
        expect(d.validateSecret(), isNotNull);
        d.newSecret = 'fresh';
        expect(d.validateSecret(), isNull);
        expect(d.buildSave().keepClientSecret, isFalse);
        expect(d.build().auth.oauth2.clientSecret, 'fresh');
        d.secretEdit = SecretEdit.clear;
        expect(d.buildSave().keepClientSecret, isFalse);
        expect(d.build().auth.oauth2.clientSecret, '');
        expect(d.build().auth.oauth2.clientId, 'cid');
      },
    );

    test('a preconfigured client needs its ID', () {
      final d = McpDraft.create()
        ..id = 'a'
        ..name = 'n'
        ..url = 'https://x.example'
        ..authKind = McpAuthKind.oauth2
        ..dynamicRegistration = false;
      expect(d.firstError(), contains('client ID'));
      d.clientId = 'cid';
      expect(d.firstError(), isNull);
    });

    test('the endpoint overrides must be absolute http(s) URLs', () {
      final d = McpDraft.edit(oauthStored())
        ..secretEdit = SecretEdit.clear
        ..tokenUrl = 'ftp://as';
      expect(d.firstError(), contains('http'));
      d.tokenUrl = '';
      expect(d.firstError(), isNull);
      expect(d.build().auth.oauth2.tokenUrl, '');
    });

    test('switching away from OAuth drops its settings', () {
      final d = McpDraft.edit(oauthStored())..authKind = McpAuthKind.none;
      final s = d.build();
      expect(s.auth.type, MCPServerAuthType.MCP_SERVER_AUTH_TYPE_NONE);
      expect(s.auth.hasOauth2(), isFalse);
    });
  });

  group('preservation', () {
    test('unknown fields, metadata and the workspace survive an edit', () {
      final stored = _stored();
      stored.unknownFields.mergeVarintField(99, Int64(7));
      stored.auth.unknownFields.mergeVarintField(98, Int64(8));
      final d = McpDraft.edit(stored)..name = 'Renamed';
      final s = d.build();
      expect(s.name, 'Renamed');
      expect(s.metadata['owner'], 'platform');
      expect(s.workspaceId, 'w1');
      expect(s.id, 'srv');
      expect(s.unknownFields.getField(99)?.varints.single.toInt(), 7);
      expect(s.auth.unknownFields.getField(98)?.varints.single.toInt(), 8);
    });

    test('the log retention of the MCP Gateway is left to the server', () {
      for (final days in [0, 90]) {
        final d = McpDraft.edit(_stored()..gatewayLogRetentionDays = days)
          ..name = 'Renamed';
        expect(d.build().hasGatewayLogRetentionDays(), isFalse);
      }
    });

    test('the ID of a stored server cannot be changed', () {
      final d = McpDraft.edit(_stored())..id = 'other';
      expect(d.build().id, 'srv');
    });
  });

  group('headers under every sign-in', () {
    MCPServer withHeaders(MCPServerAuthType type) => _stored(type: type)
      ..headers['Authorization'] = '***'
      ..headers['X-Team'] = '***';

    for (final type in [
      MCPServerAuthType.MCP_SERVER_AUTH_TYPE_NONE,
      MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2,
    ]) {
      test('a name-only edit keeps the headers of a $type server', () {
        final stored = withHeaders(type);
        if (type == MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2) {
          stored.auth.ensureOauth2().clientId = 'cid';
        }
        final d = McpDraft.edit(stored)..name = 'Renamed';
        expect(d.firstError(), isNull);
        final save = d.buildSave();
        expect(save.server.name, 'Renamed');
        expect(save.server.headers, isEmpty);
        expect(save.keepHeaderKeys, ['Authorization', 'X-Team']);
        expect(save.server.auth.type, type);
      });
    }

    test('only an explicit removal drops a header, and a new one is added', () {
      final d = McpDraft.edit(
        withHeaders(MCPServerAuthType.MCP_SERVER_AUTH_TYPE_NONE),
      );
      final byKey = {for (final h in d.headers) h.key: h};
      byKey['X-Team']!.removed = true;
      d.headers.add(McpHeaderRow.added(key: 'X-New', replacement: 'n'));
      expect(d.firstError(), isNull);
      expect(d.buildSave().keepHeaderKeys, ['Authorization']);
      expect(d.build().headers, {'X-New': 'n'});
    });

    test('they are validated even when the sign-in is not Headers', () {
      final d = McpDraft.edit(_stored())
        ..headers.add(McpHeaderRow.added(key: 'Bad Name', replacement: 'v'));
      expect(d.firstError(), contains('valid header name'));
      d.headers.last.key = 'X-Ok';
      d.headers.last.replacement = '';
      expect(d.firstError(), contains('value'));
    });

    test('switching sign-in no longer discards headers', () {
      final d = McpDraft.edit(
        withHeaders(MCPServerAuthType.MCP_SERVER_AUTH_TYPE_STATIC_HEADERS),
      )..authKind = McpAuthKind.none;
      expect(d.buildSave().keepHeaderKeys, hasLength(2));
      expect(d.discards(), isEmpty);
    });

    test('an unspecified type that behaves like another stays as stored', () {
      final stored = withHeaders(
        MCPServerAuthType.MCP_SERVER_AUTH_TYPE_UNSPECIFIED,
      );
      final d = McpDraft.edit(stored)..name = 'Renamed';
      expect(d.authKind, McpAuthKind.staticHeaders);
      expect(
        d.build().auth.type,
        MCPServerAuthType.MCP_SERVER_AUTH_TYPE_UNSPECIFIED,
      );
    });
  });

  group('stored credentials are kept by name', () {
    MCPServer hidden({bool oauth = true}) {
      final s = _stored(
        type: oauth
            ? MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2
            : MCPServerAuthType.MCP_SERVER_AUTH_TYPE_STATIC_HEADERS,
      );
      s.headers['Authorization'] = '***';
      s.headers['X-Team'] = '***';
      if (oauth) {
        s.ensureAuth().ensureOauth2()
          ..clientId = 'cid'
          ..clientSecret = '***'
          ..tokenUrl = 'https://as.example/token';
      }
      return s;
    }

    test('an installed preset is recognised by its marker', () {
      expect(isInstalledPreset(_stored()), isFalse);
      expect(
        isInstalledPreset(_stored()..metadata[mcpPresetMetadataKey] = 'p'),
        isTrue,
      );
    });

    test('an older server hides the secret of a preset as empty: it is still '
        'kept, where an ordinary server has none', () {
      final plain = hidden()..headers.clear();
      plain.auth.oauth2.clearClientSecret();
      expect(McpDraft.edit(plain).hasStoredSecret, isFalse);
      expect(McpDraft.edit(plain).needsKeep, isFalse);

      final preset = plain.deepCopy()..metadata[mcpPresetMetadataKey] = 'p';
      final d = McpDraft.edit(preset)..name = 'Renamed';
      expect(d.hasStoredSecret, isTrue);
      expect(d.mayHaveSecret, isTrue);
      expect(d.buildSave().keepClientSecret, isTrue);

      preset.auth.oauth2.clientSecret = '***';
      expect(McpDraft.edit(preset).hasStoredSecret, isTrue);
      expect(McpDraft.edit(preset).mayHaveSecret, isFalse);
    });

    test('a name-only edit sends no mask and names every kept credential', () {
      final d = McpDraft.edit(hidden())..name = 'Renamed';
      expect(d.firstError(), isNull);
      final save = d.buildSave();
      expect(save.server.name, 'Renamed');
      expect(save.server.headers, isEmpty);
      expect(save.keepHeaderKeys, unorderedEquals(['Authorization', 'X-Team']));
      expect(save.keepClientSecret, isTrue);
      expect(save.server.auth.oauth2.clientSecret, '');
      expect(save.server.toString(), isNot(contains('***')));
      expect(d.discards(), isEmpty);
    });

    test('a mask is never sent, whatever the edit', () {
      // A sign-in other than OAuth cannot keep a client secret that is stored
      // beside it, so saving says that it goes.
      final unused = hidden()
        ..auth.type = MCPServerAuthType.MCP_SERVER_AUTH_TYPE_NONE;
      final d = McpDraft.edit(unused)..name = 'Renamed';
      expect(d.discards().single, contains('client secret'));
      for (final draft in [
        d,
        McpDraft.edit(hidden())..authKind = McpAuthKind.none,
        McpDraft.edit(hidden())..authKind = McpAuthKind.staticHeaders,
        McpDraft.edit(hidden())..dynamicRegistration = true,
        McpDraft.edit(hidden())..secretEdit = SecretEdit.clear,
      ]) {
        expect(draft.build().toString(), isNot(contains('***')));
        // The server would refuse to keep a secret that nothing uses.
        expect(draft.buildSave().keepClientSecret, isFalse);
      }
    });

    test('a header is kept under its exact stored name', () {
      final d = McpDraft.edit(_stored()..headers[' X-Team'] = '***');
      expect(d.firstError(), isNull);
      expect(d.buildSave().keepHeaderKeys, [' X-Team']);
    });

    test('a mask that is typed is refused', () {
      final header = McpDraft.edit(hidden());
      header.headers.first.replacement = ' *** ';
      expect(header.firstError(), contains('not shown'));
      final secret = McpDraft.edit(hidden())
        ..secretEdit = SecretEdit.replace
        ..newSecret = '***';
      expect(secret.firstError(), contains('not shown'));
    });

    test('needsKeep always agrees with the keep fields of the save', () {
      void agrees(McpDraft d) =>
          expect(d.needsKeep, d.buildSave().keepsCredentials);
      agrees(McpDraft.edit(hidden()));
      agrees(McpDraft.edit(hidden(oauth: false)));
      agrees(McpDraft.edit(hidden())..authKind = McpAuthKind.none);
      agrees(McpDraft.edit(hidden())..dynamicRegistration = true);
      final replaced = McpDraft.edit(hidden())
        ..secretEdit = SecretEdit.replace
        ..newSecret = 'x';
      for (final h in replaced.headers) {
        h.removed = true;
      }
      agrees(replaced);
      expect(replaced.needsKeep, isFalse);
      agrees(McpDraft.edit(_stored()));
      final secretOnly = McpDraft.edit(hidden()..headers.clear());
      agrees(secretOnly);
      expect(secretOnly.needsKeep, isTrue);
      expect(McpDraft.create().needsKeep, isFalse);
    });

    test('a replaced header is sent as a value, a removed one is omitted', () {
      final d = McpDraft.edit(hidden());
      final byKey = {for (final h in d.headers) h.key: h};
      byKey['Authorization']!.replacement = 'Bearer fresh';
      byKey['X-Team']!.removed = true;
      final save = d.buildSave();
      expect(save.server.headers, {'Authorization': 'Bearer fresh'});
      expect(save.keepHeaderKeys, isEmpty);
      expect(d.discards(), [contains('"X-Team"')]);
    });

    test('a replaced or cleared client secret is explicit', () {
      final d = McpDraft.edit(hidden());
      expect(d.hasStoredSecret, isTrue);
      d.secretEdit = SecretEdit.replace;
      d.newSecret = 'fresh';
      var save = d.buildSave();
      expect(save.keepClientSecret, isFalse);
      expect(save.server.auth.oauth2.clientSecret, 'fresh');
      d.secretEdit = SecretEdit.clear;
      save = d.buildSave();
      expect(save.keepClientSecret, isFalse);
      expect(save.server.auth.oauth2.clientSecret, '');
      expect(d.discards(), [contains('client secret')]);
    });

    test('changing the client ID cannot keep the hidden secret', () {
      final d = McpDraft.edit(hidden())..clientId = 'other';
      expect(d.validateSecret(), contains('belongs to its client ID'));
      expect(d.firstError(), isNotNull);
      d.secretEdit = SecretEdit.replace;
      d.newSecret = 'new';
      expect(d.firstError(), isNull);
    });

    test('name, filter, timeout and endpoints edit with credentials kept', () {
      final d = McpDraft.edit(hidden(oauth: false))
        ..name = 'Renamed'
        ..url = 'https://MCP.example.com:443/v2/mcp'
        ..toolFilter = 'echo'
        ..timeout = '30';
      expect(d.firstError(), isNull, reason: 'it is the same address');
      final save = d.buildSave();
      expect(save.server.url, 'https://MCP.example.com:443/v2/mcp');
      expect(save.server.toolFilter, ['echo']);
      expect(save.server.timeoutSeconds, 30);
      expect(save.keepHeaderKeys, hasLength(2));
      expect(save.keepClientSecret, isFalse);
    });

    test('another address needs every credential again', () {
      for (final (from, to, kept) in [
        ('https://a.example/mcp', 'https://b.example/mcp', false),
        ('https://a.example/mcp', 'https://a.example:8443/mcp', false),
        ('https://a.example/mcp', 'http://a.example/mcp', false),
        ('http://a.example/mcp', 'https://a.example/mcp', true),
        ('http://a.example:81/mcp', 'https://a.example:81/mcp', true),
        ('http://a.example:81/mcp', 'https://a.example/mcp', false),
      ]) {
        final d = McpDraft.edit(hidden()..url = from)..url = to;
        final reason = '$from to $to';
        if (kept) {
          expect(d.firstError(), isNull, reason: reason);
          continue;
        }
        expect(d.firstError(), contains('"Authorization"'), reason: reason);
        expect(d.validateSecret(), contains('enter it again'), reason: reason);
        for (final h in d.headers) {
          h.replacement = 'again';
        }
        d
          ..secretEdit = SecretEdit.replace
          ..newSecret = 'again';
        expect(d.firstError(), isNull, reason: reason);
      }
    });

    test('a URL that is not valid yet asks for no credential', () {
      for (final url in ['', 'ftp://b.example', 'https://']) {
        final d = McpDraft.edit(hidden())..url = url;
        expect(d.firstError(), contains('URL'), reason: url);
        expect(d.headers.map(d.validateHeaderValue), everyElement(isNull));
        expect(d.validateSecret(), isNull, reason: url);
      }
    });

    test('another OAuth endpoint needs the client secret again', () {
      for (final change in <void Function(McpDraft)>[
        (d) => d.tokenUrl = 'https://other.example/token',
        (d) => d.tokenUrl = '',
        (d) => d.authorizationUrl = 'https://other.example/authorize',
        (d) => d.authorizationServerUrl = 'https://other.example',
        (d) => d.resourceMetadataUrl = 'https://other.example/meta',
      ]) {
        final d = McpDraft.edit(hidden());
        change(d);
        expect(d.firstError(), contains('OAuth addresses'));
        d.secretEdit = SecretEdit.clear;
        expect(d.firstError(), isNull, reason: 'the headers are not affected');
      }
      // The scopes and the resource do not say where the secret goes.
      final d = McpDraft.edit(hidden())
        ..scopes = 'read'
        ..resource = 'https://other.example/mcp';
      expect(d.firstError(), isNull);
    });

    test(
      'dropping OAuth or its registered client discards the hidden client',
      () {
        final off = McpDraft.edit(hidden())..authKind = McpAuthKind.none;
        expect(off.discards().single, contains('client ID'));
        final dynamicRegistration = McpDraft.edit(hidden())
          ..dynamicRegistration = true;
        expect(dynamicRegistration.discards().single, contains('client ID'));
        expect(dynamicRegistration.buildSave().keepClientSecret, isFalse);
      },
    );
  });

  group('credential-destructive changes name their target', () {
    test('only discarding edits ask; ordinary ones do not', () {
      final stored = _stored(
        type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2,
      )..headers['X-Key'] = '***';
      stored.auth.ensureOauth2()
        ..clientId = 'cid'
        ..clientSecret = '***';

      expect((McpDraft.edit(stored)..name = 'n').discards(), isEmpty);
      expect(
        (McpDraft.edit(stored)
              ..secretEdit = SecretEdit.replace
              ..newSecret = 'rotated')
            .discards(),
        isEmpty,
        reason: 'rotating a secret is not discarding it',
      );

      final removeHeader = McpDraft.edit(stored)..headers.single.removed = true;
      expect(removeHeader.discards().single, contains('"X-Key"'));

      final clear = McpDraft.edit(stored)..secretEdit = SecretEdit.clear;
      expect(clear.discards().single, contains('client secret'));

      final off = McpDraft.edit(stored)..authKind = McpAuthKind.staticHeaders;
      expect(off.discards().single, contains('client ID and client secret'));
    });

    test('a created server never asks', () {
      expect(McpDraft.create().discards(), isEmpty);
    });

    test('typed secrets are forgotten once submitted, replacements remain', () {
      final stored = _stored(
        type: MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2,
      )..headers['X-Key'] = '***';
      stored.auth.ensureOauth2()
        ..clientId = 'cid'
        ..clientSecret = '***';
      final d = McpDraft.edit(stored)
        ..secretEdit = SecretEdit.replace
        ..newSecret = 'typed-secret'
        ..headers.single.replacement = 'typed-header'
        ..headers.add(
          McpHeaderRow.added(key: 'X-New', replacement: 'typed-new'),
        );
      d.clearTypedSecrets();
      expect(d.newSecret, '');
      expect(d.headers.map((h) => h.replacement), ['', '']);
      expect(d.secretEdit, SecretEdit.replace);
      expect(d.firstError(), isNotNull, reason: 'it must be typed again');
    });
  });

  test('validateHttpUrl', () {
    expect(validateHttpUrl('', required: false), isNull);
    expect(validateHttpUrl('', required: true), isNotNull);
    expect(validateHttpUrl('ftp://a', required: true), isNotNull);
    expect(validateHttpUrl('https://', required: true), isNotNull);
    expect(validateHttpUrl('http://localhost:8080/x', required: true), isNull);
  });
}
