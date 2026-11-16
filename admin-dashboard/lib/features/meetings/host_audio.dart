import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:livekit_client/livekit_client.dart';

import 'meetings_repository.dart';
import 'voice_quality.dart';

/// Audio events the Host console reacts to.
sealed class HostAudioEvent {
  const HostAudioEvent();
}

/// The set of User identities whose audio is currently arriving (they hold a
/// server-granted PTT lease).
class TalkingChanged extends HostAudioEvent {
  const TalkingChanged(this.identities);
  final Set<String> identities;
}

/// A room connection ended (e.g. the meeting ended and the rooms were deleted).
class HostAudioDisconnected extends HostAudioEvent {
  const HostAudioDisconnected();
}

/// The Host's audio: speaks in LISTEN, hears Users in TALK.
abstract class HostAudio {
  Stream<HostAudioEvent> get events;
  Future<void> connect(HostConnection connection);
  Future<void> setMicrophone(bool on);
  Future<void> disconnect();
}

class LiveKitHostAudio implements HostAudio {
  final _events = StreamController<HostAudioEvent>.broadcast();
  Room? _listen;
  Room? _talk;
  EventsListener<RoomEvent>? _listenEvents;
  EventsListener<RoomEvent>? _talkEvents;
  final _talking = <String>{};
  bool _closing = false;

  @override
  Stream<HostAudioEvent> get events => _events.stream;

  @override
  Future<void> connect(HostConnection c) async {
    // LISTEN: the Host publishes here, with natural-voice microphone settings.
    final listen = Room(roomOptions: voiceRoomOptions);
    _listen = listen;
    _listenEvents = listen.createListener()..on<RoomDisconnectedEvent>((_) => _gone());
    await listen.connect(c.listen.url, c.listen.token, connectOptions: const ConnectOptions(autoSubscribe: false));

    final talk = Room(roomOptions: const RoomOptions(adaptiveStream: false, dynacast: false));
    _talk = talk;
    _talkEvents = talk.createListener()
      ..on<TrackSubscribedEvent>((e) {
        if (e.track is RemoteAudioTrack) {
          _talking.add(e.participant.identity);
          _events.add(TalkingChanged({..._talking}));
        }
      })
      ..on<TrackUnsubscribedEvent>((e) {
        if (_talking.remove(e.participant.identity)) _events.add(TalkingChanged({..._talking}));
      })
      ..on<ParticipantDisconnectedEvent>((e) {
        if (_talking.remove(e.participant.identity)) _events.add(TalkingChanged({..._talking}));
      })
      ..on<RoomDisconnectedEvent>((_) => _gone());
    await talk.connect(c.talk.url, c.talk.token, connectOptions: const ConnectOptions(autoSubscribe: true));
    if (kIsWeb) await talk.startAudio(); // connecting was a click, so playback is allowed
  }

  void _gone() {
    if (_closing) return;
    _events.add(const HostAudioDisconnected());
  }

  @override
  Future<void> setMicrophone(bool on) async {
    final lp = _listen?.localParticipant;
    if (lp == null) throw StateError('audio not connected');
    await lp.setMicrophoneEnabled(on);
  }

  @override
  Future<void> disconnect() async {
    _closing = true;
    await _listenEvents?.dispose();
    await _talkEvents?.dispose();
    await _listen?.disconnect();
    await _talk?.disconnect();
    await _listen?.dispose();
    await _talk?.dispose();
    _listen = null;
    _talk = null;
    _talking.clear();
    await _events.close();
  }
}
