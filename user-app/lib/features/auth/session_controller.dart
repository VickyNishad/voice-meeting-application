import 'dart:async';
import 'dart:math';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/auth/token_store.dart';
import '../../core/errors/api_exception.dart';
import '../../core/models/models.dart';
import '../../di/providers.dart';
import '../meeting/meeting_controller.dart';
import 'auth_repository.dart';

enum SessionStatus { restoring, signedOut, signedIn }

class SessionState {
  const SessionState._(
    this.status,
    this.user, {
    this.mustChangePassword = false,
    this.expired = false,
    this.offline = false,
  });

  const SessionState.restoring() : this._(SessionStatus.restoring, null);
  const SessionState.signedOut({bool expired = false}) : this._(SessionStatus.signedOut, null, expired: expired);
  const SessionState.signedIn(UserAccount user, {required bool mustChangePassword})
    : this._(SessionStatus.signedIn, user, mustChangePassword: mustChangePassword);

  /// A saved session restored while the server could not be reached: signed in,
  /// but with no access token and no profile yet ([user] is null). The
  /// controller keeps retrying and becomes [SessionState.signedIn] once the
  /// server answers, or signed out if the server rejects the saved session.
  const SessionState.offline() : this._(SessionStatus.signedIn, null, offline: true);

  final SessionStatus status;

  /// The signed-in User. Null while [offline]: the profile is not cached on the
  /// device, so screens show no name until the server is reachable.
  final UserAccount? user;

  /// The backend blocks every other action until the temporary password is changed.
  final bool mustChangePassword;

  /// True when the session ended because tokens could not be refreshed.
  final bool expired;

  /// See [SessionState.offline].
  final bool offline;

  bool get signedIn => status == SessionStatus.signedIn;
  bool get restoring => status == SessionStatus.restoring;
}

/// Owns the signed-in User and the token lifecycle. The UI never reads tokens.
class SessionController extends Notifier<SessionState> {
  static const offlineRetryBase = Duration(seconds: 2);
  static const offlineRetryMax = Duration(seconds: 30);

  late TokenStore _tokens;
  late AuthRepository _auth;
  final _rand = Random();

  /// Incremented whenever the session is replaced (login, logout, expiry): a
  /// restore that finishes afterwards is discarded.
  int _epoch = 0;
  Timer? _retry;
  int _retryFailures = 0;
  Future<void>? _resuming;

  @override
  SessionState build() {
    _tokens = ref.watch(tokenStoreProvider);
    _auth = ref.watch(authRepositoryProvider);
    final api = ref.watch(apiClientProvider);
    api.refresher = _refresh;
    api.onSessionExpired = () => _clear(expired: true);
    ref.onDispose(() => _retry?.cancel());
    Future<void>.microtask(_restore);
    return const SessionState.restoring();
  }

  Future<void> loginWithUserId(String userId, String password) async {
    await _apply(await _auth.loginWithUserId(userId.trim(), password));
  }

  /// Changes the password; the backend revokes all other sessions and returns new tokens.
  Future<void> changePassword(String current, String next) async {
    final tokens = await _auth.changePassword(current, next);
    await _tokens.save(tokens);
    state = SessionState.signedIn(await _auth.me(), mustChangePassword: tokens.mustChangePassword);
  }

  /// Leaves any meeting first (microphone off, media disconnected, server
  /// told), then ends the session on the server (best effort) and on this device.
  Future<void> logout() async {
    try {
      await ref.read(meetingControllerProvider.notifier).leave();
    } catch (_) {}
    try {
      await _auth.logout();
    } catch (_) {
      // Signing out locally must not depend on the network.
    }
    await _clear();
  }

  /// While [SessionState.offline]: try to reach the server now (app resumed,
  /// presence refresh). Otherwise a no-op.
  Future<void> retryOffline() {
    if (!state.offline) return Future<void>.value();
    _retry?.cancel();
    _retry = null;
    return _resumeSaved();
  }

  Future<void> _apply(UserSession s) async {
    _epoch++;
    _stopRetry();
    await _tokens.save(s.tokens);
    state = SessionState.signedIn(s.user, mustChangePassword: s.tokens.mustChangePassword);
  }

  /// Resumes a session from a refresh token kept in the platform keystore
  /// (Android/iOS only; the web build never persists tokens).
  ///
  /// The saved session is deleted only when the server rejects it (4xx). If the
  /// server cannot be reached the app stays signed in ([SessionState.offline])
  /// and keeps retrying with backoff.
  Future<void> _restore() async {
    final String? refresh;
    try {
      refresh = await _tokens.loadRefreshToken();
    } catch (_) {
      state = const SessionState.signedOut();
      return;
    }
    if (refresh == null) {
      state = const SessionState.signedOut();
      return;
    }
    await _resumeSaved();
  }

  Future<void> _resumeSaved() {
    final pending = _resuming;
    if (pending != null) return pending;
    final f = _resumeOnce().whenComplete(() => _resuming = null);
    _resuming = f;
    return f;
  }

  Future<void> _resumeOnce() async {
    final epoch = _epoch;
    try {
      var tokens = _tokens.tokens;
      if (tokens == null) {
        final saved = await _tokens.loadRefreshToken();
        if (epoch != _epoch) return;
        if (saved == null) {
          state = const SessionState.signedOut();
          return;
        }
        tokens = await _auth.refresh(saved);
        if (epoch != _epoch) return;
        await _tokens.save(tokens);
      }
      final user = await _auth.me();
      if (epoch != _epoch) return;
      _stopRetry();
      state = SessionState.signedIn(user, mustChangePassword: tokens.mustChangePassword);
    } on ApiException catch (e) {
      if (epoch != _epoch) return;
      if (_unreachable(e)) {
        _goOffline();
        return;
      }
      await _clear();
    } catch (_) {
      if (epoch != _epoch) return;
      await _clear();
    }
  }

  /// The server could not be reached or answered with a temporary failure.
  static bool _unreachable(ApiException e) {
    final s = e.statusCode;
    return e.code == ApiException.networkError ||
        e.code == ApiException.timeout ||
        (e.code == ApiException.invalidResponse && s == null) ||
        s == 429 ||
        (s != null && s >= 500);
  }

  void _goOffline() {
    if (!state.offline) state = const SessionState.offline();
    _retryFailures++;
    final ms = min(offlineRetryBase.inMilliseconds * pow(2, _retryFailures - 1), offlineRetryMax.inMilliseconds);
    final delay = Duration(milliseconds: (ms * (0.8 + _rand.nextDouble() * 0.4)).round());
    _retry?.cancel();
    _retry = Timer(delay, () {
      _retry = null;
      if (state.offline) unawaited(_resumeSaved());
    });
  }

  void _stopRetry() {
    _retry?.cancel();
    _retry = null;
    _retryFailures = 0;
  }

  Future<bool> _refresh() async {
    final current = _tokens.tokens;
    if (current == null) return false;
    try {
      final tokens = await _auth.refresh(current.refreshToken);
      await _tokens.save(tokens);
      return true;
    } catch (_) {
      return false;
    }
  }

  Future<void> _clear({bool expired = false}) async {
    _epoch++;
    _stopRetry();
    await _tokens.save(null);
    state = SessionState.signedOut(expired: expired);
  }
}

final sessionProvider = NotifierProvider<SessionController, SessionState>(SessionController.new);
