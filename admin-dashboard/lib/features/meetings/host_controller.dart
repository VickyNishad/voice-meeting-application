import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../di/providers.dart';
import 'host_audio.dart';
import 'meetings_repository.dart';

enum AudioPhase { off, connecting, on, failed }

class HostState {
  const HostState({
    this.loading = true,
    this.meeting,
    this.participants = const [],
    this.globalMute = false,
    this.capacityMax = 0,
    this.audio = AudioPhase.off,
    this.micOn = false,
    this.talking = const {},
    this.busy = false,
    this.error,
  });

  final bool loading;

  /// The Admin's LIVE meeting, or null.
  final Meeting? meeting;
  final List<Participant> participants;
  final bool globalMute;
  final int capacityMax;
  final AudioPhase audio;

  /// The Host's own microphone (local switch; starts off).
  final bool micOn;

  /// LiveKit identities of Users whose audio is arriving right now.
  final Set<String> talking;

  /// A start/end/mute request is in flight.
  final bool busy;
  final Object? error;

  HostState copyWith({
    bool? loading,
    Meeting? meeting,
    bool clearMeeting = false,
    List<Participant>? participants,
    bool? globalMute,
    int? capacityMax,
    AudioPhase? audio,
    bool? micOn,
    Set<String>? talking,
    bool? busy,
    Object? error,
    bool clearError = false,
  }) => HostState(
    loading: loading ?? this.loading,
    meeting: clearMeeting ? null : (meeting ?? this.meeting),
    participants: participants ?? this.participants,
    globalMute: globalMute ?? this.globalMute,
    capacityMax: capacityMax ?? this.capacityMax,
    audio: audio ?? this.audio,
    micOn: micOn ?? this.micOn,
    talking: talking ?? this.talking,
    busy: busy ?? this.busy,
    error: clearError ? null : (error ?? this.error),
  );
}

/// Runs the Host side of a meeting. Lives outside the page so the audio stays
/// connected while the Admin uses other dashboard pages.
class HostController extends Notifier<HostState> {
  static const pollInterval = Duration(seconds: 3);

  late MeetingsRepository _repo;
  late HostAudio Function() _newAudio;
  HostAudio? _audio;
  StreamSubscription<HostAudioEvent>? _sub;
  Timer? _poll;

  @override
  HostState build() {
    _repo = ref.watch(meetingsRepositoryProvider);
    _newAudio = ref.watch(hostAudioFactoryProvider);
    ref.onDispose(_teardown);
    Future<void>.microtask(refresh);
    return const HostState();
  }

  /// Reloads the live meeting and its participants.
  Future<void> refresh() async {
    try {
      final m = await _repo.current();
      if (!ref.mounted) return;
      if (m == null || !m.live) {
        await _stopAudio();
        _poll?.cancel();
        _poll = null;
        state = state.copyWith(loading: false, clearMeeting: true, participants: const [], talking: const {});
        return;
      }
      final p = await _repo.participants(m.id);
      if (!ref.mounted) return;
      state = state.copyWith(
        loading: false,
        meeting: m,
        participants: p.items,
        globalMute: p.globalMute,
        capacityMax: p.capacityMax,
      );
      _poll ??= Timer.periodic(pollInterval, (_) => refresh());
    } catch (e) {
      if (!ref.mounted) return;
      state = state.copyWith(loading: false, error: e);
    }
  }

  /// Starts the meeting and joins the Host's audio straight away. The
  /// "Start meeting" click is the user gesture browsers require for audio, so
  /// no separate "Join audio" click is needed. If audio still fails, the
  /// "Join audio" button remains as a fallback.
  Future<void> start() async {
    await _run(() async {
      final m = await _repo.start();
      state = state.copyWith(meeting: m, participants: const [], globalMute: m.globalMute, capacityMax: m.capacityMax);
      _poll ??= Timer.periodic(pollInterval, (_) => refresh());
    });
    if (ref.mounted && state.meeting != null && state.error == null) await connectAudio();
  }

  Future<void> end() => _run(() async {
    final m = state.meeting;
    if (m == null) return;
    await _repo.end(m.id);
    await _stopAudio();
    _poll?.cancel();
    _poll = null;
    state = state.copyWith(clearMeeting: true, participants: const [], talking: const {});
  });

  /// Connects the Host's audio (must follow a click: browsers block audio otherwise).
  Future<void> connectAudio() async {
    final m = state.meeting;
    if (m == null || state.audio == AudioPhase.connecting || state.audio == AudioPhase.on) return;
    state = state.copyWith(audio: AudioPhase.connecting, clearError: true);
    try {
      final conn = await _repo.hostConnection(m.id);
      final a = _newAudio();
      _audio = a;
      _sub = a.events.listen(_onAudio);
      await a.connect(conn);
      if (!ref.mounted) return;
      state = state.copyWith(audio: AudioPhase.on, micOn: false);
    } catch (e) {
      await _stopAudio();
      state = state.copyWith(audio: AudioPhase.failed, error: e);
    }
  }

  Future<void> setMicrophone(bool on) async {
    final a = _audio;
    if (a == null || state.audio != AudioPhase.on) return;
    try {
      await a.setMicrophone(on);
      state = state.copyWith(micOn: on, clearError: true);
    } catch (e) {
      state = state.copyWith(error: e);
    }
  }

  Future<void> setUserMute(Participant p, {required bool mute}) => _run(() async {
    final m = state.meeting;
    if (m == null) return;
    await _repo.setUserMute(m.id, p.userId, mute: mute);
    await refresh();
  });

  Future<void> setGlobalMute({required bool mute}) => _run(() async {
    final m = state.meeting;
    if (m == null) return;
    await _repo.setGlobalMute(m.id, mute: mute);
    state = state.copyWith(globalMute: mute);
    await refresh();
  });

  Future<void> disconnectAudio() async {
    await _stopAudio();
    state = state.copyWith(audio: AudioPhase.off, micOn: false, talking: const {});
  }

  void _onAudio(HostAudioEvent e) {
    switch (e) {
      case TalkingChanged(:final identities):
        state = state.copyWith(talking: identities);
      case HostAudioDisconnected():
        unawaited(
          _stopAudio().then((_) {
            state = state.copyWith(audio: AudioPhase.off, micOn: false, talking: const {});
            return refresh();
          }),
        );
    }
  }

  Future<void> _run(Future<void> Function() action) async {
    state = state.copyWith(busy: true, clearError: true);
    try {
      await action();
    } catch (e) {
      if (ref.mounted) state = state.copyWith(error: e);
    } finally {
      if (ref.mounted) state = state.copyWith(busy: false);
    }
  }

  Future<void> _stopAudio() async {
    await _sub?.cancel();
    _sub = null;
    final a = _audio;
    _audio = null;
    if (a != null) {
      try {
        await a.disconnect();
      } catch (_) {}
    }
  }

  void _teardown() {
    _poll?.cancel();
    unawaited(_stopAudio());
  }
}

final meetingsRepositoryProvider = Provider<MeetingsRepository>(
  (ref) => MeetingsRepository(ref.watch(apiClientProvider)),
);

/// Creates the Host's LiveKit connection (tests provide a fake).
final hostAudioFactoryProvider = Provider<HostAudio Function()>((ref) => LiveKitHostAudio.new);

final hostControllerProvider = NotifierProvider<HostController, HostState>(HostController.new);
