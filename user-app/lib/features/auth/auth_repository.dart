import '../../core/auth/token_store.dart';
import '../../core/models/models.dart';
import '../../core/network/api_client.dart';

/// User authentication endpoints (`/auth/user/*`, `/me`, `/links/*`).
class AuthRepository {
  AuthRepository(this._api);

  final ApiClient _api;

  Future<UserSession> loginWithUserId(String userId, String password) => _api.post(
    '/api/v1/auth/user/login',
    {'method': 'USER_ID', 'userId': userId, 'password': password},
    (d) => UserSession.fromJson(asMap(d)),
    auth: false,
  );

  /// Rotates the refresh token (the old one becomes invalid).
  Future<TokenPair> refresh(String refreshToken) => _api.post(
    '/api/v1/auth/user/refresh',
    {'refreshToken': refreshToken},
    (d) => TokenPair.fromJson(asMap(d)),
    auth: false,
  );

  Future<TokenPair> changePassword(String current, String next) => _api.post('/api/v1/auth/user/change-password', {
    'currentPassword': current,
    'newPassword': next,
  }, (d) => TokenPair.fromJson(asMap(d)));

  Future<void> logout() => _api.post('/api/v1/auth/user/logout', null, ignore);

  Future<UserAccount> me() => _api.get('/api/v1/me', (d) => UserAccount.fromJson(asMap(d)));

  /// Checks that an access link is valid (no account data is revealed).
  Future<void> resolveLink(String code) => _api.get('/api/v1/links/${Uri.encodeComponent(code)}', ignore, auth: false);
}
