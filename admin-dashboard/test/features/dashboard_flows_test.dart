import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/core/models/models.dart';
import 'package:voicemeeting_admin/features/retention/retention_page.dart';
import 'package:voicemeeting_admin/features/users/users_pages.dart';

import '../support/fake_backend.dart';

Map<String, dynamic> body(Object? data) =>
    data is String ? jsonDecode(data) as Map<String, dynamic> : data! as Map<String, dynamic>;

void main() {
  testWidgets('login shows the backend message and request reference on failure', (tester) async {
    final b = FakeBackend()
      ..on('POST', '/api/v1/auth/admin/login', (_) => err(401, 'UNAUTHENTICATED', 'Invalid credentials'));
    await pumpApp(tester, b);
    await signIn(tester);
    expect(find.text('Invalid credentials'), findsOneWidget);
    expect(find.textContaining('req-123'), findsOneWidget);
    expect(b.calls('POST', '/api/v1/auth/admin/login').single.headers.containsKey('Authorization'), isFalse);
  });

  testWidgets('temporary password: sign-in lands on the forced change-password page', (tester) async {
    final b = FakeBackend()
      ..on(
        'POST',
        '/api/v1/auth/admin/login',
        (_) => ok({...tokensJson(mustChange: true), 'admin': adminJson(mustChange: true)}),
      );
    await pumpApp(tester, b);
    await signIn(tester);
    expect(find.text('Set a new password'), findsOneWidget);
    expect(find.text('Temporary password'), findsOneWidget);
    expect(find.text('Users'), findsNothing); // no shell/navigation
  });

  testWidgets('Admin: lands on Meetings; no Overview, retention or Admin management', (tester) async {
    final b = FakeBackend()..on('POST', '/api/v1/auth/admin/login', (_) => ok({...tokensJson(), 'admin': adminJson()}));
    stubOverview(b);
    await pumpApp(tester, b);
    await signIn(tester);
    expect(find.text('No meeting is running'), findsOneWidget);
    expect(find.text('Overview'), findsNothing);
    expect(find.text('Recording retention'), findsNothing);
    expect(find.text('Admins'), findsNothing);
    // Requests after login carry the access token.
    expect(b.calls('GET', '/api/v1/meetings/current').first.headers['Authorization'], 'Bearer access-1');
  });

  testWidgets('Admin without a retention policy is told to ask the Super Admin', (tester) async {
    final b = FakeBackend()..on('POST', '/api/v1/auth/admin/login', (_) => ok({...tokensJson(), 'admin': adminJson()}));
    stubOverview(b);
    b.on(
      'POST',
      '/api/v1/meetings',
      (_) => err(409, 'RETENTION_POLICY_REQUIRED', 'A recording retention policy is required.'),
    );
    await pumpApp(tester, b);
    await signIn(tester);
    await tester.tap(find.byKey(const Key('start-meeting')));
    await tester.pumpAndSettle();
    expect(find.text('Recording retention policy required'), findsOneWidget);
    expect(find.textContaining('Ask your Super Admin'), findsOneWidget);
  });

  testWidgets('Super Admin: sees Admins, not retention/notifications; cannot create Users', (tester) async {
    final b = FakeBackend()
      ..on('POST', '/api/v1/auth/admin/login', (_) => ok({...tokensJson(), 'admin': adminJson(role: 'SUPER_ADMIN')}));
    stubOverview(b);
    await pumpApp(tester, b);
    await signIn(tester);
    expect(find.text('Admins'), findsWidgets);
    expect(find.text('Overview'), findsNothing);
    expect(find.text('Recording retention'), findsNothing);
    expect(find.text('Notifications'), findsNothing);
    await tester.tap(find.text('Users').first);
    await tester.pumpAndSettle();
    expect(find.text('Uma User'), findsOneWidget);
    expect(find.byKey(const Key('create-user')), findsNothing);
  });

  testWidgets('Admin creates a user; validation errors from the backend appear on the field', (tester) async {
    final b = FakeBackend()..on('POST', '/api/v1/auth/admin/login', (_) => ok({...tokensJson(), 'admin': adminJson()}));
    stubOverview(b);
    var attempt = 0;
    b.on('POST', '/api/v1/users', (r) {
      attempt++;
      if (attempt == 1) {
        return err(
          422,
          'VALIDATION_FAILED',
          'Validation failed',
          details: [
            {'field': 'mobileNumber', 'message': 'is already used by another user'},
          ],
        );
      }
      return ok({...userJson(), 'accessLink': 'https://app.test/l/abc'}, status: 201);
    });
    await pumpApp(tester, b);
    await signIn(tester);
    await tester.tap(find.text('Users').first);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('create-user')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('user-name')), 'Uma User');
    await tester.enterText(find.byKey(const Key('user-mobile')), '+919800000001');
    await tester.enterText(find.byKey(const Key('user-password')), 'Tmp123');
    await tester.tap(find.byKey(const Key('user-create-submit')));
    await tester.pumpAndSettle();
    expect(find.text('is already used by another user'), findsOneWidget);

    await tester.tap(find.byKey(const Key('user-create-submit')));
    await tester.pumpAndSettle();
    expect(find.text('User created'), findsOneWidget);
    expect(find.text('https://app.test/l/abc'), findsOneWidget);
    final sent = body(b.calls('POST', '/api/v1/users').last.data);
    expect(sent['mobileNumber'], '+919800000001');
    expect(sent['email'], isNull);
  });

  testWidgets('permanent delete requires the typed User ID and a reason', (tester) async {
    final b = FakeBackend()..on('DELETE', '/api/v1/users/u1', (_) => ok({'pttRecordingsDeleted': 3}));
    tester.view.physicalSize = const Size(1200, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Builder(
            builder: (context) => TextButton(
              onPressed: () => showDialog<bool>(
                context: context,
                builder: (_) => DeleteUserDialog(user: UserAccount.fromJson(userJson())),
              ),
              child: const Text('open'),
            ),
          ),
        ),
      ).wrapWithFakeScope(b),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    FilledButton submit() => tester.widget<FilledButton>(find.byKey(const Key('delete-submit')));
    expect(find.textContaining('Complete meeting recordings are kept'), findsOneWidget);
    expect(submit().onPressed, isNull);
    await tester.enterText(find.byKey(const Key('delete-confirm-id')), 'U999999');
    await tester.enterText(find.byKey(const Key('delete-reason')), 'Requested by user');
    await tester.pump();
    expect(submit().onPressed, isNull, reason: 'wrong ID');
    await tester.enterText(find.byKey(const Key('delete-confirm-id')), 'U123456');
    await tester.pump();
    expect(submit().onPressed, isNotNull);
    await tester.tap(find.byKey(const Key('delete-submit')));
    await tester.pumpAndSettle();
    final sent = body(b.calls('DELETE', '/api/v1/users/u1').single.data);
    expect(sent, {'confirmPublicUserId': 'U123456', 'reason': 'Requested by user'});
  });

  testWidgets('Super Admin retention change requires a reason', (tester) async {
    int? savedDays;
    String? savedReason;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: RetentionEditor(
            status: RetentionStatus.fromJson(retentionJson()),
            requireReason: true,
            onSave: (d, r) async {
              savedDays = d;
              savedReason = r;
              return RetentionStatus.fromJson(retentionJson(days: d));
            },
          ),
        ),
      ),
    );
    await tester.enterText(find.byKey(const Key('retention-days')), '400');
    await tester.tap(find.byKey(const Key('retention-save')));
    await tester.pumpAndSettle();
    expect(find.text('Must be at most 365'), findsOneWidget);
    expect(find.text('A reason is required'), findsOneWidget);

    await tester.enterText(find.byKey(const Key('retention-days')), '90');
    await tester.enterText(find.byKey(const Key('retention-reason')), 'Legal hold policy');
    await tester.tap(find.byKey(const Key('retention-save')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save')); // confirmation dialog
    await tester.pumpAndSettle();
    expect(savedDays, 90);
    expect(savedReason, 'Legal hold policy');
  });

  testWidgets('retention banner explains invalid policies', (tester) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: RetentionStatusBanner(
            status: RetentionStatus.fromJson(
              retentionJson(valid: false, violation: 'retention_days must be at most 365'),
            ),
          ),
        ),
      ),
    );
    expect(find.byKey(const Key('retention-invalid')), findsOneWidget);
    expect(find.textContaining('cannot start meetings'), findsOneWidget);
    expect(find.textContaining('at most 365'), findsOneWidget);
  });

  testWidgets('expired session returns to login with an explanation', (tester) async {
    final b = FakeBackend()
      ..on('POST', '/api/v1/auth/admin/login', (_) => ok({...tokensJson(), 'admin': adminJson()}))
      ..on('POST', '/api/v1/auth/admin/refresh', (_) => err(401, 'UNAUTHENTICATED', 'Session expired'));
    stubOverview(b);
    b.on('GET', '/api/v1/meetings/current', (_) => err(401, 'UNAUTHENTICATED', 'expired'));
    await pumpApp(tester, b);
    await signIn(tester);
    expect(find.text('Sign in'), findsWidgets);
    expect(find.text('Your session expired. Please sign in again.'), findsOneWidget);
    // One refresh attempt at startup (cookie restore) and one after the 401.
    expect(b.calls('POST', '/api/v1/auth/admin/refresh').length, 2);
  });
}
