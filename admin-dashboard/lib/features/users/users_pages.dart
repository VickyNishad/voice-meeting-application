import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../app/theme/app_theme.dart';
import '../../core/models/models.dart';
import '../../di/providers.dart';
import '../../shared/data_list.dart';
import '../../shared/layout.dart';
import '../../shared/view_cache.dart';
import '../../shared/widgets.dart';
import '../accounts/accounts_repository.dart';
import '../auth/session_controller.dart';

class UsersPage extends ConsumerStatefulWidget {
  const UsersPage({super.key});

  @override
  ConsumerState<UsersPage> createState() => _UsersPageState();
}

class _UserCounts {
  const _UserCounts(this.total, this.active, this.deactivated);
  final int total;
  final int active;
  final int deactivated;
}

class _UsersPageState extends ConsumerState<UsersPage> {
  final _search = TextEditingController();
  String? _status;
  int _page = 1;
  late Future<PageResult<UserAccount>> _future = _load();
  late Future<_UserCounts> _counts = _loadCounts();

  String _key = '';

  Future<PageResult<UserAccount>> _load() {
    final q = _search.text.trim();
    _key = 'users:$_page:${_status ?? ''}:$q';
    return ref.read(usersRepositoryProvider).list(page: _page, status: _status, q: q);
  }

  /// Totals from the server (one small request per status).
  Future<_UserCounts> _loadCounts() async {
    final repo = ref.read(usersRepositoryProvider);
    final r = await Future.wait([
      repo.list(pageSize: 1),
      repo.list(pageSize: 1, status: 'ACTIVE'),
      repo.list(pageSize: 1, status: 'DEACTIVATED'),
    ]);
    return _UserCounts(r[0].total, r[1].total, r[2].total);
  }

  void _reload({int? page, bool counts = false}) => setState(() {
    if (page != null) _page = page;
    _future = _load();
    if (counts) _counts = _loadCounts();
  });

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  Future<void> _create() async {
    final res = await showDialog<CreatedUser>(context: context, builder: (_) => const _CreateUserDialog());
    if (res == null) return;
    _reload(page: 1, counts: true);
    if (mounted && res.accessLink.isNotEmpty) {
      await showSecretOnce(
        context,
        title: 'User created',
        secret: res.accessLink,
        note:
            'Share this access link and the temporary password with ${res.user.displayName} (User ID '
            '${res.user.publicUserId}). They sign in with that User ID and the temporary password, and must change the password at first sign-in.',
      );
    }
  }

  void _copy(String id) {
    Clipboard.setData(ClipboardData(text: id));
    ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('User ID copied')));
  }

  Widget _identity(UserAccount u) => IdentityCell(
    avatar: InitialsAvatar(u.displayName, size: 36, muted: u.status != 'ACTIVE'),
    title: u.displayName,
    subtitle: u.email,
  );

  @override
  Widget build(BuildContext context) {
    ref.listen(usersVersionProvider, (_, _) => _reload(counts: true));
    final isSuper = ref.watch(sessionProvider.select((s) => s.admin?.isSuperAdmin ?? false));
    final s = StatusColors.of(context);
    return PageFrame(
      title: 'Users',
      actions: [
        // Only the owning Admin creates Users (Super Admin cannot act as an Admin).
        if (!isSuper)
          FilledButton.icon(
            key: const Key('create-user'),
            onPressed: _create,
            icon: const Icon(Icons.person_add_alt_1_rounded),
            label: const Text('Add user'),
          ),
      ],
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          FutureBuilder<_UserCounts>(
            future: _counts,
            builder: (context, snap) => StatGrid([
              StatTile(
                icon: Icons.people_outline,
                label: isSuper ? 'Users on the platform' : 'Total users',
                value: snap.data?.total,
                tone: (s.info, s.infoContainer),
              ),
              StatTile(
                icon: Icons.verified_user_outlined,
                label: 'Active',
                value: snap.data?.active,
                tone: (s.success, s.successContainer),
              ),
              StatTile(
                icon: Icons.block_rounded,
                label: 'Deactivated',
                value: snap.data?.deactivated,
                tone: (s.danger, s.dangerContainer),
              ),
            ]),
          ),
          const SizedBox(height: Space.md),
          ListCard(
            toolbar: ListToolbar(
              search: SearchField(
                fieldKey: const Key('users-search'),
                controller: _search,
                hint: 'Search name, mobile or User ID',
                onSubmitted: () => _reload(page: 1),
              ),
              trailing: [
                SegmentedButton<String>(
                  key: const Key('users-status'),
                  showSelectedIcon: false,
                  segments: const [
                    ButtonSegment(value: '', label: Text('All')),
                    ButtonSegment(value: 'ACTIVE', label: Text('Active')),
                    ButtonSegment(value: 'DEACTIVATED', label: Text('Deactivated')),
                    ButtonSegment(value: 'DELETED', label: Text('Deleted')),
                  ],
                  selected: {_status ?? ''},
                  onSelectionChanged: (v) {
                    _status = v.first.isEmpty ? null : v.first;
                    _reload(page: 1);
                  },
                ),
                IconButton(
                  tooltip: 'Refresh',
                  onPressed: () => _reload(counts: true),
                  icon: const Icon(Icons.refresh_rounded),
                ),
              ],
            ),
            child: AsyncView<PageResult<UserAccount>>(
              future: _future,
              onRetry: _reload,
              cacheKey: _key,
              builder: (context, page) => Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (page.items.isEmpty)
                    _status == null && _search.text.trim().isEmpty
                        ? EmptyState(
                            icon: Icons.people_outline,
                            title: 'No users yet',
                            message: isSuper
                                ? 'Users appear here when Admins create them.'
                                : 'Add your first user. They sign in to the VoiceMeeting app with their User ID.',
                            action: isSuper
                                ? null
                                : FilledButton.icon(
                                    onPressed: _create,
                                    icon: const Icon(Icons.person_add_alt_1_rounded),
                                    label: const Text('Add user'),
                                  ),
                          )
                        : const EmptyState(
                            icon: Icons.search_off_rounded,
                            title: 'No users found',
                            message: 'Try another search term or status filter.',
                          )
                  else
                    DataList<UserAccount>(
                      columns: const [
                        DataColumnSpec('User', flex: 5),
                        DataColumnSpec('User ID'),
                        DataColumnSpec('Mobile'),
                        DataColumnSpec('Status'),
                        DataColumnSpec('Last sign-in'),
                      ],
                      items: page.items,
                      rowKey: (u) => Key('user-row-${u.id}'),
                      onTap: (u) => context.go('/users/${u.id}'),
                      cells: (u) => [
                        _identity(u),
                        IdTag(u.publicUserId, onCopy: () => _copy(u.publicUserId)),
                        Text(u.mobileNumber ?? '—'),
                        StatusChip(u.status),
                        Tooltip(message: formatDateTime(u.lastLoginAt), child: Text(relativeTime(u.lastLoginAt))),
                      ],
                      card: (u) => Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              Expanded(child: _identity(u)),
                              StatusChip(u.status),
                            ],
                          ),
                          const SizedBox(height: Space.xs),
                          Wrap(
                            spacing: Space.md,
                            runSpacing: Space.xxs,
                            crossAxisAlignment: WrapCrossAlignment.center,
                            children: [
                              IdTag(u.publicUserId),
                              if (u.mobileNumber != null)
                                Text(u.mobileNumber!, style: Theme.of(context).textTheme.bodySmall),
                            ],
                          ),
                        ],
                      ),
                    ),
                  if (page.pageCount > 1)
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: Space.md, vertical: Space.xxs),
                      child: PagerBar(
                        page: page.page,
                        pageCount: page.pageCount,
                        total: page.total,
                        onPage: (p) => _reload(page: p),
                      ),
                    ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _CreateUserDialog extends ConsumerStatefulWidget {
  const _CreateUserDialog();

  @override
  ConsumerState<_CreateUserDialog> createState() => _CreateUserDialogState();
}

class _CreateUserDialogState extends ConsumerState<_CreateUserDialog> {
  final _form = GlobalKey<FormState>();
  final _name = TextEditingController();
  final _mobile = TextEditingController();
  final _email = TextEditingController();
  final _password = TextEditingController();
  bool _busy = false;
  Object? _error;

  @override
  void dispose() {
    for (final c in [_name, _mobile, _email, _password]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> _submit() async {
    if (!_form.currentState!.validate()) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final res = await ref
          .read(usersRepositoryProvider)
          .create(
            displayName: _name.text.trim(),
            mobileNumber: _mobile.text.trim(),
            email: _email.text.trim(),
            temporaryPassword: _password.text,
          );
      if (mounted) Navigator.pop(context, res);
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Add user'),
      content: SizedBox(
        width: 460,
        child: Form(
          key: _form,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 12)],
                TextFormField(
                  key: const Key('user-name'),
                  controller: _name,
                  decoration: InputDecoration(labelText: 'Display name', errorText: fieldError(_error, 'displayName')),
                  validator: (v) => (v == null || v.trim().isEmpty) ? 'Required' : null,
                ),
                const SizedBox(height: 12),
                TextFormField(
                  key: const Key('user-mobile'),
                  controller: _mobile,
                  keyboardType: TextInputType.phone,
                  decoration: InputDecoration(
                    labelText: 'Mobile number',
                    helperText: '$mobileHint Must be unique among your users.',
                    errorText: fieldError(_error, 'mobileNumber'),
                  ),
                  validator: validateIndianMobile,
                ),
                const SizedBox(height: 12),
                TextFormField(
                  controller: _email,
                  keyboardType: TextInputType.emailAddress,
                  decoration: InputDecoration(labelText: 'Email (optional)', errorText: fieldError(_error, 'email')),
                ),
                const SizedBox(height: 12),
                TextFormField(
                  key: const Key('user-password'),
                  controller: _password,
                  obscureText: true,
                  decoration: InputDecoration(
                    labelText: 'Temporary password',
                    helperText: '$passwordHint The user must change it at first sign-in.',
                    errorText: fieldError(_error, 'temporaryPassword'),
                  ),
                  validator: validatePassword,
                ),
              ],
            ),
          ),
        ),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context), child: const Text('Cancel')),
        FilledButton(
          key: const Key('user-create-submit'),
          onPressed: _busy ? null : _submit,
          child: const Text('Create'),
        ),
      ],
    );
  }
}

class UserDetailPage extends ConsumerStatefulWidget {
  const UserDetailPage({super.key, required this.userId});
  final String userId;

  @override
  ConsumerState<UserDetailPage> createState() => _UserDetailPageState();
}

class _UserDetailPageState extends ConsumerState<UserDetailPage> {
  late Future<UserAccount> _future = ref.read(usersRepositoryProvider).get(widget.userId);
  Object? _actionError;

  void _reload() {
    setState(() => _future = ref.read(usersRepositoryProvider).get(widget.userId));
    ref.read(usersVersionProvider.notifier).bump();
  }

  Future<void> _run(Future<void> Function() action) async {
    setState(() => _actionError = null);
    try {
      await action();
      _reload();
    } catch (e) {
      if (mounted) setState(() => _actionError = e);
    }
  }

  @override
  Widget build(BuildContext context) {
    final isSuper = ref.watch(sessionProvider.select((s) => s.admin?.isSuperAdmin ?? false));
    final repo = ref.read(usersRepositoryProvider);
    return PageFrame(
      title: 'User details',
      actions: [
        TextButton.icon(
          onPressed: () => context.go('/users'),
          icon: const Icon(Icons.arrow_back),
          label: const Text('All users'),
        ),
      ],
      child: AsyncView<UserAccount>(
        future: _future,
        onRetry: _reload,
        cacheKey: 'user:${widget.userId}',
        builder: (context, u) {
          final deleted = u.status == 'DELETED';
          final active = u.status == 'ACTIVE';
          final details = SectionCard(
            icon: Icons.badge_outlined,
            title: 'Account details',
            subtitle: 'Contact information and sign-in activity',
            child: InfoGrid([
              InfoItem('User ID', u.publicUserId, icon: Icons.tag, copyable: true),
              InfoItem('Mobile number', u.mobileNumber ?? '—', icon: Icons.phone_outlined),
              InfoItem('Email', u.email ?? '—', icon: Icons.mail_outline),
              InfoItem('Status', switch (u.status) {
                'ACTIVE' => 'Active',
                'DEACTIVATED' => 'Deactivated',
                'DELETED' => 'Deleted',
                _ => u.status,
              }, icon: Icons.verified_user_outlined),
              InfoItem('Created', formatDateTime(u.createdAt), icon: Icons.calendar_today_outlined),
              InfoItem('Last sign-in', formatDateTime(u.lastLoginAt), icon: Icons.login),
            ]),
          );
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (_actionError != null) ...[ErrorBanner(_actionError!), const SizedBox(height: 16)],
              ProfileHeaderCard(
                name: u.displayName,
                muted: !active,
                badges: [
                  StatusChip(u.status),
                  const Pill('User', icon: Icons.person_outline),
                ],
                subtitle: 'User ID ${u.publicUserId} · Member since ${formatDateTime(u.createdAt)}',
                actions: [
                  if (!isSuper && !deleted)
                    OutlinedButton.icon(
                      key: const Key('edit-user'),
                      icon: const Icon(Icons.edit_outlined, size: 18),
                      label: const Text('Edit profile'),
                      onPressed: () async {
                        final saved = await showDialog<bool>(
                          context: context,
                          builder: (_) => _EditUserDialog(user: u),
                        );
                        if (saved ?? false) _reload();
                      },
                    ),
                ],
              ),
              const SizedBox(height: 20),
              if (deleted) ...[
                const NoticeBanner(
                  title: 'Permanently deleted',
                  message:
                      'Personal data was removed and individual PTT recordings were deleted. '
                      'Complete meeting recordings were not modified.',
                ),
                const SizedBox(height: 20),
                details,
              ] else
                TwoColumn(
                  main: [
                    details,
                    _AccessLinkCard(user: u, canGenerate: !isSuper),
                  ],
                  side: [
                    SectionCard(
                      icon: Icons.shield_outlined,
                      title: 'Security & access',
                      subtitle: 'Sign-in and account state',
                      child: Column(
                        children: [
                          ActionRow(
                            title: 'Reset password',
                            description: 'Issues a temporary password and signs the user out everywhere.',
                            action: OutlinedButton(
                              key: const Key('reset-user-password'),
                              child: const Text('Reset'),
                              onPressed: () async {
                                if (!await confirm(
                                  context,
                                  title: 'Reset password?',
                                  message:
                                      'A new temporary password is issued and all of the user\'s sessions are signed out.',
                                  confirmLabel: 'Reset',
                                )) {
                                  return;
                                }
                                await _run(() async {
                                  final tmp = await repo.resetPassword(u.id);
                                  if (context.mounted) {
                                    await showSecretOnce(context, title: 'Temporary password', secret: tmp);
                                  }
                                });
                              },
                            ),
                          ),
                          const RowGap(),
                          if (active)
                            ActionRow(
                              title: 'Deactivate account',
                              description: 'Blocks sign-in and meetings until the account is reactivated.',
                              action: OutlinedButton(
                                key: const Key('deactivate-user'),
                                style: OutlinedButton.styleFrom(
                                  foregroundColor: Theme.of(context).colorScheme.error,
                                  side: BorderSide(color: Theme.of(context).colorScheme.error.withValues(alpha: 0.5)),
                                ),
                                child: const Text('Deactivate'),
                                onPressed: () async {
                                  if (await confirm(
                                    context,
                                    title: 'Deactivate ${u.displayName}?',
                                    message:
                                        'They are signed out everywhere and cannot sign in or join meetings until reactivated.',
                                    confirmLabel: 'Deactivate',
                                    destructive: true,
                                  )) {
                                    await _run(() => repo.setActive(u.id, active: false));
                                  }
                                },
                              ),
                            )
                          else
                            ActionRow(
                              title: 'Reactivate account',
                              description: 'Lets the user sign in and join meetings again.',
                              action: FilledButton(
                                child: const Text('Reactivate'),
                                onPressed: () => _run(() => repo.setActive(u.id, active: true)),
                              ),
                            ),
                        ],
                      ),
                    ),
                    if (isSuper)
                      SectionCard(
                        danger: true,
                        icon: Icons.warning_amber_rounded,
                        title: 'Danger zone',
                        subtitle: 'This cannot be undone',
                        child: ActionRow(
                          title: 'Permanently delete',
                          description: 'Removes personal data and the user\'s PTT recordings.',
                          action: FilledButton(
                            key: const Key('delete-user'),
                            style: FilledButton.styleFrom(backgroundColor: Theme.of(context).colorScheme.error),
                            child: const Text('Delete'),
                            onPressed: () async {
                              final done = await showDialog<bool>(
                                context: context,
                                builder: (_) => DeleteUserDialog(user: u),
                              );
                              if (done ?? false) _reload();
                            },
                          ),
                        ),
                      ),
                  ],
                ),
            ],
          );
        },
      ),
    );
  }
}

class _AccessLinkCard extends ConsumerStatefulWidget {
  const _AccessLinkCard({required this.user, required this.canGenerate});
  final UserAccount user;
  final bool canGenerate;

  @override
  ConsumerState<_AccessLinkCard> createState() => _AccessLinkCardState();
}

class _AccessLinkCardState extends ConsumerState<_AccessLinkCard> {
  AccessLink? _link;
  Object? _error;
  bool _busy = false;

  Future<void> _fetch({required bool generate}) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final repo = ref.read(usersRepositoryProvider);
      final l = generate ? await repo.ensureAccessLink(widget.user.id) : await repo.accessLink(widget.user.id);
      if (mounted) setState(() => _link = l);
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return SectionCard(
      icon: Icons.phone_iphone_rounded,
      title: 'Mobile app access',
      subtitle: 'The link opens the VoiceMeeting app; the user signs in with User ID and password.',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 12)],
          if (_link != null)
            Container(
              padding: const EdgeInsets.fromLTRB(14, 6, 6, 6),
              decoration: BoxDecoration(
                color: scheme.surfaceContainerLow,
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: scheme.outlineVariant),
              ),
              child: Row(
                children: [
                  Icon(Icons.link_rounded, size: 18, color: scheme.primary),
                  const SizedBox(width: 10),
                  Expanded(child: SelectableText(_link!.url, key: const Key('access-link'))),
                  IconButton(
                    tooltip: 'Copy link',
                    icon: const Icon(Icons.copy_rounded, size: 18),
                    onPressed: () {
                      Clipboard.setData(ClipboardData(text: _link!.url));
                      ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Link copied')));
                    },
                  ),
                ],
              ),
            )
          else
            Wrap(
              spacing: 12,
              runSpacing: 8,
              children: [
                OutlinedButton.icon(
                  icon: const Icon(Icons.visibility_outlined, size: 18),
                  onPressed: _busy ? null : () => _fetch(generate: false),
                  label: const Text('Show link'),
                ),
                if (widget.canGenerate)
                  FilledButton.icon(
                    icon: const Icon(Icons.add_link_rounded, size: 18),
                    onPressed: _busy ? null : () => _fetch(generate: true),
                    label: const Text('Generate link'),
                  ),
              ],
            ),
        ],
      ),
    );
  }
}

class _EditUserDialog extends ConsumerStatefulWidget {
  const _EditUserDialog({required this.user});
  final UserAccount user;

  @override
  ConsumerState<_EditUserDialog> createState() => _EditUserDialogState();
}

class _EditUserDialogState extends ConsumerState<_EditUserDialog> {
  final _form = GlobalKey<FormState>();
  late final _name = TextEditingController(text: widget.user.displayName);
  late final _mobile = TextEditingController(text: widget.user.mobileNumber ?? '');
  late final _email = TextEditingController(text: widget.user.email ?? '');
  bool _busy = false;
  Object? _error;

  @override
  void dispose() {
    for (final c in [_name, _mobile, _email]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> _save() async {
    if (!_form.currentState!.validate()) return;
    final u = widget.user;
    final email = _email.text.trim().isEmpty ? null : _email.text.trim();
    final changes = <String, Object?>{
      if (_name.text.trim() != u.displayName) 'displayName': _name.text.trim(),
      if (_mobile.text.trim() != u.mobileNumber) 'mobileNumber': _mobile.text.trim(),
      if (email != u.email) 'email': email,
    };
    if (changes.isEmpty) {
      Navigator.pop(context, false);
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(usersRepositoryProvider).update(u.id, changes);
      if (mounted) Navigator.pop(context, true);
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Edit user'),
      content: SizedBox(
        width: 460,
        child: Form(
          key: _form,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 12)],
              TextFormField(
                controller: _name,
                decoration: InputDecoration(labelText: 'Display name', errorText: fieldError(_error, 'displayName')),
                validator: (v) => (v == null || v.trim().isEmpty) ? 'Required' : null,
              ),
              const SizedBox(height: 12),
              TextFormField(
                controller: _mobile,
                decoration: InputDecoration(labelText: 'Mobile number', errorText: fieldError(_error, 'mobileNumber')),
                validator: validateIndianMobile,
              ),
              const SizedBox(height: 12),
              TextFormField(
                controller: _email,
                decoration: InputDecoration(
                  labelText: 'Email (optional)',
                  helperText: 'Leave empty to remove.',
                  errorText: fieldError(_error, 'email'),
                ),
              ),
            ],
          ),
        ),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('Cancel')),
        FilledButton(onPressed: _busy ? null : _save, child: const Text('Save')),
      ],
    );
  }
}

/// Super Admin permanent deletion (ADR-0002 §4): typed confirmation of the
/// User ID plus a mandatory reason. Wording states what is and is not deleted.
class DeleteUserDialog extends ConsumerStatefulWidget {
  const DeleteUserDialog({super.key, required this.user});
  final UserAccount user;

  @override
  ConsumerState<DeleteUserDialog> createState() => _DeleteUserDialogState();
}

class _DeleteUserDialogState extends ConsumerState<DeleteUserDialog> {
  final _confirmId = TextEditingController();
  final _reason = TextEditingController();
  bool _busy = false;
  Object? _error;

  @override
  void initState() {
    super.initState();
    _confirmId.addListener(() => setState(() {}));
    _reason.addListener(() => setState(() {}));
  }

  @override
  void dispose() {
    _confirmId.dispose();
    _reason.dispose();
    super.dispose();
  }

  bool get _ready => _confirmId.text.trim() == widget.user.publicUserId && _reason.text.trim().isNotEmpty;

  Future<void> _delete() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final n = await ref
          .read(usersRepositoryProvider)
          .permanentlyDelete(widget.user.id, confirmPublicUserId: _confirmId.text.trim(), reason: _reason.text.trim());
      if (!mounted) return;
      Navigator.pop(context, true);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text('User deleted. $n PTT recording(s) deleted; complete meeting recordings were not modified.'),
        ),
      );
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Permanently delete user?'),
      content: SizedBox(
        width: 480,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 12)],
            const Text(
              'This cannot be undone. The user\'s personal data is removed and the account is shown as '
              '"Deleted User". Their individual PTT recordings are deleted. Complete meeting recordings are '
              'kept and are not modified.',
            ),
            const SizedBox(height: 16),
            TextField(
              key: const Key('delete-confirm-id'),
              controller: _confirmId,
              decoration: InputDecoration(labelText: 'Type the User ID (${widget.user.publicUserId}) to confirm'),
            ),
            const SizedBox(height: 12),
            TextField(
              key: const Key('delete-reason'),
              controller: _reason,
              maxLines: 2,
              decoration: const InputDecoration(labelText: 'Reason (recorded in the audit log)'),
            ),
          ],
        ),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('Cancel')),
        FilledButton(
          key: const Key('delete-submit'),
          style: FilledButton.styleFrom(backgroundColor: Theme.of(context).colorScheme.error),
          onPressed: _ready && !_busy ? _delete : null,
          child: const Text('Delete permanently'),
        ),
      ],
    );
  }
}
