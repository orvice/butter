import 'dart:async';

import 'package:flutter/material.dart';

import '../core/automation_errors.dart';
import '../core/cells.dart';
import '../core/config_resource_controller.dart';
import '../core/management_page.dart';
import '../features/agents/agent_lifecycle_pages.dart';
import '../features/agents/agent_pages.dart';
import '../features/automation/automation_pages.dart';
import '../features/butterboxes/box_pages.dart';
import '../features/chat/agent_avatar.dart';
import '../features/chat/chat_pages.dart';
import '../features/daemons/daemon_pages.dart';
import '../features/files/file_pages.dart';
import '../features/linear/linear_pages.dart';
import '../features/mcp/mcp_pages.dart';
import '../features/memory/memory_pages.dart';
import '../features/model_providers/model_provider_pages.dart';
import '../features/notify_groups/notify_group_pages.dart';
import '../features/ops/invocation_logic.dart';
import '../features/ops/ops_pages.dart';
import '../features/remote_agents/remote_agent_pages.dart';
import '../features/sessions/session_pages.dart';
import '../features/telegram/telegram_pages.dart';
import '../features/workspaces/workspace_pages.dart';
import '../gen/agents/v1/agent.pb.dart';
import '../gen/agents/v1/automation.pb.dart';
import 'app_preferences.dart';
import 'client_context.dart';

enum HomeTab {
  home('Home', Icons.home_outlined, Icons.home),
  chat('Chat', Icons.chat_bubble_outline, Icons.chat_bubble),
  activity('Activity', Icons.timeline, Icons.timeline),
  manage('Manage', Icons.tune, Icons.tune);

  const HomeTab(this.label, this.icon, this.selectedIcon);
  final String label;
  final IconData icon;
  final IconData selectedIcon;
}

/// A Workspace: what needs somebody and its Agents, the conversations, what
/// ran, and everything that is set up rarely.
class HomeShell extends StatefulWidget {
  const HomeShell({
    super.key,
    required this.client,
    required this.preferences,
    required this.status,
    required this.account,
  });
  final ClientContext client;
  final AppPreferences preferences;

  /// What the client is busy with, or why something failed.
  final Widget status;

  /// Rows for the person and the server, which do not belong to the Workspace.
  final List<Widget> account;
  @override
  State<HomeShell> createState() => _HomeShellState();
}

class _HomeShellState extends State<HomeShell> {
  var _tab = HomeTab.home;

  @override
  Widget build(BuildContext context) {
    final client = widget.client;
    return PopScope(
      // Back leads to the first tab before it leaves the App.
      canPop: _tab == HomeTab.home,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop) setState(() => _tab = HomeTab.home);
      },
      child: Scaffold(
        // Conversations bring their own bar.
        appBar: _tab == HomeTab.chat
            ? null
            : AppBar(
                centerTitle: false,
                titleSpacing: 20,
                titleTextStyle: Theme.of(context).textTheme.titleLarge,
                title: _tab == HomeTab.home
                    ? _WorkspaceTitle(client: client)
                    : Text(_tab.label),
              ),
        body: _tab == HomeTab.chat
            // The controller belongs to one scope; another one starts over.
            ? ThreadListPage(key: ObjectKey(client.chat), client: client)
            : SafeArea(
                bottom: false,
                child: Column(
                  children: [
                    widget.status,
                    Expanded(
                      child: switch (_tab) {
                        HomeTab.activity => _Activity(
                          key: ObjectKey(client.ops),
                          client: client,
                        ),
                        HomeTab.manage => _Manage(
                          client: client,
                          account: widget.account,
                        ),
                        _ => _Agents(
                          key: ObjectKey(client.ops),
                          client: client,
                          showIdentifiers: widget.preferences.showIdentifiers,
                        ),
                      },
                    ),
                  ],
                ),
              ),
        bottomNavigationBar: NavigationBar(
          selectedIndex: _tab.index,
          onDestinationSelected: (index) =>
              setState(() => _tab = HomeTab.values[index]),
          destinations: [
            for (final tab in HomeTab.values)
              NavigationDestination(
                key: Key('open-${tab.name}'),
                icon: Icon(tab.icon),
                selectedIcon: Icon(tab.selectedIcon),
                label: tab.label,
              ),
          ],
        ),
      ),
    );
  }
}

/// The Workspace's name, which also leads to the others.
class _WorkspaceTitle extends StatelessWidget {
  const _WorkspaceTitle({required this.client});
  final ClientContext client;
  @override
  Widget build(BuildContext context) => Tooltip(
    message: 'Change Workspace',
    child: InkWell(
      key: const Key('change-workspace'),
      borderRadius: BorderRadius.circular(10),
      onTap: client.busy ? null : client.refreshWorkspaces,
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 8),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Flexible(
              child: Text(
                client.workspace?.name ?? 'Workspace',
                overflow: TextOverflow.ellipsis,
              ),
            ),
            const SizedBox(width: 4),
            Icon(
              Icons.expand_more,
              size: 22,
              color: Theme.of(context).colorScheme.onSurfaceVariant,
            ),
          ],
        ),
      ),
    ),
  );
}

class _Agents extends StatefulWidget {
  const _Agents({
    super.key,
    required this.client,
    required this.showIdentifiers,
  });
  final ClientContext client;
  final bool showIdentifiers;
  @override
  State<_Agents> createState() => _AgentsState();
}

class _AgentsState extends State<_Agents> {
  late final _ops = widget.client.ops;

  Future<void> _openRun(AutomationRun run) async {
    await openManagementPage(
      context,
      widget.client,
      AutomationRunPage(
        client: widget.client,
        runId: run.id,
        automationName: run.automationName,
      ),
    );
    // It may be answered now.
    if (mounted) unawaited(_ops?.loadAttention());
  }

  String _subtitle(Agent agent) => [
    if (widget.showIdentifiers) agent.agentId,
    if (agent.lifecycleStatus !=
            AgentLifecycleStatus.AGENT_LIFECYCLE_STATUS_UNSPECIFIED &&
        agent.lifecycleStatus !=
            AgentLifecycleStatus.AGENT_LIFECYCLE_STATUS_ACTIVE)
      agentStatusLabel(agent),
    agent.description,
  ].where((s) => s.isNotEmpty).join('\n');

  @override
  Widget build(BuildContext context) {
    final client = widget.client;
    return RefreshIndicator(
      onRefresh: client.refreshAgents,
      child: PageList(
        children: [
          if (_ops case final ops?)
            ListenableBuilder(
              listenable: ops,
              builder: (context, _) => CellGroup(
                title: 'Needs you',
                attention: true,
                children: [
                  for (final run in ops.attention)
                    Cell(
                      key: Key('attention-${run.id}'),
                      tone: automationRunTone(run.status),
                      title: run.automationName,
                      subtitle: automationRunStatusLabel(run.status),
                      onTap: () => _openRun(run),
                    ),
                ],
              ),
            ),
          SectionTitle(
            'Agents',
            trailing: TextButton.icon(
              key: const Key('create-agent'),
              style: TextButton.styleFrom(
                minimumSize: const Size(44, 36),
                padding: const EdgeInsets.symmetric(horizontal: 8),
              ),
              onPressed: client.busy
                  ? null
                  : () => openAgentEditor(context, client),
              icon: const Icon(Icons.add, size: 18),
              label: const Text('Create Agent'),
            ),
          ),
          if (!client.busy && client.agents.isEmpty && client.error == null)
            const EmptyNote(
              'No Agents in this Workspace.',
              text: 'Create one to start a conversation.',
            ),
          CellGroup(
            gap: false,
            children: [
              for (final agent in client.agents)
                Cell(
                  leading: AgentAvatar(
                    name: agent.displayName.isEmpty
                        ? agent.name
                        : agent.displayName,
                    icon: agentIconUri(agent),
                    radius: 18,
                  ),
                  title: agent.displayName.isEmpty
                      ? agent.name
                      : agent.displayName,
                  subtitle: _subtitle(agent),
                  subtitleLines: widget.showIdentifiers ? 3 : 2,
                  onTap: client.busy
                      ? null
                      : () => openAgentDetail(context, client, agent.agentId),
                ),
            ],
          ),
          if (client.hasMoreAgents)
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child: OutlinedButton(
                onPressed: client.busy ? null : client.moreAgents,
                child: const Text('Load more Agents'),
              ),
            ),
        ],
      ),
    );
  }
}

class _Activity extends StatefulWidget {
  const _Activity({super.key, required this.client});
  final ClientContext client;
  @override
  State<_Activity> createState() => _ActivityState();
}

class _ActivityState extends State<_Activity> {
  late final _ops = widget.client.ops;

  @override
  void initState() {
    super.initState();
    unawaited(_ops?.loadInvocations());
  }

  @override
  Widget build(BuildContext context) {
    final client = widget.client;
    final ops = _ops;
    return RefreshIndicator(
      onRefresh: () async => ops?.loadInvocations(),
      child: PageList(
        children: [
          CellGroup(
            children: [
              Cell(
                key: const Key('open-operations'),
                icon: Icons.playlist_play,
                title: 'Operations',
                subtitle: 'Every run of an Agent',
                onTap: () => openInvocations(context, client),
              ),
              Cell(
                key: const Key('open-automations'),
                icon: Icons.schedule,
                title: 'Automations',
                subtitle: 'What runs on its own',
                onTap: () => openAutomations(context, client),
              ),
              Cell(
                key: const Key('open-sessions'),
                icon: Icons.forum_outlined,
                title: 'Sessions',
                subtitle: 'Conversations from every channel',
                onTap: () => openSessions(context, client),
              ),
              Cell(
                key: const Key('open-overview'),
                icon: Icons.insights,
                title: 'Overview',
                subtitle: 'Counts and health',
                onTap: () => openOverview(context, client),
              ),
              Cell(
                icon: Icons.history_toggle_off,
                title: 'Agent operations',
                subtitle: 'Deleted and restored Agents',
                onTap: () => openAgentOperations(context, client),
              ),
            ],
          ),
          if (ops != null)
            ListenableBuilder(
              listenable: ops,
              builder: (context, _) => Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (ops.invocationsState == ConfigLoad.loading &&
                      ops.invocations.isEmpty)
                    const Padding(
                      padding: EdgeInsets.only(top: 24),
                      child: LinearProgressIndicator(semanticsLabel: 'Loading'),
                    ),
                  if (ops.invocationsError != null)
                    Note(ops.invocationsError!, tone: Tone.danger),
                  CellGroup(
                    title: 'Recent runs',
                    children: [
                      for (final run in ops.invocations.take(10))
                        Cell(
                          tone: invocationTone(run.status),
                          title: run.agentName.isEmpty
                              ? run.agentId
                              : run.agentName,
                          subtitle: [
                            invocationStatusLabel(run.status),
                            if (run.source.isNotEmpty) run.source,
                          ].join(' · '),
                          value: run.hasStartedAt()
                              ? shortTime(run.startedAt.toDateTime())
                              : null,
                          onTap: () => openInvocation(context, client, run.id),
                        ),
                    ],
                  ),
                ],
              ),
            ),
        ],
      ),
    );
  }
}

class _Manage extends StatelessWidget {
  const _Manage({required this.client, required this.account});
  final ClientContext client;
  final List<Widget> account;

  @override
  Widget build(BuildContext context) {
    Cell cell(
      String title,
      IconData icon,
      VoidCallback open, {
      String? id,
      String? subtitle,
    }) => Cell(
      key: id == null ? null : Key('open-$id'),
      icon: icon,
      title: title,
      subtitle: subtitle,
      onTap: client.busy ? null : open,
    );
    return PageList(
      children: [
        CellGroup(
          title: 'Workspace',
          children: [
            cell(
              'Manage Workspace',
              Icons.group_outlined,
              () => openWorkspaceDetails(context, client, client.workspace!.id),
              subtitle: 'Name, members and roles',
            ),
            cell(
              'Memory',
              Icons.psychology_outlined,
              () => openMemorySettings(context, client),
              id: 'memory',
            ),
            cell(
              'API tokens',
              Icons.key_outlined,
              () => openApiTokens(context, client),
              id: 'api-tokens',
            ),
          ],
        ),
        CellGroup(
          title: 'Models and tools',
          children: [
            cell(
              'Model providers',
              Icons.memory,
              () => openModelProviders(context, client),
            ),
            cell(
              'MCP servers',
              Icons.extension_outlined,
              () => openMcpServers(context, client),
              id: 'mcp',
            ),
            cell(
              'File spaces',
              Icons.folder_outlined,
              () => openFileSpaces(context, client),
              id: 'files',
            ),
          ],
        ),
        CellGroup(
          title: 'Where Agents run',
          children: [
            cell(
              'ButterBoxes',
              Icons.dns_outlined,
              () => openButterBoxes(context, client),
              id: 'boxes',
            ),
            cell(
              'Remote Agents',
              Icons.hub_outlined,
              () => openRemoteAgents(context, client),
              id: 'remote-agents',
            ),
            cell(
              'Daemon execution',
              Icons.developer_board,
              () => openDaemons(context, client),
              id: 'daemons',
            ),
          ],
        ),
        CellGroup(
          title: 'Channels',
          children: [
            cell(
              'Telegram',
              Icons.send_outlined,
              () => openTelegram(context, client),
              id: 'telegram',
            ),
            cell(
              'Linear',
              Icons.bolt_outlined,
              () => openLinearApps(context, client),
              id: 'linear',
            ),
            cell(
              'Notify Groups',
              Icons.notifications_outlined,
              () => openNotifyGroups(context, client),
              id: 'notify-groups',
            ),
            cell(
              'Integrations',
              Icons.link,
              () => openIntegrationsHub(context, client),
              id: 'integrations',
              subtitle: 'Addresses for other programs',
            ),
          ],
        ),
        CellGroup(title: 'You', children: account),
      ],
    );
  }
}
