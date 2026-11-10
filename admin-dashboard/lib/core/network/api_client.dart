import 'dart:async';

import 'package:dio/dio.dart';

import '../auth/token_store.dart';
import '../errors/api_exception.dart';

/// Refreshes the session; returns true if new tokens were stored.
typedef SessionRefresher = Future<bool> Function();

/// Thin HTTP client that understands the backend response envelope:
///
///   success: { success: true,  message, data, requestId }
///   failure: { success: false, message, error: { code, details }, requestId }
///
/// Repositories receive the unwrapped `data` member, or an [ApiException].
///
/// When a [TokenStore] is attached, requests carry the access token. On a 401
/// the client refreshes once (concurrent 401s share one refresh) and retries;
/// if refreshing fails, [onSessionExpired] is called and the 401 is rethrown.
class ApiClient {
  ApiClient(this._dio, {TokenStore? tokens, this.refresher, this.onSessionExpired}) : _tokens = tokens;

  /// Creates a client with production-appropriate timeouts.
  factory ApiClient.create(String baseUrl, {TokenStore? tokens}) => ApiClient(
    Dio(
      BaseOptions(
        baseUrl: baseUrl,
        connectTimeout: const Duration(seconds: 10),
        receiveTimeout: const Duration(seconds: 30),
        sendTimeout: const Duration(seconds: 30),
        responseType: ResponseType.json,
        // Non-2xx responses still carry the envelope; parse them ourselves.
        validateStatus: (_) => true,
      ),
    ),
    tokens: tokens,
  );

  final Dio _dio;
  final TokenStore? _tokens;
  SessionRefresher? refresher;
  void Function()? onSessionExpired;
  Future<bool>? _refreshing;

  Future<T> get<T>(String path, T Function(Object? data) parse, {Map<String, Object?>? query, bool auth = true}) =>
      _send('GET', path, null, parse, query: query, auth: auth);

  Future<T> post<T>(
    String path,
    Object? body,
    T Function(Object? data) parse, {
    bool auth = true,
    Map<String, String>? headers,
  }) => _send('POST', path, body, parse, auth: auth, headers: headers);

  Future<T> put<T>(String path, Object? body, T Function(Object? data) parse) => _send('PUT', path, body, parse);

  Future<T> patch<T>(String path, Object? body, T Function(Object? data) parse) => _send('PATCH', path, body, parse);

  Future<T> delete<T>(String path, Object? body, T Function(Object? data) parse) => _send('DELETE', path, body, parse);

  Future<T> _send<T>(
    String method,
    String path,
    Object? body,
    T Function(Object? data) parse, {
    Map<String, Object?>? query,
    bool auth = true,
    Map<String, String>? headers,
  }) async {
    final cleanQuery = query == null
        ? null
        : {
            for (final e in query.entries)
              if (e.value != null && e.value.toString().isNotEmpty) e.key: e.value.toString(),
          };
    Future<Response<Object?>> call() {
      final h = <String, Object?>{...?headers};
      final access = auth ? _tokens?.tokens?.accessToken : null;
      if (access != null) h['Authorization'] = 'Bearer $access';
      return _dio.request<Object?>(
        path,
        data: body,
        queryParameters: cleanQuery,
        // withCredentials: the browser sends/stores the HttpOnly refresh cookie
        // (ignored by the native adapter).
        options: Options(method: method, headers: h, extra: const {'withCredentials': true}),
      );
    }

    var response = await _call(call);
    if (auth && response.statusCode == 401 && _tokens?.tokens != null && refresher != null) {
      if (await _refreshOnce()) {
        response = await _call(call);
      }
      if (response.statusCode == 401) {
        onSessionExpired?.call();
      }
    }
    return _unwrap(response, parse);
  }

  Future<bool> _refreshOnce() {
    final pending = _refreshing;
    if (pending != null) return pending;
    final f = refresher!().catchError((Object _) => false).whenComplete(() => _refreshing = null);
    _refreshing = f;
    return f;
  }

  Future<Response<Object?>> _call(Future<Response<Object?>> Function() call) async {
    try {
      return await call();
    } on DioException catch (e) {
      throw _fromDioException(e);
    }
  }

  T _unwrap<T>(Response<Object?> response, T Function(Object? data) parse) {
    final body = response.data;
    final status = response.statusCode;
    if (body is! Map<String, dynamic>) {
      throw ApiException(
        code: ApiException.invalidResponse,
        message: 'Unexpected response from server',
        statusCode: status,
      );
    }
    final requestId = body['requestId'] as String?;
    if (body['success'] == true && status != null && status >= 200 && status < 300) {
      return parse(body['data']);
    }
    final error = body['error'];
    final errorMap = error is Map<String, dynamic> ? error : const <String, dynamic>{};
    final rawDetails = errorMap['details'];
    throw ApiException(
      code: errorMap['code'] as String? ?? ApiException.invalidResponse,
      message: body['message'] as String? ?? 'Request failed',
      statusCode: status,
      requestId: requestId,
      details: rawDetails is List
          ? rawDetails.whereType<Map<String, dynamic>>().map(FieldError.fromJson).toList()
          : const [],
    );
  }

  ApiException _fromDioException(DioException e) {
    switch (e.type) {
      case DioExceptionType.connectionTimeout:
      case DioExceptionType.sendTimeout:
      case DioExceptionType.receiveTimeout:
        return const ApiException(code: ApiException.timeout, message: 'The server took too long to respond');
      case DioExceptionType.badResponse:
        return const ApiException(code: ApiException.invalidResponse, message: 'Unexpected response from server');
      case DioExceptionType.unknown when e.error is FormatException:
        // Server responded, but the body could not be decoded (e.g. malformed JSON).
        return const ApiException(code: ApiException.invalidResponse, message: 'Unexpected response from server');
      default:
        return const ApiException(
          code: ApiException.networkError,
          message: 'Unable to reach the server. Check your connection.',
        );
    }
  }
}

/// Parses `data` as a JSON object.
Map<String, dynamic> asMap(Object? data) {
  if (data is Map<String, dynamic>) return data;
  throw const ApiException(code: ApiException.invalidResponse, message: 'Unexpected response from server');
}

/// Ignores `data` (for endpoints that return no payload).
void ignore(Object? _) {}
