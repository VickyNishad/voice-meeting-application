import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/app/app.dart';
import 'package:voicemeeting_admin/core/auth/token_store.dart';
import 'package:voicemeeting_admin/core/network/api_client.dart';
import 'package:voicemeeting_admin/di/providers.dart';

typedef Reply = (int status, Map<String, dynamic> body);
typedef Handler = Reply Function(RequestOptions req);

Reply ok(Object? data, {int status = 200}) =>
    (status, {'success': true, 'message': 'OK', 'data': data, 'requestId': 'r1'});

Reply err(int status, String code, String message, {List<Map<String, String>> details = const []}) => (
  status,
  {
    'success': false,
    'message': message,
    'error': {'code': code, 'details': details},
    'requestId': 'req-123',
  },
);

/// In-memory backend: routes "METHOD /path" to handlers and records requests.
class FakeBackend implements HttpClientAdapter {
  final Map<String, Handler> routes = {};
  final List<RequestOptions> requests = [];

  void on(String method, String path, Handler h) => routes['$method $path'] = h;

  List<RequestOptions> calls(String method, String path) =>
      requests.where((r) => r.method == method && r.path == path).toList();

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    requests.add(options);
    final h = routes['${options.method} ${options.path}'];
    final (status, body) = h == null ? err(404, 'NOT_FOUND', 'No route ${options.method} ${options.path}') : h(options);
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

Map<String, dynamic> adminJson({
  String id = 'a1',
  String role = 'ADMIN',
  String username = 'alice',
  String displayName = 'Alice Admin',
  bool mustChange = false,
  String status = 'ACTIVE',
}) => {
  'id': id,
  'role': role,
  'userId': role == 'ADMIN' ? 'ADM100001' : null,
  'username': username,
  'displayName': displayName,
  // Regular Admins have no email.
  'email': role == 'ADMIN' ? null : '$username@example.test',
  'mobileNumber': null,
  'organizationName': null,
  'status': status,
  'mustChangePassword': mustChange,
  'lastLoginAt': null,
  'createdAt': '2026-11-01T10:00:00Z',
};

Map<String, dynamic> userJson({String id = 'u1', String publicId = 'U123456', String status = 'ACTIVE'}) => {
  'id': id,
  'publicUserId': publicId,
  'adminId': 'a1',
  'displayName': 'Uma User',
  'mobileNumber': '+919800000001',
  'email': null,
  'status': status,
  'lastLoginAt': null,
  'createdAt': '2026-11-01T10:00:00Z',
  'updatedAt': '2026-11-01T10:00:00Z',
};

Map<String, dynamic> tokensJson({bool mustChange = false, String access = 'access-1', String refresh = 'refresh-1'}) =>
    {
      'accessToken': access,
      'accessTokenExpiresAt': '2030-01-01T00:00:00Z',
      'refreshToken': refresh,
      'refreshTokenExpiresAt': '2030-01-01T00:00:00Z',
      'mustChangePassword': mustChange,
    };

Map<String, dynamic> page(List<Map<String, dynamic>> items, {int total = -1, int page = 1}) => {
  'items': items,
  'page': page,
  'pageSize': 20,
  'total': total < 0 ? items.length : total,
};

Map<String, dynamic> retentionJson({bool configured = true, bool valid = true, int days = 30, String? violation}) => {
  'adminId': 'a1',
  'configured': configured,
  'valid': valid,
  'violation': violation,
  'policy': configured
      ? {
          'id': 'p1',
          'retentionDays': days,
          'createdByAdminId': 'a1',
          'changeReason': null,
          'createdAt': '2026-11-01T10:00:00Z',
        }
      : null,
  'limits': {'minDays': 7, 'maxDays': 365},
};

/// Registers the endpoints the shell's landing page needs.
void stubOverview(FakeBackend b) {
  b.on('GET', '/api/v1/retention-policy', (_) => ok(retentionJson()));
  b.on('GET', '/api/v1/users', (_) => ok(page([userJson()])));
  b.on('GET', '/api/v1/admins', (_) => ok(page([adminJson()])));
  b.on('GET', '/api/v1/meetings/current', (_) => ok({'meeting': null}));
  b.on('GET', '/api/v1/meetings', (_) => ok(page([])));
}

ApiClient fakeClient(FakeBackend b, TokenStore tokens) {
  final dio = Dio(BaseOptions(baseUrl: 'http://test', validateStatus: (_) => true))..httpClientAdapter = b;
  return ApiClient(dio, tokens: tokens);
}

/// Pumps the full app (router, session, shell) against [backend].
Future<ProviderContainer> pumpApp(WidgetTester tester, FakeBackend backend, {Size size = const Size(1400, 900)}) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  final tokens = MemoryTokenStore();
  final container = ProviderContainer(
    overrides: [
      tokenStoreProvider.overrideWithValue(tokens),
      apiClientProvider.overrideWithValue(fakeClient(backend, tokens)),
    ],
  );
  addTearDown(container.dispose);
  await tester.pumpWidget(UncontrolledProviderScope(container: container, child: const App()));
  await tester.pumpAndSettle();
  return container;
}

/// Signs in through the real login form.
Future<void> signIn(WidgetTester tester) async {
  await tester.enterText(find.byKey(const Key('login-username')), 'alice');
  await tester.enterText(find.byKey(const Key('login-password')), 'correct horse battery');
  await tester.tap(find.byKey(const Key('login-submit')));
  await tester.pumpAndSettle();
}

extension FakeScope on Widget {
  /// Wraps a widget so repositories talk to [b].
  Widget wrapWithFakeScope(FakeBackend b) {
    final tokens = MemoryTokenStore()..tokens = TokenPair.fromJson(tokensJson());
    return ProviderScope(
      overrides: [
        tokenStoreProvider.overrideWithValue(tokens),
        apiClientProvider.overrideWithValue(fakeClient(b, tokens)),
      ],
      child: this,
    );
  }
}
