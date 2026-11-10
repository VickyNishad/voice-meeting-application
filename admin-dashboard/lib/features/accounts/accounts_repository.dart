import '../../core/auth/token_store.dart';
import '../../core/models/models.dart';
import '../../core/network/api_client.dart';

/// Result of signing in or accepting an invitation.
class AdminSession {
  const AdminSession(this.tokens, this.admin);
  final TokenPair tokens;
  final AdminAccount admin;
}

AdminSession _session(Object? d) {
  final m = asMap(d);
  return AdminSession(TokenPair.fromJson(m), AdminAccount.fromJson(asMap(m['admin'])));
}

/// Authentication endpoints (public and own-session).
class AuthRepository {
  AuthRepository(this._api);
  final ApiClient _api;

  /// Regular Admins sign in with their User ID (ADM…) only; the Super Admin with
  /// its username. The backend accepts each role only through its own identifier.
  Future<AdminSession> login(String identifier, String password) {
    final id = identifier.trim();
    final field = isAdminUserId(id) ? 'userId' : 'username';
    return _api.post('/api/v1/auth/admin/login', {field: id, 'password': password}, _session, auth: false);
  }

  /// Cookie-based refresh: the browser sends the HttpOnly cookie; the custom
  /// header is the backend's CSRF requirement.
  Future<AdminSession> refresh() =>
      _api.post('/api/v1/auth/admin/refresh', null, _session, auth: false, headers: const {'X-CSRF-Protection': '1'});

  Future<void> logout() => _api.post('/api/v1/auth/admin/logout', null, ignore);

  /// Returns new tokens (all other sessions are revoked by the backend).
  Future<TokenPair> changePassword(String current, String next) => _api.post('/api/v1/auth/admin/change-password', {
    'currentPassword': current,
    'newPassword': next,
  }, (d) => TokenPair.fromJson(asMap(d)));

  Future<AdminAccount> me() => _api.get('/api/v1/me', (d) => AdminAccount.fromJson(asMap(d)));

  Future<void> requestPasswordReset(String email) =>
      _api.post('/api/v1/auth/admin/password-reset/request', {'email': email}, ignore, auth: false);

  Future<void> confirmPasswordReset(String token, String newPassword) => _api.post(
    '/api/v1/auth/admin/password-reset/confirm',
    {'token': token, 'newPassword': newPassword},
    ignore,
    auth: false,
  );

  Future<AdminSession> acceptInvitation(String token, String newPassword) => _api.post(
    '/api/v1/auth/admin/invitations/accept',
    {'token': token, 'newPassword': newPassword},
    _session,
    auth: false,
  );

  Future<void> confirmEmailChange(String token) =>
      _api.post('/api/v1/auth/admin/email-change/confirm', {'token': token}, ignore, auth: false);
}

/// Own profile (ADR-0004).
class ProfileRepository {
  ProfileRepository(this._api);
  final ApiClient _api;

  /// Only changed fields are sent; `null` clears an optional field.
  Future<AdminAccount> update(Map<String, Object?> changes) =>
      _api.patch('/api/v1/me/profile', changes, (d) => AdminAccount.fromJson(asMap(d)));

  Future<String> requestEmailChange(String newEmail, String currentPassword) => _api.post('/api/v1/me/email-change', {
    'newEmail': newEmail,
    'currentPassword': currentPassword,
  }, (d) => asMap(d)['pendingEmail'] as String);
}

String _tmpPassword(Object? d) => asMap(d)['temporaryPassword'] as String;

/// Admin management (Super Admin only).
class AdminsRepository {
  AdminsRepository(this._api);
  final ApiClient _api;

  Future<PageResult<AdminAccount>> list({int page = 1, int pageSize = 20, String? status}) => _api.get(
    '/api/v1/admins',
    (d) => PageResult.fromJson(asMap(d), AdminAccount.fromJson),
    query: {'page': page, 'pageSize': pageSize, 'status': status},
  );

  Future<AdminAccount> get(String id) => _api.get('/api/v1/admins/$id', (d) => AdminAccount.fromJson(asMap(d)));

  /// Creates an Admin; the backend generates the User ID (returned in `userId`).
  Future<AdminAccount> create({required String displayName, required String temporaryPassword}) => _api.post(
    '/api/v1/admins',
    {'displayName': displayName, 'temporaryPassword': temporaryPassword},
    (d) => AdminAccount.fromJson(asMap(d)),
  );

  Future<AdminAccount> setActive(String id, {required bool active}) => _api.post(
    '/api/v1/admins/$id/${active ? 'activate' : 'deactivate'}',
    null,
    (d) => AdminAccount.fromJson(asMap(d)),
  );

  Future<String> resetPassword(String id) => _api.post('/api/v1/admins/$id/reset-password', null, _tmpPassword);
}

class CreatedUser {
  const CreatedUser(this.user, this.accessLink);
  final UserAccount user;
  final String accessLink;
}

/// User management (Admin: own tenant; Super Admin: all tenants, read/limited).
class UsersRepository {
  UsersRepository(this._api);
  final ApiClient _api;

  Future<PageResult<UserAccount>> list({int page = 1, int pageSize = 20, String? status, String? q, String? adminId}) =>
      _api.get(
        '/api/v1/users',
        (d) => PageResult.fromJson(asMap(d), UserAccount.fromJson),
        query: {'page': page, 'pageSize': pageSize, 'status': status, 'q': q, 'adminId': adminId},
      );

  Future<UserAccount> get(String id) => _api.get('/api/v1/users/$id', (d) => UserAccount.fromJson(asMap(d)));

  Future<CreatedUser> create({
    required String displayName,
    required String mobileNumber,
    String? email,
    required String temporaryPassword,
  }) => _api.post(
    '/api/v1/users',
    {
      'displayName': displayName,
      'mobileNumber': mobileNumber,
      'email': (email == null || email.isEmpty) ? null : email,
      'temporaryPassword': temporaryPassword,
    },
    (d) {
      final m = asMap(d);
      return CreatedUser(UserAccount.fromJson(m), m['accessLink'] as String? ?? '');
    },
  );

  /// Only changed fields are sent; `null` clears the optional email.
  Future<UserAccount> update(String id, Map<String, Object?> changes) =>
      _api.patch('/api/v1/users/$id', changes, (d) => UserAccount.fromJson(asMap(d)));

  Future<UserAccount> setActive(String id, {required bool active}) => _api.post(
    '/api/v1/users/$id/${active ? 'reactivate' : 'deactivate'}',
    null,
    (d) => UserAccount.fromJson(asMap(d)),
  );

  Future<String> resetPassword(String id) => _api.post('/api/v1/users/$id/reset-password', null, _tmpPassword);

  Future<AccessLink> accessLink(String id) =>
      _api.get('/api/v1/users/$id/access-link', (d) => AccessLink.fromJson(asMap(d)));

  Future<AccessLink> ensureAccessLink(String id) =>
      _api.post('/api/v1/users/$id/access-link', null, (d) => AccessLink.fromJson(asMap(d)));

  /// Super Admin only. [confirmPublicUserId] must equal the User's public ID.
  Future<int> permanentlyDelete(String id, {required String confirmPublicUserId, required String reason}) =>
      _api.delete('/api/v1/users/$id', {
        'confirmPublicUserId': confirmPublicUserId,
        'reason': reason,
      }, (d) => (asMap(d)['pttRecordingsDeleted'] as num?)?.toInt() ?? 0);
}

/// Retention policy: own (Admin) or any Admin's (Super Admin, reason required).
class RetentionRepository {
  RetentionRepository(this._api);
  final ApiClient _api;

  Future<RetentionStatus> own() => _api.get('/api/v1/retention-policy', (d) => RetentionStatus.fromJson(asMap(d)));

  Future<RetentionStatus> setOwn(int days, {String? reason}) => _api.put('/api/v1/retention-policy', {
    'retentionDays': days,
    if (reason != null && reason.isNotEmpty) 'reason': reason,
  }, (d) => RetentionStatus.fromJson(asMap(d)));

  Future<RetentionStatus> ofAdmin(String adminId) =>
      _api.get('/api/v1/admins/$adminId/retention-policy', (d) => RetentionStatus.fromJson(asMap(d)));

  Future<RetentionStatus> setForAdmin(String adminId, int days, String reason) => _api.put(
    '/api/v1/admins/$adminId/retention-policy',
    {'retentionDays': days, 'reason': reason},
    (d) => RetentionStatus.fromJson(asMap(d)),
  );
}

/// A regular Admin's sign-in User ID (ADM100001; the old ADM-100001 form too), case-insensitive.
bool isAdminUserId(String s) => RegExp(r'^adm-?[0-9]{6,}$', caseSensitive: false).hasMatch(s.trim());
