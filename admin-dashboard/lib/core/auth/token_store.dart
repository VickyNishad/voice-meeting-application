/// Access/refresh token pair returned by the backend.
class TokenPair {
  const TokenPair({
    required this.accessToken,
    required this.accessTokenExpiresAt,
    required this.refreshToken,
    required this.refreshTokenExpiresAt,
    required this.mustChangePassword,
  });

  factory TokenPair.fromJson(Map<String, dynamic> json) => TokenPair(
    accessToken: json['accessToken'] as String,
    accessTokenExpiresAt: DateTime.parse(json['accessTokenExpiresAt'] as String),
    refreshToken: json['refreshToken'] as String?,
    refreshTokenExpiresAt: DateTime.parse(json['refreshTokenExpiresAt'] as String),
    mustChangePassword: json['mustChangePassword'] as bool? ?? false,
  );

  final String accessToken;
  final DateTime accessTokenExpiresAt;

  /// Null for Admins: their refresh token lives only in an HttpOnly cookie.
  final String? refreshToken;
  final DateTime refreshTokenExpiresAt;
  final bool mustChangePassword;
}

/// Holds the current session tokens.
///
/// Security decision (Phase 6): the ACCESS token is kept in memory only; the
/// refresh token is an HttpOnly, Secure, SameSite=Strict cookie set by the
/// backend (never readable by scripts, never in localStorage/sessionStorage).
/// A page reload restores the session through the cookie (refresh endpoint).
/// Persisting a refresh token in browser storage would expose it
/// to any XSS.
abstract class TokenStore {
  TokenPair? get tokens;
  set tokens(TokenPair? value);
}

class MemoryTokenStore implements TokenStore {
  @override
  TokenPair? tokens;
}
