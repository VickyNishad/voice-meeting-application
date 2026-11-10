import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/models/models.dart';
import '../../di/providers.dart';
import '../../shared/layout.dart';
import '../../shared/widgets.dart';
import '../auth/session_controller.dart';

/// Own profile (ADR-0004): display name, mobile and organization are
/// self-service; email changes need the current password and verification;
/// username, role and status are read-only here.
class ProfilePage extends ConsumerStatefulWidget {
  const ProfilePage({super.key});

  @override
  ConsumerState<ProfilePage> createState() => _ProfilePageState();
}

class _ProfilePageState extends ConsumerState<ProfilePage> {
  late Future<AdminAccount> _future = ref.read(authRepositoryProvider).me();

  void _reload() => setState(() => _future = ref.read(authRepositoryProvider).me());

  @override
  Widget build(BuildContext context) {
    return PageFrame(
      title: 'My profile',
      child: AsyncView<AdminAccount>(
        future: _future,
        onRetry: _reload,
        cacheKey: 'me',
        builder: (context, admin) {
          final role = admin.isSuperAdmin ? 'Super Admin' : 'Admin';
          final idLabel = admin.isSuperAdmin ? 'Username' : 'User ID';
          final idValue = admin.isSuperAdmin ? admin.username : (admin.userId ?? '—');
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              ProfileHeaderCard(
                name: admin.displayName,
                badges: [
                  StatusChip(admin.status),
                  Pill(role, icon: admin.isSuperAdmin ? Icons.admin_panel_settings_outlined : Icons.person_outline),
                ],
                subtitle: [
                  '$idLabel $idValue',
                  if (admin.organizationName != null) admin.organizationName!,
                  'Member since ${formatDateTime(admin.createdAt)}',
                ].join(' · '),
              ),
              const SizedBox(height: 20),
              TwoColumn(
                main: [
                  SectionCard(
                    icon: Icons.person_outline,
                    title: 'Personal details',
                    subtitle: 'How you appear to your team',
                    child: _ProfileForm(
                      admin: admin,
                      onSaved: (a) {
                        ref.read(sessionProvider.notifier).updateAdmin(a);
                        _reload();
                      },
                    ),
                  ),
                  // Regular Admins have no email address (sign-in is User ID + password).
                  if (admin.isSuperAdmin)
                    SectionCard(
                      icon: Icons.alternate_email,
                      title: 'Email address',
                      subtitle: 'Used for sign-in recovery and notices',
                      child: _EmailChange(admin: admin, onRequested: _reload),
                    ),
                ],
                side: [
                  SectionCard(
                    icon: Icons.badge_outlined,
                    title: 'Account',
                    subtitle: 'Managed by the system',
                    child: InfoGrid(maxColumns: 1, [
                      InfoItem(idLabel, idValue, icon: Icons.tag, copyable: true),
                      InfoItem('Role', role, icon: Icons.workspace_premium_outlined),
                      if (admin.isSuperAdmin) InfoItem('Email', admin.email ?? '—', icon: Icons.mail_outline),
                      InfoItem('Member since', formatDateTime(admin.createdAt), icon: Icons.calendar_today_outlined),
                      InfoItem('Last sign-in', formatDateTime(admin.lastLoginAt), icon: Icons.login),
                    ]),
                  ),
                  SectionCard(
                    icon: Icons.lock_outline,
                    title: 'Security',
                    child: ActionRow(
                      title: 'Password',
                      description: 'Change the password you sign in with.',
                      action: OutlinedButton(
                        onPressed: () => context.go('/change-password'),
                        child: const Text('Change password'),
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

class _ProfileForm extends ConsumerStatefulWidget {
  const _ProfileForm({required this.admin, required this.onSaved});
  final AdminAccount admin;
  final ValueChanged<AdminAccount> onSaved;

  @override
  ConsumerState<_ProfileForm> createState() => _ProfileFormState();
}

class _ProfileFormState extends ConsumerState<_ProfileForm> {
  final _form = GlobalKey<FormState>();
  late final _name = TextEditingController(text: widget.admin.displayName);
  late final _mobile = TextEditingController(text: widget.admin.mobileNumber ?? '');
  late final _org = TextEditingController(text: widget.admin.organizationName ?? '');
  bool _busy = false;
  Object? _error;

  @override
  void dispose() {
    _name.dispose();
    _mobile.dispose();
    _org.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    if (!_form.currentState!.validate()) return;
    final a = widget.admin;
    String? opt(String v) => v.trim().isEmpty ? null : v.trim();
    final changes = <String, Object?>{
      if (_name.text.trim() != a.displayName) 'displayName': _name.text.trim(),
      if (opt(_mobile.text) != a.mobileNumber) 'mobileNumber': opt(_mobile.text),
      if (opt(_org.text) != a.organizationName) 'organizationName': opt(_org.text),
    };
    if (changes.isEmpty) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final updated = await ref.read(profileRepositoryProvider).update(changes);
      widget.onSaved(updated);
      if (mounted) ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('Profile updated')));
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Form(
      key: _form,
      child: ConstrainedBox(
        constraints: const BoxConstraints(),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 12)],
            TextFormField(
              key: const Key('profile-name'),
              controller: _name,
              decoration: InputDecoration(labelText: 'Display name', errorText: fieldError(_error, 'displayName')),
              validator: (v) => (v == null || v.trim().isEmpty) ? 'Display name is required' : null,
            ),
            const SizedBox(height: 12),
            TextFormField(
              controller: _mobile,
              keyboardType: TextInputType.phone,
              decoration: InputDecoration(
                labelText: 'Mobile number (optional)',
                helperText: mobileHint,
                errorText: fieldError(_error, 'mobileNumber'),
              ),
              validator: (v) => validateIndianMobile(v, optional: true),
            ),
            const SizedBox(height: 12),
            TextFormField(
              controller: _org,
              decoration: InputDecoration(
                labelText: 'Organization (optional)',
                errorText: fieldError(_error, 'organizationName'),
              ),
            ),
            const SizedBox(height: 16),
            Align(
              alignment: Alignment.centerRight,
              child: FilledButton(onPressed: _busy ? null : _save, child: const Text('Save changes')),
            ),
          ],
        ),
      ),
    );
  }
}

class _EmailChange extends ConsumerStatefulWidget {
  const _EmailChange({required this.admin, required this.onRequested});
  final AdminAccount admin;
  final VoidCallback onRequested;

  @override
  ConsumerState<_EmailChange> createState() => _EmailChangeState();
}

class _EmailChangeState extends ConsumerState<_EmailChange> {
  final _form = GlobalKey<FormState>();
  final _email = TextEditingController();
  final _password = TextEditingController();
  bool _busy = false;
  Object? _error;

  @override
  void dispose() {
    _email.dispose();
    _password.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (!_form.currentState!.validate()) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final pending = await ref.read(profileRepositoryProvider).requestEmailChange(_email.text.trim(), _password.text);
      _password.clear();
      _email.clear();
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('Verification link sent to $pending. The change applies after you confirm it.')),
        );
      }
      widget.onRequested();
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final a = widget.admin;
    return ConstrainedBox(
      constraints: const BoxConstraints(),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          InfoGrid([InfoItem('Current email', a.email ?? '—', icon: Icons.mail_outline)]),
          if (a.pendingEmail != null) ...[
            const SizedBox(height: 8),
            NoticeBanner(
              title: 'Change pending verification',
              message:
                  'A link was sent to ${a.pendingEmail}. Your email stays ${a.email} until you open it'
                  ' (expires ${formatDateTime(a.pendingEmailExpiresAt)}).',
            ),
          ],
          const SizedBox(height: 12),
          if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 12)],
          Form(
            key: _form,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                TextFormField(
                  controller: _email,
                  keyboardType: TextInputType.emailAddress,
                  decoration: InputDecoration(labelText: 'New email', errorText: fieldError(_error, 'newEmail')),
                  validator: (v) => (v == null || !v.contains('@')) ? 'Enter a valid email address' : null,
                ),
                const SizedBox(height: 12),
                TextFormField(
                  controller: _password,
                  obscureText: true,
                  decoration: InputDecoration(
                    labelText: 'Current password',
                    helperText: 'Required to change your email address.',
                    errorText: fieldError(_error, 'currentPassword'),
                  ),
                  validator: (v) => (v == null || v.isEmpty) ? 'Enter your current password' : null,
                ),
                const SizedBox(height: 16),
                Align(
                  alignment: Alignment.centerRight,
                  child: FilledButton(onPressed: _busy ? null : _submit, child: const Text('Send verification link')),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
