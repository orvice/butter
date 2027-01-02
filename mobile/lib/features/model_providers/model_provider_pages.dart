import 'package:flutter/material.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/agent.pb.dart';
import 'provider_draft.dart';

const contextWindowExplanation =
    'Context window is how many tokens of input a model can take, including '
    'the conversation so far. It is not the maximum output tokens. This '
    'provider has no setting for output length.';

String _modelCount(int count) => count == 1 ? '1 model' : '$count models';

String _typeLabel(String type) => switch (type) {
  'openai' => 'OpenAI',
  'gemini' => 'Gemini',
  '' => 'No type',
  _ => type,
};

/// Loads the selected Workspace's providers, then opens the list. The list
/// itself offers a reload when this read failed.
Future<void> openModelProviders(
  BuildContext context,
  ClientContext client,
) async {
  final loading = client.loadModelProviders();
  final scope = client.scope;
  await loading;
  if (context.mounted && client.scope == scope && client.user != null) {
    await openManagementPage(
      context,
      client,
      ModelProviderListPage(client: client),
    );
  }
}

Future<void> _openDetail(
  BuildContext context,
  ClientContext client,
  String name,
) async {
  final loading = client.loadModelProvider(name);
  final scope = client.scope;
  await loading;
  if (context.mounted && client.scope == scope && client.user != null) {
    await openManagementPage(
      context,
      client,
      ModelProviderDetailPage(client: client, name: name),
    );
  }
}

class ModelProviderListPage extends StatelessWidget {
  const ModelProviderListPage({super.key, required this.client});
  final ClientContext client;

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: client,
    builder: (context, _) {
      final providers = client.modelProviders;
      return ManagementPage(
        client: client,
        title: 'Model providers',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            onPressed: client.busy ? null : client.loadModelProviders,
            icon: const Icon(Icons.refresh),
          ),
        ],
        child: RefreshIndicator(
          onRefresh: () async {
            if (!client.busy) await client.loadModelProviders();
          },
          child: PageList(
            children: [
              const Note(
                'A provider connects this Workspace to an LLM service and names the models its Agents can use.',
              ),
              CellGroup(
                children: [
                  Cell(
                    icon: Icons.add,
                    title: 'Add provider',
                    onTap: client.busy
                        ? null
                        : () => openManagementPage(
                            context,
                            client,
                            ModelProviderFormPage(client: client),
                          ),
                  ),
                ],
              ),
              if (!client.modelProvidersLoaded && !client.busy)
                TextButton(
                  onPressed: client.loadModelProviders,
                  child: const Text('Load providers'),
                ),
              if (client.modelProvidersLoaded && providers.isEmpty)
                const EmptyNote(
                  'No model providers yet',
                  text:
                      'Add a provider to make its models available to Agents in this Workspace.',
                ),
              CellGroup(
                title: 'Providers',
                children: [
                  for (final provider in providers)
                    Cell(
                      title: provider.name,
                      subtitle: [
                        '${_typeLabel(provider.type)} · ${_modelCount(provider.models.length)}',
                        provider.baseUrl.isEmpty
                            ? 'Default provider endpoint'
                            : provider.baseUrl,
                        provider.apiKey.isEmpty ? 'No API key' : 'API key set',
                      ].join('\n'),
                      subtitleLines: 5,
                      onTap: client.busy
                          ? null
                          : () => _openDetail(context, client, provider.name),
                    ),
                ],
              ),
            ],
          ),
        ),
      );
    },
  );
}

class ModelProviderDetailPage extends StatelessWidget {
  const ModelProviderDetailPage({
    super.key,
    required this.client,
    required this.name,
  });
  final ClientContext client;
  final String name;

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: client,
    builder: (context, _) {
      final provider = client.modelProvider;
      final loaded = provider != null && provider.name == name;
      return ManagementPage(
        client: client,
        title: 'Model provider',
        actions: [
          if (loaded)
            IconButton(
              tooltip: 'Refresh',
              onPressed: client.busy
                  ? null
                  : () => client.loadModelProvider(name),
              icon: const Icon(Icons.refresh),
            ),
        ],
        child: loaded
            ? _detail(context, provider)
            : PageList(
                children: [
                  TextButton(
                    onPressed: client.busy
                        ? null
                        : () => client.loadModelProvider(name),
                    child: const Text('Load provider'),
                  ),
                ],
              ),
      );
    },
  );

  Widget _detail(BuildContext context, ModelProvider provider) => PageList(
    children: [
      DetailHeader(title: provider.name),
      const SizedBox(height: 8),
      FilledButton.icon(
        onPressed: client.busy
            ? null
            : () => openManagementPage(
                context,
                client,
                ModelProviderFormPage(client: client, provider: provider),
              ),
        icon: const Icon(Icons.edit),
        label: const Text('Edit provider'),
      ),
      CellGroup(
        title: 'Connection',
        children: [
          FactCell('Type', _typeLabel(provider.type)),
          FactCell(
            'Base URL',
            provider.baseUrl.isEmpty
                ? 'Default provider endpoint'
                : provider.baseUrl,
            mono: provider.baseUrl.isNotEmpty,
          ),
          // The key itself is never shown, only whether one is stored.
          FactCell('API key', provider.apiKey.isEmpty ? 'Not set' : 'Set'),
        ],
      ),
      const SectionTitle('Models'),
      const Note(contextWindowExplanation),
      if (provider.models.isEmpty) const Note('No models.'),
      for (final (index, model) in provider.models.indexed)
        Semantics(
          container: true,
          explicitChildNodes: true,
          label: 'Model ${index + 1}',
          child: CellGroup(
            children: [
              FactCell('Model ID', model.name, mono: true),
              FactCell('Alias', model.alias.isEmpty ? 'None' : model.alias),
              FactCell(
                'Context window',
                model.contextWindowTokens == 0
                    ? 'Not set. The server uses the model’s built-in metadata.'
                    : '${formatTokens(model.contextWindowTokens)} tokens',
              ),
            ],
          ),
        ),
      const SizedBox(height: 12),
      CellGroup(
        children: [
          Cell(
            icon: Icons.delete_outline,
            title: 'Delete provider',
            danger: true,
            onTap: client.busy ? null : () => _confirmDelete(context, provider),
          ),
        ],
      ),
    ],
  );

  Future<void> _confirmDelete(
    BuildContext context,
    ModelProvider provider,
  ) async {
    final aliases = provider.models.length;
    final confirmed = await confirmChange(
      context,
      'Delete ${provider.name}?',
      'Removes this provider and its ${_modelCount(aliases)} from the Workspace. '
          'Agents and channels that use these models may stop working. '
          'Telegram destinations that use them keep the provider from being deleted. '
          'This cannot be undone. A lost reply does not mean nothing was deleted.',
      action: 'Delete provider',
    );
    if (!confirmed || !context.mounted) return;
    final ok = await client.deleteModelProvider(provider.name);
    if (ok && context.mounted) Navigator.pop(context);
  }
}

/// One editable model row. It owns its controllers and the server's message
/// for that row, so removing a row never moves unknown fields to another.
class _Row {
  _Row([this.original])
    : name = TextEditingController(text: original?.name),
      alias = TextEditingController(text: original?.alias),
      window = TextEditingController(
        text: (original?.contextWindowTokens ?? 0) > 0
            ? '${original!.contextWindowTokens}'
            : '',
      );
  final ModelConfig? original;
  final TextEditingController name;
  final TextEditingController alias;
  final TextEditingController window;
  final nameFocus = FocusNode();
  final aliasFocus = FocusNode();
  final windowFocus = FocusNode();

  ModelRowInput get input => ModelRowInput(
    original: original,
    name: name.text,
    alias: alias.text,
    contextWindow: window.text,
  );

  void dispose() {
    name.dispose();
    alias.dispose();
    window.dispose();
    nameFocus.dispose();
    aliasFocus.dispose();
    windowFocus.dispose();
  }
}

class ModelProviderFormPage extends StatefulWidget {
  const ModelProviderFormPage({super.key, required this.client, this.provider});
  final ClientContext client;

  /// The provider as the server returned it; null creates a new one.
  final ModelProvider? provider;
  @override
  State<ModelProviderFormPage> createState() => _ModelProviderFormPageState();
}

class _ModelProviderFormPageState extends State<ModelProviderFormPage> {
  final _form = GlobalKey<FormState>();
  final _nameFocus = FocusNode();
  final _urlFocus = FocusNode();
  final _keyFocus = FocusNode();
  final _addFocus = FocusNode();
  late final _name = TextEditingController(text: widget.provider?.name);
  late final _baseUrl = TextEditingController(text: widget.provider?.baseUrl);
  final _newKey = TextEditingController();
  late String _type = (widget.provider?.type.isEmpty ?? true)
      ? 'openai'
      : widget.provider!.type;
  KeyAction _keyAction = KeyAction.keep;
  late final List<_Row> _rows = [
    for (final model in widget.provider?.models ?? const <ModelConfig>[])
      _Row(model),
    if (widget.provider == null) _Row(),
  ];
  bool _dirty = false;
  String? _modelsError;

  bool get _editing => widget.provider != null;
  bool get _hasKey => widget.provider?.apiKey.isNotEmpty ?? false;
  bool get _entersKey => !_editing || _keyAction == KeyAction.replace;

  @override
  void dispose() {
    _name.dispose();
    _baseUrl.dispose();
    _newKey.dispose();
    for (final row in _rows) {
      row.dispose();
    }
    _nameFocus.dispose();
    _urlFocus.dispose();
    _keyFocus.dispose();
    _addFocus.dispose();
    super.dispose();
  }

  void _touch(VoidCallback change) => setState(() {
    change();
    _dirty = true;
  });

  /// Focus goes to the first field that fails, in reading order.
  void _focusFirstInvalid() {
    final checks = <(FocusNode, String? Function())>[
      if (!_editing) (_nameFocus, () => validateProviderName(_name.text)),
      (_urlFocus, () => validateBaseUrl(_baseUrl.text)),
      if (_keyAction == KeyAction.replace && _editing)
        (
          _keyFocus,
          () => _newKey.text.trim().isEmpty ? 'Enter the new API key.' : null,
        ),
      for (final row in _rows) ...[
        (row.nameFocus, () => validateModelId(row.name.text)),
        (row.windowFocus, () => validateContextWindow(row.window.text)),
      ],
    ];
    for (final (node, check) in checks) {
      if (check() != null) {
        node.requestFocus();
        return;
      }
    }
  }

  Future<void> _submit() async {
    final valid = _form.currentState!.validate();
    final noModels = _rows.isEmpty;
    setState(
      () => _modelsError = noModels
          ? 'Add at least one model to this provider.'
          : null,
    );
    if (!valid || noModels) {
      if (!valid) {
        _focusFirstInvalid();
      } else {
        _addFocus.requestFocus();
      }
      return;
    }
    final provider = widget.provider;
    if (_keyAction == KeyAction.clear) {
      final confirmed = await confirmChange(
        context,
        'Remove the API key?',
        'The key is deleted from ${provider!.name} and cannot be read back in this app. Agents that use this provider will fail until a key is set again, unless the server supplies one.',
        action: 'Remove key and save',
      );
      if (!confirmed || !mounted) return;
    }
    FocusScope.of(context).unfocus();
    final draft = buildModelProvider(
      base: provider,
      name: _name.text,
      type: _type,
      baseUrl: _baseUrl.text,
      key: _editing
          ? _keyAction
          : _newKey.text.trim().isNotEmpty
          ? KeyAction.replace
          : KeyAction.keep,
      newKey: _newKey.text,
      rows: [for (final row in _rows) row.input],
    );
    final messenger = ScaffoldMessenger.of(context);
    final navigator = Navigator.of(context);
    final ok = await widget.client.saveModelProvider(draft, create: !_editing);
    if (!ok || !mounted) return;
    setState(() {
      _dirty = false;
      _newKey.clear();
    });
    messenger.showSnackBar(SnackBar(content: Text('${draft.name} saved.')));
    navigator.pop();
  }

  @override
  Widget build(BuildContext context) {
    final client = widget.client;
    return ManagementPage(
      client: client,
      title: _editing ? 'Edit provider' : 'Add provider',
      child: AnimatedBuilder(
        animation: client,
        builder: (context, _) => DraftGuard(
          dirty: _dirty,
          busy: client.busy,
          child: Form(
            key: _form,
            onChanged: () => setState(() => _dirty = true),
            // Not a lazy list: every field is validated, also those that are
            // scrolled out of view.
            child: SingleChildScrollView(
              keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  FieldGroup(
                    children: [
                      TextFormField(
                        controller: _name,
                        focusNode: _nameFocus,
                        readOnly: _editing,
                        enabled: !client.busy,
                        autocorrect: false,
                        decoration: InputDecoration(
                          labelText: 'Name',
                          helperText: _editing
                              ? 'The name cannot be changed. Create a new provider to use another name.'
                              : 'Identifies this provider in the Workspace, for example openai.',
                        ),
                        validator: _editing ? null : validateProviderName,
                      ),
                      DropdownButtonFormField<String>(
                        isExpanded: true,
                        initialValue: _type,
                        decoration: const InputDecoration(
                          labelText: 'Type',
                          helperText:
                              'Choose OpenAI for OpenAI-compatible services and set a base URL.',
                        ),
                        items: [
                          for (final type in {...providerTypes, _type})
                            DropdownMenuItem(
                              value: type,
                              child: Text(
                                providerTypes.contains(type)
                                    ? _typeLabel(type)
                                    : '$type (not supported by this app)',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                              ),
                            ),
                        ],
                        onChanged: client.busy
                            ? null
                            : (value) => _touch(() => _type = value ?? _type),
                      ),
                      TextFormField(
                        controller: _baseUrl,
                        focusNode: _urlFocus,
                        enabled: !client.busy,
                        keyboardType: TextInputType.url,
                        autocorrect: false,
                        decoration: const InputDecoration(
                          labelText: 'Base URL',
                          hintText: 'https://api.openai.com/v1',
                          helperText:
                              'Optional. Leave empty to use the provider’s default endpoint.',
                        ),
                        validator: validateBaseUrl,
                      ),
                    ],
                  ),
                  const SectionTitle('API key'),
                  if (_editing) ...[
                    Note(
                      _hasKey
                          ? 'A key is set for this provider. This app never shows saved keys.'
                          : 'No key is set for this provider.',
                    ),
                    _keyChoice(),
                    if (_entersKey) const SizedBox(height: 12),
                  ],
                  if (_entersKey) _keyField(),
                  const SectionTitle('Models'),
                  const Note(
                    'Model ID is the name the provider uses. Agents and channels can refer to a model by its alias instead.',
                  ),
                  const Note(contextWindowExplanation),
                  for (final (index, row) in _rows.indexed)
                    _modelCard(index, row),
                  if (_modelsError != null) ErrorLine(_modelsError!),
                  Align(
                    alignment: AlignmentDirectional.centerStart,
                    child: TextButton.icon(
                      focusNode: _addFocus,
                      onPressed: client.busy
                          ? null
                          : () => _touch(() {
                              _rows.add(_Row());
                              _modelsError = null;
                            }),
                      icon: const Icon(Icons.add),
                      label: const Text('Add model'),
                    ),
                  ),
                  const SizedBox(height: 24),
                  if (_editing) ...[
                    const Note(
                      'Saving replaces this provider with the values loaded when you opened it. The server has no concurrent-edit protection, so refresh first if someone else may have changed it.',
                    ),
                    const SizedBox(height: 8),
                  ],
                  FilledButton(
                    onPressed: client.busy ? null : _submit,
                    child: Text(_editing ? 'Save changes' : 'Create provider'),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }

  /// What happens to the stored key.
  Widget _keyChoice() => RadioGroup<KeyAction>(
    groupValue: _keyAction,
    onChanged: (value) {
      if (widget.client.busy || value == null) return;
      _touch(() {
        _keyAction = value;
        if (value != KeyAction.replace) _newKey.clear();
      });
    },
    child: CellGroup(
      children: [
        RadioListTile<KeyAction>(
          value: KeyAction.keep,
          title: Text(_hasKey ? 'Keep current key' : 'Keep without a key'),
        ),
        RadioListTile<KeyAction>(
          value: KeyAction.replace,
          title: Text(_hasKey ? 'Replace key' : 'Set a key'),
        ),
        if (_hasKey)
          const RadioListTile<KeyAction>(
            value: KeyAction.clear,
            title: Text('Remove key'),
          ),
      ],
    ),
  );

  Widget _keyField() => TextFormField(
    controller: _newKey,
    focusNode: _keyFocus,
    enabled: !widget.client.busy,
    obscureText: true,
    autocorrect: false,
    enableSuggestions: false,
    enableIMEPersonalizedLearning: false,
    decoration: InputDecoration(
      labelText: _editing ? 'New API key' : 'API key',
      helperText: _editing
          ? 'Sent to the server when you save.'
          : 'Optional. Leave empty if the server supplies the key.',
    ),
    validator: (value) => _editing && (value ?? '').trim().isEmpty
        ? 'Enter the new API key.'
        : null,
  );

  Widget _modelCard(int index, _Row row) {
    final busy = widget.client.busy;
    return Semantics(
      key: ObjectKey(row),
      container: true,
      explicitChildNodes: true,
      label: 'Model ${index + 1}',
      child: Card(
        margin: const EdgeInsets.only(top: 12),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(
                      'Model ${index + 1}',
                      style: Theme.of(context).textTheme.titleSmall,
                    ),
                  ),
                  IconButton(
                    tooltip: row.name.text.trim().isEmpty
                        ? 'Remove model ${index + 1}'
                        : 'Remove model ${row.name.text.trim()}',
                    icon: const Icon(Icons.delete_outline),
                    onPressed: busy
                        ? null
                        : () => _touch(() {
                            _rows.remove(row);
                            // Disposed after the frame that stops using its
                            // controllers.
                            WidgetsBinding.instance.addPostFrameCallback(
                              (_) => row.dispose(),
                            );
                          }),
                  ),
                ],
              ),
              const SizedBox(height: 4),
              TextFormField(
                controller: row.name,
                focusNode: row.nameFocus,
                enabled: !busy,
                autocorrect: false,
                decoration: const InputDecoration(
                  labelText: 'Model ID',
                  hintText: 'gpt-4o',
                ),
                validator: validateModelId,
              ),
              const SizedBox(height: 12),
              TextFormField(
                controller: row.alias,
                focusNode: row.aliasFocus,
                enabled: !busy,
                autocorrect: false,
                decoration: const InputDecoration(
                  labelText: 'Alias',
                  helperText: 'Optional.',
                ),
              ),
              const SizedBox(height: 12),
              TextFormField(
                controller: row.window,
                focusNode: row.windowFocus,
                enabled: !busy,
                keyboardType: TextInputType.number,
                decoration: const InputDecoration(
                  labelText: 'Context window (tokens)',
                  helperText:
                      'Optional. Empty or 0 uses the model’s built-in metadata.',
                ),
                validator: validateContextWindow,
              ),
            ],
          ),
        ),
      ),
    );
  }
}
