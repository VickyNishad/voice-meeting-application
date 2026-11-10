import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../app/app.dart';
import '../../app/theme/app_theme.dart';
import '../../di/providers.dart';
import '../../shared/widgets.dart';
import 'session_controller.dart';

/// Centered card used by every unauthenticated page.
class AuthCard extends StatelessWidget {
  const AuthCard({super.key, required this.title, required this.children});

  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final form = Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(24),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 420),
          child: Card(
            child: Padding(
              padding: const EdgeInsets.all(32),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Row(
                    children: [
                      const _AuthLogo(size: 30),
                      const SizedBox(width: 10),
                      Text(App.title, style: Theme.of(context).textTheme.labelLarge?.copyWith(color: scheme.primary)),
                    ],
                  ),
                  const SizedBox(height: 20),
                  Text(title, style: Theme.of(context).textTheme.headlineSmall),
                  const SizedBox(height: 24),
                  ...children,
                ],
              ),
            ),
          ),
        ),
      ),
    );
    return Scaffold(
      body: LayoutBuilder(
        builder: (context, c) {
          if (c.maxWidth < 960) return form;
          return Row(
            children: [
              const Expanded(flex: 5, child: _AuthBrandPanel()),
              Expanded(flex: 6, child: form),
            ],
          );
        },
      ),
    );
  }
}

/// Left panel of the sign-in pages on wide screens.
class _AuthBrandPanel extends StatelessWidget {
  const _AuthBrandPanel();

  @override
  Widget build(BuildContext context) {
    return Container(
      decoration: const BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
          colors: [Brand.navy, Color(0xFF141B3A), Color(0xFF1E1B4B)],
        ),
      ),
      padding: const EdgeInsets.all(48),
      child: const Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              _AuthLogo(size: 40),
              SizedBox(width: 12),
              Text(
                'VoiceMeeting',
                style: TextStyle(color: Colors.white, fontSize: 18, fontWeight: FontWeight.w700),
              ),
            ],
          ),
          Spacer(),
          Text(
            'Run your voice meetings\nwith confidence.',
            style: TextStyle(
              color: Colors.white,
              fontSize: 34,
              height: 1.2,
              fontWeight: FontWeight.w700,
              letterSpacing: -0.6,
            ),
          ),
          SizedBox(height: 16),
          Text(
            'Manage users, host live meetings and keep every session under control from one console.',
            style: TextStyle(color: Brand.navyText, fontSize: 15, height: 1.5),
          ),
          Spacer(),
          Text('Admin console', style: TextStyle(color: Color(0xFF64748B), fontSize: 12.5)),
        ],
      ),
    );
  }
}

class _AuthLogo extends StatelessWidget {
  const _AuthLogo({required this.size});
  final double size;

  @override
  Widget build(BuildContext context) {
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(gradient: Brand.markGradient, borderRadius: BorderRadius.circular(size * 0.28)),
      child: Icon(Icons.graphic_eq_rounded, color: Colors.white, size: size * 0.58),
    );
  }
}

class LoginPage extends ConsumerStatefulWidget {
  const LoginPage({super.key});

  @override
  ConsumerState<LoginPage> createState() => _LoginPageState();
}

class _LoginPageState extends ConsumerState<LoginPage> {
  final _form = GlobalKey<FormState>();
  final _username = TextEditingController();
  final _password = TextEditingController();
  bool _busy = false;
  bool _obscure = true;
  Object? _error;

  @override
  void dispose() {
    _username.dispose();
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
      await ref.read(sessionProvider.notifier).login(_username.text, _password.text);
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final expired = ref.watch(sessionProvider.select((s) => s.expired));
    return AuthCard(
      title: 'Sign in',
      children: [
        if (expired && _error == null) ...[
          const NoticeBanner(title: 'Session ended', message: 'Your session expired. Please sign in again.'),
          const SizedBox(height: 16),
        ],
        if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 16)],
        AutofillGroup(
          child: Form(
            key: _form,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                TextFormField(
                  key: const Key('login-username'),
                  controller: _username,
                  decoration: const InputDecoration(
                    labelText: 'User ID',
                    hintText: 'ADM100001',
                    helperText: 'Admins: your User ID. Super Admin: your username.',
                    helperMaxLines: 2,
                  ),
                  autofillHints: const [AutofillHints.username],
                  textInputAction: TextInputAction.next,
                  validator: (v) => (v == null || v.trim().isEmpty) ? 'Enter your User ID' : null,
                ),
                const SizedBox(height: 16),
                TextFormField(
                  key: const Key('login-password'),
                  controller: _password,
                  obscureText: _obscure,
                  decoration: InputDecoration(
                    labelText: 'Password',
                    suffixIcon: IconButton(
                      tooltip: _obscure ? 'Show password' : 'Hide password',
                      icon: Icon(_obscure ? Icons.visibility : Icons.visibility_off),
                      onPressed: () => setState(() => _obscure = !_obscure),
                    ),
                  ),
                  autofillHints: const [AutofillHints.password],
                  onFieldSubmitted: (_) => _busy ? null : _submit(),
                  validator: (v) => (v == null || v.isEmpty) ? 'Enter your password' : null,
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 24),
        FilledButton(
          key: const Key('login-submit'),
          onPressed: _busy ? null : _submit,
          child: _busy
              ? const SizedBox(height: 20, width: 20, child: CircularProgressIndicator(strokeWidth: 2))
              : const Text('Sign in'),
        ),
        const SizedBox(height: 8),
        Text(
          'Forgot your password? Admins: ask your Super Admin to reset it.',
          textAlign: TextAlign.center,
          style: Theme.of(context).textTheme.bodySmall,
        ),
        TextButton(
          key: const Key('super-admin-forgot'),
          onPressed: () => context.go('/forgot-password'),
          child: const Text('Super Admin: reset password by email'),
        ),
      ],
    );
  }
}

/// New-password form shared by change-password, reset and invitation pages.
class NewPasswordFields extends StatefulWidget {
  const NewPasswordFields({super.key, required this.controller, this.error});

  final TextEditingController controller;
  final String? error;

  @override
  State<NewPasswordFields> createState() => _NewPasswordFieldsState();
}

class _NewPasswordFieldsState extends State<NewPasswordFields> {
  final _confirm = TextEditingController();

  @override
  void dispose() {
    _confirm.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        TextFormField(
          key: const Key('new-password'),
          controller: widget.controller,
          obscureText: true,
          autofillHints: const [AutofillHints.newPassword],
          decoration: InputDecoration(labelText: 'New password', helperText: passwordHint, errorText: widget.error),
          validator: validatePassword,
        ),
        const SizedBox(height: 16),
        TextFormField(
          key: const Key('confirm-password'),
          controller: _confirm,
          obscureText: true,
          decoration: const InputDecoration(labelText: 'Confirm new password'),
          validator: (v) => v != widget.controller.text ? 'Passwords do not match' : null,
        ),
      ],
    );
  }
}

/// Required after signing in with a temporary password (the backend blocks
/// every other action with PASSWORD_CHANGE_REQUIRED until this is done).
class ChangePasswordPage extends ConsumerStatefulWidget {
  const ChangePasswordPage({super.key});

  @override
  ConsumerState<ChangePasswordPage> createState() => _ChangePasswordPageState();
}

class _ChangePasswordPageState extends ConsumerState<ChangePasswordPage> {
  final _form = GlobalKey<FormState>();
  final _current = TextEditingController();
  final _next = TextEditingController();
  bool _busy = false;
  Object? _error;

  @override
  void dispose() {
    _current.dispose();
    _next.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (!_form.currentState!.validate()) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(sessionProvider.notifier).changePassword(_current.text, _next.text);
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(const SnackBar(content: Text('Password changed. Other sessions were signed out.')));
        context.go('/');
      }
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final forced = ref.watch(sessionProvider.select((s) => s.mustChangePassword));
    return AuthCard(
      title: forced ? 'Set a new password' : 'Change password',
      children: [
        if (forced) ...[
          const NoticeBanner(
            title: 'Temporary password',
            message: 'You signed in with a temporary password. Choose a new password to continue.',
            warning: true,
          ),
          const SizedBox(height: 16),
        ],
        if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 16)],
        Form(
          key: _form,
          child: Column(
            children: [
              TextFormField(
                key: const Key('current-password'),
                controller: _current,
                obscureText: true,
                autofillHints: const [AutofillHints.password],
                decoration: InputDecoration(
                  labelText: 'Current password',
                  errorText: fieldError(_error, 'currentPassword'),
                ),
                validator: (v) => (v == null || v.isEmpty) ? 'Enter your current password' : null,
              ),
              const SizedBox(height: 16),
              NewPasswordFields(controller: _next, error: fieldError(_error, 'newPassword')),
            ],
          ),
        ),
        const SizedBox(height: 24),
        FilledButton(onPressed: _busy ? null : _submit, child: const Text('Change password')),
        TextButton(onPressed: () => ref.read(sessionProvider.notifier).logout(), child: const Text('Sign out')),
      ],
    );
  }
}

class ForgotPasswordPage extends ConsumerStatefulWidget {
  const ForgotPasswordPage({super.key});

  @override
  ConsumerState<ForgotPasswordPage> createState() => _ForgotPasswordPageState();
}

class _ForgotPasswordPageState extends ConsumerState<ForgotPasswordPage> {
  final _email = TextEditingController();
  bool _busy = false;
  bool _sent = false;
  Object? _error;

  @override
  void dispose() {
    _email.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (_email.text.trim().isEmpty) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(authRepositoryProvider).requestPasswordReset(_email.text.trim());
      if (mounted) setState(() => _sent = true);
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AuthCard(
      title: 'Super Admin password reset',
      children: [
        if (_sent)
          // Same message whether or not the address exists (no account enumeration).
          const NoticeBanner(
            title: 'Check your email',
            message: 'If the Super Admin account uses this address, a reset link has been sent.',
          )
        else ...[
          const Text(
            'Only the Super Admin can reset a password by email. Admins: ask your Super Admin to reset your password.',
          ),
          const SizedBox(height: 16),
          if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 16)],
          TextField(
            controller: _email,
            keyboardType: TextInputType.emailAddress,
            autofillHints: const [AutofillHints.email],
            decoration: const InputDecoration(labelText: 'Super Admin email'),
            onSubmitted: (_) => _submit(),
          ),
          const SizedBox(height: 24),
          FilledButton(onPressed: _busy ? null : _submit, child: const Text('Send reset link')),
        ],
        TextButton(onPressed: () => context.go('/login'), child: const Text('Back to sign in')),
      ],
    );
  }
}

enum TokenAction { resetPassword, acceptInvitation, confirmEmail }

/// Landing page for single-use links sent by email (`?token=...`).
class TokenActionPage extends ConsumerStatefulWidget {
  const TokenActionPage({super.key, required this.action, required this.token});

  final TokenAction action;
  final String? token;

  @override
  ConsumerState<TokenActionPage> createState() => _TokenActionPageState();
}

class _TokenActionPageState extends ConsumerState<TokenActionPage> {
  final _form = GlobalKey<FormState>();
  final _password = TextEditingController();
  bool _busy = false;
  bool _done = false;
  Object? _error;

  @override
  void dispose() {
    _password.dispose();
    super.dispose();
  }

  String get _title => switch (widget.action) {
    TokenAction.resetPassword => 'Choose a new password',
    TokenAction.acceptInvitation => 'Accept invitation',
    TokenAction.confirmEmail => 'Confirm email change',
  };

  Future<void> _submit() async {
    if (widget.action != TokenAction.confirmEmail && !_form.currentState!.validate()) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final token = widget.token!;
      switch (widget.action) {
        case TokenAction.resetPassword:
          await ref.read(authRepositoryProvider).confirmPasswordReset(token, _password.text);
        case TokenAction.acceptInvitation:
          await ref.read(sessionProvider.notifier).acceptInvitation(token, _password.text);
        case TokenAction.confirmEmail:
          await ref.read(authRepositoryProvider).confirmEmailChange(token);
      }
      if (mounted) setState(() => _done = true);
    } catch (e) {
      if (mounted) setState(() => _error = e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final token = widget.token;
    if (token == null || token.isEmpty) {
      return AuthCard(
        title: _title,
        children: [
          const NoticeBanner(
            title: 'Invalid link',
            message: 'This link is incomplete. Open the link from the email again.',
            warning: true,
          ),
          TextButton(onPressed: () => context.go('/login'), child: const Text('Back to sign in')),
        ],
      );
    }
    if (_done) {
      final message = switch (widget.action) {
        TokenAction.resetPassword => 'Your password has been reset. Please sign in.',
        TokenAction.acceptInvitation => 'Your account is ready.',
        TokenAction.confirmEmail => 'Your email address has been updated.',
      };
      return AuthCard(
        title: _title,
        children: [
          NoticeBanner(title: 'Done', message: message),
          const SizedBox(height: 16),
          FilledButton(onPressed: () => context.go('/'), child: const Text('Continue')),
        ],
      );
    }
    return AuthCard(
      title: _title,
      children: [
        if (_error != null) ...[ErrorBanner(_error!), const SizedBox(height: 16)],
        if (widget.action == TokenAction.confirmEmail)
          const Text('Confirm that this email address should be used for your account.')
        else
          Form(
            key: _form,
            child: NewPasswordFields(controller: _password, error: fieldError(_error, 'newPassword')),
          ),
        const SizedBox(height: 24),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: Text(widget.action == TokenAction.confirmEmail ? 'Confirm' : 'Save password'),
        ),
      ],
    );
  }
}
