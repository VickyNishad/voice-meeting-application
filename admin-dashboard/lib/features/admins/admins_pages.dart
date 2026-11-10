import 'dart:math';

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
import '../retention/retention_page.dart';

void _copy(BuildContext context, String label, String value) {
  Clipboard.setData(ClipboardData(text: value));
  ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('$label copied')));
}

// ===========================================================================
// List
// ===========================================================================

/// Super Admin: all Admin (Host) accounts.
class AdminsPage extends ConsumerStatefulWidget {
  const AdminsPage({super.key});

  @override
  ConsumerState<AdminsPage> createState() => _AdminsPageState();
}

class _AdminsPageState extends ConsumerState<AdminsPage> {
  static const _pageSize = 50;
  final _search = TextEditingController();
  String? _status;
  int _page = 1;
  late Future<PageResult<AdminAccount>> _future = _load();
  late Future<_Counts> _counts = _loadCounts();

  Future<PageResult<AdminAccount>> _load() =>
      ref.read(adminsRepositoryProvider).list(page: _page, pageSize: _pageSize, status: _status);

  /// Totals from the server (one small request per status).
  Future<_Counts> _loadCounts() async {
    final repo = ref.read(adminsRepositoryProvider);
    final r = await Future.wait([
      repo.list(pageSize: 1),
      repo.list(pageSize: 1, status: 'ACTIVE'),
      repo.list(pageSize: 1, status: 'DEACTIVATED'),
    ]);
    return _Counts(r[0].total, r[1].total, r[2].total);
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

  Future<void> _add() async {
    final created = await showDialog<(AdminAccount, String)>(context: context, builder: (_) => const _NewAdminDialog());
    if (created == null || !mounted) return;
    final (a, password) = created;
    _reload(page: 1, counts: true);
    await showSecretOnce(
      context,
      title: 'Admin created',
      secret: 'User ID: ${a.userId}\nTemporary password: $password',
      note:
          'Give ${a.displayName} this User ID and temporary password through a secure channel. '
          'They sign in with the User ID and must choose a new password at first sign-in. '
          'The password is not shown again.',
    );
  }

  /// Filters the loaded page (the Admins API has no text search).
  List<AdminAccount> _filter(List<AdminAccount> items) {
    final q = _search.text.trim().toLowerCase().replaceAll('-', '');
    if (q.isEmpty) return items;
    return [
      for (final a in items)
        if ([
          a.displayName,
          a.userId ?? '',
          a.organizationName ?? '',
          a.mobileNumber ?? '',
        ].any((f) => f.toLowerCase().replaceAll('-', '').contains(q)))
          a,
    ];
  }

  @override
  Widget build(BuildContext context) {
    ref.listen(adminsVersionProvider, (_, _) => _reload(counts: true));
    final s = StatusColors.of(context);
    return PageFrame(
      title: 'Admins',
      actions: [
        FilledButton.icon(
          key: const Key('create-admin'),
          onPressed: _add,
          icon: const Icon(Icons.person_add_alt_1_rounded),
          label: const Text('Create admin'),
        ),
      ],
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          FutureBuilder<_Counts>(
            future: _counts,
            builder: (context, snap) => StatGrid([
              StatTile(
                icon: Icons.groups_2_outlined,
                label: 'Total admins',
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
                fieldKey: const Key('admins-search'),
                controller: _search,
                hint: 'Search name, User ID, organization or mobile',
                onChanged: () => setState(() {}),
              ),
              trailing: [
                SegmentedButton<String>(
                  key: const Key('admins-status'),
                  showSelectedIcon: false,
                  segments: const [
                    ButtonSegment(value: '', label: Text('All')),
                    ButtonSegment(value: 'ACTIVE', label: Text('Active')),
                    ButtonSegment(value: 'DEACTIVATED', label: Text('Deactivated')),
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
            child: AsyncView<PageResult<AdminAccount>>(
              future: _future,
              onRetry: _reload,
              cacheKey: 'admins:$_page:${_status ?? ''}',
              builder: (context, page) {
                final items = _filter(page.items);
                return Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    if (page.items.isEmpty && _status == null)
                      EmptyState(
                        icon: Icons.admin_panel_settings_outlined,
                        title: 'No admins yet',
                        message: 'Create the first Admin. Each Admin hosts meetings for their own users.',
                        action: FilledButton.icon(
                          onPressed: _add,
                          icon: const Icon(Icons.person_add_alt_1_rounded),
                          label: const Text('Create admin'),
                        ),
                      )
                    else if (items.isEmpty)
                      const EmptyState(
                        icon: Icons.search_off_rounded,
                        title: 'No matching admins',
                        message: 'Try another search term or status filter.',
                      )
                    else
                      DataList<AdminAccount>(
                        columns: const [
                          DataColumnSpec('Admin', flex: 5),
                          DataColumnSpec('User ID'),
                          DataColumnSpec('Status'),
                          DataColumnSpec('Last sign-in'),
                          DataColumnSpec('Created'),
                        ],
                        items: items,
                        rowKey: (a) => Key('admin-row-${a.id}'),
                        onTap: (a) => context.go('/admins/${a.id}'),
                        cells: (a) => [
                          _identity(a),
                          a.userId == null
                              ? const Text('—')
                              : IdTag(a.userId!, onCopy: () => _copy(context, 'User ID', a.userId!)),
                          StatusChip(a.status),
                          Tooltip(message: formatDateTime(a.lastLoginAt), child: Text(relativeTime(a.lastLoginAt))),
                          Text(formatDateTime(a.createdAt).split(' ').first),
                        ],
                        card: (a) => Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Row(
                              children: [
                                Expanded(child: _identity(a)),
                                StatusChip(a.status),
                              ],
                            ),
                            const SizedBox(height: Space.xs),
                            Wrap(
                              spacing: Space.md,
                              runSpacing: Space.xxs,
                              crossAxisAlignment: WrapCrossAlignment.center,
                              children: [
                                if (a.userId != null) IdTag(a.userId!),
                                Text(
                                  'Last sign-in: ${relativeTime(a.lastLoginAt)}',
                                  style: Theme.of(context).textTheme.bodySmall,
                                ),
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
                );
              },
            ),
          ),
        ],
      ),
    );
  }

  Widget _identity(AdminAccount a) => IdentityCell(
    avatar: InitialsAvatar(a.displayName, size: 36, muted: a.status != 'ACTIVE'),
    title: a.displayName,
    subtitle: a.organizationName ?? 'No organization',
  );
}

class _Counts {
  const _Counts(this.total, this.active, this.deactivated);
  final int total;
  final int active;
  final int deactivated;
}

// ===========================================================================
// Create dialog
// ===========================================================================

/// Creates a regular Admin. The system generates the sign-in User ID; the Super
/// Admin sets the initial (temporary) password. No email, mobile or username.
class _NewAdminDialog extends ConsumerStatefulWidget {
  const _NewAdminDialog();

  @override
  ConsumerState<_NewAdminDialog> createState() => _NewAdminDialogState();
}

class _NewAdminDialogState extends ConsumerState<_NewAdminDialog> {
  // Unambiguous characters (no 0/O, 1/l/I), like the server's generator.
  static const _alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
  final _form = GlobalKey<FormState>();
  final _name = TextEditingController();
  final _password = TextEditingController();
  bool _busy = false;
  bool _show = false;
  Object? _error;

  @override
  void dispose() {
    for (final c in [_name, _password]) {
      c.dispose();
    }
    super.dispose();
  }

  void _generate() {
    final r = Random.secure();
    setState(() {
      _password.text = List.generate(passwordLength, (_) => _alphabet[r.nextInt(_alphabet.length)]).join();
      _show = true;
    });
  }

  Future<void> _submit() async {
    if (!_form.currentState!.validate()) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final a = await ref
          .read(adminsRepositoryProvider)
          .create(displayName: _name.text.trim(), temporaryPassword: _password.text);
      if (mounted) Navigator.pop(context, (a, _password.text));
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final scheme = Theme.of(context).colorScheme;
    return AlertDialog(
      titlePadding: const EdgeInsets.fromLTRB(Space.xl, Space.lg, Space.xl, 0),
      title: Row(
        children: [
          Container(
            width: 36,
            height: 36,
            decoration: BoxDecoration(color: scheme.primaryContainer, borderRadius: Radii.control),
            child: Icon(Icons.person_add_alt_1_rounded, size: 20, color: scheme.primary),
          ),
          const SizedBox(width: 14),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text('Create admin'),
                Text('A new Host account', style: text.bodySmall?.copyWith(color: scheme.onSurfaceVariant)),
              ],
            ),
          ),
        ],
      ),
      content: SizedBox(
        width: 480,
        child: Form(
          key: _form,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const SizedBox(height: 4),
                if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 12)],
                Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(color: scheme.primaryContainer, borderRadius: Radii.control),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Icon(Icons.info_outline_rounded, size: 18, color: scheme.primary),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Text(
                          'A unique User ID (e.g. ADM100001) is generated. The Admin signs in with it and '
                          'must replace the temporary password at first sign-in.',
                          style: text.bodySmall?.copyWith(color: scheme.onPrimaryContainer),
                        ),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: Space.md),
                TextFormField(
                  key: const Key('admin-display-name'),
                  controller: _name,
                  autofocus: true,
                  textInputAction: TextInputAction.next,
                  decoration: InputDecoration(
                    labelText: 'Display name',
                    prefixIcon: const Icon(Icons.badge_outlined),
                    errorText: fieldError(_error, 'displayName'),
                  ),
                  validator: (v) => (v == null || v.trim().isEmpty) ? 'Required' : null,
                ),
                const SizedBox(height: Space.sm),
                TextFormField(
                  key: const Key('admin-password'),
                  controller: _password,
                  obscureText: !_show,
                  maxLength: passwordLength,
                  onFieldSubmitted: (_) => _busy ? null : _submit(),
                  decoration: InputDecoration(
                    labelText: 'Temporary password',
                    prefixIcon: const Icon(Icons.lock_outline_rounded),
                    helperText: passwordHint,
                    counterText: '',
                    errorText: fieldError(_error, 'temporaryPassword'),
                    suffixIcon: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        IconButton(
                          tooltip: _show ? 'Hide password' : 'Show password',
                          icon: Icon(_show ? Icons.visibility_off_outlined : Icons.visibility_outlined),
                          onPressed: () => setState(() => _show = !_show),
                        ),
                        TextButton(
                          key: const Key('admin-generate-password'),
                          onPressed: _generate,
                          child: const Text('Generate'),
                        ),
                        const SizedBox(width: 4),
                      ],
                    ),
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
        FilledButton.icon(
          key: const Key('admin-submit'),
          onPressed: _busy ? null : _submit,
          icon: _busy
              ? const SizedBox(width: 16, height: 16, child: CircularProgressIndicator(strokeWidth: 2))
              : const Icon(Icons.check_rounded),
          label: const Text('Create admin'),
        ),
      ],
    );
  }
}

// ===========================================================================
// Detail
// ===========================================================================

class _AdminDetail {
  const _AdminDetail(this.admin, this.retention, this.userCount);
  final AdminAccount admin;
  final RetentionStatus? retention;

  /// Users owned by this Admin (all statuses); null if it could not be loaded.
  final int? userCount;
}

/// Super Admin: one Admin, including its retention policy.
class AdminDetailPage extends ConsumerStatefulWidget {
  const AdminDetailPage({super.key, required this.adminId});
  final String adminId;

  @override
  ConsumerState<AdminDetailPage> createState() => _AdminDetailPageState();
}

class _AdminDetailPageState extends ConsumerState<AdminDetailPage> {
  late Future<_AdminDetail> _future = _load();
  Object? _actionError;

  Future<_AdminDetail> _load() async {
    final a = await ref.read(adminsRepositoryProvider).get(widget.adminId);
    // Super Admins have no retention policy or Users of their own.
    if (a.isSuperAdmin) return _AdminDetail(a, null, null);
    final results = await Future.wait<Object?>([
      ref.read(retentionRepositoryProvider).ofAdmin(widget.adminId),
      ref
          .read(usersRepositoryProvider)
          .list(pageSize: 1, adminId: widget.adminId)
          .then<int?>((p) => p.total)
          .catchError((Object _) => null), // informational only
    ]);
    return _AdminDetail(a, results[0] as RetentionStatus?, results[1] as int?);
  }

  void _reload() {
    setState(() => _future = _load());
    ref.read(adminsVersionProvider.notifier).bump();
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
    final repo = ref.read(adminsRepositoryProvider);
    final scheme = Theme.of(context).colorScheme;
    return PageFrame(
      title: 'Admin details',
      actions: [
        TextButton.icon(
          onPressed: () => context.go('/admins'),
          icon: const Icon(Icons.arrow_back),
          label: const Text('All admins'),
        ),
      ],
      child: AsyncView<_AdminDetail>(
        future: _future,
        onRetry: _reload,
        cacheKey: 'admin:${widget.adminId}',
        builder: (context, data) {
          final a = data.admin;
          final retention = data.retention;
          final active = a.status == 'ACTIVE';
          final details = SectionCard(
            icon: Icons.badge_outlined,
            title: 'Account details',
            subtitle: 'Sign-in identity and activity',
            child: InfoGrid([
              InfoItem('User ID', a.userId ?? '—', icon: Icons.tag, copyable: true),
              InfoItem('Organization', a.organizationName ?? '—', icon: Icons.apartment_outlined),
              InfoItem('Mobile number', a.mobileNumber ?? '—', icon: Icons.phone_outlined),
              InfoItem('Users', data.userCount?.toString() ?? '—', icon: Icons.people_outline),
              InfoItem('Created', formatDateTime(a.createdAt), icon: Icons.calendar_today_outlined),
              InfoItem(
                'Last sign-in',
                a.lastLoginAt == null ? 'Never' : formatDateTime(a.lastLoginAt),
                icon: Icons.login_rounded,
              ),
            ]),
          );
          final security = SectionCard(
            icon: Icons.shield_outlined,
            title: 'Security & access',
            subtitle: 'Sign-in and account state',
            child: Column(
              children: [
                ActionRow(
                  title: 'Reset password',
                  description: 'Issues a temporary password and signs the Admin out everywhere.',
                  action: OutlinedButton(
                    key: const Key('reset-admin-password'),
                    child: const Text('Reset'),
                    onPressed: () async {
                      if (!await confirm(
                        context,
                        title: 'Reset password?',
                        message: 'A temporary password is issued and all of their sessions are signed out.',
                        confirmLabel: 'Reset',
                      )) {
                        return;
                      }
                      await _run(() async {
                        final tmp = await repo.resetPassword(a.id);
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
                    description: 'Signs them out and blocks sign-in and hosting until reactivated.',
                    action: OutlinedButton(
                      key: const Key('deactivate-admin'),
                      style: OutlinedButton.styleFrom(
                        foregroundColor: scheme.error,
                        side: BorderSide(color: scheme.error.withValues(alpha: 0.5)),
                      ),
                      child: const Text('Deactivate'),
                      onPressed: () async {
                        if (await confirm(
                          context,
                          title: 'Deactivate ${a.displayName}?',
                          message: 'They are signed out everywhere and cannot sign in until reactivated.',
                          confirmLabel: 'Deactivate',
                          destructive: true,
                        )) {
                          await _run(() => repo.setActive(a.id, active: false));
                        }
                      },
                    ),
                  )
                else
                  ActionRow(
                    title: 'Reactivate account',
                    description: 'Lets the Admin sign in and host meetings again.',
                    action: FilledButton(
                      key: const Key('activate-admin'),
                      child: const Text('Reactivate'),
                      onPressed: () => _run(() => repo.setActive(a.id, active: true)),
                    ),
                  ),
              ],
            ),
          );
          final managedNote = SectionCard(
            icon: Icons.manage_accounts_outlined,
            title: 'Managed by the Admin',
            subtitle: 'Profile fields',
            child: Text(
              'Display name, mobile number and organization are maintained by the Admin in their own profile. '
              'Admins sign in with their User ID.',
              style: Theme.of(
                context,
              ).textTheme.bodyMedium?.copyWith(color: Theme.of(context).colorScheme.onSurfaceVariant),
            ),
          );
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (_actionError != null) ...[ErrorBanner(_actionError!), const SizedBox(height: 16)],
              ProfileHeaderCard(
                name: a.displayName,
                muted: !active,
                badges: [
                  StatusChip(a.status),
                  Pill(a.isSuperAdmin ? 'Super Admin' : 'Admin · Host', icon: Icons.admin_panel_settings_outlined),
                  if (a.mustChangePassword)
                    Pill('Password change pending', icon: Icons.key_outlined, color: StatusColors.of(context).warning),
                ],
                subtitle: [
                  if (a.userId != null) 'User ID ${a.userId}',
                  if (a.organizationName != null) a.organizationName!,
                  'Member since ${formatDateTime(a.createdAt).split(' ').first}',
                ].join(' · '),
                actions: [
                  if (a.userId != null)
                    OutlinedButton.icon(
                      icon: const Icon(Icons.copy_rounded, size: 18),
                      label: const Text('Copy User ID'),
                      onPressed: () => _copy(context, 'User ID', a.userId!),
                    ),
                ],
              ),
              const SizedBox(height: 20),
              if (a.isSuperAdmin)
                details
              else
                TwoColumn(
                  main: [
                    details,
                    if (retention != null)
                      SectionCard(
                        icon: Icons.inventory_2_outlined,
                        title: 'Recording retention',
                        subtitle: 'How long this Admin\'s recordings are kept',
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            RetentionStatusBanner(status: retention, forSelf: false),
                            const SizedBox(height: 16),
                            RetentionEditor(
                              status: retention,
                              requireReason: true,
                              onSave: (days, reason) async {
                                final s = await ref.read(retentionRepositoryProvider).setForAdmin(a.id, days, reason);
                                if (context.mounted) {
                                  ScaffoldMessenger.of(
                                    context,
                                  ).showSnackBar(const SnackBar(content: Text('Retention policy saved.')));
                                }
                                _reload();
                                return s;
                              },
                            ),
                          ],
                        ),
                      ),
                  ],
                  side: [security, managedNote],
                ),
            ],
          );
        },
      ),
    );
  }
}
