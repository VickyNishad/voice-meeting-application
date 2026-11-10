import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import '../support/fake_backend.dart';

void main() {
  testWidgets('page reload: session restored from the HttpOnly cookie without signing in', (tester) async {
    final b = FakeBackend()
      // Admin responses carry no refresh token (it is an HttpOnly cookie).
      ..on('POST', '/api/v1/auth/admin/refresh', (_) {
        final t = tokensJson()..remove('refreshToken');
        return ok({...t, 'admin': adminJson()});
      });
    stubOverview(b);
    await pumpApp(tester, b);
    expect(find.text('No meeting is running'), findsOneWidget);
    expect(find.byKey(const Key('login-submit')), findsNothing);
    final req = b.calls('POST', '/api/v1/auth/admin/refresh').single;
    expect(req.headers['X-CSRF-Protection'], '1');
    expect(req.data, isNull, reason: 'no token in the body');
    expect(req.extra['withCredentials'], isTrue, reason: 'browser must send the cookie');
    // Later requests use the restored access token.
    expect(b.calls('GET', '/api/v1/meetings/current').first.headers['Authorization'], 'Bearer access-1');
  });

  testWidgets('no valid cookie: lands on sign-in', (tester) async {
    final b = FakeBackend()
      ..on('POST', '/api/v1/auth/admin/refresh', (_) => err(401, 'UNAUTHENTICATED', 'Session has ended'));
    await pumpApp(tester, b);
    expect(find.byKey(const Key('login-submit')), findsOneWidget);
    expect(
      find.text('Your session expired. Please sign in again.'),
      findsNothing,
      reason: 'not an expiry, just no session',
    );
  });
}
