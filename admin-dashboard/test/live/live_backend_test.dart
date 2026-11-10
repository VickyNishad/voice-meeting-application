// Live contract test: runs the dashboard's real repositories and models against a
// running backend. Skipped unless LIVE_API_BASE_URL, LIVE_SA_USERNAME and
// LIVE_SA_PASSWORD are set (use a throwaway database — it creates accounts).
//
//   LIVE_API_BASE_URL=http://localhost:58090 LIVE_SA_USERNAME=... LIVE_SA_PASSWORD=... \
//     flutter test test/live/live_backend_test.dart
import 'dart:io';
import 'dart:math';

import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/core/auth/token_store.dart';
import 'package:voicemeeting_admin/core/errors/api_exception.dart';
import 'package:voicemeeting_admin/core/network/api_client.dart';
import 'package:voicemeeting_admin/features/accounts/accounts_repository.dart';

void main() {
  final base = Platform.environment['LIVE_API_BASE_URL'];
  final saUser = Platform.environment['LIVE_SA_USERNAME'];
  final saPass = Platform.environment['LIVE_SA_PASSWORD'];
  final skip = (base == null || saUser == null || saPass == null) ? 'LIVE_* environment not set' : null;

  ApiClient client(TokenStore t) => ApiClient.create(base!, tokens: t);
  final rnd = Random().nextInt(1 << 30).toRadixString(16);
  // Plus-addresses of the real sender mailbox (LIVE_MAIL_BASE) so notification emails reach their owner.
  final mailBase = Platform.environment['LIVE_MAIL_BASE'] ?? 'live@example.test';
  String mail(String tag) => '${mailBase.split('@').first}+$tag@${mailBase.split('@').last}';

  test('Super Admin → Admin → User flow against the real backend', skip: skip, () async {
    // Super Admin signs in.
    final saTokens = MemoryTokenStore();
    final saApi = client(saTokens);
    final saAuth = AuthRepository(saApi);
    final sa = await saAuth.login(saUser!, saPass!);
    saTokens.tokens = sa.tokens;
    expect(sa.admin.isSuperAdmin, isTrue);
    if (sa.admin.mustChangePassword) {
      // A bootstrapped Super Admin must replace the initial password first.
      await expectLater(
        AdminsRepository(saApi).list(),
        throwsA(isA<ApiException>().having((e) => e.code, 'code', 'PASSWORD_CHANGE_REQUIRED')),
      );
      saTokens.tokens = await saAuth.changePassword(saPass, '$saPass-rotated');
    }

    // Creates an Admin with a temporary password.
    final admins = AdminsRepository(saApi);
    const tmp = 'Temporary-pass-123';
    final created = await admins.create(displayName: 'Live Admin', temporaryPassword: tmp);
    expect(created.mustChangePassword, isTrue);
    expect(created.userId, matches(RegExp(r'^ADM[0-9]{6,}$')));
    expect(created.email, isNull);
    final listed = await admins.list(status: 'ACTIVE');
    expect(listed.items.any((a) => a.id == created.id), isTrue);

    // Admin signs in; everything except password change is blocked.
    final aTokens = MemoryTokenStore();
    final aApi = client(aTokens);
    final auth = AuthRepository(aApi);
    // Admins sign in with the generated User ID only.
    final s = await auth.login(created.userId!, tmp);
    aTokens.tokens = s.tokens;
    expect(s.admin.mustChangePassword, isTrue);
    await expectLater(
      UsersRepository(aApi).list(),
      throwsA(isA<ApiException>().having((e) => e.code, 'code', 'PASSWORD_CHANGE_REQUIRED')),
    );
    aTokens.tokens = await auth.changePassword(tmp, 'A-much-better-password-1');
    expect((await auth.me()).mustChangePassword, isFalse);

    // Retention gate: not configured → configure.
    final retention = RetentionRepository(aApi);
    final before = await retention.own();
    expect(before.canStartMeetings, isFalse);
    final after = await retention.setOwn(30);
    expect(after.canStartMeetings, isTrue);
    expect(after.policy!.retentionDays, 30);

    // Users.
    final users = UsersRepository(aApi);
    final mobile = '+9198${(10000000 + Random().nextInt(89999999))}';
    final u = await users.create(displayName: 'Live User', mobileNumber: mobile, temporaryPassword: tmp);
    expect(u.user.mobileNumber, mobile);
    expect(u.accessLink, isNotEmpty);
    final page = await users.list(q: 'Live User');
    expect(page.items.any((x) => x.id == u.user.id), isTrue);
    final edited = await users.update(u.user.id, {'email': mail('lu-$rnd')});
    expect(edited.email, mail('lu-$rnd'));
    expect((await users.setActive(u.user.id, active: false)).status, 'DEACTIVATED');
    expect((await users.resetPassword(u.user.id)), isNotEmpty);
    expect((await users.accessLink(u.user.id)).url, isNotEmpty);

    // Super Admin changes the Admin's policy (reason required).
    final r2 = await RetentionRepository(saApi).setForAdmin(created.id, 45, 'Live test change');
    expect(r2.policy!.retentionDays, 45);
    expect(r2.policy!.changeReason, 'Live test change');

    // Profile.
    final prof = await ProfileRepository(aApi).update({'organizationName': 'Live Org'});
    expect(prof.organizationName, 'Live Org');

    // Super Admin permanently deletes the User.
    final deleted = await users.get(u.user.id);
    final n = await UsersRepository(
      saApi,
    ).permanentlyDelete(u.user.id, confirmPublicUserId: deleted.publicUserId, reason: 'Live test cleanup');
    expect(n, 0);
    expect((await UsersRepository(saApi).get(u.user.id)).status, 'DELETED');

    await auth.logout();
  });
}
