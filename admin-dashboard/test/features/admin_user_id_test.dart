import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/features/accounts/accounts_repository.dart';

import '../support/fake_backend.dart';

Map<String, dynamic> body(Object? data) =>
    data is String ? jsonDecode(data) as Map<String, dynamic> : data! as Map<String, dynamic>;

Future<void> signInAs(WidgetTester tester, String id) async {
  await tester.enterText(find.byKey(const Key('login-username')), id);
  await tester.enterText(find.byKey(const Key('login-password')), 'correct horse battery');
  await tester.tap(find.byKey(const Key('login-submit')));
  await tester.pumpAndSettle();
}

void main() {
  test('Admin User IDs are recognised case-insensitively', () {
    expect(isAdminUserId('ADM100001'), isTrue);
    expect(isAdminUserId('ADM-100001'), isTrue, reason: 'the old hyphenated form still works');
    expect(isAdminUserId(' adm-100001 '), isTrue);
    expect(isAdminUserId('platform.superadmin'), isFalse);
    expect(isAdminUserId('alice@example.test'), isFalse);
    expect(isAdminUserId('ADM-12'), isFalse);
  });

  testWidgets('an Admin User ID is sent as userId (never as username or email)', (tester) async {
    final b = FakeBackend()..on('POST', '/api/v1/auth/admin/login', (_) => ok({...tokensJson(), 'admin': adminJson()}));
    stubOverview(b);
    await pumpApp(tester, b);
    expect(find.text('User ID'), findsOneWidget);
    await signInAs(tester, 'adm-100001');
    final sent = body(b.calls('POST', '/api/v1/auth/admin/login').single.data);
    expect(sent, {'userId': 'adm-100001', 'password': 'correct horse battery'});
  });

  testWidgets('the Super Admin username is sent as username', (tester) async {
    final b = FakeBackend()
      ..on('POST', '/api/v1/auth/admin/login', (_) => ok({...tokensJson(), 'admin': adminJson(role: 'SUPER_ADMIN')}));
    stubOverview(b);
    await pumpApp(tester, b);
    await signInAs(tester, 'platform.superadmin');
    final sent = body(b.calls('POST', '/api/v1/auth/admin/login').single.data);
    expect(sent, {'username': 'platform.superadmin', 'password': 'correct horse battery'});
  });

  testWidgets('creating an Admin sends no email or username and shows the generated User ID', (tester) async {
    final b = FakeBackend()
      ..on('POST', '/api/v1/auth/admin/login', (_) => ok({...tokensJson(), 'admin': adminJson(role: 'SUPER_ADMIN')}))
      ..on('POST', '/api/v1/admins', (_) => ok(adminJson(id: 'a9', displayName: 'New Host', mustChange: true)));
    stubOverview(b);
    await pumpApp(tester, b);
    await signInAs(tester, 'platform.superadmin');
    await tester.tap(find.text('Admins').first);
    await tester.pumpAndSettle();
    expect(find.text('Invite'), findsNothing);
    await tester.tap(find.byKey(const Key('create-admin')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('admin-email')), findsNothing);
    expect(find.byKey(const Key('admin-username')), findsNothing);
    await tester.enterText(find.byKey(const Key('admin-display-name')), 'New Host');
    await tester.enterText(find.byKey(const Key('admin-password')), 'Tmp123');
    await tester.tap(find.byKey(const Key('admin-submit')));
    await tester.pumpAndSettle();
    expect(body(b.calls('POST', '/api/v1/admins').single.data), {
      'displayName': 'New Host',
      'temporaryPassword': 'Tmp123',
    });
    expect(find.textContaining('User ID: ADM100001'), findsOneWidget);
  });
}
