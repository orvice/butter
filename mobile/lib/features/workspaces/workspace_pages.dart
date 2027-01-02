import 'package:flutter/material.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/workspace.pb.dart';

const workspaceRoles = ['member', 'admin', 'owner'];

Future<void> openWorkspaceDetails(
  BuildContext context,
  ClientContext client,
  String id,
) async {
  final loading = client.openWorkspace(id);
  // openWorkspace synchronously advances the intentional management scope.
  // Only replacements after that transition should suppress navigation.
  final scope = client.scope;
  await loading;
  if (context.mounted && client.scope == scope && client.user != null) {
    await openManagementPage(
      context,
      client,
      WorkspaceDetailPage(client: client, id: id),
    );
  }
}

class WorkspaceDetailPage extends StatefulWidget {
  const WorkspaceDetailPage({
    super.key,
    required this.client,
    required this.id,
  });
  final ClientContext client;
  final String id;
  @override
  State<WorkspaceDetailPage> createState() => _WorkspaceDetailPageState();
}

class _WorkspaceDetailPageState extends State<WorkspaceDetailPage> {
  Future<void> _deleteWorkspace(Workspace space) async {
    final confirmed = await confirmChange(
      context,
      'Delete ${space.name}?',
      'Deletes everything in this Workspace for all its members: agents, conversations, skills, files, automations, channels, connections and API tokens. It takes effect at once and cannot be undone. A lost reply does not mean nothing was deleted.',
      action: 'Delete Workspace',
    );
    if (!confirmed || !mounted) return;
    if (await widget.client.deleteWorkspace() && mounted) {
      Navigator.pop(context);
    }
  }

  Future<void> _removeMember(Workspace space, WorkspaceMember member) async {
    final client = widget.client;
    final confirmed = await confirmChange(
      context,
      'Remove ${member.userId}?',
      'Removes access to ${space.name}.${member.userId == client.user?.id ? ' You will lose access yourself.' : ''}',
      action: 'Remove member',
    );
    if (confirmed && mounted) await client.removeMember(member.userId);
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.client,
    builder: (context, _) {
      final client = widget.client;
      final managed = client.managedWorkspace;
      final space = managed?.id == widget.id ? managed : null;
      return ManagementPage(
        client: client,
        title: 'Workspace details',
        actions: [
          if (space != null)
            IconButton(
              tooltip: 'Refresh',
              onPressed: client.busy
                  ? null
                  : () => client.openWorkspace(widget.id),
              icon: const Icon(Icons.refresh),
            ),
        ],
        child: space == null
            ? Center(
                child: TextButton(
                  onPressed: client.busy
                      ? null
                      : () => client.openWorkspace(widget.id),
                  child: const Text('Load Workspace'),
                ),
              )
            : _detail(client, space),
      );
    },
  );

  Widget _detail(ClientContext client, Workspace space) {
    final canManage = client.canManageWorkspace;
    return PageList(
      children: [
        DetailHeader(title: space.name, subtitle: space.description),
        if (canManage)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: FilledButton.icon(
              onPressed: client.busy
                  ? null
                  : () => openManagementPage(
                      context,
                      client,
                      WorkspaceFormPage(client: client, workspace: space),
                    ),
              icon: const Icon(Icons.edit),
              label: const Text('Edit Workspace'),
            ),
          )
        else
          const Note(
            'Read-only. Only a Workspace owner can manage this Workspace and its members.',
          ),
        CellGroup(
          children: [
            FactCell('ID', space.id, mono: true),
            FactCell('Slug', space.slug, mono: true),
          ],
        ),
        const SectionTitle('Members'),
        const Note(
          'Members are identified by their existing user IDs; this is not user administration.',
        ),
        CellGroup(
          children: [
            if (canManage)
              Cell(
                icon: Icons.person_add_outlined,
                title: 'Add member',
                onTap: client.busy
                    ? null
                    : () => openManagementPage(
                        context,
                        client,
                        MemberFormPage(client: client),
                      ),
              ),
            for (final member in client.members)
              Row(
                children: [
                  Expanded(
                    child: FactCell(
                      'Role: ${member.role}',
                      member.userId,
                      mono: true,
                    ),
                  ),
                  if (canManage)
                    PopupMenuButton<VoidCallback>(
                      key: Key('member-actions-${member.userId}'),
                      tooltip: 'Actions for ${member.userId}',
                      enabled: !client.busy,
                      onSelected: (action) => action(),
                      itemBuilder: (context) => [
                        PopupMenuItem(
                          enabled: workspaceRoles.contains(member.role),
                          value: () => openManagementPage(
                            this.context,
                            client,
                            MemberFormPage(client: client, member: member),
                          ),
                          child: Text('Change role for ${member.userId}'),
                        ),
                        PopupMenuItem(
                          value: () => _removeMember(space, member),
                          child: Text(
                            'Remove ${member.userId}',
                            style: TextStyle(
                              color: toneColor(context, Tone.danger),
                            ),
                          ),
                        ),
                      ],
                    ),
                ],
              ),
          ],
        ),
        if (client.members.isEmpty) const Note('No members.'),
        CellGroup(
          children: [
            if (canManage)
              Cell(
                icon: Icons.delete_outline,
                title: 'Delete Workspace',
                danger: true,
                onTap: client.busy ? null : () => _deleteWorkspace(space),
              ),
          ],
        ),
      ],
    );
  }
}

class WorkspaceFormPage extends StatefulWidget {
  const WorkspaceFormPage({super.key, required this.client, this.workspace});
  final ClientContext client;
  final Workspace? workspace;
  @override
  State<WorkspaceFormPage> createState() => _WorkspaceFormPageState();
}

class _WorkspaceFormPageState extends State<WorkspaceFormPage> {
  final _form = GlobalKey<FormState>();
  late final _name = TextEditingController(text: widget.workspace?.name);
  late final _slug = TextEditingController(text: widget.workspace?.slug);
  late final _description = TextEditingController(
    text: widget.workspace?.description,
  );
  bool _dirty = false;
  String? _notice;
  @override
  void dispose() {
    _name.dispose();
    _slug.dispose();
    _description.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ManagementPage(
    client: widget.client,
    title: widget.workspace == null ? 'Create Workspace' : 'Edit Workspace',
    child: AnimatedBuilder(
      animation: widget.client,
      builder: (context, _) => DraftGuard(
        dirty: _dirty,
        busy: widget.client.busy,
        child: Form(
          key: _form,
          onChanged: () => setState(() {
            _dirty = true;
            _notice = null;
          }),
          child: _FormBody(
            children: [
              FieldGroup(
                children: [
                  TextFormField(
                    controller: _name,
                    enabled: !widget.client.busy,
                    decoration: const InputDecoration(labelText: 'Name'),
                    validator: _required,
                  ),
                  TextFormField(
                    controller: _slug,
                    enabled: !widget.client.busy,
                    decoration: const InputDecoration(labelText: 'Slug'),
                    validator: _required,
                  ),
                  TextFormField(
                    controller: _description,
                    enabled: !widget.client.busy,
                    decoration: const InputDecoration(
                      labelText: 'Description',
                      alignLabelWithHint: true,
                    ),
                    minLines: 2,
                    maxLines: 6,
                  ),
                ],
              ),
              const Note(
                'No concurrent-edit protection is provided by this API. Refresh before editing again.',
              ),
              if (_notice != null)
                Semantics(liveRegion: true, child: Note(_notice!)),
              const SizedBox(height: 24),
              FilledButton(
                onPressed:
                    widget.client.busy ||
                        (widget.workspace != null &&
                            !widget.client.canManageWorkspace)
                    ? null
                    : () async {
                        if (!_form.currentState!.validate()) return;
                        FocusScope.of(context).unfocus();
                        // Retain timestamps and protobuf unknown fields rather than rebuilding.
                        final draft =
                            widget.workspace?.deepCopy() ?? Workspace();
                        draft
                          ..name = _name.text.trim()
                          ..slug = _slug.text.trim()
                          ..description = _description.text;
                        final ok = await widget.client.saveWorkspace(draft);
                        if (!mounted || !ok) return;
                        setState(() {
                          _dirty = false;
                          _notice = 'Workspace saved.';
                        });
                        Navigator.pop(this.context);
                      },
                child: const Text('Save Workspace'),
              ),
            ],
          ),
        ),
      ),
    ),
  );
}

/// A form's body, which keeps the fields out of sight mounted and so validated.
class _FormBody extends StatelessWidget {
  const _FormBody({required this.children});
  final List<Widget> children;
  @override
  Widget build(BuildContext context) => SingleChildScrollView(
    padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: children,
    ),
  );
}

String? _required(String? value) =>
    value == null || value.trim().isEmpty ? 'Required.' : null;

class MemberFormPage extends StatefulWidget {
  const MemberFormPage({super.key, required this.client, this.member});
  final ClientContext client;
  final WorkspaceMember? member;
  @override
  State<MemberFormPage> createState() => _MemberFormPageState();
}

class _MemberFormPageState extends State<MemberFormPage> {
  final _form = GlobalKey<FormState>();
  late final _userId = TextEditingController(text: widget.member?.userId);
  late String _role = widget.member?.role ?? 'member';
  bool _dirty = false;
  @override
  void dispose() {
    _userId.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ManagementPage(
    client: widget.client,
    title: widget.member == null ? 'Add member' : 'Change member role',
    child: AnimatedBuilder(
      animation: widget.client,
      builder: (context, _) => DraftGuard(
        dirty: _dirty,
        busy: widget.client.busy,
        child: Form(
          key: _form,
          onChanged: () => setState(() => _dirty = true),
          child: _FormBody(
            children: [
              FieldGroup(
                children: [
                  TextFormField(
                    controller: _userId,
                    enabled: widget.member == null && !widget.client.busy,
                    decoration: const InputDecoration(
                      labelText: 'Existing user ID',
                    ),
                    validator: _required,
                  ),
                  DropdownButtonFormField<String>(
                    initialValue: _role,
                    isExpanded: true,
                    decoration: const InputDecoration(
                      labelText: 'Workspace role',
                    ),
                    items: [
                      for (final role in workspaceRoles)
                        DropdownMenuItem(value: role, child: Text(role)),
                    ],
                    onChanged: widget.client.busy
                        ? null
                        : (value) => setState(() {
                            _role = value!;
                            _dirty = true;
                          }),
                  ),
                ],
              ),
              const Note(
                'Workspace admin is not a global admin and cannot manage Workspace metadata or members on this server.',
              ),
              const SizedBox(height: 24),
              FilledButton(
                onPressed:
                    widget.client.busy || !widget.client.canManageWorkspace
                    ? null
                    : () async {
                        if (!_form.currentState!.validate()) return;
                        final confirmed = await confirmChange(
                          context,
                          '${widget.member == null ? 'Add' : 'Change role for'} ${_userId.text.trim()}?',
                          'Assign $_role in ${widget.client.managedWorkspace!.name}.${_userId.text.trim() == widget.client.user?.id ? ' Changing your own role may remove your management access.' : ''}',
                        );
                        if (!confirmed || !context.mounted) return;
                        final ok = widget.member == null
                            ? await widget.client.addMember(
                                _userId.text.trim(),
                                _role,
                              )
                            : await widget.client.updateMember(
                                _userId.text.trim(),
                                _role,
                              );
                        if (ok && mounted) {
                          setState(() => _dirty = false);
                          Navigator.pop(this.context);
                        }
                      },
                child: const Text('Save member'),
              ),
            ],
          ),
        ),
      ),
    ),
  );
}
