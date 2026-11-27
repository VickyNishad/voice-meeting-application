import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/core/errors/api_exception.dart';
import 'package:voicemeeting_admin/features/meetings/host_audio.dart';
import 'package:voicemeeting_admin/features/meetings/host_controller.dart';
import 'package:voicemeeting_admin/features/meetings/meetings_repository.dart';

Meeting _meeting({bool globalMute = false}) => Meeting(
  id: 'm1',
  status: 'LIVE',
  startedAt: DateTime(2026),
  endedAt: null,
  globalMute: globalMute,
  capacityMax: 300,
  capacityCurrent: 1,
);

class FakeRepo implements MeetingsRepository {
  Meeting? live;
  bool globalMute = false;
  final muted = <String>{};
  final calls = <String>[];
  ApiException? startError;

  @override
  Future<Meeting?> current() async => live;

  @override
  Future<List<Meeting>> recent({int pageSize = 10}) async => [];

  @override
  Future<Meeting> start() async {
    calls.add('start');
    if (startError != null) throw startError!;
    return live = _meeting();
  }

  @override
  Future<Meeting> end(String meetingId) async {
    calls.add('end');
    final m = live!;
    live = null;
    return m;
  }

  @override
  Future<HostConnection> hostConnection(String meetingId) async {
    calls.add('host-token');
    return const HostConnection(RoomConnection('ws://lk', 'l'), RoomConnection('ws://lk', 't'));
  }

  @override
  Future<ParticipantList> participants(String meetingId) async => ParticipantList(
    [
      Participant(
        participantId: 'p1',
        userId: 'u1',
        publicUserId: 'USR-1',
        displayName: 'Ana',
        joinedAt: DateTime(2026),
        muted: muted.contains('u1'),
      ),
    ],
    globalMute,
    300,
  );

  @override
  Future<void> setUserMute(String meetingId, String userId, {required bool mute}) async {
    calls.add('${mute ? 'mute' : 'unmute'}:$userId');
    mute ? muted.add(userId) : muted.remove(userId);
  }

  @override
  Future<void> setGlobalMute(String meetingId, {required bool mute}) async {
    calls.add(mute ? 'mute-all' : 'unmute-all');
    globalMute = mute;
  }
}

class FakeAudio implements HostAudio {
  final _events = StreamController<HostAudioEvent>.broadcast();
  final calls = <String>[];

  void emit(HostAudioEvent e) => _events.add(e);

  @override
  Stream<HostAudioEvent> get events => _events.stream;

  @override
  Future<void> connect(HostConnection connection) async => calls.add('connect');

  @override
  Future<void> setMicrophone(bool on) async => calls.add(on ? 'mic-on' : 'mic-off');

  @override
  Future<void> disconnect() async => calls.add('disconnect');
}

({ProviderContainer c, FakeRepo repo, FakeAudio audio}) setup() {
  final repo = FakeRepo();
  final audio = FakeAudio();
  final c = ProviderContainer(
    overrides: [
      meetingsRepositoryProvider.overrideWithValue(repo),
      hostAudioFactoryProvider.overrideWithValue(() => audio),
    ],
  );
  addTearDown(c.dispose);
  return (c: c, repo: repo, audio: audio);
}

HostController ctl(ProviderContainer c) => c.read(hostControllerProvider.notifier);
HostState st(ProviderContainer c) => c.read(hostControllerProvider);

void main() {
  test('a User'
      's LiveKit identity is user:<participantId>', () {
    final p = Participant(
      participantId: 'p1',
      userId: 'u1',
      publicUserId: 'USR-1',
      displayName: 'Ana',
      joinedAt: DateTime(2026),
      muted: false,
    );
    expect(p.identity, 'user:p1');
  });

  test('no live meeting: nothing to host', () async {
    final s = setup();
    await ctl(s.c).refresh();
    expect(st(s.c).loading, isFalse);
    expect(st(s.c).meeting, isNull);
  });

  test('start shows the live meeting and its participants', () async {
    final s = setup();
    await ctl(s.c).refresh();
    await ctl(s.c).start();
    await ctl(s.c).refresh();
    expect(st(s.c).meeting?.id, 'm1');
    expect(st(s.c).participants.single.displayName, 'Ana');
  });

  test('start joins the Host audio automatically, microphone off', () async {
    final s = setup();
    await ctl(s.c).refresh();
    await ctl(s.c).start();
    expect(st(s.c).audio, AudioPhase.on);
    expect(st(s.c).micOn, isFalse);
    expect(s.audio.calls, ['connect']);
  });

  test('start without a retention policy surfaces the server error', () async {
    final s = setup();
    s.repo.startError = const ApiException(code: 'RETENTION_POLICY_REQUIRED', message: 'Configure a retention policy');
    await ctl(s.c).start();
    expect((st(s.c).error! as ApiException).code, 'RETENTION_POLICY_REQUIRED');
    expect(st(s.c).meeting, isNull);
    expect(s.audio.calls, isEmpty, reason: 'no audio when the meeting did not start');
  });

  test('connecting audio leaves the Host microphone off until switched on', () async {
    final s = setup();
    s.repo.live = _meeting();
    await ctl(s.c).refresh();
    await ctl(s.c).connectAudio();
    expect(st(s.c).audio, AudioPhase.on);
    expect(st(s.c).micOn, isFalse);
    expect(s.audio.calls, ['connect']);
    await ctl(s.c).setMicrophone(true);
    expect(st(s.c).micOn, isTrue);
    await ctl(s.c).setMicrophone(false);
    expect(s.audio.calls, ['connect', 'mic-on', 'mic-off']);
  });

  test('talking Users are shown while their audio arrives', () async {
    final s = setup();
    s.repo.live = _meeting();
    await ctl(s.c).refresh();
    await ctl(s.c).connectAudio();
    s.audio.emit(const TalkingChanged({'user:p1'}));
    await Future<void>.delayed(Duration.zero);
    expect(st(s.c).talking, {'user:p1'});
    s.audio.emit(const TalkingChanged({}));
    await Future<void>.delayed(Duration.zero);
    expect(st(s.c).talking, isEmpty);
  });

  test('mute and unmute a User, mute and unmute everyone', () async {
    final s = setup();
    s.repo.live = _meeting();
    await ctl(s.c).refresh();
    final ana = st(s.c).participants.single;
    await ctl(s.c).setUserMute(ana, mute: true);
    expect(st(s.c).participants.single.muted, isTrue);
    await ctl(s.c).setUserMute(st(s.c).participants.single, mute: false);
    await ctl(s.c).setGlobalMute(mute: true);
    expect(st(s.c).globalMute, isTrue);
    await ctl(s.c).setGlobalMute(mute: false);
    expect(s.repo.calls, ['mute:u1', 'unmute:u1', 'mute-all', 'unmute-all']);
  });

  test('ending the meeting disconnects the Host audio', () async {
    final s = setup();
    s.repo.live = _meeting();
    await ctl(s.c).refresh();
    await ctl(s.c).connectAudio();
    await ctl(s.c).end();
    expect(st(s.c).meeting, isNull);
    expect(s.audio.calls.last, 'disconnect');
  });

  test('audio dropped by the server: back to "Connect audio"', () async {
    final s = setup();
    s.repo.live = _meeting();
    await ctl(s.c).refresh();
    await ctl(s.c).connectAudio();
    s.audio.emit(const HostAudioDisconnected());
    await Future<void>.delayed(const Duration(milliseconds: 10));
    expect(st(s.c).audio, AudioPhase.off);
    expect(st(s.c).micOn, isFalse);
  });
}
