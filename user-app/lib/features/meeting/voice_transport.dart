import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:livekit_client/livekit_client.dart';

import '../../core/logging/log.dart';
import '../../core/models/models.dart';
import '../../platform/user_activation.dart';
import 'host_speaking.dart';
import 'voice_quality.dart';

/// Events the meeting logic cares about.
sealed class TransportEvent {
  const TransportEvent();
}

/// The server changed this client's publish permission in the TALK room.
class PublishPermissionChanged extends TransportEvent {
  const PublishPermissionChanged(this.canPublish);
  final bool canPublish;
}

/// A room connection ended for good (meeting ended, removed, or network lost
/// beyond LiveKit's own reconnection).
class TransportDisconnected extends TransportEvent {
  const TransportDisconnected(this.reason);
  final String reason;
}

/// LiveKit is trying to restore a dropped connection.
class TransportReconnecting extends TransportEvent {
  const TransportReconnecting();
}

class TransportReconnected extends TransportEvent {
  const TransportReconnected();
}

/// Real Host audio activity in the LISTEN room changed (Host identity only,
/// debounced; false on reconnect/disconnect/mute). Contract: ptt_contract.dart.
class HostSpeakingChanged extends TransportEvent {
  const HostSpeakingChanged(this.speaking);
  final bool speaking;
}

/// Whether the platform currently allows audio playback (browsers block it
/// until a user gesture). When false the UI asks for a tap → [VoiceTransport.startAudio].
class AudioPlaybackChanged extends TransportEvent {
  const AudioPlaybackChanged(this.canPlay);
  final bool canPlay;
}

/// The audio connection of one meeting: LISTEN (hear the Host) and TALK (send
/// audio only while the server has granted a PTT lease).
abstract class VoiceTransport {
  Stream<TransportEvent> get events;

  /// Current publish permission in the TALK room, as granted by the server.
  bool get canPublish;

  Future<void> connect(MeetingConnection connection);

  /// Asks for microphone access up front so the first press is not interrupted
  /// by a permission prompt. Returns false if access was denied.
  Future<bool> prepareMicrophone();

  /// Publishes the microphone. Only works while the server grant is active.
  Future<void> startTalking();

  /// Removes the microphone track and stops capturing.
  Future<void> stopTalking();

  /// Starts (or resumes) Host audio playback; must follow a user gesture on web.
  Future<void> startAudio();

  Future<void> disconnect();
}

class LiveKitTransport implements VoiceTransport {
  LiveKitTransport({HoldTimerFactory? holdTimerFactory}) {
    _host = HostSpeakingDetector(
      onChanged: (speaking) => _emit(HostSpeakingChanged(speaking)),
      timerFactory: holdTimerFactory,
    );
  }

  final _events = StreamController<TransportEvent>.broadcast();
  late final HostSpeakingDetector _host;
  final _reconnect = ReconnectAggregator();
  Room? _listen;
  Room? _talk;
  EventsListener<RoomEvent>? _listenEvents;
  EventsListener<RoomEvent>? _talkEvents;
  bool _closing = false;

  /// Playback allowed, as last reported to the controller (null = not yet).
  bool? _canPlay;

  @override
  Stream<TransportEvent> get events => _events.stream;

  @override
  bool get canPublish => _talk?.localParticipant?.permissions.canPublish ?? false;

  /// Never adds to the stream once [disconnect] started closing it.
  void _emit(TransportEvent e) {
    if (_closing || _events.isClosed) return;
    _events.add(e);
  }

  @override
  Future<void> connect(MeetingConnection c) async {
    // LISTEN: subscribe to the Host's audio (the only publisher in this room).
    final listen = Room(roomOptions: const RoomOptions(adaptiveStream: false, dynacast: false));
    _listen = listen;
    _listenEvents = listen.createListener()
      ..on<RoomDisconnectedEvent>((e) {
        _host.forceOff();
        _disconnected('listen', e);
      })
      ..on<RoomReconnectingEvent>((_) {
        _host.forceOff();
        _onReconnecting('listen');
      })
      ..on<RoomReconnectedEvent>((_) {
        _onReconnected('listen');
        _evaluateHost(); // rebuild from room.activeSpeakers
      })
      ..on<AudioPlaybackStatusChanged>((e) => _setCanPlay(e.isPlaying))
      ..on<ActiveSpeakersChangedEvent>((_) => _evaluateHost())
      ..on<TrackSubscribedEvent>((_) => _evaluateHost())
      ..on<TrackUnmutedEvent>((_) => _evaluateHost())
      ..on<TrackUnsubscribedEvent>((e) => _hostTrackLost(e.participant, e.publication))
      ..on<TrackMutedEvent>((e) => _hostTrackLost(e.participant, e.publication))
      ..on<ParticipantDisconnectedEvent>((e) {
        if (!isHostIdentity(e.participant.identity)) return;
        _host.forceOff();
        _evaluateHost(); // another Host connection may still be speaking
      });
    await listen.connect(c.listen.url, c.listen.token, connectOptions: const ConnectOptions(autoSubscribe: true));
    if (_closing) return;
    await _initialPlayback(listen);
    if (_closing) return;

    // TALK: never subscribe (Users must not hear each other); publish only when granted.
    // Its speaker info is deliberately ignored: it contains other Users and this User.
    // Natural-voice microphone settings (voice_quality.dart).
    final talk = Room(roomOptions: voiceRoomOptions);
    _talk = talk;
    _talkEvents = talk.createListener()
      ..on<ParticipantPermissionsUpdatedEvent>((e) {
        if (e.participant is LocalParticipant) _emit(PublishPermissionChanged(e.permissions.canPublish));
      })
      ..on<RoomReconnectingEvent>((_) => _onReconnecting('talk'))
      ..on<RoomReconnectedEvent>((_) => _onReconnected('talk'))
      ..on<RoomDisconnectedEvent>((e) => _disconnected('talk', e));
    await talk.connect(c.talk.url, c.talk.token, connectOptions: const ConnectOptions(autoSubscribe: false));
  }

  /// Reports whether Host audio can play after joining. Auto-join runs without
  /// a user gesture:
  ///  * native: [Room.startAudio] always succeeds (no autoplay policy).
  ///  * web: livekit_client 2.13.2 creates its AudioContext lazily on the first
  ///    [Room.startAudio] call and never resumes it; created without user
  ///    activation it stays "suspended" for good. So it is started here only
  ///    if the page already has user activation (the User typed to log in);
  ///    otherwise web starts as "blocked" and the first startAudio happens
  ///    inside the User's tap ([startAudio]).
  Future<void> _initialPlayback(Room listen) async {
    if (kIsWeb && !hasUserActivation()) {
      // No interaction with the page yet: starting the AudioContext now would
      // leave it suspended for good. Ask for a tap instead (startAudio()).
      _setCanPlay(false);
      return;
    }
    try {
      await listen.startAudio();
    } catch (e) {
      vmLog('startAudio failed: $e');
    }
    _setCanPlay(listen.canPlaybackAudio);
  }

  void _setCanPlay(bool canPlay) {
    if (_canPlay == canPlay) return;
    _canPlay = canPlay;
    _emit(AudioPlaybackChanged(canPlay));
    if (!canPlay) _host.forceOff();
    _evaluateHost();
  }

  void _onReconnecting(String room) {
    if (_reconnect.reconnectingStarted(room) == true) _emit(const TransportReconnecting());
  }

  void _onReconnected(String room) {
    if (_reconnect.reconnected(room) == false) _emit(const TransportReconnected());
  }

  void _hostTrackLost(Participant participant, TrackPublication publication) {
    if (!isHostIdentity(participant.identity) || publication.kind != TrackType.AUDIO) return;
    _host.forceOff();
    _evaluateHost(); // another subscribed, unmuted Host track may still be active
  }

  /// Recomputes the raw Host-speaking signal from the LISTEN room only.
  void _evaluateHost() {
    final listen = _listen;
    if (_closing || listen == null) return;
    final live = listen.connectionState == ConnectionState.connected && !_reconnect.reconnecting;
    final raw = live && isHostSpeaking(listen.activeSpeakers.map(_sample), canPlay: _canPlay ?? false);
    _host.update(raw);
  }

  static SpeakerSample _sample(Participant p) {
    final audio = p is RemoteParticipant
        ? p.audioTrackPublications.where((t) => t.subscribed).toList()
        : const <RemoteTrackPublication>[];
    return SpeakerSample(
      identity: p.identity,
      audioSubscribed: audio.isNotEmpty,
      audioMuted: audio.isNotEmpty && audio.every((t) => t.muted),
    );
  }

  void _disconnected(String room, RoomDisconnectedEvent e) {
    vmLog('$room room disconnected: ${e.reason?.name} (closing=$_closing)');
    if (_closing) return;
    _emit(TransportDisconnected(e.reason?.name ?? 'unknown'));
  }

  @override
  Future<bool> prepareMicrophone() async {
    try {
      final track = await LocalAudioTrack.create(naturalVoiceCapture);
      await track.stop();
      return true;
    } catch (_) {
      return false;
    }
  }

  @override
  Future<void> startTalking() async {
    final lp = _talk?.localParticipant;
    if (lp == null) throw StateError('not connected');
    await lp.setMicrophoneEnabled(true);
  }

  @override
  Future<void> stopTalking() async {
    final lp = _talk?.localParticipant;
    if (lp == null) return;
    await lp.unpublishAllTracks(stopOnUnpublish: true);
  }

  @override
  Future<void> startAudio() async {
    final listen = _listen;
    if (listen == null || _closing) return;
    try {
      await listen.startAudio();
    } catch (e) {
      vmLog('startAudio failed: $e');
    }
    _setCanPlay(listen.canPlaybackAudio);
  }

  @override
  Future<void> disconnect() async {
    if (_closing) return;
    _host.forceOff(); // last Host-speaking event before the stream closes
    _closing = true;
    _host.dispose();
    await _listenEvents?.dispose();
    await _talkEvents?.dispose();
    await _talk?.disconnect();
    await _listen?.disconnect();
    await _talk?.dispose();
    await _listen?.dispose();
    _talk = null;
    _listen = null;
    await _events.close();
  }
}
