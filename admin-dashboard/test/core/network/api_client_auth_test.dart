import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/core/auth/token_store.dart';
import 'package:voicemeeting_admin/core/errors/api_exception.dart';
import 'package:voicemeeting_admin/core/network/api_client.dart';

import '../../support/fake_backend.dart';

void main() {
  late FakeBackend backend;
  late MemoryTokenStore tokens;
  late ApiClient api;

  setUp(() {
    backend = FakeBackend();
    tokens = MemoryTokenStore()..tokens = TokenPair.fromJson(tokensJson(access: 'old'));
    api = fakeClient(backend, tokens);
  });

  test('sends the access token; public calls do not', () async {
    backend.on('GET', '/x', (_) => ok(1));
    await api.get('/x', (d) => d);
    await api.get('/x', (d) => d, auth: false);
    expect(backend.requests[0].headers['Authorization'], 'Bearer old');
    expect(backend.requests[1].headers.containsKey('Authorization'), isFalse);
  });

  test('drops empty query parameters', () async {
    backend.on('GET', '/x', (_) => ok(1));
    await api.get('/x', (d) => d, query: {'page': 1, 'status': null, 'q': ''});
    expect(backend.requests.single.queryParameters, {'page': '1'});
  });

  test('401 → one refresh → retry with the new token', () async {
    backend.on(
      'GET',
      '/x',
      (r) => r.headers['Authorization'] == 'Bearer new' ? ok(42) : err(401, 'UNAUTHENTICATED', 'expired'),
    );
    var refreshes = 0;
    api.refresher = () async {
      refreshes++;
      tokens.tokens = TokenPair.fromJson(tokensJson(access: 'new'));
      return true;
    };
    expect(await api.get('/x', (d) => d), 42);
    expect(refreshes, 1);
  });

  test('concurrent 401s share a single refresh', () async {
    backend.on(
      'GET',
      '/x',
      (r) => r.headers['Authorization'] == 'Bearer new' ? ok(1) : err(401, 'UNAUTHENTICATED', 'x'),
    );
    var refreshes = 0;
    api.refresher = () async {
      refreshes++;
      await Future<void>.delayed(const Duration(milliseconds: 20));
      tokens.tokens = TokenPair.fromJson(tokensJson(access: 'new'));
      return true;
    };
    await Future.wait([for (var i = 0; i < 5; i++) api.get('/x', (d) => d)]);
    expect(refreshes, 1);
  });

  test('failed refresh expires the session and surfaces the 401', () async {
    backend.on('GET', '/x', (_) => err(401, 'UNAUTHENTICATED', 'expired'));
    var expired = false;
    api
      ..refresher = (() async => false)
      ..onSessionExpired = () => expired = true;
    await expectLater(
      api.get('/x', (d) => d),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'UNAUTHENTICATED')),
    );
    expect(expired, isTrue);
  });

  test('a 403 never triggers a refresh', () async {
    backend.on('GET', '/x', (_) => err(403, 'FORBIDDEN', 'no'));
    var refreshes = 0;
    api.refresher = () async {
      refreshes++;
      return true;
    };
    await expectLater(api.get('/x', (d) => d), throwsA(isA<ApiException>()));
    expect(refreshes, 0);
  });
}
