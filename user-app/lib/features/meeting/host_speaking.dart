// Host-speaking detection for the LISTEN room (Audio agent). Pure Dart, no
// LiveKit types, so the filtering and the debounce are unit-testable.
//
// Contract (ptt_contract.dart): the indicator reflects REAL incoming Host audio
// only. The microphone is never opened for detection, and the TALK room's
// speaker info is never used (it contains other Users and this User).

import 'dart:async';

/// LiveKit identities of the Host start with this prefix (the hidden guard is
/// "guard:…", Users have their own prefix).
const hostIdentityPrefix = 'host:';

bool isHostIdentity(String identity) => identity.startsWith(hostIdentityPrefix);

/// One entry of the LISTEN room's active-speaker list, reduced to what the
/// decision needs.
class SpeakerSample {
  const SpeakerSample({required this.identity, required this.audioSubscribed, required this.audioMuted});

  final String identity;

  /// At least one of the participant's audio tracks is subscribed here...
  final bool audioSubscribed;

  /// ...and that subscribed track is muted (false if any subscribed audio
  /// track is unmuted).
  final bool audioMuted;
}

/// Whether Host audio is actually reaching this User right now: a Host
/// identity is an active speaker, its audio is subscribed and unmuted, and the
/// platform allows playback.
bool isHostSpeaking(Iterable<SpeakerSample> activeSpeakers, {required bool canPlay}) {
  if (!canPlay) return false;
  return activeSpeakers.any((s) => isHostIdentity(s.identity) && s.audioSubscribed && !s.audioMuted);
}

typedef HoldTimerFactory = Timer Function(Duration duration, void Function() callback);

/// Debounces the raw "Host is speaking" signal: true is reported at once,
/// false only after [hold] without speech, so short pauses between words do
/// not make the indicator flicker. [forceOff] reports false immediately
/// (reconnect, disconnect, Host left / muted / unsubscribed).
///
/// [onChanged] is called only when the reported value changes.
class HostSpeakingDetector {
  HostSpeakingDetector({
    required this.onChanged,
    this.hold = const Duration(milliseconds: 400),
    HoldTimerFactory? timerFactory,
  }) : _timerFactory = timerFactory ?? Timer.new;

  final void Function(bool speaking) onChanged;
  final Duration hold;
  final HoldTimerFactory _timerFactory;

  bool _speaking = false;
  Timer? _holdTimer;
  bool _disposed = false;

  /// The value last reported through [onChanged].
  bool get speaking => _speaking;

  /// Feeds the current raw signal (e.g. from [isHostSpeaking]).
  void update(bool rawSpeaking) {
    if (_disposed) return;
    if (rawSpeaking) {
      _cancelHold();
      _set(true);
      return;
    }
    if (!_speaking || _holdTimer != null) return;
    _holdTimer = _timerFactory(hold, () {
      _holdTimer = null;
      if (!_disposed) _set(false);
    });
  }

  /// Reports false now, skipping the hold.
  void forceOff() {
    if (_disposed) return;
    _cancelHold();
    _set(false);
  }

  /// Stops the hold timer; no further callbacks.
  void dispose() {
    _cancelHold();
    _disposed = true;
  }

  void _cancelHold() {
    _holdTimer?.cancel();
    _holdTimer = null;
  }

  void _set(bool value) {
    if (value == _speaking) return;
    _speaking = value;
    onChanged(value);
  }
}

/// Aggregates the reconnect state of the LISTEN and TALK rooms: the meeting is
/// "reconnecting" while EITHER room is, and "reconnected" only once BOTH are.
/// Returns the transition to report (true = reconnecting, false =
/// reconnected) or null when nothing changes.
class ReconnectAggregator {
  final Set<String> _reconnecting = {};
  bool _reported = false;

  bool get reconnecting => _reported;

  bool? reconnectingStarted(String room) {
    _reconnecting.add(room);
    if (_reported) return null;
    _reported = true;
    return true;
  }

  bool? reconnected(String room) {
    _reconnecting.remove(room);
    if (!_reported || _reconnecting.isNotEmpty) return null;
    _reported = false;
    return false;
  }
}
