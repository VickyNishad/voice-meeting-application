import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/core/errors/api_exception.dart';
import 'package:voicemeeting_user/core/models/models.dart';
import 'package:voicemeeting_user/di/providers.dart';
import 'package:voicemeeting_user/features/meeting/meeting_controller.dart';
import 'package:voicemeeting_user/features/meeting/meeting_repository.dart';
import 'package:voicemeeting_user/features/meeting/voice_transport.dart';

const _conn = MeetingConnection(
  meetingId: 'm1',
  participantId: 'p1',
  listen: RoomConnection('ws://lk', 'listen-token'),
  talk: RoomConnection('ws://lk', 'talk-token'),
);

/// Records every server call; behaviour is configurable per test.
class FakeRepo implements MeetingRepository {
  final calls = <String>[];
  ApiException? startError;
  ApiException? renewError;
  Completer<void>? startGate;
  bool live = true;
  bool globalMute = false;
  bool mutedByHost = false;
  Duration renewAfter = const Duration(hours: 1);

  @override
  Future<CurrentMeeting> current() async => CurrentMeeting(
    live ? Meeting(id: 'm1', status: 'LIVE', globalMute: globalMute, capacityMax: 300, capacityCurrent: 1) : null,
    'This meeting is recorded.',
    mutedByHost: mutedByHost,
  );

  @override
  Future<MeetingConnection> join(String meetingId) async {
    calls.add('join');
    if (joinGate != null) await joinGate!.future;
    return _conn;
  }

  @override
  Future<void> leave(String meetingId) async => calls.add('leave');

  /// Completes the join once set (to test leaving while the server is answering).
  Completer<void>? joinGate;

  @override
  Future<String> eventsTicket() async => 'ticket';

  @override
  Future<PttLease> pttStart(String meetingId, int clientSeq) async {
    calls.add('start');
    if (startGate != null) await startGate!.future;
    if (startError != null) throw startError!;
    return PttLease(clientSeq: clientSeq, renewAfter: renewAfter, leaseExpiresAt: DateTime.now());
  }

  @override
  Future<PttLease> pttRenew(String meetingId, int clientSeq) async {
    calls.add('renew');
    if (renewError != null) throw renewError!;
    return PttLease(clientSeq: clientSeq, renewAfter: renewAfter, leaseExpiresAt: DateTime.now());
  }

  @override
  Future<void> pttStop(String meetingId, int clientSeq, StopReason reason) async => calls.add('stop:${reason.name}');
}

/// A LiveKit stand-in. The "server" grants publish permission when [grantOnStart] is set.
class FakeTransport implements VoiceTransport {
  final _events = StreamController<TransportEvent>.broadcast();
  final calls = <String>[];
  bool _canPublish = false;
  bool micOk = true;

  void grant(bool can) {
    _canPublish = can;
    _events.add(PublishPermissionChanged(can));
  }

  void emit(TransportEvent e) => _events.add(e);

  @override
  Stream<TransportEvent> get events => _events.stream;

  @override
  bool get canPublish => _canPublish;

  @override
  Future<void> connect(MeetingConnection connection) async => calls.add('connect');

  @override
  Future<bool> prepareMicrophone() async => micOk;

  @override
  Future<void> startTalking() async {
    if (!_canPublish) throw StateError('publishing without a grant');
    calls.add('mic-on');
  }

  @override
  Future<void> stopTalking() async => calls.add('mic-off');

  @override
  Future<void> startAudio() async => calls.add('start-audio');

  @override
  Future<void> disconnect() async => calls.add('disconnect');
}

/// Wires the controller with fakes; the fake repo grants on the transport when start returns.
({ProviderContainer c, FakeRepo repo, FakeTransport t}) setup({bool autoGrant = true}) {
  final repo = FakeRepo();
  final t = FakeTransport();
  final c = ProviderContainer(
    overrides: [
      meetingRepositoryProvider.overrideWithValue(_GrantingRepo(repo, t, autoGrant)),
      voiceTransportFactoryProvider.overrideWithValue(() => t),
    ],
  );
  addTearDown(c.dispose);
  return (c: c, repo: repo, t: t);
}

/// Simulates the backend: a successful start grants LiveKit publish before answering.
class _GrantingRepo implements MeetingRepository {
  _GrantingRepo(this.inner, this.t, this.autoGrant);
  final FakeRepo inner;
  final FakeTransport t;
  final bool autoGrant;

  @override
  Future<PttLease> pttStart(String m, int s) async {
    final l = await inner.pttStart(m, s);
    if (autoGrant) Timer(const Duration(milliseconds: 5), () => t.grant(true));
    return l;
  }

  @override
  Future<void> pttStop(String m, int s, StopReason r) async {
    await inner.pttStop(m, s, r);
    t.grant(false);
  }

  @override
  Future<CurrentMeeting> current() => inner.current();
  @override
  Future<MeetingConnection> join(String m) => inner.join(m);
  @override
  Future<void> leave(String m) => inner.leave(m);
  @override
  Future<String> eventsTicket() => inner.eventsTicket();
  @override
  Future<PttLease> pttRenew(String m, int s) => inner.pttRenew(m, s);
}

MeetingController ctl(ProviderContainer c) => c.read(meetingControllerProvider.notifier);
MeetingState st(ProviderContainer c) => c.read(meetingControllerProvider);

void main() {
  test('join connects both rooms and starts listening without a microphone', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    expect(st(s.c).phase, MeetingPhase.connected);
    expect(s.t.calls, ['connect']);
    expect(st(s.c).talk, TalkState.idle);
  });

  test('press → server grant → microphone on; release → microphone off, then server stop', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    await ctl(s.c).press();
    expect(st(s.c).talk, TalkState.talking);
    expect(s.t.calls, ['connect', 'mic-on']);
    await ctl(s.c).release();
    expect(st(s.c).talk, TalkState.idle);
    expect(s.t.calls.last, 'mic-off');
    expect(s.repo.calls, ['join', 'start', 'stop:released']);
  });

  test('microphone is never published before the server grant arrives', () async {
    final s = setup(autoGrant: false);
    await ctl(s.c).join('m1');
    final pressing = ctl(s.c).press();
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(s.t.calls.contains('mic-on'), isFalse);
    expect(st(s.c).talk, TalkState.requesting);
    s.t.grant(true);
    await pressing;
    expect(s.t.calls.last, 'mic-on');
  });

  test(
    'no grant within the wait: microphone stays off and the press is stopped',
    () async {
      final s = setup(autoGrant: false);
      await ctl(s.c).join('m1');
      await ctl(s.c).press(); // waits MeetingController.grantWait
      expect(s.t.calls.contains('mic-on'), isFalse);
      expect(s.repo.calls.last, 'stop:released');
      expect(st(s.c).talk, TalkState.idle);
      expect(st(s.c).message, isNotNull);
    },
    timeout: const Timeout(Duration(seconds: 10)),
  );

  test('released while the server is still deciding: nothing is published', () async {
    final s = setup();
    s.repo.startGate = Completer<void>();
    await ctl(s.c).join('m1');
    final pressing = ctl(s.c).press();
    await ctl(s.c).release();
    s.repo.startGate!.complete();
    await pressing;
    expect(s.t.calls.contains('mic-on'), isFalse);
    expect(s.repo.calls, ['join', 'start', 'stop:released']);
    expect(st(s.c).talk, TalkState.idle);
  });

  test('muted by the host: the press is refused and explained', () async {
    final s = setup();
    s.repo.startError = const ApiException(code: 'PTT_MUTED', message: 'muted');
    await ctl(s.c).join('m1');
    await ctl(s.c).press();
    expect(st(s.c).mutedByHost, isTrue);
    expect(st(s.c).message, 'The host has muted you.');
    expect(s.t.calls.contains('mic-on'), isFalse);
  });

  test('a Host mute is shown by the status check, before any press', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    expect(st(s.c).mutedByHost, isFalse);
    s.repo.mutedByHost = true;
    await Future<void>.delayed(MeetingController.pollInterval + const Duration(milliseconds: 200));
    expect(st(s.c).mutedByHost, isTrue);
    expect(s.repo.calls.contains('start'), isFalse, reason: 'learned without pressing');
    s.repo.mutedByHost = false;
    await Future<void>.delayed(MeetingController.pollInterval + const Duration(milliseconds: 200));
    expect(st(s.c).mutedByHost, isFalse);
  });
  test('global mute: the press is refused', () async {
    final s = setup();
    s.repo.startError = const ApiException(code: 'PTT_GLOBAL_MUTED', message: 'muted');
    await ctl(s.c).join('m1');
    await ctl(s.c).press();
    expect(st(s.c).globalMute, isTrue);
    expect(s.t.calls.contains('mic-on'), isFalse);
  });

  test('server revokes while the button is held: microphone off immediately', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    await ctl(s.c).press();
    s.t.grant(false); // Host mute / global mute / lease expiry
    await Future<void>.delayed(const Duration(milliseconds: 20));
    expect(s.t.calls.last, 'mic-off');
    expect(st(s.c).talk, TalkState.idle);
    expect(st(s.c).message, 'Your microphone was turned off.');
    expect(s.repo.calls.where((c) => c.startsWith('stop')), isEmpty); // the server already closed it
  });

  test('app backgrounded while talking: microphone off and reported as APP_BACKGROUNDED', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    await ctl(s.c).press();
    await ctl(s.c).onBackground();
    expect(s.t.calls.last, 'mic-off');
    expect(s.repo.calls.last, 'stop:appBackgrounded');
  });

  test('renewal keeps the lease; a failed renewal turns the microphone off', () async {
    final s = setup();
    s.repo.renewAfter = const Duration(milliseconds: 30);
    await ctl(s.c).join('m1');
    await ctl(s.c).press();
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(s.repo.calls.where((c) => c == 'renew').length, greaterThanOrEqualTo(1));
    s.repo.renewError = const ApiException(code: 'PTT_NOT_ACTIVE', message: 'gone');
    await Future<void>.delayed(const Duration(milliseconds: 80));
    expect(st(s.c).talk, TalkState.idle);
    expect(s.t.calls.last, 'mic-off');
  });

  test('disconnected and the meeting has ended: shows ended', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    await ctl(s.c).press();
    s.repo.live = false;
    s.t.emit(const TransportDisconnected('roomDeleted'));
    await Future<void>.delayed(const Duration(milliseconds: 20));
    expect(st(s.c).phase, MeetingPhase.ended);
    expect(s.t.calls, containsAllInOrder(['mic-off', 'disconnect']));
  });

  test('disconnected while the meeting is still live: offers rejoin', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    s.t.emit(const TransportDisconnected('networkError'));
    await Future<void>.delayed(const Duration(milliseconds: 20));
    expect(st(s.c).phase, MeetingPhase.disconnected);
  });

  test('microphone permission denied: can listen but pressing does nothing', () async {
    final s = setup();
    s.t.micOk = false;
    await ctl(s.c).join('m1');
    expect(st(s.c).micAvailable, isFalse);
    await ctl(s.c).press();
    expect(s.repo.calls.contains('start'), isFalse);
  });

  test('leave stops talking, disconnects and tells the server', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    await ctl(s.c).press();
    await ctl(s.c).leave();
    expect(s.t.calls, containsAllInOrder(['mic-off', 'disconnect']));
    expect(s.repo.calls.last, 'leave');
    expect(st(s.c).phase, MeetingPhase.idle);
  });

  test('press sequence numbers increase', () async {
    final s = setup();
    final seqs = <int>[];
    final c = ProviderContainer(
      overrides: [
        meetingRepositoryProvider.overrideWithValue(_SeqRepo(s.repo, s.t, seqs)),
        voiceTransportFactoryProvider.overrideWithValue(() => s.t),
      ],
    );
    addTearDown(c.dispose);
    await ctl(c).join('m1');
    for (var i = 0; i < 3; i++) {
      await ctl(c).press();
      await ctl(c).release();
    }
    expect(seqs.length, 3);
    expect(seqs[0] < seqs[1] && seqs[1] < seqs[2], isTrue);
  });

  // ---- Host speaking: echo of this User's own voice -------------------------------

  test('Host speaking follows the transport while this User is idle', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    s.t.emit(const HostSpeakingChanged(true));
    await Future<void>.delayed(Duration.zero);
    expect(st(s.c).hostSpeaking, isTrue);
    s.t.emit(const HostSpeakingChanged(false));
    await Future<void>.delayed(Duration.zero);
    expect(st(s.c).hostSpeaking, isFalse);
  });

  test('a press clears Host speaking, and the echo tail ignores it for ~800 ms after release', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    s.t.emit(const HostSpeakingChanged(true));
    await Future<void>.delayed(Duration.zero);
    expect(st(s.c).hostSpeaking, isTrue);

    final pressing = ctl(s.c).press();
    expect(st(s.c).hostSpeaking, isFalse, reason: 'cleared as soon as the press starts');
    await pressing;
    expect(st(s.c).talk, TalkState.talking);
    s.t.emit(const HostSpeakingChanged(true)); // own voice echoed back while talking
    await Future<void>.delayed(Duration.zero);
    expect(st(s.c).hostSpeaking, isFalse);

    await ctl(s.c).release();
    s.t.emit(const HostSpeakingChanged(true)); // echo tail
    await Future<void>.delayed(const Duration(milliseconds: 300));
    expect(st(s.c).hostSpeaking, isFalse, reason: 'inside the echo tail');
    s.t.emit(const HostSpeakingChanged(false));
    await Future<void>.delayed(MeetingController.echoTail);
    expect(st(s.c).hostSpeaking, isFalse, reason: 'echo ended inside the tail');

    s.t.emit(const HostSpeakingChanged(true)); // the Host really speaks now
    await Future<void>.delayed(Duration.zero);
    expect(st(s.c).hostSpeaking, isTrue);
  });

  test('Host still speaking when the echo tail ends is shown then', () async {
    final s = setup();
    await ctl(s.c).join('m1');
    await ctl(s.c).press();
    await ctl(s.c).release();
    s.t.emit(const HostSpeakingChanged(true));
    await Future<void>.delayed(const Duration(milliseconds: 100));
    expect(st(s.c).hostSpeaking, isFalse);
    await Future<void>.delayed(MeetingController.echoTail);
    expect(st(s.c).hostSpeaking, isTrue);
  });

  // ---- joining ----------------------------------------------------------------------

  test('a second join while joining or connected does nothing (no duplicate connection)', () async {
    final s = setup();
    s.repo.joinGate = Completer<void>();
    final first = ctl(s.c).join('m1');
    await ctl(s.c).join('m1');
    s.repo.joinGate!.complete();
    await first;
    await ctl(s.c).join('m1');
    expect(s.repo.calls.where((c) => c == 'join').length, 1);
    expect(s.t.calls.where((c) => c == 'connect').length, 1);
    expect(st(s.c).phase, MeetingPhase.connected);
  });

  test('leaving while the join is still being answered abandons it', () async {
    final s = setup();
    s.repo.joinGate = Completer<void>();
    final joining = ctl(s.c).join('m1');
    await Future<void>.delayed(Duration.zero);
    await ctl(s.c).leave();
    s.repo.joinGate!.complete();
    await joining;
    expect(s.t.calls.contains('connect'), isFalse);
    expect(st(s.c).phase, MeetingPhase.idle);
    expect(s.repo.calls.where((c) => c == 'leave'), isNotEmpty);
  });

  test('join failure returns to idle with a message', () async {
    final s = setup();
    final c = ProviderContainer(
      overrides: [
        meetingRepositoryProvider.overrideWithValue(_FailingJoinRepo(s.repo, s.t)),
        voiceTransportFactoryProvider.overrideWithValue(() => s.t),
      ],
    );
    addTearDown(c.dispose);
    await ctl(c).join('m1');
    expect(st(c).phase, MeetingPhase.idle);
    expect(st(c).message, 'not live');
    expect(s.t.calls, isEmpty);
  });
}

class _FailingJoinRepo extends _GrantingRepo {
  _FailingJoinRepo(FakeRepo inner, FakeTransport t) : super(inner, t, true);
  @override
  Future<MeetingConnection> join(String m) async =>
      throw const ApiException(code: 'MEETING_NOT_LIVE', message: 'not live', statusCode: 409);
}

class _SeqRepo extends _GrantingRepo {
  _SeqRepo(FakeRepo inner, FakeTransport t, this.seqs) : super(inner, t, true);
  final List<int> seqs;

  @override
  Future<PttLease> pttStart(String m, int s) {
    seqs.add(s);
    return super.pttStart(m, s);
  }
}
