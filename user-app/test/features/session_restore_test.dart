import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/core/auth/token_store.dart';
import 'package:voicemeeting_user/core/constants/app_config.dart';
import 'package:voicemeeting_user/core/errors/api_exception.dart';
import 'package:voicemeeting_user/core/models/models.dart';
import 'package:voicemeeting_user/di/providers.dart';
import 'package:voicemeeting_user/features/auth/auth_repository.dart';
import 'package:voicemeeting_user/features/auth/session_controller.dart';
import 'package:voicemeeting_user/features/meeting/meeting_controller.dart';
import 'package:voicemeeting_user/features/meeting/meeting_repository.dart';
import 'package:voicemeeting_user/features/meeting/voice_transport.dart';

const _user = UserAccount(id: 'u1', publicUserId: 'USR100001', displayName: 'Ann', status: 'ACTIVE');
const _network = ApiException(code: ApiException.networkError, message: 'offline');

TokenPair _pair(String refresh) => TokenPair(
  accessToken: 'a-$refresh',
  refreshToken: refresh,
  refreshTokenExpiresAt: DateTime(2030),
  mustChangePassword: false,
);

/// The platform keystore: only the refresh token survives a restart.
class FakeTokenStore implements TokenStore {
  FakeTokenStore(this.saved, this.log);
  String? saved;
  final List<String> log;

  @override
  TokenPair? tokens;

  @override
  Future<void> save(TokenPair? value) async {
    tokens = value;
    saved = value?.refreshToken;
    log.add(value == null ? 'tokens-cleared' : 'tokens-saved');
  }

  @override
  Future<String?> loadRefreshToken() async => saved;
}

class FakeAuth implements AuthRepository {
  FakeAuth(this.log);
  final List<String> log;
  ApiException? refreshError;
  ApiException? meError;
  int refreshes = 0;

  @override
  Future<TokenPair> refresh(String refreshToken) async {
    refreshes++;
    if (refreshError != null) throw refreshError!;
    return _pair('r${refreshes + 1}');
  }

  @override
  Future<UserAccount> me() async {
    if (meError != null) throw meError!;
    return _user;
  }

  @override
  Future<void> logout() async {
    log.add('auth-logout');
    if (refreshError != null) throw refreshError!;
  }

  @override
  Future<UserSession> loginWithUserId(String userId, String password) async => UserSession(_pair('r-login'), _user);
  @override
  Future<TokenPair> changePassword(String current, String next) => throw UnimplementedError();
  @override
  Future<void> resolveLink(String code) async {}
}

class LoggingMeetingRepo implements MeetingRepository {
  LoggingMeetingRepo(this.log);
  final List<String> log;

  @override
  Future<CurrentMeeting> current() async => const CurrentMeeting(
    Meeting(id: 'm1', status: 'LIVE', globalMute: false, capacityMax: 300, capacityCurrent: 1),
    '',
  );
  @override
  Future<MeetingConnection> join(String meetingId) async => const MeetingConnection(
    meetingId: 'm1',
    participantId: 'p',
    listen: RoomConnection('ws://lk', 'l'),
    talk: RoomConnection('ws://lk', 't'),
  );
  @override
  Future<void> leave(String meetingId) async => log.add('meeting-leave');
  @override
  Future<String> eventsTicket() async => 't';
  @override
  Future<PttLease> pttStart(String meetingId, int clientSeq) => throw UnimplementedError();
  @override
  Future<PttLease> pttRenew(String meetingId, int clientSeq) => throw UnimplementedError();
  @override
  Future<void> pttStop(String meetingId, int clientSeq, StopReason reason) async {}
}

class LoggingTransport implements VoiceTransport {
  LoggingTransport(this.log);
  final List<String> log;
  final _events = StreamController<TransportEvent>.broadcast();

  @override
  Stream<TransportEvent> get events => _events.stream;
  @override
  bool get canPublish => false;
  @override
  Future<void> connect(MeetingConnection connection) async => log.add('media-connect');
  @override
  Future<bool> prepareMicrophone() async => true;
  @override
  Future<void> startTalking() async {}
  @override
  Future<void> stopTalking() async => log.add('mic-off');
  @override
  Future<void> startAudio() async {}
  @override
  Future<void> disconnect() async {
    log.add('media-disconnect');
    await _events.close();
  }
}

({ProviderContainer c, FakeTokenStore tokens, FakeAuth auth, List<String> log}) setup({String? saved = 'r1'}) {
  final log = <String>[];
  final tokens = FakeTokenStore(saved, log);
  final auth = FakeAuth(log);
  final c = ProviderContainer(
    overrides: [
      appConfigProvider.overrideWithValue(const AppConfig(apiBaseUrl: 'http://api.test', environment: 'test')),
      tokenStoreProvider.overrideWithValue(tokens),
      authRepositoryProvider.overrideWithValue(auth),
      meetingRepositoryProvider.overrideWithValue(LoggingMeetingRepo(log)),
      voiceTransportFactoryProvider.overrideWithValue(() => LoggingTransport(log)),
    ],
  );
  addTearDown(c.dispose);
  c.listen(sessionProvider, (_, _) {});
  return (c: c, tokens: tokens, auth: auth, log: log);
}

Future<void> settle([int ms = 20]) => Future<void>.delayed(Duration(milliseconds: ms));

void main() {
  test('restore online: signed in with the profile', () async {
    final s = setup();
    await settle();
    final st = s.c.read(sessionProvider);
    expect(st.signedIn, isTrue);
    expect(st.offline, isFalse);
    expect(st.user?.displayName, 'Ann');
    expect(s.tokens.saved, 'r2', reason: 'rotated refresh token stored');
  });

  test('no saved session: signed out', () async {
    final s = setup(saved: null);
    await settle();
    expect(s.c.read(sessionProvider).status, SessionStatus.signedOut);
  });

  test('restore while offline keeps the saved session and stays signed in (offline)', () async {
    final s = setup();
    s.auth.refreshError = _network;
    await settle();
    final st = s.c.read(sessionProvider);
    expect(st.signedIn, isTrue);
    expect(st.offline, isTrue);
    expect(st.user, isNull, reason: 'profile unknown until the server is reachable');
    expect(s.tokens.saved, 'r1', reason: 'never cleared on a network error');
    expect(s.log, isNot(contains('tokens-cleared')));
  });

  test('server errors (5xx) and timeouts are treated as offline, not as sign-out', () async {
    for (final e in const [
      ApiException(code: 'INTERNAL', message: 'down', statusCode: 503),
      ApiException(code: ApiException.timeout, message: 'slow'),
    ]) {
      final s = setup();
      s.auth.refreshError = e;
      await settle();
      expect(s.c.read(sessionProvider).offline, isTrue, reason: e.code);
      expect(s.tokens.saved, 'r1');
    }
  });

  test('network back: retry signs in fully (profile loaded)', () async {
    final s = setup();
    s.auth.refreshError = _network;
    await settle();
    s.auth.refreshError = null;
    await s.c.read(sessionProvider.notifier).retryOffline();
    final st = s.c.read(sessionProvider);
    expect(st.offline, isFalse);
    expect(st.user?.id, 'u1');
  });

  test('offline restore retries by itself with backoff', () async {
    final s = setup();
    s.auth.refreshError = _network;
    await settle();
    s.auth.refreshError = null;
    // First automatic retry: 2 s ± 20 %.
    await settle(2600);
    expect(s.c.read(sessionProvider).offline, isFalse);
    expect(s.c.read(sessionProvider).user?.id, 'u1');
  });

  test('refresh token rejected (401): saved session cleared, signed out', () async {
    final s = setup();
    s.auth.refreshError = const ApiException(code: 'UNAUTHENTICATED', message: 'no', statusCode: 401);
    await settle();
    expect(s.c.read(sessionProvider).status, SessionStatus.signedOut);
    expect(s.tokens.saved, isNull);
  });

  test('rejected later, after an offline start: signed out then', () async {
    final s = setup();
    s.auth.refreshError = _network;
    await settle();
    s.auth.refreshError = const ApiException(code: 'UNAUTHENTICATED', message: 'no', statusCode: 401);
    await s.c.read(sessionProvider.notifier).retryOffline();
    expect(s.c.read(sessionProvider).status, SessionStatus.signedOut);
    expect(s.tokens.saved, isNull);
  });

  test('profile fetch offline after a successful refresh: offline, then only the profile is fetched', () async {
    final s = setup();
    s.auth.meError = _network;
    await settle();
    expect(s.c.read(sessionProvider).offline, isTrue);
    expect(s.tokens.saved, 'r2');
    s.auth.meError = null;
    await s.c.read(sessionProvider.notifier).retryOffline();
    expect(s.c.read(sessionProvider).user?.id, 'u1');
    expect(s.auth.refreshes, 1, reason: 'no second rotation');
  });

  test('logout leaves the meeting (mic off, media disconnected) before clearing the session', () async {
    final s = setup();
    await settle();
    await s.c.read(meetingControllerProvider.notifier).join('m1');
    expect(s.c.read(meetingControllerProvider).phase, MeetingPhase.connected);
    s.log.clear();

    await s.c.read(sessionProvider.notifier).logout();
    expect(s.c.read(meetingControllerProvider).phase, MeetingPhase.idle);
    expect(s.c.read(sessionProvider).status, SessionStatus.signedOut);
    expect(s.log, containsAllInOrder(['media-disconnect', 'meeting-leave', 'auth-logout', 'tokens-cleared']));
  });

  test('logout while offline still signs out locally', () async {
    final s = setup();
    s.auth.refreshError = _network;
    await settle();
    await s.c.read(sessionProvider.notifier).logout();
    expect(s.c.read(sessionProvider).status, SessionStatus.signedOut);
    expect(s.tokens.saved, isNull);
    await settle(2600);
    expect(s.c.read(sessionProvider).status, SessionStatus.signedOut, reason: 'no retry after logout');
  });
}
