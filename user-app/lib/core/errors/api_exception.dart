/// A failure returned by the backend (or the network) in a uniform shape.
///
/// [code] mirrors the backend's machine-readable error code (e.g.
/// `UNAUTHENTICATED`, `VALIDATION_FAILED`). Client-side failures use
/// [networkError], [timeout] or [invalidResponse].
class ApiException implements Exception {
  const ApiException({
    required this.code,
    required this.message,
    this.statusCode,
    this.details = const [],
    this.requestId,
  });

  static const networkError = 'NETWORK_ERROR';
  static const timeout = 'TIMEOUT';
  static const invalidResponse = 'INVALID_RESPONSE';

  final String code;
  final String message;
  final int? statusCode;
  final List<FieldError> details;
  final String? requestId;

  @override
  String toString() => 'ApiException($code, $statusCode): $message';
}

/// A single field validation problem reported by the backend.
class FieldError {
  const FieldError({required this.field, required this.message});

  factory FieldError.fromJson(Map<String, dynamic> json) =>
      FieldError(field: json['field'] as String? ?? '', message: json['message'] as String? ?? '');

  final String field;
  final String message;
}
