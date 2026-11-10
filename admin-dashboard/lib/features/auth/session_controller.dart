import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/auth/token_store.dart';
import '../../core/models/models.dart';
import '../../di/providers.dart';
import '../accounts/accounts_repository.dart';

enum SessionStatus { restoring, signedOut, signedIn }

class SessionState {
  const SessionState._(this.status, this.admin, {this.expired = false});

  const SessionState.restoring() : this._(SessionStatus.restoring, null);
  const SessionState.signedOut({bool expired = false}) : this._(SessionStatus.signedOut, null, expired: expired);
  const SessionState.signedIn(AdminAccount admin) : this._(SessionStatus.signedIn, admin);

  final SessionStatus status;
  final AdminAccount? admin;

  /// True when the session ended because tokens could not be refreshed.
  final bool expired;

  bool get signedIn => status == SessionStatus.signedIn;
  bool get restoring => status == SessionStatus.restoring;

  /// The backend blocks every other action until the temporary password is changed.
  bool get mustChangePassword => admin?.mustChangePassword ?? false;
}

/// Owns the signed-in Admin and the token lifecycle. The UI never reads tokens.
class SessionController extends Notifier<SessionState> {
  late final TokenStore _tokens;
  late final AuthRepository _auth;

  @override
  SessionState build() {
    _tokens = ref.watch(tokenStoreProvider);
    _auth = ref.watch(authRepositoryProvider);
    final api = ref.watch(apiClientProvider);
    api.refresher = _refresh;
    api.onSessionExpired = () => _clear(expired: true);
    // Restore a session from the HttpOnly refresh cookie (page reload).
    Future<void>.microtask(_restore);
    return const SessionState.restoring();
  }

  Future<void> login(String username, String password) async {
    _apply(await _auth.login(username.trim(), password));
  }

  Future<void> acceptInvitation(String token, String newPassword) async {
    _apply(await _auth.acceptInvitation(token, newPassword));
  }

  /// Changes the password; the backend revokes all other sessions and returns new tokens.
  Future<void> changePassword(String current, String next) async {
    _tokens.tokens = await _auth.changePassword(current, next);
    await reloadMe();
  }

  Future<void> reloadMe() async {
    state = SessionState.signedIn(await _auth.me());
  }

  /// Updates the cached Admin after a profile change.
  void updateAdmin(AdminAccount admin) {
    if (state.signedIn) state = SessionState.signedIn(admin);
  }

  Future<void> logout() async {
    try {
      await _auth.logout();
    } catch (_) {
      // Signing out locally must not depend on the network.
    }
    _clear();
  }

  void _apply(AdminSession s) {
    _tokens.tokens = s.tokens;
    state = SessionState.signedIn(s.admin);
  }

  Future<void> _restore() async {
    if (!state.restoring) return;
    try {
      _apply(await _auth.refresh());
    } catch (_) {
      if (state.restoring) state = const SessionState.signedOut();
    }
  }

  Future<bool> _refresh() async {
    try {
      _apply(await _auth.refresh());
      return true;
    } catch (_) {
      return false;
    }
  }

  void _clear({bool expired = false}) {
    _tokens.tokens = null;
    state = SessionState.signedOut(expired: expired);
  }
}

final sessionProvider = NotifierProvider<SessionController, SessionState>(SessionController.new);
