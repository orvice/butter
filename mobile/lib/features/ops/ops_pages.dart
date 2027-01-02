import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../app/client_context.dart';
import '../../core/automation_errors.dart';
import '../../core/cells.dart';
import '../../core/config_resource_controller.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../automation/automation_pages.dart';
import '../daemons/daemon_pages.dart';
import '../mcp/mcp_pages.dart';
import '../remote_agents/remote_agent_pages.dart';
import 'api_token_logic.dart';
import 'integration_urls.dart';
import '../../gen/agents/v1/agent_service.pb.dart' as agentspb;
import '../../gen/agents/v1/api_token.pb.dart';
import '../../gen/agents/v1/dashboard.pb.dart';
import 'invocation_logic.dart';
import 'workspace_ops_controller.dart';

Future<void> openOverview(BuildContext context, ClientContext client) async {
  final ops = client.ops;
  if (ops == null) return;
  await openManagementPage(
    context,
    client,
    _OverviewPage(client: client, ops: ops),
  );
}

Future<void> openInvocations(BuildContext context, ClientContext client) async {
  final ops = client.ops;
  if (ops == null) return;
  await openManagementPage(
    context,
    client,
    _InvocationsPage(client: client, ops: ops),
  );
}

Future<void> openInvocation(
  BuildContext context,
  ClientContext client,
  String id,
) async {
  final ops = client.ops;
  if (ops == null) return;
  await openManagementPage(
    context,
    client,
    _InvocationDetailPage(client: client, ops: ops, invocationId: id),
  );
}

Future<void> openApiTokens(BuildContext context, ClientContext client) async {
  final ops = client.ops;
  if (ops == null) return;
  await openManagementPage(
    context,
    client,
    _ApiTokensPage(client: client, ops: ops),
  );
}

Future<void> openIntegrationsHub(
  BuildContext context,
  ClientContext client,
) async =>
    openManagementPage(context, client, _IntegrationsHubPage(client: client));

class _OverviewPage extends StatefulWidget {
  const _OverviewPage({required this.client, required this.ops});
  final ClientContext client;
  final WorkspaceOpsController ops;
  @override
  State<_OverviewPage> createState() => _OverviewPageState();
}

class _OverviewPageState extends State<_OverviewPage> {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      unawaited(widget.ops.loadOverview());
    });
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: widget.ops,
    builder: (context, _) {
      final ops = widget.ops;
      final loading = ops.overviewState == ConfigLoad.loading;
      return Scaffold(
        appBar: AppBar(
          title: const Text('Overview'),
          actions: [
            IconButton(
              tooltip: 'Refresh',
              onPressed: loading ? null : ops.loadOverview,
              icon: const Icon(Icons.refresh),
            ),
          ],
        ),
        body: SafeArea(
          bottom: false,
          child: RefreshIndicator(
            onRefresh: ops.loadOverview,
            child: PageList(
              children: [
                if (loading)
                  const LoadingLine()
                else if (ops.overviewState == ConfigLoad.failed) ...[
                  ErrorLine(ops.overviewError ?? 'Could not load overview.'),
                  TextButton(
                    onPressed: () => ops.loadOverview(),
                    child: const Text('Retry'),
                  ),
                ] else if (ops.overviewIsServerWide)
                  ..._server(ops)
                else
                  ..._workspace(ops),
              ],
            ),
          ),
        ),
      );
    },
  );

  List<Widget> _server(WorkspaceOpsController ops) {
    final overview = ops.serverOverview;
    final metrics = ops.activityMetrics;
    return [
      const Note(
        'Server-wide metrics (all Workspaces). These are not limited '
        'to the Workspace selected in the header.',
        tone: Tone.attention,
      ),
      if (overview != null) ...[
        const SectionTitle('Counts (all Workspaces)'),
        _Counts({
          'Agents': overview.counts.activeAgents,
          'MCP': overview.counts.mcpServers,
          'Remote': overview.counts.remoteAgents,
          'Automations': overview.counts.automations,
          'Sessions': overview.counts.activeSessions,
          'Daemons online': overview.counts.connectedDaemons,
        }),
        if (overview.hasHealth())
          CellGroup(
            title: 'Health',
            children: [
              _health('Database', overview.health.mongodb.status),
              _health('Redis', overview.health.redis.status),
              _health('Runner', overview.health.runner.status),
            ],
          ),
      ],
      if (metrics != null) ...[
        const SectionTitle('Activity metrics (7d)'),
        _Counts({
          'Agent runs': metrics.agentRuns,
          'Automation runs': metrics.automationRuns,
        }),
      ],
      ..._activity(ops),
      if (ops.automationBuckets.isEmpty) ...const [
        SectionTitle('Automation runs'),
        Note('No automation run buckets in this range.'),
      ],
      CellGroup(
        title: 'Automation runs',
        children: [
          for (final b in ops.automationBuckets)
            Cell(
              title: b.hasStart()
                  ? b.start.toDateTime().toLocal().toString().split('.').first
                  : 'Bucket',
              subtitle: 'OK ${b.success} · errors ${b.error}',
            ),
        ],
      ),
    ];
  }

  List<Widget> _workspace(WorkspaceOpsController ops) {
    final counts = ops.workspaceCounts;
    final health = ops.serverHealth;
    return [
      Note(
        'Workspace: ${widget.client.workspace?.name ?? ops.workspaceId}. '
        'Counts and recent activity below are scoped to this Workspace only.',
      ),
      if (counts != null) ...[
        const SectionTitle('This Workspace'),
        _Counts({
          'Agents': counts.agents,
          'MCP servers': counts.mcpServers,
          'Remote Agents': counts.remoteAgents,
          'Automations': counts.automations,
          'Daemon runtimes': counts.daemonRuntimes,
        }),
      ],
      ..._activity(ops),
      const SectionTitle('Automation runs'),
      const Note(
        'Recent automation runs in this Workspace (see Automations for full management).',
      ),
      if (ops.recentAutomationRuns.isEmpty) const Note('No runs yet.'),
      CellGroup(
        children: [
          for (final run in ops.recentAutomationRuns.take(20))
            Cell(
              tone: automationRunTone(run.status),
              title: run.automationName,
              subtitle: automationRunStatusLabel(run.status),
              value: run.hasStartedAt()
                  ? shortTime(run.startedAt.toDateTime())
                  : null,
            ),
        ],
      ),
      if (counts != null && health != null)
        CellGroup(
          title: 'Server health',
          footer:
              'Process metrics from the Butter server (not Workspace-specific).',
          children: [
            FactCell('Goroutines', '${health.goroutines}'),
            FactCell('Memory', '${health.memoryUsedBytes} bytes'),
          ],
        ),
    ];
  }

  List<Widget> _activity(WorkspaceOpsController ops) => [
    if (ops.activityEvents.isEmpty) ...const [
      SectionTitle('Recent activity'),
      Note('No recent invocations to show.'),
    ],
    CellGroup(
      title: 'Recent activity',
      children: [
        for (final e in ops.activityEvents)
          Cell(
            title: e.message.isEmpty ? e.id : e.message,
            subtitle: e.actor,
            value: e.hasTimestamp()
                ? shortTime(e.timestamp.toDateTime())
                : null,
          ),
      ],
    ),
  ];

  Widget _health(String name, ComponentHealth_Status status) => Cell(
    title: name,
    tone: switch (status) {
      ComponentHealth_Status.STATUS_HEALTHY => Tone.success,
      ComponentHealth_Status.STATUS_DEGRADED => Tone.attention,
      ComponentHealth_Status.STATUS_DOWN => Tone.danger,
      _ => Tone.off,
    },
    value: switch (status) {
      ComponentHealth_Status.STATUS_HEALTHY => 'Healthy',
      ComponentHealth_Status.STATUS_DEGRADED => 'Degraded',
      ComponentHealth_Status.STATUS_DOWN => 'Down',
      _ => 'Unknown',
    },
  );
}

class _InvocationsPage extends StatefulWidget {
  const _InvocationsPage({required this.client, required this.ops});
  final ClientContext client;
  final WorkspaceOpsController ops;
  @override
  State<_InvocationsPage> createState() => _InvocationsPageState();
}

class _InvocationsPageState extends State<_InvocationsPage> {
  // The filters outlive this page, so the fields start with what applies.
  late final _agentFilter = TextEditingController(
    text: widget.ops.invocationFilterAgentId,
  );
  late final _sessionFilter = TextEditingController(
    text: widget.ops.invocationFilterSessionId,
  );

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      unawaited(widget.ops.loadInvocations());
    });
  }

  @override
  void dispose() {
    _agentFilter.dispose();
    _sessionFilter.dispose();
    super.dispose();
  }

  void _applyFilters() {
    widget.ops.setInvocationFilters(
      agentId: _agentFilter.text,
      sessionId: _sessionFilter.text,
    );
    unawaited(widget.ops.loadInvocations());
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: widget.ops,
    builder: (context, _) {
      final ops = widget.ops;
      final loading = ops.invocationsState == ConfigLoad.loading;
      return Scaffold(
        appBar: AppBar(
          title: const Text('Operations'),
          actions: [
            IconButton(
              tooltip: 'Refresh',
              onPressed: loading ? null : () => ops.loadInvocations(),
              icon: const Icon(Icons.refresh),
            ),
          ],
        ),
        body: SafeArea(
          bottom: false,
          child: RefreshIndicator(
            onRefresh: () => ops.loadInvocations(),
            child: PageList(
              children: [
                Note(
                  'Agent invocations in ${widget.client.workspace?.name ?? ops.workspaceId}. '
                  'Cancel behavior depends on how the run started; the detail screen explains each case.',
                ),
                _filters(ops),
                if (loading && ops.invocations.isEmpty) const LoadingLine(),
                if (ops.invocationsError != null)
                  ErrorLine(ops.invocationsError!),
                if (ops.invocationsState == ConfigLoad.ready &&
                    ops.invocations.isEmpty)
                  const EmptyNote('No invocations to show.'),
                CellGroup(
                  children: [
                    for (final inv in ops.invocations)
                      Cell(
                        tone: invocationTone(inv.status),
                        title: inv.agentName.isEmpty
                            ? inv.agentId
                            : inv.agentName,
                        subtitle: [
                          invocationStatusLabel(inv.status),
                          if (inv.source.isNotEmpty) inv.source,
                        ].join(' · '),
                        value: inv.hasStartedAt()
                            ? shortTime(inv.startedAt.toDateTime())
                            : null,
                        onTap: () => Navigator.push<void>(
                          context,
                          MaterialPageRoute(
                            builder: (_) => _InvocationDetailPage(
                              client: widget.client,
                              ops: ops,
                              invocationId: inv.id,
                            ),
                          ),
                        ),
                      ),
                  ],
                ),
                if (ops.invocationsNextPage.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 12),
                    child: OutlinedButton(
                      onPressed: () => ops.loadInvocations(more: true),
                      child: const Text('Load more'),
                    ),
                  ),
              ],
            ),
          ),
        ),
      );
    },
  );

  Widget _filters(WorkspaceOpsController ops) {
    final applied = [
      if (ops.invocationFilterAgentId.isNotEmpty) ops.invocationFilterAgentId,
      if (ops.invocationFilterSessionId.isNotEmpty)
        ops.invocationFilterSessionId,
    ];
    return CellGroup(
      children: [
        ExpansionTile(
          key: const Key('invocation-filters'),
          title: const Text('Filters'),
          subtitle: Text(
            applied.isEmpty ? 'None applied' : applied.join(' · '),
          ),
          childrenPadding: const EdgeInsets.fromLTRB(16, 4, 16, 16),
          expandedCrossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextField(
              key: const Key('invocation-filter-agent'),
              controller: _agentFilter,
              autocorrect: false,
              decoration: const InputDecoration(
                labelText: 'Filter by Agent ID',
              ),
              onSubmitted: (_) => _applyFilters(),
            ),
            const SizedBox(height: 12),
            TextField(
              key: const Key('invocation-filter-session'),
              controller: _sessionFilter,
              autocorrect: false,
              decoration: const InputDecoration(
                labelText: 'Filter by session ID',
              ),
              onSubmitted: (_) => _applyFilters(),
            ),
            const SizedBox(height: 12),
            FilledButton(
              onPressed: _applyFilters,
              child: const Text('Apply filters'),
            ),
          ],
        ),
      ],
    );
  }
}

class _InvocationDetailPage extends StatefulWidget {
  const _InvocationDetailPage({
    required this.client,
    required this.ops,
    required this.invocationId,
  });
  final ClientContext client;
  final WorkspaceOpsController ops;
  final String invocationId;
  @override
  State<_InvocationDetailPage> createState() => _InvocationDetailPageState();
}

class _InvocationDetailPageState extends State<_InvocationDetailPage> {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      unawaited(widget.ops.loadInvocationDetail(widget.invocationId));
    });
  }

  Future<void> _confirmCancel(agentspb.Invocation inv) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Cancel invocation?'),
        content: Text(invocationCancelExplanation(inv)),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Keep running'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Cancel'),
          ),
        ],
      ),
    );
    if (ok == true && mounted) {
      await widget.ops.cancelInvocation(inv.id);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Invocation')),
    body: SafeArea(
      bottom: false,
      child: ListenableBuilder(
        listenable: widget.ops,
        builder: (context, _) {
          final ops = widget.ops;
          final inv = ops.selectedInvocation;
          if (inv == null || inv.id != widget.invocationId) {
            return PageList(
              children: [
                if (ops.invocationsError != null)
                  ErrorLine(ops.invocationsError!)
                else
                  const LoadingLine(),
              ],
            );
          }
          return PageList(
            children: [
              DetailHeader(
                title: inv.agentName.isEmpty ? inv.agentId : inv.agentName,
                status: invocationStatusLabel(inv.status),
                tone: invocationTone(inv.status),
              ),
              if (invocationSupportsCancel(inv)) ...[
                const SizedBox(height: 8),
                FilledButton(
                  onPressed: ops.cancelBusy ? null : () => _confirmCancel(inv),
                  child: ops.cancelBusy
                      ? const Text('Cancelling…')
                      : const Text('Cancel invocation'),
                ),
              ],
              if (ops.cancelMessage != null)
                Semantics(
                  liveRegion: true,
                  child: Note(ops.cancelMessage!, tone: Tone.attention),
                ),
              CellGroup(
                title: 'Run',
                footer: invocationCancelExplanation(inv),
                children: [
                  FactCell('Source', inv.source),
                  FactCell('Session', inv.sessionId, mono: true),
                  FactCell('Agent', inv.agentId, mono: true),
                ],
              ),
            ],
          );
        },
      ),
    ),
  );
}

class _ApiTokensPage extends StatefulWidget {
  const _ApiTokensPage({required this.client, required this.ops});
  final ClientContext client;
  final WorkspaceOpsController ops;
  @override
  State<_ApiTokensPage> createState() => _ApiTokensPageState();
}

class _ApiTokensPageState extends State<_ApiTokensPage> {
  final _name = TextEditingController();

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      unawaited(widget.ops.loadPersonalTokens());
    });
  }

  @override
  void dispose() {
    widget.ops.leaveTokenScreen(notify: false);
    _name.dispose();
    super.dispose();
  }

  Future<void> _confirmRevoke(APIToken t) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Revoke token?'),
        content: Text(
          'Revoke "${t.name}"? Anything using this '
          'token will stop working immediately.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Keep token'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Revoke'),
          ),
        ],
      ),
    );
    if (ok == true && mounted) await widget.ops.revokePersonalToken(t.id);
  }

  Future<void> _create() async {
    final name = _name.text.trim();
    if (name.isEmpty) return;
    final ok = await widget.ops.createPersonalToken(name);
    if (ok) _name.clear();
  }

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: Listenable.merge([widget.client, widget.ops]),
      builder: (context, _) {
        final canManage = widget.client.canManageWorkspaceResources;
        final ops = widget.ops;
        final loading = ops.tokenState == ConfigLoad.loading;
        return Scaffold(
          appBar: AppBar(
            title: const Text('API tokens'),
            actions: [
              IconButton(
                tooltip: 'Refresh',
                onPressed: loading ? null : ops.loadPersonalTokens,
                icon: const Icon(Icons.refresh),
              ),
            ],
          ),
          body: SafeArea(
            bottom: false,
            child: RefreshIndicator(
              onRefresh: ops.loadPersonalTokens,
              child: PageList(
                children: [
                  const Note(
                    'Personal API tokens authenticate automation against this '
                    'Workspace. They are not sign-in tokens and are separate from '
                    'Daemon worker tokens (see Daemon execution).',
                  ),
                  if (!canManage)
                    const Note(
                      'Only workspace owners and admins can create or revoke tokens.',
                    ),
                  if (ops.tokenWriteError != null)
                    ErrorLine(ops.tokenWriteError!),
                  if (ops.minted?.secret case final secret?) _secret(secret),
                  if (canManage && ops.minted == null)
                    FieldGroup(
                      title: 'New token',
                      children: [
                        TextField(
                          controller: _name,
                          decoration: const InputDecoration(
                            labelText: 'Token name',
                          ),
                        ),
                        FilledButton(
                          onPressed: _create,
                          child: const Text('Create token'),
                        ),
                      ],
                    ),
                  if (loading ||
                      ops.tokenError != null ||
                      ops.personalTokens.isEmpty) ...[
                    const SectionTitle('Tokens in this Workspace'),
                    if (loading)
                      const LoadingLine()
                    else if (ops.tokenError != null)
                      ErrorLine(ops.tokenError!)
                    else
                      const Note('No personal API tokens.'),
                  ] else
                    CellGroup(
                      title: 'Tokens in this Workspace',
                      children: [
                        for (final t in ops.personalTokens)
                          _tokenCell(t, canManage),
                      ],
                    ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }

  Widget _secret(String secret) => CellGroup(
    title: 'Your new token',
    attention: true,
    children: [
      Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Semantics(
              liveRegion: true,
              child: Text(
                'Copy this secret now. It will not be shown again.',
                style: Theme.of(context).textTheme.titleSmall?.copyWith(
                  color: toneColor(context, Tone.attention),
                ),
              ),
            ),
            const SizedBox(height: 8),
            SelectableText(
              secret,
              style: const TextStyle(
                fontFamily: 'monospace',
                fontFamilyFallback: ['Menlo', 'Courier'],
                fontSize: 14,
              ),
            ),
            const SizedBox(height: 16),
            FilledButton.icon(
              onPressed: () {
                Clipboard.setData(ClipboardData(text: secret));
                ScaffoldMessenger.of(
                  context,
                ).showSnackBar(const SnackBar(content: Text('Copied')));
              },
              icon: const Icon(Icons.copy, size: 18),
              label: const Text('Copy secret'),
            ),
            const SizedBox(height: 8),
            TextButton(
              onPressed: widget.ops.clearMintedSecret,
              child: const Text('Done'),
            ),
          ],
        ),
      ),
    ],
  );

  Widget _tokenCell(APIToken t, bool canManage) {
    final expired =
        t.hasExpiresAt() && t.expiresAt.toDateTime().isBefore(DateTime.now());
    return Cell(
      tone: t.revoked || expired ? Tone.off : Tone.success,
      title: t.name,
      subtitle: [
        t.revoked
            ? 'Revoked'
            : expired
            ? 'Expired'
            : 'Active',
        '${t.prefix}… · ${apiTokenExpiryLabel(t)}',
      ].join('\n'),
      subtitleLines: 4,
      trailing: canManage && !t.revoked
          ? IconButton(
              tooltip: 'Revoke ${t.name}',
              icon: const Icon(Icons.delete_outline),
              onPressed: () => _confirmRevoke(t),
            )
          : null,
    );
  }
}

class _IntegrationsHubPage extends StatelessWidget {
  const _IntegrationsHubPage({required this.client});
  final ClientContext client;

  @override
  Widget build(BuildContext context) {
    final address = client.address;
    return Scaffold(
      appBar: AppBar(title: const Text('Integrations & manage')),
      body: SafeArea(
        bottom: false,
        child: PageList(
          children: [
            const Note(
              'Entry points and API bases for this server. Copy URLs for external '
              'tools; open linked screens to manage Workspace resources.',
            ),
            CellGroup(
              title: 'Addresses',
              children: [
                if (address != null) ...[
                  _CopyRow(
                    label: 'Connect RPC base',
                    value: connectApiBase(address),
                  ),
                  _CopyRow(
                    label: 'OpenAI-compatible API',
                    value: openAiCompatibleBase(address),
                  ),
                ],
              ],
            ),
            CellGroup(
              title: 'Workspace resources',
              children: [
                Cell(
                  icon: Icons.extension_outlined,
                  title: 'MCP servers',
                  onTap: () => openMcpServers(context, client),
                ),
                Cell(
                  icon: Icons.hub_outlined,
                  title: 'Remote Agents',
                  onTap: () => openRemoteAgents(context, client),
                ),
                Cell(
                  icon: Icons.dns_outlined,
                  title: 'Daemon execution',
                  onTap: () => openDaemons(context, client),
                ),
                Cell(
                  icon: Icons.schedule,
                  title: 'Automations',
                  onTap: () => openAutomations(context, client),
                ),
                Cell(
                  icon: Icons.key_outlined,
                  title: 'API tokens',
                  onTap: () => openApiTokens(context, client),
                ),
                Cell(
                  icon: Icons.playlist_play,
                  title: 'Operations / invocations',
                  onTap: () => openInvocations(context, client),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

/// An address that is read here and used elsewhere.
class _CopyRow extends StatelessWidget {
  const _CopyRow({required this.label, required this.value});
  final String label;
  final String value;
  @override
  Widget build(BuildContext context) => Row(
    children: [
      Expanded(child: FactCell(label, value, mono: true)),
      IconButton(
        tooltip: 'Copy $label',
        icon: const Icon(Icons.copy, size: 20),
        onPressed: () {
          Clipboard.setData(ClipboardData(text: value));
          ScaffoldMessenger.of(
            context,
          ).showSnackBar(SnackBar(content: Text('Copied $label')));
        },
      ),
      const SizedBox(width: 4),
    ],
  );
}

/// Counts as quiet tiles, as many in a row as the text size leaves room for.
class _Counts extends StatelessWidget {
  const _Counts(this.counts);
  final Map<String, int> counts;

  static const _gap = 8.0;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) {
      final tile = MediaQuery.textScalerOf(context).scale(130);
      final columns = ((constraints.maxWidth + _gap) / (tile + _gap))
          .floor()
          .clamp(1, 3);
      final entries = counts.entries.toList();
      return Column(
        children: [
          for (var i = 0; i < entries.length; i += columns)
            Padding(
              padding: EdgeInsets.only(top: i == 0 ? 0 : _gap),
              child: IntrinsicHeight(
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    for (var c = 0; c < columns; c++) ...[
                      if (c > 0) const SizedBox(width: _gap),
                      Expanded(
                        child: i + c < entries.length
                            ? _Count(entries[i + c].key, entries[i + c].value)
                            : const SizedBox.shrink(),
                      ),
                    ],
                  ],
                ),
              ),
            ),
        ],
      );
    },
  );
}

class _Count extends StatelessWidget {
  const _Count(this.label, this.count);
  final String label;
  final int count;
  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return MergeSemantics(
      child: Card(
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('$count', style: text.headlineSmall),
              Text(label, style: text.labelMedium),
            ],
          ),
        ),
      ),
    );
  }
}
