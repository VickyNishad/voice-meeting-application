// End-to-end flow through the REAL app: router, session, presence (auto-join),
// meeting controller and PTT screen. Only the network (fake HTTP backend) and
// the LiveKit connection (fake transport) are replaced.
//
// Proves: Login → PTT screen directly (no separate waiting page) → automatic
// detection and join → Connected only after the audio connection → Reconnecting
// on the same screen → meeting end returns to waiting on the same screen; no
// duplicate joins; PTT never reaches the server while not connected.

import 'dart:async';
import 'dart:convert';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:voicemeeting_user/app/app.dart';
import 'package:voicemeeting_user/core/auth/token_store.dart';
import 'package:voicemeeting_user/core/constants/app_config.dart';
import 'package:voicemeeting_user/core/models/models.dart';
import 'package:voicemeeting_user/core/network/api_client.dart';
import 'package:voicemeeting_user/di/providers.dart';
import 'package:voicemeeting_user/features/meeting/meeting_pages.dart';
import 'package:voicemeeting_user/features/meeting/meeting_presence.dart';
import 'package:voicemeeting_user/features/meeting/voice_transport.dart';
import 'package:voicemeeting_user/platform/background_keeper.dart';

/// Fake backend: routes "METHOD path" (query ignored) and records requests.
class _Backend implements HttpClientAdapter {
  Map<String, dynamic>? liveMeeting; // null = no meeting for this User's Admin
  final requests = <String>[];

  int count(String key) => requests.where((r) => r == key).length;

  @override
  Future<ResponseBody> fetch(RequestOptions o, Stream<Uint8List>? s, Future<void>? c) async {
    final key = '${o.method} ${o.path.split('?').first}';
    requests.add(key);
    (int, Object?) reply;
    switch (key) {
      case 'POST /api/v1/auth/user/login':
        reply = (200, {
          'accessToken': 'a',
          'accessTokenExpiresAt': '2030-01-01T00:00:00Z',
          'refreshToken': 'r',
          'refreshTokenExpiresAt': '2030-01-01T00:00:00Z',
          'mustChangePassword': false,
          'user': {'id': 'u1', 'publicUserId': 'USR100001', 'displayName': 'Uma', 'status': 'ACTIVE'},
        });
      case 'GET /api/v1/me':
        reply = (200, {'id': 'u1', 'publicUserId': 'USR100001', 'displayName': 'Uma', 'status': 'ACTIVE'});
      case 'GET /api/v1/meetings/current':
        reply = (200, {'meeting': liveMeeting, 'recordingConsentNotice': '', 'mutedByHost': false});
      case 'POST /api/v1/meetings/m1/join':
        reply = (200, {
          'meetingId': 'm1',
          'participantId': 'p1',
          'identity': 'user:s1',
          'listen': {'url': 'ws://lk', 'token': 'l', 'expiresAt': '2030-01-01T00:00:00Z'},
          'talk': {'url': 'ws://lk', 'token': 't', 'expiresAt': '2030-01-01T00:00:00Z'},
        });
      case 'POST /api/v1/meetings/m1/leave':
        reply = (200, null);
      case 'GET /api/v1/recordings':
        reply = (200, {'items': <Object>[], 'total': 0, 'page': 1, 'pageSize': 50});
      default: // e.g. the SSE ticket: missing endpoint → the app falls back to polling
        reply = (404, null);
    }
    final (status, data) = reply;
    final body = status < 400
        ? {'success': true, 'message': 'OK', 'data': data}
        : {
            'success': false,
            'message': 'Not found',
            'error': {'code': 'NOT_FOUND', 'details': <Object>[]},
          };
    return ResponseBody.fromString(
      jsonEncode(body),
      status,
      headers: {
        Headers.contentTypeHeader: [Headers.jsonContentType],
      },
    );
  }

  @override
  void close({bool force = false}) {}
}

/// Fake LiveKit connection: the test decides when media connects.
class _Transport implements VoiceTransport {
  _Transport(this.log);
  final List<String> log;
  final _events = StreamController<TransportEvent>.broadcast();
  final connectGate = Completer<void>();

  void emit(TransportEvent e) => _events.add(e);

  @override
  Stream<TransportEvent> get events => _events.stream;
  @override
  bool get canPublish => false; // the server never granted anything in this test
  @override
  Future<void> connect(MeetingConnection connection) async {
    log.add('connect ${connection.meetingId}');
    await connectGate.future;
  }

  @override
  Future<bool> prepareMicrophone() async => true;
  @override
  Future<void> startTalking() async => log.add('mic-on');
  @override
  Future<void> stopTalking() async => log.add('mic-off');
  @override
  Future<void> startAudio() async {}
  @override
  Future<void> disconnect() async {
    log.add('disconnect');
    if (!_events.isClosed) unawaited(_events.close());
  }
}

const _live = {
  'id': 'm1',
  'adminId': 'a1',
  'status': 'LIVE',
  'startedAt': '2026-11-10T10:00:00Z',
  'endedAt': null,
  'globalMute': false,
  'capacity': {'max': 300, 'current': 1},
};

void main() {
  testWidgets('login lands on the PTT screen; auto-join, reconnect and meeting end stay on it', (tester) async {
    SharedPreferences.setMockInitialValues({});
    tester.view
      ..physicalSize = const Size(390, 844)
      ..devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    final b = _Backend();
    final log = <String>[];
    final transports = <_Transport>[];
    final tokens = MemoryTokenStore();
    final dio = Dio(BaseOptions(baseUrl: 'http://test', validateStatus: (_) => true))..httpClientAdapter = b;
    final container = ProviderContainer(
      overrides: [
        appConfigProvider.overrideWithValue(const AppConfig(apiBaseUrl: 'http://test', environment: 'test')),
        tokenStoreProvider.overrideWithValue(tokens),
        apiClientProvider.overrideWithValue(ApiClient(dio, tokens: tokens)),
        voiceTransportFactoryProvider.overrideWithValue(() => (transports..add(_Transport(log))).last),
        backgroundKeeperImplProvider.overrideWithValue(const NoopBackgroundKeeper()),
        presenceTimingProvider.overrideWithValue(
          const PresenceTiming(
            pollWithoutStream: Duration(milliseconds: 200),
            pollWithStream: Duration(milliseconds: 200),
            pollErrorBase: Duration(milliseconds: 200),
            streamRetryBase: Duration(milliseconds: 200),
            streamUnavailableRetry: Duration(minutes: 5),
            joinRetryBase: Duration(milliseconds: 200),
            maxBackoff: Duration(milliseconds: 400),
          ),
        ),
      ],
    );
    addTearDown(container.dispose);
    await tester.pumpWidget(UncontrolledProviderScope(container: container, child: const App()));
    Future<void> settle([int ms = 600]) async {
      for (var i = 0; i < ms ~/ 50; i++) {
        await tester.pump(const Duration(milliseconds: 50));
      }
    }

    await settle();

    // ---- 1. Login → the PTT screen directly (no separate waiting page) ----
    await tester.enterText(find.byKey(const Key('userId')), 'USR100001');
    await tester.enterText(find.byKey(const Key('password')), 'correct horse battery');
    await tester.tap(find.byKey(const Key('login')));
    await settle();
    expect(find.byType(PttScreen), findsOneWidget);
    expect(find.byKey(const Key('ptt')), findsOneWidget, reason: 'PTT button always visible');
    expect(find.text('Waiting for the meeting'), findsNothing, reason: 'the old separate waiting page is gone');

    // ---- 2. No meeting: still the PTT screen, waiting for the Host ----
    expect(find.text(PttCopy.waitingForHost), findsOneWidget);
    expect(b.count('POST /api/v1/meetings/m1/join'), 0);
    // Pressing while not connected never reaches the server.
    await tester.tap(find.byKey(const Key('ptt')));
    await settle(200);
    expect(b.requests.where((r) => r.contains('/ptt/')), isEmpty);

    // ---- 3. Host starts the meeting → automatic join (exactly once) ----
    b.liveMeeting = _live;
    await settle(1200); // several polls happen while the media connection is pending
    expect(b.count('POST /api/v1/meetings/m1/join'), 1, reason: 'no duplicate joins while connecting');
    expect(transports, hasLength(1), reason: 'no duplicate audio connections');
    // ---- 4. Connected only after the audio connection succeeds ----
    expect(find.text(PttCopy.listening), findsNothing);
    expect(find.text(PttCopy.connecting), findsOneWidget);
    transports.single.connectGate.complete();
    await settle();
    expect(find.text(PttCopy.listening), findsOneWidget);
    expect(find.byType(PttScreen), findsOneWidget);
    await settle(1000);
    expect(b.count('POST /api/v1/meetings/m1/join'), 1, reason: 'polls while connected do not rejoin');

    // ---- 5. Network interruption → Reconnecting on the same screen ----
    transports.single.emit(const TransportReconnecting());
    await settle(200);
    expect(find.text(PttCopy.reconnecting), findsOneWidget);
    expect(find.byType(PttScreen), findsOneWidget);
    transports.single.emit(const TransportReconnected());
    await settle(200);
    expect(find.text(PttCopy.listening), findsOneWidget);

    // ---- 6. Meeting ends → back to waiting on the same screen ----
    b.liveMeeting = null;
    transports.single.emit(const TransportDisconnected('roomDeleted'));
    for (var i = 0; i < 24; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 10)));
      await tester.pump(const Duration(milliseconds: 50));
    }
    expect(find.byType(PttScreen), findsOneWidget);
    expect(find.text(PttCopy.waitingForHost), findsOneWidget);
    expect(log, contains('disconnect'));
    expect(log, isNot(contains('mic-on')), reason: 'the microphone was never published without a grant');
    expect(b.requests.where((r) => r.contains('/ptt/')), isEmpty);

    // Clean up timers before the test ends.
    await tester.pumpWidget(const SizedBox());
    container.dispose();
    await tester.pump(const Duration(seconds: 1));
  });
}
