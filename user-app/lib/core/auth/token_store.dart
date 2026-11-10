import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// Access/refresh token pair returned by the backend for a User.
class TokenPair {
  const TokenPair({
    required this.accessToken,
    required this.refreshToken,
    required this.refreshTokenExpiresAt,
    required this.mustChangePassword,
  });

  factory TokenPair.fromJson(Map<String, dynamic> json) => TokenPair(
    accessToken: json['accessToken'] as String,
    refreshToken: json['refreshToken'] as String,
    refreshTokenExpiresAt: DateTime.parse(json['refreshTokenExpiresAt'] as String),
    mustChangePassword: json['mustChangePassword'] as bool? ?? false,
  );

  final String accessToken;
  final String refreshToken;
  final DateTime refreshTokenExpiresAt;
  final bool mustChangePassword;
}

/// Holds the session tokens.
///
/// Security decisions:
/// - The ACCESS token is kept in memory only.
/// - Android/iOS: the REFRESH token is persisted in the platform keystore
///   (flutter_secure_storage: Android Keystore / iOS Keychain) so the app can
///   resume a session after a restart.
/// - Web: nothing is persisted (never localStorage/sessionStorage, which any
///   XSS could read); a page reload requires signing in again.
abstract class TokenStore {
  TokenPair? get tokens;

  /// Sets (or clears, with null) the tokens and persists the refresh token where supported.
  Future<void> save(TokenPair? value);

  /// Returns a persisted refresh token, if any.
  Future<String?> loadRefreshToken();
}

class MemoryTokenStore implements TokenStore {
  @override
  TokenPair? tokens;

  @override
  Future<void> save(TokenPair? value) async => tokens = value;

  @override
  Future<String?> loadRefreshToken() async => null;
}

class SecureTokenStore implements TokenStore {
  SecureTokenStore([FlutterSecureStorage? storage]) : _storage = storage ?? const FlutterSecureStorage();

  static const _key = 'vm_user_refresh_token';
  final FlutterSecureStorage _storage;

  @override
  TokenPair? tokens;

  @override
  Future<void> save(TokenPair? value) async {
    tokens = value;
    if (value == null) {
      await _storage.delete(key: _key);
    } else {
      await _storage.write(key: _key, value: value.refreshToken);
    }
  }

  @override
  Future<String?> loadRefreshToken() => _storage.read(key: _key);
}

/// Picks the store for the current platform.
TokenStore platformTokenStore() => kIsWeb ? MemoryTokenStore() : SecureTokenStore();
