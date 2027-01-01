import '../../core/url_validation.dart';
import '../../gen/agents/v1/agent.pb.dart';

enum McpAuthKind { none, staticHeaders, oauth2 }

/// The metadata key the server stamps on a server installed from a global
/// preset.
const mcpPresetMetadataKey = 'butter.global_mcp_preset_id';

bool isInstalledPreset(MCPServer server) =>
    (server.metadata[mcpPresetMetadataKey] ?? '').isNotEmpty;

/// What the server returns in place of every stored header value and client
/// secret. It is never sent: a save names what it keeps instead
/// (`keep_header_keys`, `keep_oauth_client_secret`).
const mcpHiddenValue = '***';

const _hiddenValueTyped =
    '$mcpHiddenValue only stands for a value that is not shown. Enter the value itself.';

McpAuthKind mcpAuthKindOf(MCPServer server) {
  final type = server.hasAuth()
      ? server.auth.type
      : MCPServerAuthType.MCP_SERVER_AUTH_TYPE_UNSPECIFIED;
  switch (type) {
    case MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2:
      return McpAuthKind.oauth2;
    case MCPServerAuthType.MCP_SERVER_AUTH_TYPE_STATIC_HEADERS:
      return McpAuthKind.staticHeaders;
    case MCPServerAuthType.MCP_SERVER_AUTH_TYPE_NONE:
      return McpAuthKind.none;
    default:
      // An unspecified type keeps its old behavior: headers are sent when
      // present, otherwise nothing.
      return server.headers.isNotEmpty
          ? McpAuthKind.staticHeaders
          : McpAuthKind.none;
  }
}

/// One header of a server. The value of a stored one is not known to the App:
/// it can only be kept by name, replaced or removed.
class McpHeaderRow {
  McpHeaderRow.stored(this.key) : isStored = true;
  McpHeaderRow.added({this.key = '', this.replacement = ''}) : isStored = false;

  String key;
  final bool isStored;
  bool removed = false;

  /// A new value for a stored header, or the value of an added one.
  String? replacement;

  /// A stored header whose value is left as it is.
  bool get kept => isStored && !removed && replacement == null;
}

/// IDs of new servers, which are part of the address of the MCP Gateway.
/// Servers stored before this rule may have others.
final _newServerId = RegExp(r'^[a-z0-9-]{1,64}$');

final _headerName = RegExp(r"^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$");

List<String> splitList(String text) {
  final out = <String>[];
  for (final part in text.split(RegExp(r'[\s,]+'))) {
    final t = part.trim();
    if (t.isNotEmpty && !out.contains(t)) out.add(t);
  }
  return out;
}

/// What to send to save an edited server: the whole message plus the stored
/// credentials it keeps without having them.
class McpSave {
  const McpSave(
    this.server, {
    this.keepHeaderKeys = const [],
    this.keepClientSecret = false,
  });
  final MCPServer server;
  final List<String> keepHeaderKeys;
  final bool keepClientSecret;

  /// Whether the save depends on the server keeping stored credentials the App
  /// cannot read, which needs a server that supports it.
  bool get keepsCredentials => keepHeaderKeys.isNotEmpty || keepClientSecret;
}

/// The editable form of an MCP server. It is built from the stored message and
/// builds the complete message back: every field the form does not edit
/// (`metadata`, `workspace_id`, fields this App does not know yet) is carried
/// over from the copy it started from. Only `gateway_log_retention_days` is left
/// out, which the server then keeps.
class McpDraft {
  McpDraft.create()
    : base = null,
      transport = MCPServerTransport.MCP_SERVER_TRANSPORT_STREAMABLE_HTTP,
      authKind = McpAuthKind.none,
      headers = [],
      dynamicRegistration = true,
      secretEdit = SecretEdit.keep {
    _initial = snapshot();
  }

  McpDraft.edit(MCPServer server)
    : base = server.deepCopy(),
      id = server.id,
      name = server.name,
      url = server.url,
      transport = server.transport,
      authKind = mcpAuthKindOf(server),
      headers = [
        for (final key in server.headers.keys) McpHeaderRow.stored(key),
      ],
      toolFilter = server.toolFilter.join('\n'),
      timeout = server.timeoutSeconds > 0 ? '${server.timeoutSeconds}' : '',
      dynamicRegistration =
          !(server.hasAuth() && server.auth.oauth2.clientId.isNotEmpty),
      secretEdit = SecretEdit.keep {
    if (server.hasAuth()) {
      final o = server.auth.oauth2;
      clientId = o.clientId;
      originalClientId = o.clientId;
      scopes = o.scopes.join(' ');
      authorizationUrl = o.authorizationUrl;
      tokenUrl = o.tokenUrl;
      resourceMetadataUrl = o.resourceMetadataUrl;
      authorizationServerUrl = o.authorizationServerUrl;
      resource = o.resource;
    }
    headers.sort((a, b) => a.key.compareTo(b.key));
    _initial = snapshot();
  }

  final MCPServer? base;
  bool get isCreate => base == null;

  String id = '';
  String name = '';
  String url = '';
  MCPServerTransport transport;
  McpAuthKind authKind;
  List<McpHeaderRow> headers;
  String toolFilter = '';
  String timeout = '';

  // OAuth 2.0
  bool dynamicRegistration;
  String clientId = '';
  String originalClientId = '';
  SecretEdit secretEdit;
  String newSecret = '';
  String scopes = '';
  String authorizationUrl = '';
  String tokenUrl = '';
  String resourceMetadataUrl = '';
  String authorizationServerUrl = '';
  String resource = '';

  late final String _initial;

  /// Whether a stored client secret exists to keep, replace or clear.
  bool get hasStoredSecret =>
      (base?.auth.oauth2.clientSecret.isNotEmpty ?? false) || mayHaveSecret;

  /// Whether it is not known if there is a client secret: an older server
  /// returns that of an installed preset as empty, so there a client ID means
  /// one may exist. Keeping one that does not is harmless.
  bool get mayHaveSecret {
    final b = base;
    if (b == null || !isInstalledPreset(b)) return false;
    final o = b.auth.oauth2;
    return o.clientId.isNotEmpty && o.clientSecret.isEmpty;
  }

  /// Whether the save asks the server to keep the client secret it has.
  bool get _keepsSecret =>
      authKind == McpAuthKind.oauth2 &&
      !dynamicRegistration &&
      secretEdit == SecretEdit.keep &&
      hasStoredSecret;

  /// Whether the URL now leads to another address than the stored one. The
  /// server sends stored credentials only to the scheme, host and port they
  /// were entered for, or from http to https there, and refuses to keep them
  /// for any other. A URL that is not valid yet has an error of its own.
  bool get _movesAway {
    final b = base;
    if (b == null || validateUrl() != null) return false;
    final from = Uri.tryParse(b.url.trim()), to = Uri.tryParse(url.trim());
    if (from == null || to == null) return false;
    if (from.host != to.host) return true;
    if (from.scheme == to.scheme) return from.port != to.port;
    return !(from.scheme == 'http' &&
        to.scheme == 'https' &&
        (from.port == to.port || (from.port == 80 && to.port == 443)));
  }

  /// Whether an OAuth URL that can name another authorization server changed.
  bool get _changesOAuthEndpoint {
    final o = base?.auth.oauth2;
    return o != null &&
        (authorizationUrl.trim() != o.authorizationUrl ||
            tokenUrl.trim() != o.tokenUrl ||
            resourceMetadataUrl.trim() != o.resourceMetadataUrl ||
            authorizationServerUrl.trim() != o.authorizationServerUrl);
  }

  String snapshot() => [
    id,
    name,
    url,
    '$transport',
    '$authKind',
    for (final h in headers)
      '${h.key}=${h.removed ? '<removed>' : (h.replacement ?? '<kept>')}',
    toolFilter,
    timeout,
    '$dynamicRegistration',
    clientId,
    '$secretEdit',
    newSecret,
    scopes,
    authorizationUrl,
    tokenUrl,
    resourceMetadataUrl,
    authorizationServerUrl,
    resource,
  ].join('\u0000');

  bool get dirty => snapshot() != _initial;

  /// Whether the credentials this form sends would travel unencrypted.
  bool get sendsCredentialsInClear =>
      isCleartextUrl(url) &&
      (authKind == McpAuthKind.staticHeaders ||
          (authKind == McpAuthKind.oauth2 && !dynamicRegistration));

  // ---- Validation (the server validates again) ----

  String? validateId() {
    if (!isCreate) return null;
    final t = id.trim();
    if (t.isEmpty) return 'Enter an ID.';
    if (!_newServerId.hasMatch(t)) {
      return 'Use 1 to 64 lower-case letters, digits and hyphens.';
    }
    return null;
  }

  String? validateName() => name.trim().isEmpty ? 'Enter a name.' : null;

  String? validateUrl() => validateHttpUrl(url, required: true, what: 'a URL');

  String? validateTimeout() {
    final t = timeout.trim();
    if (t.isEmpty) return null;
    final n = int.tryParse(t);
    if (n == null || n < 0 || n > 2147483647) {
      return 'Enter whole seconds, or leave empty for the default.';
    }
    return null;
  }

  String? validateHeaderKey(McpHeaderRow row) {
    if (row.removed) return null;
    final key = row.key.trim();
    if (key.isEmpty) return 'Enter a header name.';
    if (!_headerName.hasMatch(key)) return 'Not a valid header name.';
    final same = headers.where(
      (h) => !h.removed && h.key.trim().toLowerCase() == key.toLowerCase(),
    );
    if (same.length > 1) return 'This header is listed twice.';
    return null;
  }

  String? validateHeaderValue(McpHeaderRow row) {
    if (row.removed) return null;
    if (row.kept) {
      return _movesAway
          ? 'The stored value of "${row.key}" is only for the address it was entered for. Choose Replace and enter it again, or remove the header.'
          : null;
    }
    final v = row.replacement ?? '';
    if (v.isEmpty) return 'Enter a value, or remove the header.';
    if (v.trim() == mcpHiddenValue) return _hiddenValueTyped;
    if (v.contains(RegExp(r'[\r\n\u0000]'))) {
      return 'A header value cannot contain line breaks.';
    }
    return null;
  }

  String? validateClientId() {
    if (authKind != McpAuthKind.oauth2 || dynamicRegistration) return null;
    return clientId.trim().isEmpty ? 'Enter the client ID.' : null;
  }

  String? validateSecret() {
    if (authKind != McpAuthKind.oauth2 || dynamicRegistration) return null;
    if (_keepsSecret && clientId.trim() != originalClientId) {
      return 'A client secret belongs to its client ID. Choose Replace and enter the new one, or Clear.';
    }
    if (_keepsSecret && (_movesAway || _changesOAuthEndpoint)) {
      return 'The stored client secret is only for the server and OAuth addresses it was entered for. Choose Replace and enter it again, or Clear.';
    }
    if (secretEdit == SecretEdit.replace && newSecret.isEmpty) {
      return 'Enter the new client secret, or choose Keep or Clear.';
    }
    if (secretEdit == SecretEdit.replace &&
        newSecret.trim() == mcpHiddenValue) {
      return _hiddenValueTyped;
    }
    return null;
  }

  String? validateOAuthUrl(String value) => authKind != McpAuthKind.oauth2
      ? null
      : validateHttpUrl(value, required: false);

  /// The first problem, or null when the form can be saved.
  String? firstError() {
    final problems = <String?>[
      validateId(),
      validateName(),
      validateUrl(),
      validateTimeout(),
    ];
    if (authKind == McpAuthKind.staticHeaders &&
        headers.where((h) => !h.removed).isEmpty) {
      problems.add('Add at least one header, or choose another sign-in.');
    }
    // Headers are sent with every request whatever the sign-in, so they are
    // validated whatever the sign-in.
    for (final h in headers) {
      problems
        ..add(validateHeaderKey(h))
        ..add(validateHeaderValue(h));
    }
    if (authKind == McpAuthKind.oauth2) {
      problems
        ..add(validateClientId())
        ..add(validateSecret())
        ..add(validateOAuthUrl(authorizationUrl))
        ..add(validateOAuthUrl(tokenUrl))
        ..add(validateOAuthUrl(resourceMetadataUrl))
        ..add(validateOAuthUrl(authorizationServerUrl))
        ..add(validateOAuthUrl(resource));
    }
    for (final p in problems) {
      if (p != null) return p;
    }
    return null;
  }

  /// What leaving this form would discard from what is stored, each as a
  /// sentence that names its target. Empty for harmless edits.
  List<String> discards() {
    final b = base;
    if (b == null) return const [];
    final out = <String>[
      for (final h in headers)
        if (h.isStored && h.removed)
          'Remove the header "${h.key}" and its stored value.',
    ];
    final hadClient = b.hasAuth() && b.auth.oauth2.clientId.isNotEmpty;
    final hadSecret = hasStoredSecret;
    if (authKind == McpAuthKind.oauth2 &&
        !dynamicRegistration &&
        secretEdit == SecretEdit.clear &&
        hadSecret) {
      out.add('Clear the stored client secret.');
    }
    if (mcpAuthKindOf(b) == McpAuthKind.oauth2 && hadClient) {
      if (authKind != McpAuthKind.oauth2) {
        out.add(
          'Stop using OAuth 2.0: the stored client ID${hadSecret ? ' and client secret are' : ' is'} discarded.',
        );
      } else if (dynamicRegistration) {
        out.add(
          'Register the client automatically: the stored client ID${hadSecret ? ' and client secret are' : ' is'} discarded.',
        );
      }
    } else if (hadSecret &&
        (authKind != McpAuthKind.oauth2 || dynamicRegistration)) {
      out.add('Discard a stored client secret that only OAuth 2.0 can keep.');
    }
    return out;
  }

  /// Forgets every typed secret (new header values, a new client secret) once
  /// they have been submitted. Replacements stay chosen but empty, so sending
  /// another one needs them typed again.
  void clearTypedSecrets() {
    newSecret = '';
    for (final h in headers) {
      if (h.replacement != null) h.replacement = '';
    }
  }

  /// The complete message of a new server. Call only after [firstError] is
  /// null. An edit saves [buildSave]: credentials it keeps are named there, not
  /// in this message.
  MCPServer build() => buildSave().server;

  /// Whether saving this draft would rely on the server keeping credentials
  /// the form cannot read. Always agrees with [buildSave]'s keep fields.
  bool get needsKeep => headers.any((h) => h.kept) || _keepsSecret;

  /// What to send to store this draft. Call only after [firstError] is null.
  McpSave buildSave() {
    final s = base?.deepCopy() ?? MCPServer();
    if (isCreate) s.id = id.trim();
    s
      ..name = name.trim()
      ..url = url.trim()
      ..transport = transport;
    final seconds = int.tryParse(timeout.trim()) ?? 0;
    if (s.timeoutSeconds != seconds) s.timeoutSeconds = seconds;
    // It may have been changed since this was read.
    s.clearGatewayLogRetentionDays();
    s.toolFilter
      ..clear()
      ..addAll(splitList(toolFilter));

    // Headers are sent whatever the sign-in, so they are written whatever the
    // sign-in: only an explicit removal drops one.
    final keepHeaderKeys = <String>[];
    s.headers.clear();
    for (final h in headers) {
      if (h.removed) continue;
      if (h.kept) {
        // Exactly as stored: the server looks it up.
        keepHeaderKeys.add(h.key);
      } else {
        s.headers[h.key.trim()] = h.replacement ?? '';
      }
    }
    // What was read is a mask, whatever the sign-in.
    if (s.hasAuth() && s.auth.hasOauth2()) s.auth.oauth2.clearClientSecret();

    // The sign-in type is only rewritten when the person changed it, so an
    // unspecified type that behaves like another stays as stored.
    final kindChanged = base == null || mcpAuthKindOf(base!) != authKind;
    switch (authKind) {
      case McpAuthKind.none:
        if (kindChanged) {
          s.ensureAuth()
            ..type = MCPServerAuthType.MCP_SERVER_AUTH_TYPE_NONE
            ..clearOauth2();
        }
      case McpAuthKind.staticHeaders:
        if (kindChanged) {
          s.ensureAuth()
            ..type = MCPServerAuthType.MCP_SERVER_AUTH_TYPE_STATIC_HEADERS
            ..clearOauth2();
        }
      case McpAuthKind.oauth2:
        final auth = s.ensureAuth()
          ..type = MCPServerAuthType.MCP_SERVER_AUTH_TYPE_OAUTH2;
        final o = auth.ensureOauth2();
        if (dynamicRegistration) {
          o.clearClientId();
        } else {
          o.clientId = clientId.trim();
          if (secretEdit == SecretEdit.replace) o.clientSecret = newSecret;
        }
        o.scopes
          ..clear()
          ..addAll(splitList(scopes));
        o
          ..authorizationUrl = authorizationUrl.trim()
          ..tokenUrl = tokenUrl.trim()
          ..resourceMetadataUrl = resourceMetadataUrl.trim()
          ..authorizationServerUrl = authorizationServerUrl.trim()
          ..resource = resource.trim();
    }
    return McpSave(
      s,
      keepHeaderKeys: keepHeaderKeys,
      keepClientSecret: _keepsSecret,
    );
  }
}
