import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/core/constants/app_config.dart';
import 'package:voicemeeting_user/core/errors/api_exception.dart';
import 'package:voicemeeting_user/core/models/models.dart';
import 'package:voicemeeting_user/di/providers.dart';
import 'package:voicemeeting_user/features/auth/session_controller.dart';
import 'package:voicemeeting_user/features/meeting/meeting_controller.dart';
import 'package:voicemeeting_user/features/meeting/meeting_events_client.dart';
import 'package:voicemeeting_user/features/meeting/meeting_presence.dart';
import 'package:voicemeeting_user/features/meeting/meeting_repository.dart';
import 'package:voicemeeting_user/features/meeting/ptt_contract.dart';
import 'package:voicemeeting_user/features/meeting/voice_transport.dart';

const _network = ApiException(code: ApiException.networkError, message: 'offline');

/// The backend as seen by one User: which meeting of their Admin is live.
class FakeServer implements MeetingRepository {
  String? liveId;
  bool down = false;
  ApiException? joinError;
  Completer<void>? joinGate;
  bool streamAvailable = false;
  final joins = <String>[];
  final leaves = <String>[];
  int currentCalls = 0;
  int tickets = 0;

  @override
  Future<CurrentMeeting> current() async {
    currentCalls++;
    if (down) throw _network;
    final id = liveId;
    return CurrentMeeting(
      id == null ? null : Meeting(id: id, status: 'LIVE', globalMute: false, capacityMax: 300, capacityCurrent: 1),
      'This meeting is recorded.',
    );
  }

  @override
  Future<MeetingConnection> join(String meetingId) async {
    joins.add(meetingId);
    if (joinGate != null) await joinGate!.future;
    if (down) throw _network;
    if (joinError != null) throw joinError!;
    if (liveId != meetingId) throw const ApiException(code: 'MEETING_NOT_LIVE', message: 'ended', statusCode: 409);
    return MeetingConnection(
      meetingId: meetingId,
      participantId: 'p',
      listen: const RoomConnection('ws://lk', 'l'),
      talk: const RoomConnection('ws://lk', 't'),
    );
  }

  @override
  Future<void> leave(String meetingId) async => leaves.add(meetingId);

  @override
  Future<String> eventsTicket() async {
    tickets++;
    if (down) throw _network;
    if (!streamAvailable) throw const ApiException(code: 'NOT_FOUND', message: 'no', statusCode: 404);
    return 'ticket-$tickets';
  }

  @override
  Future<PttLease> pttStart(String meetingId, int clientSeq) => throw UnimplementedError();
  @override
  Future<PttLease> pttRenew(String meetingId, int clientSeq) => throw UnimplementedError();
  @override
  Future<void> pttStop(String meetingId, int clientSeq, StopReason reason) async {}
}

class FakeTransport implements VoiceTransport {
  final _events = StreamController<TransportEvent>.broadcast();
  final calls = <String>[];
  void emit(TransportEvent e) => _events.add(e);

  @override
  Stream<TransportEvent> get events => _events.stream;
  @override
  bool get canPublish => false;
  @override
  Future<void> connect(MeetingConnection connection) async => calls.add('connect:${connection.meetingId}');
  @override
  Future<bool> prepareMicrophone() async => true;
  @override
  Future<void> startTalking() async => calls.add('mic-on');
  @override
  Future<void> stopTalking() async => calls.add('mic-off');
  @override
  Future<void> startAudio() async {}
  @override
  Future<void> disconnect() async => calls.add('disconnect');
}

/// The realtime stream: the test opens/emits/closes it.
class FakeConnector implements MeetingEventsConnector {
  final opened = <Uri>[];
  StreamController<MeetingStreamSignal>? current;

  @override
  Stream<MeetingStreamSignal> open(Uri url) {
    opened.add(url);
    current = StreamController<MeetingStreamSignal>();
    return current!.stream;
  }

  void emit(MeetingStreamSignal s) => current!.add(s);

  Future<void> closeCurrent() async => current?.close();
}

class FakeSession extends SessionController {
  FakeSession(this.initial);
  final SessionState initial;
  int offlineRetries = 0;

  @override
  SessionState build() => initial;

  void set(SessionState s) => state = s;

  @override
  Future<void> retryOffline() async => offlineRetries++;
}

const _user = UserAccount(id: 'u1', publicUserId: 'USR100001', displayName: 'Ann', status: 'ACTIVE');

class Harness {
  Harness(this.c, this.server, this.connector, this.transports, this.session);
  final ProviderContainer c;
  final FakeServer server;
  final FakeConnector connector;
  final List<FakeTransport> transports;
  final FakeSession session;

  MeetingPresence get presence => c.read(meetingPresenceProvider);
  MeetingState get meeting => c.read(meetingControllerProvider);
  PttScreenPhase get screen => pttScreenPhase(presence, meeting);
  FakeTransport get transport => transports.last;
}

const fastTiming = PresenceTiming(
  pollWithoutStream: Duration(milliseconds: 60),
  pollWithStream: Duration(seconds: 30),
  pollErrorBase: Duration(milliseconds: 20),
  streamRetryBase: Duration(milliseconds: 20),
  streamUnavailableRetry: Duration(seconds: 30),
  joinRetryBase: Duration(milliseconds: 40),
  maxBackoff: Duration(milliseconds: 200),
);

Harness start({
  String? liveId,
  bool stream = false,
  PresenceTiming timing = fastTiming,
  SessionState session = const SessionState.signedIn(_user, mustChangePassword: false),
}) {
  final server = FakeServer()
    ..liveId = liveId
    ..streamAvailable = stream;
  final connector = FakeConnector();
  final transports = <FakeTransport>[];
  final fakeSession = FakeSession(session);
  final c = ProviderContainer(
    overrides: [
      appConfigProvider.overrideWithValue(const AppConfig(apiBaseUrl: 'http://api.test', environment: 'test')),
      sessionProvider.overrideWith(() => fakeSession),
      meetingRepositoryProvider.overrideWithValue(server),
      meetingEventsConnectorProvider.overrideWithValue(connector),
      presenceTimingProvider.overrideWithValue(timing),
      voiceTransportFactoryProvider.overrideWithValue(() {
        final t = FakeTransport();
        transports.add(t);
        return t;
      }),
    ],
  );
  addTearDown(c.dispose);
  // The screen keeps the presence alive by watching it.
  c.listen(meetingPresenceProvider, (_, _) {});
  return Harness(c, server, connector, transports, fakeSession);
}

Future<void> wait([int ms = 10]) => Future<void>.delayed(Duration(milliseconds: ms));

void main() {
  test('no meeting: waiting for the Host, nothing joined', () async {
    final h = start();
    expect(h.presence, isA<PresenceUnknown>());
    await wait(150);
    expect(h.presence, isA<PresenceNoMeeting>());
    expect(h.screen, PttScreenPhase.waitingForHost);
    expect(h.server.joins, isEmpty);
    expect(h.server.currentCalls, greaterThan(1), reason: 'keeps polling while waiting');
  });

  test('already live at startup: joins by itself and plays Host audio', () async {
    final h = start(liveId: 'm1');
    await wait(50);
    expect(h.presence, isA<PresenceLive>());
    expect((h.presence as PresenceLive).recordingNotice, 'This meeting is recorded.');
    expect(h.meeting.phase, MeetingPhase.connected);
    expect(h.meeting.meetingId, 'm1');
    expect(h.screen, PttScreenPhase.connected);
    expect(h.server.joins, ['m1']);
    expect(h.transports.single.calls, ['connect:m1']);
  });

  test('meeting starts (seen by polling): joins exactly once', () async {
    final h = start();
    await wait(80);
    expect(h.screen, PttScreenPhase.waitingForHost);
    h.server.liveId = 'm1';
    await wait(400); // several poll cycles
    expect(h.meeting.phase, MeetingPhase.connected);
    expect(h.server.joins, ['m1']);
    expect(h.transports.length, 1);
  });

  test('meeting starts (event stream): joins once, duplicate events are harmless', () async {
    final h = start(
      stream: true,
      timing: const PresenceTiming(
        pollWithoutStream: Duration(seconds: 30),
        pollWithStream: Duration(seconds: 30),
        streamRetryBase: Duration(milliseconds: 20),
        maxBackoff: Duration(milliseconds: 200),
      ),
    );
    await wait(30);
    expect(h.connector.opened.single.toString(), 'http://api.test/api/v1/meetings/events?ticket=ticket-1');
    h.connector.emit(const MeetingStreamOpened());
    await wait(20);
    expect(h.presence, isA<PresenceNoMeeting>());
    final reads = h.server.currentCalls;

    h.server.liveId = 'm1';
    const started = MeetingStreamEvent('meeting', '{"type":"meeting.started","meetingId":"m1","status":"LIVE"}');
    for (var i = 0; i < 4; i++) {
      h.connector.emit(started);
    }
    await wait(50);
    expect(h.server.currentCalls, greaterThan(reads), reason: 'events re-read /meetings/current');
    expect(h.meeting.phase, MeetingPhase.connected);
    expect(h.server.joins, ['m1']);
    expect(h.transports.length, 1);
  });

  test('event stream drops: reconnects with a new ticket and re-reads the meeting', () async {
    final h = start(stream: true);
    await wait(30);
    h.connector.emit(const MeetingStreamOpened());
    await wait(10);
    await h.connector.closeCurrent();
    await wait(150);
    expect(h.connector.opened.length, greaterThanOrEqualTo(2));
    expect(h.connector.opened[1].queryParameters['ticket'], isNot(h.connector.opened[0].queryParameters['ticket']));
  });

  test('stream endpoint missing (404): falls back to polling silently', () async {
    final h = start(); // tickets answer 404
    await wait(30);
    expect(h.connector.opened, isEmpty);
    h.server.liveId = 'm1';
    await wait(200);
    expect(h.meeting.phase, MeetingPhase.connected);
    expect(h.server.tickets, 1, reason: 'not retried every few ms');
  });

  test('meeting ends: back to waiting, then a new meeting is joined', () async {
    final h = start(liveId: 'm1');
    await wait(50);
    expect(h.meeting.phase, MeetingPhase.connected);

    h.server.liveId = null; // Host ends: LiveKit room deleted
    h.transport.emit(const TransportDisconnected('roomDeleted'));
    await wait(100);
    expect(h.presence, isA<PresenceNoMeeting>());
    expect(h.meeting.phase, MeetingPhase.idle, reason: 'no "ended" screen persists');
    expect(h.screen, PttScreenPhase.waitingForHost);
    expect(h.transports.first.calls, contains('disconnect'));

    h.server.liveId = 'm2';
    await wait(200);
    expect(h.meeting.phase, MeetingPhase.connected);
    expect(h.meeting.meetingId, 'm2');
    expect(h.server.joins, ['m1', 'm2']);
    expect(h.transports.length, 2);
  });

  test('network lost: reconnecting, offline, then rejoins after recovery', () async {
    final h = start(liveId: 'm1');
    await wait(50);
    final first = h.transport;

    h.server.down = true;
    first.emit(const TransportReconnecting());
    await wait(5);
    expect(h.screen, PttScreenPhase.reconnecting);
    first.emit(const TransportDisconnected('networkError')); // LiveKit gave up
    await wait(200);
    expect(h.meeting.phase, isNot(MeetingPhase.connected));
    expect(h.presence, isA<PresenceOffline>());
    expect(h.screen, PttScreenPhase.offline);
    expect(first.calls, contains('disconnect'));

    h.server.down = false;
    await wait(500);
    expect(h.presence, isA<PresenceLive>());
    expect(h.meeting.phase, MeetingPhase.connected);
    expect(h.meeting.meetingId, 'm1');
    // Exactly one live transport: the old one was closed before the new one connected.
    expect(h.transports.where((t) => t.calls.contains('connect:m1') && !t.calls.contains('disconnect')).length, 1);
  });

  test('a slow join is never duplicated by polls or events', () async {
    final h = start(liveId: 'm1', stream: true);
    h.server.joinGate = Completer<void>();
    await wait(30);
    h.connector.emit(const MeetingStreamOpened());
    for (var i = 0; i < 5; i++) {
      h.connector.emit(const MeetingStreamEvent('meeting', '{}'));
      await refreshSoon(h);
    }
    await wait(200);
    expect(h.meeting.phase, MeetingPhase.joining);
    expect(h.server.joins, ['m1']);
    h.server.joinGate!.complete();
    await wait(30);
    expect(h.meeting.phase, MeetingPhase.connected);
    expect(h.server.joins, ['m1']);
    expect(h.transports.length, 1);
  });

  test('join failure: retried with growing delays while the meeting is live', () async {
    final h = start(liveId: 'm1');
    h.server.joinError = const ApiException(code: 'INTERNAL', message: 'boom', statusCode: 500);
    await wait(400);
    final attempts = h.server.joins.length;
    // 40 ms base, doubling, 200 ms cap: about 4–5 attempts in 400 ms, never a tight loop.
    expect(attempts, inInclusiveRange(2, 8));
    expect(h.screen, PttScreenPhase.connecting);
    h.server.joinError = null;
    await wait(400);
    expect(h.meeting.phase, MeetingPhase.connected);
    expect(h.transports.length, 1);
  });

  test('connected to an old meeting while another is live: leaves it, then joins the new one', () async {
    final h = start(liveId: 'm1');
    await wait(50);
    h.server.liveId = 'm2';
    await h.c.read(meetingPresenceProvider.notifier).refresh();
    await wait(50);
    expect(h.server.leaves, contains('m1'));
    expect(h.meeting.meetingId, 'm2');
    expect(h.meeting.phase, MeetingPhase.connected);
    expect(h.transports.first.calls.last, 'disconnect');
  });

  test('sign-out stops presence and leaves the meeting', () async {
    final h = start(liveId: 'm1');
    await wait(50);
    expect(h.meeting.phase, MeetingPhase.connected);
    h.session.set(const SessionState.signedOut(expired: true));
    await wait(30);
    expect(h.presence, isA<PresenceUnknown>());
    expect(h.meeting.phase, MeetingPhase.idle);
    expect(h.transport.calls, contains('disconnect'));
    final reads = h.server.currentCalls;
    await wait(200);
    expect(h.server.currentCalls, reads, reason: 'no polling while signed out');
    expect(h.server.joins, ['m1']);
  });

  test('offline session: presence offline; refresh retries the session', () async {
    final h = start(liveId: 'm1', session: const SessionState.offline());
    await wait(50);
    expect(h.presence, isA<PresenceOffline>());
    expect(h.screen, PttScreenPhase.offline);
    expect(h.server.currentCalls, 0);
    await h.c.read(meetingPresenceProvider.notifier).refresh();
    expect(h.session.offlineRetries, 1);

    h.session.set(const SessionState.signedIn(_user, mustChangePassword: false));
    await wait(50);
    expect(h.meeting.phase, MeetingPhase.connected);
  });

  test('SSE parser: named events, multi-line data, comments', () {
    final p = SseLineParser();
    expect(p.add(': ping'), isNull);
    expect(p.add(''), isNull);
    expect(p.add('event: meeting'), isNull);
    expect(p.add('id: m1:LIVE'), isNull);
    expect(p.add('data: {"a":1,'), isNull);
    expect(p.add('data: "b":2}'), isNull);
    final e = p.add('');
    expect(e!.type, 'meeting');
    expect(e.data, '{"a":1,\n"b":2}');
    p.add('data:x');
    expect(p.add('')!.type, 'message');
  });
}

/// A pull-to-refresh / app resume between events.
Future<void> refreshSoon(Harness h) async {
  unawaited(h.c.read(meetingPresenceProvider.notifier).refresh());
  await wait(5);
}
