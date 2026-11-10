import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/app/router/app_router.dart';
import 'package:voicemeeting_user/core/models/models.dart';
import 'package:voicemeeting_user/features/auth/session_controller.dart';

const _user = UserAccount(id: 'u', publicUserId: 'U1', displayName: 'A', status: 'ACTIVE');

String? go(String loc, SessionState s, {bool config = true}) =>
    redirectFor(location: loc, configValid: config, session: s);

void main() {
  test('invalid configuration always shows the configuration screen', () {
    expect(go('/ptt', const SessionState.signedOut(), config: false), AppRoutes.config);
    expect(go('/config', const SessionState.signedOut(), config: false), isNull);
  });

  test('restoring stays on the splash screen', () {
    expect(go('/ptt', const SessionState.restoring()), AppRoutes.splash);
    expect(go('/', const SessionState.restoring()), isNull);
  });

  test('signed out: login, or an access link', () {
    expect(go('/ptt', const SessionState.signedOut()), AppRoutes.login);
    expect(go('/', const SessionState.signedOut()), AppRoutes.login);
    expect(go('/link/abc', const SessionState.signedOut()), isNull);
    expect(go('/login', const SessionState.signedOut()), isNull);
  });

  test('access link with a saved session skips the login screen', () {
    const s = SessionState.signedIn(_user, mustChangePassword: false);
    expect(go('/link/abc', s), AppRoutes.ptt);
    // While the saved session is being restored the link waits on the splash screen.
    expect(go('/link/abc', const SessionState.restoring()), AppRoutes.splash);
  });

  test('temporary password must be changed before anything else', () {
    const s = SessionState.signedIn(_user, mustChangePassword: true);
    expect(go('/ptt', s), AppRoutes.changePassword);
    expect(go('/login', s), AppRoutes.changePassword);
    expect(go('/change-password', s), isNull);
  });

  test('signed in: always the single Push-to-Talk screen', () {
    const s = SessionState.signedIn(_user, mustChangePassword: false);
    expect(go('/login', s), AppRoutes.ptt);
    expect(go('/', s), AppRoutes.ptt);
    expect(go('/change-password', s), AppRoutes.ptt);
    expect(go('/ptt', s), isNull);
    // Old routes no longer exist.
    expect(go('/home', s), AppRoutes.ptt);
    expect(go('/meeting', s), AppRoutes.ptt);
  });
}
