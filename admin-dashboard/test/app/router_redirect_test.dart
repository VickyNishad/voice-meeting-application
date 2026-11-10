import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/app/router/app_router.dart';
import 'package:voicemeeting_admin/core/models/models.dart';
import 'package:voicemeeting_admin/features/auth/session_controller.dart';

import '../support/fake_backend.dart';

SessionState signedIn({String role = 'ADMIN', bool mustChange = false}) =>
    SessionState.signedIn(AdminAccount.fromJson(adminJson(role: role, mustChange: mustChange)));

void main() {
  String? r(SessionState s, String url) => redirectFor(s, Uri.parse(url));

  test('signed-out users are sent to login, keeping the target', () {
    const out = SessionState.signedOut();
    expect(r(out, '/'), '/login');
    expect(r(out, '/users/u1'), '/login?from=%2Fusers%2Fu1');
    for (final p in ['/login', '/forgot-password', '/reset-password', '/accept-invitation', '/verify-email']) {
      expect(r(out, p), isNull, reason: p);
    }
  });

  test('while restoring the session nothing redirects', () {
    const s = SessionState.restoring();
    expect(r(s, '/users'), isNull);
    expect(r(s, '/login'), isNull);
  });

  test('temporary password forces the change-password page everywhere', () {
    final s = signedIn(mustChange: true);
    expect(r(s, '/'), '/change-password');
    expect(r(s, '/users'), '/change-password');
    expect(r(s, '/change-password'), isNull);
  });

  test('after login the user returns to the target, never to another origin', () {
    final s = signedIn();
    expect(r(s, '/login?from=%2Fusers'), '/users');
    expect(r(s, '/login?from=%2F%2Fevil.example'), '/meetings');
    expect(r(s, '/login?from=https%3A%2F%2Fevil.example'), '/meetings');
  });

  test('role-gated areas', () {
    expect(r(signedIn(), '/admins'), '/meetings');
    expect(r(signedIn(), '/admins/a2'), '/meetings');
    expect(r(signedIn(role: 'SUPER_ADMIN'), '/admins'), isNull);
    expect(r(signedIn(role: 'SUPER_ADMIN'), '/meetings'), '/admins');
    expect(r(signedIn(), '/meetings'), isNull);
  });

  test('Overview, retention, audit log and notifications are gone: each role lands on its home', () {
    expect(r(signedIn(), '/'), '/meetings');
    expect(r(signedIn(role: 'SUPER_ADMIN'), '/'), '/admins');
    for (final p in ['/retention', '/audit', '/notifications']) {
      expect(r(signedIn(), p), '/meetings');
      expect(r(signedIn(role: 'SUPER_ADMIN'), p), '/admins');
    }
    expect(r(signedIn(), '/login'), '/meetings');
    expect(r(signedIn(role: 'SUPER_ADMIN'), '/login'), '/admins');
  });

  test('email-link token is read from the URL fragment', () {
    expect(tokenFrom(Uri.parse('https://admin.test/reset-password#token=abc123')), 'abc123');
    expect(tokenFrom(Uri.parse('https://admin.test/verify-email?token=q1')), 'q1');
    expect(tokenFrom(Uri.parse('https://admin.test/reset-password')), isNull);

    // The router rewrote the address bar without the fragment: use the launch URL.
    launchUri = Uri.parse('https://admin.test/accept-invitation#token=inv42');
    expect(linkToken(Uri.parse('/accept-invitation')), 'inv42');
    expect(linkToken(Uri.parse('/reset-password')), isNull); // other page: not reused
    launchUri = null;
  });
}
