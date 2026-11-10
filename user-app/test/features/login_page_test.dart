import 'dart:convert';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/app/theme/app_theme.dart';
import 'package:voicemeeting_user/app/theme/theme_picker.dart';
import 'package:voicemeeting_user/app/theme/vm_themes.dart';
import 'package:voicemeeting_user/app/theme/vm_tokens.dart';
import 'package:voicemeeting_user/core/auth/token_store.dart';
import 'package:voicemeeting_user/core/network/api_client.dart';
import 'package:voicemeeting_user/di/providers.dart';
import 'package:voicemeeting_user/features/auth/auth_pages.dart';
import 'package:voicemeeting_user/features/auth/session_controller.dart';

/// Minimal backend: routes "METHOD path" to a (status, body) reply and records requests.
class _Backend implements HttpClientAdapter {
  final routes = <String, (int, Map<String, dynamic>) Function(RequestOptions)>{};
  final requests = <RequestOptions>[];

  @override
  Future<ResponseBody> fetch(RequestOptions o, Stream<Uint8List>? s, Future<void>? c) async {
    requests.add(o);
    final h = routes['${o.method} ${o.path}'];
    final (status, body) = h == null
        ? (
            404,
            {
              'success': false,
              'message': 'Not found',
              'error': {'code': 'NOT_FOUND', 'details': <Object>[]},
            },
          )
        : h(o);
    return ResponseBody.fromString(
      jsonEncode(body),
      status,
      headers: {
        Headers.contentTypeHeader: [Headers.jsonContentType],
      },
    );
  }

  @override
  void close({bool force = false}) {}
}

(int, Map<String, dynamic>) _ok(Object? data) => (200, {'success': true, 'message': 'OK', 'data': data});

Map<String, dynamic> _session() => {
  'accessToken': 'a',
  'accessTokenExpiresAt': '2030-01-01T00:00:00Z',
  'refreshToken': 'r',
  'refreshTokenExpiresAt': '2030-01-01T00:00:00Z',
  'mustChangePassword': false,
  'user': {'id': 'u1', 'publicUserId': 'USR100001', 'displayName': 'Uma', 'status': 'ACTIVE'},
};

Future<ProviderContainer> _pump(WidgetTester tester, _Backend b, {String? linkCode, VmTokens? theme}) async {
  final tokens = MemoryTokenStore();
  final dio = Dio(BaseOptions(baseUrl: 'http://test', validateStatus: (_) => true))..httpClientAdapter = b;
  final container = ProviderContainer(
    overrides: [
      tokenStoreProvider.overrideWithValue(tokens),
      apiClientProvider.overrideWithValue(ApiClient(dio, tokens: tokens)),
    ],
  );
  addTearDown(container.dispose);
  await tester.pumpWidget(
    UncontrolledProviderScope(
      container: container,
      child: MaterialApp(
        theme: theme == null ? null : AppTheme.fromTokens(theme),
        home: LoginPage(linkCode: linkCode),
      ),
    ),
  );
  await tester.pumpAndSettle();
  return container;
}

void main() {
  _themeTests();

  testWidgets('shows only User ID, Password and one Login button', (tester) async {
    await _pump(tester, _Backend());
    expect(find.byType(TextField), findsNWidgets(2));
    expect(find.byKey(const Key('userId')), findsOneWidget);
    expect(find.byKey(const Key('password')), findsOneWidget);
    expect(find.text('USER ID'), findsOneWidget); // field labels (design reference: uppercase mono)
    expect(find.text('PASSWORD'), findsOneWidget);
    expect(find.byType(FilledButton), findsOneWidget);
    expect(find.widgetWithText(FilledButton, 'Login'), findsOneWidget);
    // No other buttons or authentication options of any kind. The only icon
    // button is the show-password toggle inside the password field.
    expect(find.byType(TextButton), findsNothing);
    expect(find.byType(OutlinedButton), findsNothing);
    expect(find.byType(IconButton), findsOneWidget);
    expect(find.byTooltip('Show password'), findsOneWidget);
    expect(find.byType(SegmentedButton<Object>), findsNothing);
    for (final word in [
      'Mobile',
      'mobile',
      'Email',
      'email',
      'OTP',
      'Forgot',
      'forgot',
      'Register',
      'Sign up',
      'Guest',
      'Google',
    ]) {
      expect(find.textContaining(word), findsNothing, reason: '"$word" must not appear on the login screen');
    }
  });

  testWidgets('signs in with User ID + password only', (tester) async {
    final b = _Backend()..routes['POST /api/v1/auth/user/login'] = (_) => _ok(_session());
    final c = await _pump(tester, b);
    await tester.enterText(find.byKey(const Key('userId')), ' USR100001 ');
    await tester.enterText(find.byKey(const Key('password')), 'correct horse battery');
    await tester.tap(find.byKey(const Key('login')));
    await tester.pumpAndSettle();
    final req = b.requests.singleWhere((r) => r.path == '/api/v1/auth/user/login');
    expect(req.data, {'method': 'USER_ID', 'userId': 'USR100001', 'password': 'correct horse battery'});
    expect(c.read(sessionProvider).signedIn, isTrue);
    expect(c.read(tokenStoreProvider).tokens?.refreshToken, 'r', reason: 'the session is saved');
  });

  testWidgets('empty fields are rejected without a request', (tester) async {
    final b = _Backend();
    await _pump(tester, b);
    await tester.tap(find.byKey(const Key('login')));
    await tester.pumpAndSettle();
    expect(find.text('Enter your User ID and password.'), findsOneWidget);
    expect(b.requests.where((r) => r.path == '/api/v1/auth/user/login'), isEmpty);
  });

  testWidgets('wrong credentials show the backend message and stay signed out', (tester) async {
    final b = _Backend()
      ..routes['POST /api/v1/auth/user/login'] = (_) => (
        401,
        {
          'success': false,
          'message': 'Invalid credentials',
          'error': {'code': 'UNAUTHENTICATED', 'details': <Object>[]},
        },
      );
    final c = await _pump(tester, b);
    await tester.enterText(find.byKey(const Key('userId')), 'USR100001');
    await tester.enterText(find.byKey(const Key('password')), 'wrong');
    await tester.tap(find.byKey(const Key('login')));
    await tester.pumpAndSettle();
    expect(find.text('Invalid credentials'), findsOneWidget);
    expect(c.read(sessionProvider).signedIn, isFalse);
  });

  testWidgets('an access link without a saved session shows the same form; invalid links are reported', (tester) async {
    final b = _Backend();
    await _pump(tester, b, linkCode: 'bad-link-code-000000000');
    expect(find.text('This access link is invalid or no longer active.'), findsOneWidget);
    expect(find.byType(TextField), findsNWidgets(2));
    expect(find.widgetWithText(FilledButton, 'Login'), findsOneWidget);
  });

  testWidgets('new password must be exactly 6 letters or digits (checked before any request)', (tester) async {
    final b = _Backend();
    b.routes['POST /api/v1/auth/user/change-password'] = (_) => (
      422,
      {
        'success': false,
        'message': 'Validation failed',
        'error': {'code': 'VALIDATION_FAILED', 'details': <Object>[]},
      },
    );
    final tokens = MemoryTokenStore();
    final dio = Dio(BaseOptions(baseUrl: 'http://test', validateStatus: (_) => true))..httpClientAdapter = b;
    final container = ProviderContainer(
      overrides: [
        tokenStoreProvider.overrideWithValue(tokens),
        apiClientProvider.overrideWithValue(ApiClient(dio, tokens: tokens)),
      ],
    );
    addTearDown(container.dispose);
    await tester.pumpWidget(
      UncontrolledProviderScope(
        container: container,
        child: const MaterialApp(home: ChangePasswordPage()),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('Exactly 6 letters or digits, e.g. Ab12cd.'), findsOneWidget);
    int changeCalls() => b.requests.where((r) => r.path.endsWith('/change-password')).length;

    await tester.enterText(find.byKey(const Key('currentPassword')), 'Tmp123');
    for (final bad in ['Ab12c', 'Ab 12c', 'Ab12c!']) {
      await tester.enterText(find.byKey(const Key('newPassword')), bad);
      await tester.enterText(find.byKey(const Key('confirmPassword')), bad);
      await tester.tap(find.byKey(const Key('savePassword')));
      await tester.pumpAndSettle();
      expect(find.text('The new password must be exactly 6 letters or digits.'), findsOneWidget, reason: bad);
      expect(changeCalls(), 0, reason: bad);
    }
    // The fields stop at 6 characters.
    await tester.enterText(find.byKey(const Key('newPassword')), 'Ab12cd789');
    expect(tester.widget<TextField>(find.byKey(const Key('newPassword'))).controller!.text.length, lessThanOrEqualTo(6));

    await tester.enterText(find.byKey(const Key('newPassword')), 'Ab12cd');
    await tester.enterText(find.byKey(const Key('confirmPassword')), 'Ab12cd');
    await tester.tap(find.byKey(const Key('savePassword')));
    await tester.pumpAndSettle();
    expect(changeCalls(), 1, reason: 'a valid password is sent to the server');
  });
}

void _themeTests() {
  for (final size in const [Size(320, 568), Size(1440, 900)]) {
    for (final t in vmThemes) {
      testWidgets('renders in ${t.id} at ${size.width.toInt()}x${size.height.toInt()} without overflow', (
        tester,
      ) async {
        tester.view
          ..physicalSize = size
          ..devicePixelRatio = 1;
        addTearDown(tester.view.reset);
        await _pump(tester, _Backend(), theme: t);
        expect(tester.takeException(), isNull);
        expect(find.byKey(const Key('userId')), findsOneWidget);
        expect(find.byKey(const Key('password')), findsOneWidget);
        expect(find.byKey(const Key('login')), findsOneWidget);
        expect(find.byType(ThemePicker), findsOneWidget);
        final region = tester.widget<AnnotatedRegion<SystemUiOverlayStyle>>(
          find.byType(AnnotatedRegion<SystemUiOverlayStyle>).first,
        );
        expect(region.value.statusBarIconBrightness, t.isDark ? Brightness.light : Brightness.dark);
        // Login label uses the theme's readable ink; the card and picker stay on screen.
        final label = tester.widget<Text>(
          find.descendant(of: find.byKey(const Key('login')), matching: find.text('Login')),
        );
        expect(label.data, 'Login');
        expect(DefaultTextStyle.of(tester.element(find.text('Login').last)).style.color, t.onAccent);
        final screen = Offset.zero & size;
        for (final f in [find.byKey(const Key('login')), find.byType(ThemePicker)]) {
          final r = tester.getRect(f);
          expect(screen.contains(r.topLeft) && screen.contains(r.bottomRight - const Offset(1, 1)), isTrue);
        }
        // Empty submit marks the fields without overflowing.
        await tester.tap(find.byKey(const Key('login')));
        await tester.pumpAndSettle();
        expect(find.text('Enter your User ID and password.'), findsOneWidget);
        expect(tester.takeException(), isNull);
      });
    }
  }
}
