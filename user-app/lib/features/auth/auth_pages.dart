import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/theme/theme_picker.dart';
import '../../app/theme/vm_themes.dart';
import '../../app/theme/vm_tokens.dart';
import '../../core/errors/api_exception.dart';
import '../../di/providers.dart';
import '../../shared/widgets.dart';
import 'login_style.dart';
import 'session_controller.dart';

/// Sign-in: User ID + Password + one Login button — nothing else (decision
/// 2026-11-08: no mobile, email, OTP, registration, password recovery, social
/// or guest login; Users are created and reset by their Admin).
///
/// Opened from an access link ([linkCode]) the page is only reached when the
/// device has no saved session; the link is an entry point, never a credential
/// (ADR-0001 §1). An invalid link is reported, but the form still works.
class LoginPage extends ConsumerStatefulWidget {
  const LoginPage({super.key, this.linkCode});

  final String? linkCode;

  @override
  ConsumerState<LoginPage> createState() => _LoginPageState();
}

class _LoginPageState extends ConsumerState<LoginPage> {
  final _userId = TextEditingController();
  final _password = TextEditingController();
  bool _busy = false;
  bool _obscure = true;
  String? _error;
  bool? _linkValid;
  bool _missingUserId = false;
  bool _missingPassword = false;

  @override
  void initState() {
    super.initState();
    if (widget.linkCode != null) _checkLink(widget.linkCode!);
  }

  @override
  void dispose() {
    _userId.dispose();
    _password.dispose();
    super.dispose();
  }

  Future<void> _checkLink(String code) async {
    try {
      await ref.read(authRepositoryProvider).resolveLink(code);
      if (mounted) setState(() => _linkValid = true);
    } on ApiException {
      if (mounted) setState(() => _linkValid = false);
    }
  }

  Future<void> _submit() async {
    final missingUserId = _userId.text.trim().isEmpty, missingPassword = _password.text.isEmpty;
    setState(() {
      _missingUserId = missingUserId;
      _missingPassword = missingPassword;
    });
    if (missingUserId || missingPassword) {
      setState(() => _error = 'Enter your User ID and password.');
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(sessionProvider.notifier).loginWithUserId(_userId.text, _password.text);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final expired = ref.watch(sessionProvider.select((s) => s.expired));
    // Visual design: code.txt section 6 in the selected theme (context.vm).
    final t = context.vm;
    return AnnotatedRegion<SystemUiOverlayStyle>(
      // Status-bar icons contrasting with the theme backdrop.
      value: t.overlayStyle,
      child: Scaffold(
        backgroundColor: t.loginBase,
        body: ObsidianBackdrop(
          child: SafeArea(
            child: Stack(
              children: [
                Center(
                  child: SingleChildScrollView(
                    // Vertical room for the theme picker in the top corner.
                    padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 68),
                    child: GlassCard(
                      child: AutofillGroup(
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            const GlassHeading('Login'),
                            const SizedBox(height: 20),
                            if (expired)
                              const GlassNotice('Your session has ended. Please sign in again.', error: false),
                            if (_linkValid == false)
                              const GlassNotice('This access link is invalid or no longer active.'),
                            GlassField(
                              label: 'User ID',
                              error: _missingUserId,
                              icon: Icons.person_outline,
                              child: TextField(
                                key: const Key('userId'),
                                controller: _userId,
                                enabled: !_busy,
                                style: glassInputStyleOf(context),
                                cursorColor: t.accentPrimary,
                                decoration: glassInputDecoration('Enter User ID', tokens: t),
                                autofillHints: const [AutofillHints.username],
                                textCapitalization: TextCapitalization.characters,
                                textInputAction: TextInputAction.next,
                              ),
                            ),
                            const SizedBox(height: 14),
                            GlassField(
                              label: 'Password',
                              error: _missingPassword,
                              icon: Icons.lock_outline,
                              trailing: IconButton(
                                tooltip: _obscure ? 'Show password' : 'Hide password',
                                visualDensity: VisualDensity.compact,
                                iconSize: 15,
                                color: t.textMuted,
                                icon: Icon(_obscure ? Icons.visibility_outlined : Icons.visibility_off_outlined),
                                onPressed: () => setState(() => _obscure = !_obscure),
                              ),
                              child: TextField(
                                key: const Key('password'),
                                controller: _password,
                                enabled: !_busy,
                                obscureText: _obscure,
                                style: glassInputStyleOf(context),
                                cursorColor: t.accentPrimary,
                                decoration: glassInputDecoration('Enter password', tokens: t),
                                autofillHints: const [AutofillHints.password],
                                textInputAction: TextInputAction.done,
                                onSubmitted: (_) => _busy ? null : _submit(),
                              ),
                            ),
                            const SizedBox(height: 14),
                            if (_error != null) GlassNotice(_error!),
                            const SizedBox(height: 4),
                            GlassButton(label: 'Login', busy: _busy, onPressed: _busy ? null : _submit),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
                const Positioned(top: 12, right: 12, child: ThemePicker()),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// Forced after sign-in with a temporary password (the backend blocks
/// everything else until it is changed).
class ChangePasswordPage extends ConsumerStatefulWidget {
  const ChangePasswordPage({super.key});

  @override
  ConsumerState<ChangePasswordPage> createState() => _ChangePasswordPageState();
}

class _ChangePasswordPageState extends ConsumerState<ChangePasswordPage> {
  final _current = TextEditingController();
  final _next = TextEditingController();
  final _confirm = TextEditingController();
  bool _busy = false;
  String? _error;

  @override
  void dispose() {
    for (final c in [_current, _next, _confirm]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> _submit() async {
    if (!RegExp(r'^[A-Za-z0-9]{6}$').hasMatch(_next.text)) {
      setState(() => _error = 'The new password must be exactly 6 letters or digits.');
      return;
    }
    if (_next.text != _confirm.text) {
      setState(() => _error = 'The new passwords do not match.');
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(sessionProvider.notifier).changePassword(_current.text, _next.text);
    } on ApiException catch (e) {
      final field = e.details.isEmpty ? '' : ' (${e.details.map((d) => d.message).join('; ')})';
      setState(() => _error = '${e.message}$field');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Scaffold(
      body: CenteredCard(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text('Choose a new password', style: theme.textTheme.headlineSmall),
            const SizedBox(height: 8),
            const Text('You signed in with a temporary password. Choose your own password to continue.'),
            const SizedBox(height: 16),
            TextField(
              key: const Key('currentPassword'),
              controller: _current,
              obscureText: true,
              textInputAction: TextInputAction.next,
              decoration: const InputDecoration(labelText: 'Temporary password'),
            ),
            const SizedBox(height: 12),
            TextField(
              key: const Key('newPassword'),
              controller: _next,
              obscureText: true,
              textInputAction: TextInputAction.next,
              maxLength: 6,
              decoration: const InputDecoration(labelText: 'New password', helperText: 'Exactly 6 letters or digits, e.g. Ab12cd.'),
            ),
            const SizedBox(height: 12),
            TextField(
              key: const Key('confirmPassword'),
              controller: _confirm,
              obscureText: true,
              textInputAction: TextInputAction.done,
              maxLength: 6,
              decoration: const InputDecoration(labelText: 'Repeat new password'),
              onSubmitted: (_) => _busy ? null : _submit(),
            ),
            if (_error != null) NoticeText(_error!),
            const SizedBox(height: 16),
            FilledButton(
              key: const Key('savePassword'),
              onPressed: _busy ? null : _submit,
              child: const Text('Save password'),
            ),
            TextButton(onPressed: () => ref.read(sessionProvider.notifier).logout(), child: const Text('Sign out')),
          ],
        ),
      ),
    );
  }
}
