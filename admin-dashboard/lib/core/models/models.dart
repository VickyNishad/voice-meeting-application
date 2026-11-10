/// API models (hand-written; mirror backend `internal/dto`).
library;

DateTime? _dt(Object? v) => v is String ? DateTime.parse(v).toLocal() : null;
String? _s(Object? v) => v as String?;

enum Role { superAdmin, admin }

class AdminAccount {
  const AdminAccount({
    required this.id,
    required this.role,
    required this.username,
    required this.displayName,
    this.userId,
    this.email,
    required this.status,
    required this.mustChangePassword,
    required this.createdAt,
    this.mobileNumber,
    this.organizationName,
    this.lastLoginAt,
    this.pendingEmail,
    this.pendingEmailExpiresAt,
  });

  factory AdminAccount.fromJson(Map<String, dynamic> j) {
    final pending = j['pendingEmailChange'];
    final p = pending is Map<String, dynamic> ? pending : null;
    return AdminAccount(
      id: j['id'] as String,
      role: j['role'] == 'SUPER_ADMIN' ? Role.superAdmin : Role.admin,
      username: j['username'] as String,
      displayName: j['displayName'] as String,
      userId: _s(j['userId']),
      email: _s(j['email']),
      status: j['status'] as String,
      mustChangePassword: j['mustChangePassword'] as bool? ?? false,
      createdAt: _dt(j['createdAt'])!,
      mobileNumber: _s(j['mobileNumber']),
      organizationName: _s(j['organizationName']),
      lastLoginAt: _dt(j['lastLoginAt']),
      pendingEmail: _s(p?['email']),
      pendingEmailExpiresAt: _dt(p?['expiresAt']),
    );
  }

  final String id;
  final Role role;
  final String username;
  final String displayName;

  /// Regular Admins: system-generated sign-in User ID (ADM…). Null for the Super Admin.
  final String? userId;

  /// Super Admin only; regular Admins have no email.
  final String? email;
  final String status; // ACTIVE | DEACTIVATED | PENDING_INVITATION
  final bool mustChangePassword;
  final DateTime createdAt;
  final String? mobileNumber;
  final String? organizationName;
  final DateTime? lastLoginAt;
  final String? pendingEmail;
  final DateTime? pendingEmailExpiresAt;

  bool get isSuperAdmin => role == Role.superAdmin;

  /// What this account signs in with: User ID (Admins) or username (Super Admin).
  String get signInId => userId ?? username;
}

class UserAccount {
  const UserAccount({
    required this.id,
    required this.publicUserId,
    required this.adminId,
    required this.displayName,
    required this.status,
    required this.createdAt,
    required this.updatedAt,
    this.mobileNumber,
    this.email,
    this.lastLoginAt,
  });

  factory UserAccount.fromJson(Map<String, dynamic> j) => UserAccount(
    id: j['id'] as String,
    publicUserId: j['publicUserId'] as String,
    adminId: j['adminId'] as String,
    displayName: j['displayName'] as String,
    status: j['status'] as String,
    createdAt: _dt(j['createdAt'])!,
    updatedAt: _dt(j['updatedAt'])!,
    mobileNumber: _s(j['mobileNumber']),
    email: _s(j['email']),
    lastLoginAt: _dt(j['lastLoginAt']),
  );

  final String id;
  final String publicUserId;
  final String adminId;
  final String displayName;
  final String status; // ACTIVE | DEACTIVATED | DELETED
  final DateTime createdAt;
  final DateTime updatedAt;
  final String? mobileNumber;
  final String? email;
  final DateTime? lastLoginAt;
}

class RetentionPolicy {
  const RetentionPolicy({
    required this.id,
    required this.retentionDays,
    required this.createdByAdminId,
    required this.createdAt,
    this.changeReason,
  });

  factory RetentionPolicy.fromJson(Map<String, dynamic> j) => RetentionPolicy(
    id: j['id'] as String,
    retentionDays: (j['retentionDays'] as num).toInt(),
    createdByAdminId: j['createdByAdminId'] as String,
    createdAt: _dt(j['createdAt'])!,
    changeReason: _s(j['changeReason']),
  );

  final String id;
  final int retentionDays;
  final String createdByAdminId;
  final DateTime createdAt;
  final String? changeReason;
}

/// Retention status of one Admin. Meetings can be started only when
/// [configured] and [valid] (database-enforced gate, ADR-0001 §7).
class RetentionStatus {
  const RetentionStatus({
    required this.adminId,
    required this.configured,
    required this.valid,
    this.violation,
    this.policy,
    this.minDays,
    this.maxDays,
  });

  factory RetentionStatus.fromJson(Map<String, dynamic> j) {
    final limits = j['limits'] is Map<String, dynamic>
        ? j['limits'] as Map<String, dynamic>
        : const <String, dynamic>{};
    final policy = j['policy'];
    return RetentionStatus(
      adminId: j['adminId'] as String,
      configured: j['configured'] as bool,
      valid: j['valid'] as bool,
      violation: _s(j['violation']),
      policy: policy is Map<String, dynamic> ? RetentionPolicy.fromJson(policy) : null,
      minDays: (limits['minDays'] as num?)?.toInt(),
      maxDays: (limits['maxDays'] as num?)?.toInt(),
    );
  }

  final String adminId;
  final bool configured;
  final bool valid;
  final String? violation;
  final RetentionPolicy? policy;
  final int? minDays;
  final int? maxDays;

  bool get canStartMeetings => configured && valid;
}

class AccessLink {
  const AccessLink({required this.url, required this.createdAt});

  factory AccessLink.fromJson(Map<String, dynamic> j) =>
      AccessLink(url: j['url'] as String, createdAt: _dt(j['createdAt'])!);

  final String url;
  final DateTime createdAt;
}

class PageResult<T> {
  const PageResult({required this.items, required this.page, required this.pageSize, required this.total});

  factory PageResult.fromJson(Map<String, dynamic> j, T Function(Map<String, dynamic>) item) => PageResult(
    items: (j['items'] as List<dynamic>? ?? const []).whereType<Map<String, dynamic>>().map(item).toList(),
    page: (j['page'] as num).toInt(),
    pageSize: (j['pageSize'] as num).toInt(),
    total: (j['total'] as num).toInt(),
  );

  final List<T> items;
  final int page;
  final int pageSize;
  final int total;

  int get pageCount => total == 0 ? 1 : ((total + pageSize - 1) ~/ pageSize);
}
