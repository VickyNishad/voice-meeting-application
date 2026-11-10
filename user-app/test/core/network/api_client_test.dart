import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/core/auth/token_store.dart';
import 'package:voicemeeting_user/core/errors/api_exception.dart';
import 'package:voicemeeting_user/core/network/api_client.dart';

/// Returns a canned response, or throws a DioException, for every request.
class _FakeAdapter implements HttpClientAdapter {
  _FakeAdapter({this.status = 200, this.body, this.error, this.contentType = Headers.jsonContentType});

  final int status;
  final Object? body;
  final DioExceptionType? error;
  final String contentType;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (error != null) throw DioException(requestOptions: options, type: error!);
    return ResponseBody.fromString(
      body is String ? body! as String : jsonEncode(body),
      status,
      headers: {
        Headers.contentTypeHeader: [contentType],
      },
    );
  }

  @override
  void close({bool force = false}) {}
}

ApiClient _client(_FakeAdapter adapter) {
  final dio = Dio(BaseOptions(baseUrl: 'http://test', validateStatus: (_) => true))..httpClientAdapter = adapter;
  return ApiClient(dio);
}

void main() {
  test('unwraps data from a success envelope', () async {
    final client = _client(
      _FakeAdapter(
        body: {
          'success': true,
          'message': 'ok',
          'data': {'n': 7},
          'requestId': 'r1',
        },
      ),
    );
    final n = await client.get('/x', (d) => (d! as Map<String, dynamic>)['n'] as int);
    expect(n, 7);
  });

  test('maps a failure envelope to ApiException with details', () async {
    final client = _client(
      _FakeAdapter(
        status: 422,
        body: {
          'success': false,
          'message': 'Request validation failed',
          'error': {
            'code': 'VALIDATION_FAILED',
            'details': [
              {'field': 'username', 'message': 'required'},
            ],
          },
          'requestId': 'r2',
        },
      ),
    );
    await expectLater(
      client.get('/x', (d) => d),
      throwsA(
        isA<ApiException>()
            .having((e) => e.code, 'code', 'VALIDATION_FAILED')
            .having((e) => e.statusCode, 'statusCode', 422)
            .having((e) => e.requestId, 'requestId', 'r2')
            .having((e) => e.details.single.field, 'field', 'username'),
      ),
    );
  });

  test('rejects success:true with a non-2xx status', () async {
    final client = _client(_FakeAdapter(status: 500, body: {'success': true, 'data': <String, dynamic>{}}));
    await expectLater(client.get('/x', (d) => d), throwsA(isA<ApiException>()));
  });

  test('malformed JSON body is an invalid response, not a network error', () async {
    final client = _client(_FakeAdapter(status: 200, body: '{"success": tru'));
    await expectLater(
      client.get('/x', (d) => d),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', ApiException.invalidResponse)),
    );
  });

  test('HTML error page from a proxy is an invalid response', () async {
    final client = _client(_FakeAdapter(status: 502, body: '<html>Bad gateway</html>', contentType: 'text/html'));
    await expectLater(
      client.get('/x', (d) => d),
      throwsA(
        isA<ApiException>()
            .having((e) => e.code, 'code', ApiException.invalidResponse)
            .having((e) => e.statusCode, 'statusCode', 502),
      ),
    );
  });

  test('connection failures become NETWORK_ERROR, timeouts become TIMEOUT', () async {
    await expectLater(
      _client(_FakeAdapter(error: DioExceptionType.connectionError)).get('/x', (d) => d),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', ApiException.networkError)),
    );
    await expectLater(
      _client(_FakeAdapter(error: DioExceptionType.receiveTimeout)).get('/x', (d) => d),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', ApiException.timeout)),
    );
  });

  group('expired access token', () {
    Future<(ApiClient, List<String>)> setup(Future<bool> Function() refresher) async {
      final dio = Dio(BaseOptions(baseUrl: 'http://test', validateStatus: (_) => true))
        ..httpClientAdapter = _FakeAdapter(
          status: 401,
          body: {
            'success': false,
            'message': 'expired',
            'error': {'code': 'UNAUTHENTICATED', 'details': <Object>[]},
          },
        );
      final tokens = MemoryTokenStore();
      await tokens.save(
        TokenPair(accessToken: 'a', refreshToken: 'r', refreshTokenExpiresAt: DateTime(2030), mustChangePassword: false),
      );
      final expired = <String>[];
      final c = ApiClient(dio, tokens: tokens, refresher: refresher, onSessionExpired: () => expired.add('expired'));
      return (c, expired);
    }

    test('a refresh that fails on the network keeps the session (offline is not expiry)', () async {
      final (c, expired) = await setup(
        () async => throw const ApiException(code: ApiException.networkError, message: 'offline'),
      );
      await expectLater(
        c.get('/x', (d) => d),
        throwsA(isA<ApiException>().having((e) => e.code, 'code', ApiException.networkError)),
      );
      expect(expired, isEmpty);
    });

    test('a rejected refresh ends the session', () async {
      final (c, expired) = await setup(() async => false);
      await expectLater(c.get('/x', (d) => d), throwsA(isA<ApiException>()));
      expect(expired, ['expired']);
    });
  });
}
