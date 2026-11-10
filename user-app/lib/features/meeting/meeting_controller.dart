import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/errors/api_exception.dart';
import '../../core/logging/log.dart';
import '../../core/models/models.dart';
import '../../di/providers.dart';
import 'meeting_repository.dart';
import 'voice_transport.dart';

enum MeetingPhase { idle, joining, connected, reconnecting, disconnected, ended }

/// Push-to-talk state. Only [talking] means the microphone is published.
enum TalkState { idle, requesting, talking, stopping }

class MeetingState {
  const MeetingState({
    this.phase = MeetingPhase.idle,
    this.meetingId,
    this.talk = TalkState.idle,
    this.globalMute = false,
    this.mutedByHost = false,
    this.micAvailable = true,
    this.message,
    this.hostSpeaking = false,
    this.audioBlocked = false,
  });

  final MeetingPhase phase;
  final String? meetingId;
  final TalkState talk;

  /// The Host muted everyone.
  final bool globalMute;

  /// The Host muted this User (learned from the server when pressing, or when
  /// the server revoked the microphone mid-press).
  final bool mutedByHost;

  /// False if microphone access was denied on this device.
  final bool micAvailable;

  /// Last user-facing notice (errors, "microphone turned off", ...).
  final String? message;

  /// Real incoming Host audio activity in the LISTEN room (from the transport).
  /// The screen shows it through [showHostSpeaking] (ptt_contract.dart).
  final bool hostSpeaking;

  /// The browser blocked audio playback (no user gesture yet): the screen asks
  /// for one tap, then calls MeetingController.enableAudio().
  final bool audioBlocked;

  bool get inMeeting =>
      phase == MeetingPhase.connected || phase == MeetingPhase.reconnecting || phase == MeetingPhase.joining;

  MeetingState copyWith({
    MeetingPhase? phase,
    String? meetingId,
    TalkState? talk,
    bool? globalMute,
    bool? mutedByHost,
    bool? micAvailable,
    String? message,
    bool clearMessage = false,
    bool? hostSpeaking,
    bool? audioBlocked,
  }) => MeetingState(
    phase: phase ?? this.phase,
    meetingId: meetingId ?? this.meetingId,
    talk: talk ?? this.talk,
    globalMute: globalMute ?? this.globalMute,
    mutedByHost: mutedByHost ?? this.mutedByHost,
    micAvailable: micAvailable ?? this.micAvailable,
    message: clearMessage ? null : (message ?? this.message),
    hostSpeaking: hostSpeaking ?? this.hostSpeaking,
    audioBlocked: audioBlocked ?? this.audioBlocked,
  );
}

/// Runs one meeting: the LiveKit connection and server-enforced PTT.
///
/// The server is the only authority on who may talk (ADR-0005): a press asks
/// the backend for a short lease, the backend grants LiveKit publish permission,
/// and only then is the microphone published. Release, backgrounding, a server
/// revoke (Host mute, global mute, meeting end), a failed renewal or a
/// disconnect all stop the microphone immediately.
class MeetingController extends Notifier<MeetingState> {
  static const pollInterval = Duration(seconds: 5);
  static const grantWait = Duration(seconds: 3);

  /// After this User's talk ends, Host activity is ignored this long (echo of
  /// the User's own voice through the Host's speakers/microphone).
  static const echoTail = Duration(milliseconds: 800);

  late MeetingRepository _repo;
  late VoiceTransport Function() _newTransport;
  VoiceTransport? _transport;
  StreamSubscription<TransportEvent>? _sub;
  Timer? _poll;
  Timer? _renew;
  Completer<bool>? _grant;

  /// Incremented by every join and leave; a join whose number is stale stops.
  int _joinAttempt = 0;

  /// Latest Host-speaking value reported by the transport, before echo filtering.
  bool _hostSpeakingRaw = false;

  /// Runs for [echoTail] after this User stopped talking: the Host's microphone
  /// may still be playing this User's own voice back, so Host activity is ignored.
  Timer? _echoTail;

  /// True while the button is held down.
  bool _pressed = false;
  StopReason _releaseReason = StopReason.released;
  int _seq = 0;
  int? _activeSeq;

  @override
  MeetingState build() {
    _repo = ref.watch(meetingRepositoryProvider);
    _newTransport = ref.watch(voiceTransportFactoryProvider);
    ref.onDispose(_teardown);
    return const MeetingState();
  }

  // ---- joining and leaving ----------------------------------------------------

  /// Joins [meetingId]. Driven automatically by MeetingPresenceController
  /// (meeting_presence.dart); a no-op while already joining or in a meeting.
  /// The phase becomes [MeetingPhase.connected] only after the media
  /// connection succeeded. A [leave] while joining abandons the join.
  Future<void> join(String meetingId) async {
    if (state.inMeeting) return;
    final attempt = ++_joinAttempt;
    state = MeetingState(phase: MeetingPhase.joining, meetingId: meetingId);
    // Never two transports: drop anything left over from a previous meeting.
    await _closeTransport();
    if (attempt != _joinAttempt) return;
    final MeetingConnection conn;
    try {
      conn = await _repo.join(meetingId);
    } on ApiException catch (e) {
      if (attempt == _joinAttempt) state = MeetingState(phase: MeetingPhase.idle, message: e.message);
      return;
    } catch (_) {
      if (attempt == _joinAttempt) state = const MeetingState(message: 'Could not join the meeting.');
      return;
    }
    if (attempt != _joinAttempt) {
      // Left (or signed out) while the server was answering.
      try {
        await _repo.leave(meetingId);
      } catch (_) {}
      return;
    }
    final t = _newTransport();
    _transport = t;
    _sub = t.events.listen(_onTransportEvent);
    try {
      await t.connect(conn);
    } catch (_) {
      if (identical(_transport, t)) await _closeTransport();
      try {
        await _repo.leave(meetingId);
      } catch (_) {}
      if (attempt == _joinAttempt) {
        state = const MeetingState(message: 'Could not connect to the meeting audio. Please try again.');
      }
      return;
    }
    // Left meanwhile: leave() already closed this transport.
    if (attempt != _joinAttempt || !identical(_transport, t)) return;
    final mic = await t.prepareMicrophone();
    if (attempt != _joinAttempt || !identical(_transport, t)) return;
    state = state.copyWith(
      phase: MeetingPhase.connected,
      micAvailable: mic,
      message: mic ? null : 'Microphone access was denied. You can listen, but not talk.',
      clearMessage: mic,
    );
    _poll = Timer.periodic(pollInterval, (_) => _checkMeeting());
    unawaited(_checkMeeting());
  }

  /// Leaves the meeting (microphone off, media disconnected, server told).
  /// Also abandons a join in progress.
  Future<void> leave() async {
    final id = state.meetingId;
    _joinAttempt++;
    _pressed = false;
    await _endTalk(StopReason.released);
    await _closeTransport();
    if (id != null) {
      try {
        await _repo.leave(id);
      } catch (_) {
        // The server also closes the session when the LiveKit participant leaves.
      }
    }
    state = const MeetingState();
  }

  /// One tap from the User when the browser blocked audio playback (contract).
  Future<void> enableAudio() async {
    await _transport?.startAudio();
  }

  /// Returns to the home screen after the meeting ended or the connection was lost.
  void dismiss() {
    if (!state.inMeeting) state = const MeetingState();
  }

  // ---- push to talk --------------------------------------------------------------

  /// Button pressed (press-and-hold only, BR-MTG-07).
  Future<void> press() async {
    final id = state.meetingId;
    if (id == null || state.phase != MeetingPhase.connected || state.talk != TalkState.idle) return;
    if (!state.micAvailable) {
      state = state.copyWith(message: 'Microphone access was denied on this device.');
      return;
    }
    _pressed = true;
    _releaseReason = StopReason.released;
    final seq = _nextSeq();
    vmLog('press seq=$seq');
    state = state.copyWith(talk: TalkState.requesting, clearMessage: true, hostSpeaking: false);

    final PttLease lease;
    try {
      lease = await _repo.pttStart(id, seq);
    } on ApiException catch (e) {
      vmLog('ptt start refused: ${e.code}');
      _pressed = false;
      state = switch (e.code) {
        'PTT_MUTED' => state.copyWith(talk: TalkState.idle, mutedByHost: true, message: 'The host has muted you.'),
        'PTT_GLOBAL_MUTED' => state.copyWith(
          talk: TalkState.idle,
          globalMute: true,
          message: 'The host has muted everyone.',
        ),
        _ => state.copyWith(talk: TalkState.idle, message: e.message),
      };
      return;
    }
    _activeSeq = seq;
    state = state.copyWith(mutedByHost: false);

    // The server applied the grant before answering; wait until this client sees it.
    vmLog('granted by server; pressed=$_pressed canPublish=${_transport?.canPublish}');
    if (!_pressed || !await _waitForGrant()) {
      vmLog('no grant seen or released (pressed=$_pressed)');
      await _endTalk(_releaseReason, notice: _pressed ? 'Could not turn on the microphone. Try again.' : null);
      return;
    }
    try {
      await _transport!.startTalking();
    } catch (e) {
      vmLog('startTalking failed: $e');
      await _endTalk(StopReason.released, notice: 'Could not turn on the microphone. Try again.');
      return;
    }
    vmLog('microphone published; pressed=$_pressed');
    if (!_pressed) {
      // Released while the microphone was starting.
      await _endTalk(_releaseReason);
      return;
    }
    state = state.copyWith(talk: TalkState.talking);
    _scheduleRenew(lease.renewAfter);
  }

  /// Button released.
  Future<void> release() => _letGo(StopReason.released);

  /// App moved to the background (or the browser tab was hidden): never keep
  /// the microphone on without the button visibly held.
  Future<void> onBackground() => _letGo(StopReason.appBackgrounded);

  Future<void> _letGo(StopReason reason) async {
    vmLog('let go: ${reason.name} (pressed=$_pressed talk=${state.talk.name})');
    if (!_pressed && state.talk != TalkState.talking) return;
    _pressed = false;
    _releaseReason = reason;
    _grant?.complete(false);
    if (state.talk == TalkState.talking) await _endTalk(reason);
    // If still requesting, press() finishes the stop when the server answers.
  }

  Future<bool> _waitForGrant() async {
    final t = _transport;
    if (t == null) return false;
    if (t.canPublish) return true;
    final c = Completer<bool>();
    _grant = c;
    try {
      return await c.future.timeout(grantWait, onTimeout: () => false);
    } finally {
      _grant = null;
    }
  }

  void _scheduleRenew(Duration after) {
    _renew?.cancel();
    _renew = Timer(after, () async {
      final id = state.meetingId;
      final seq = _activeSeq;
      if (id == null || seq == null || state.talk != TalkState.talking) return;
      try {
        final lease = await _repo.pttRenew(id, seq);
        if (state.talk == TalkState.talking) _scheduleRenew(lease.renewAfter);
      } on ApiException {
        await _endTalk(StopReason.released, serverClosed: true, notice: 'Your microphone was turned off.');
      }
    });
  }

  /// Stops the microphone first (audio stops immediately), then tells the server.
  Future<void> _endTalk(StopReason reason, {bool serverClosed = false, String? notice}) async {
    _renew?.cancel();
    _renew = null;
    final seq = _activeSeq;
    _activeSeq = null;
    if (state.talk == TalkState.idle && seq == null) return;
    state = state.copyWith(talk: TalkState.stopping);
    try {
      await _transport?.stopTalking();
    } catch (_) {}
    final id = state.meetingId;
    if (!serverClosed && id != null && seq != null) {
      try {
        await _repo.pttStop(id, seq, reason);
      } catch (_) {
        // The lease expires on the server anyway (it is short and must be renewed).
      }
    }
    state = state.copyWith(talk: TalkState.idle, message: notice);
    _startEchoTail();
  }

  void _startEchoTail() {
    _echoTail?.cancel();
    _echoTail = Timer(echoTail, () {
      _echoTail = null;
      _applyHostSpeaking();
    });
  }

  /// Host activity is shown only while this User is not talking and outside the
  /// echo tail; "not speaking" always applies at once.
  void _applyHostSpeaking() {
    final quiet = state.talk != TalkState.idle || _echoTail != null;
    final v = _hostSpeakingRaw && !quiet;
    if (v != state.hostSpeaking) state = state.copyWith(hostSpeaking: v);
  }

  int _nextSeq() {
    final now = DateTime.now().millisecondsSinceEpoch;
    _seq = now > _seq ? now : _seq + 1;
    return _seq;
  }

  // ---- server and connection events ---------------------------------------------

  void _onTransportEvent(TransportEvent e) {
    vmLog(
      'transport event: ${e.runtimeType}${e is PublishPermissionChanged ? '(canPublish=${e.canPublish})' : ''} talk=${state.talk.name} pressed=$_pressed',
    );
    switch (e) {
      case PublishPermissionChanged(:final canPublish):
        if (canPublish) {
          final g = _grant;
          if (g != null && !g.isCompleted) g.complete(true);
        } else if (state.talk == TalkState.talking && _pressed) {
          // Revoked by the server while the button is held: Host mute, global mute,
          // lease expiry or meeting end.
          _pressed = false;
          unawaited(_endTalk(StopReason.released, serverClosed: true, notice: 'Your microphone was turned off.'));
          unawaited(_checkMeeting());
        }
      case TransportReconnecting():
        _pressed = false;
        unawaited(_endTalk(StopReason.released));
        state = state.copyWith(phase: MeetingPhase.reconnecting);
      case TransportReconnected():
        if (state.phase == MeetingPhase.reconnecting) state = state.copyWith(phase: MeetingPhase.connected);
      case TransportDisconnected():
        unawaited(_onDisconnected());
      case HostSpeakingChanged(:final speaking):
        _hostSpeakingRaw = speaking;
        _applyHostSpeaking();
      case AudioPlaybackChanged(:final canPlay):
        if (canPlay == state.audioBlocked) state = state.copyWith(audioBlocked: !canPlay);
    }
  }

  Future<void> _onDisconnected() async {
    vmLog('disconnected (phase=${state.phase.name})');
    if (!state.inMeeting) return;
    _pressed = false;
    await _endTalk(StopReason.released, serverClosed: true);
    await _closeTransport();
    final ended = !await _meetingStillLive();
    state = state.copyWith(
      phase: ended ? MeetingPhase.ended : MeetingPhase.disconnected,
      talk: TalkState.idle,
      message: ended ? 'The meeting has ended.' : 'You were disconnected from the meeting.',
    );
  }

  Future<bool> _meetingStillLive() async {
    try {
      final cur = await _repo.current();
      return cur.meeting != null && cur.meeting!.live && cur.meeting!.id == state.meetingId;
    } catch (_) {
      return true; // unknown: offer to rejoin rather than claim the meeting ended
    }
  }

  Future<void> _checkMeeting() async {
    if (state.phase != MeetingPhase.connected && state.phase != MeetingPhase.reconnecting) return;
    final CurrentMeeting cur;
    try {
      cur = await _repo.current();
    } catch (_) {
      return;
    }
    final m = cur.meeting;
    if (m == null || !m.live || m.id != state.meetingId) {
      vmLog('meeting check: not live any more (meeting=${m?.id} status=${m?.status})');
      _pressed = false;
      await _endTalk(StopReason.released, serverClosed: true);
      await _closeTransport();
      state = state.copyWith(phase: MeetingPhase.ended, talk: TalkState.idle, message: 'The meeting has ended.');
      return;
    }
    if (m.globalMute != state.globalMute || cur.mutedByHost != state.mutedByHost) {
      state = state.copyWith(globalMute: m.globalMute, mutedByHost: cur.mutedByHost);
    }
  }

  Future<void> _closeTransport() async {
    _poll?.cancel();
    _poll = null;
    // Detach synchronously so a join that starts meanwhile is never torn down here.
    final sub = _sub;
    _sub = null;
    final t = _transport;
    _transport = null;
    _hostSpeakingRaw = false;
    if (state.hostSpeaking) state = state.copyWith(hostSpeaking: false);
    await sub?.cancel();
    if (t != null) {
      try {
        await t.disconnect();
      } catch (_) {}
    }
  }

  void _teardown() {
    _renew?.cancel();
    _poll?.cancel();
    _echoTail?.cancel();
    unawaited(_sub?.cancel());
    unawaited(_transport?.disconnect());
  }
}

final meetingControllerProvider = NotifierProvider<MeetingController, MeetingState>(MeetingController.new);
