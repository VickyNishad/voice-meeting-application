import 'dart:async';

import 'package:just_audio/just_audio.dart';

import '../../shared/widgets.dart';
import 'recording_models.dart';
import 'recording_player.dart';
import 'recordings_repository.dart';

/// [RecordingPlayer] backed by just_audio. Each play fetches a fresh
/// short-lived signed URL from the backend (never a storage URL); a newer play
/// request always wins, so only one recording plays at a time.
class JustAudioRecordingPlayer extends RecordingPlayer {
  JustAudioRecordingPlayer(this._repo, {AudioPlayer? player}) : _p = player ?? AudioPlayer() {
    _subs = [
      _p.positionStream.listen((d) {
        _pos = d;
        notifyListeners();
      }),
      _p.durationStream.listen((d) {
        if (d != null) {
          _dur = d;
          notifyListeners();
        }
      }),
      _p.playerStateStream.listen(_onState, onError: (Object e, _) => _fail(e)),
    ];
  }

  final RecordingsRepository _repo;
  final AudioPlayer _p;
  late final List<StreamSubscription<Object?>> _subs;

  RecordingItem? _current;
  PlaybackPhase _phase = PlaybackPhase.idle;
  Duration _pos = Duration.zero;
  Duration? _dur;
  String? _error;
  int _gen = 0;
  bool _disposed = false;

  @override
  RecordingItem? get current => _current;
  @override
  PlaybackPhase get phase => _phase;
  @override
  Duration get position => _pos;
  @override
  Duration? get duration => _dur ?? _current?.duration;
  @override
  double get volume => _p.volume;
  @override
  String? get error => _error;

  void _set(PlaybackPhase p) {
    _phase = p;
    if (!_disposed) notifyListeners();
  }

  void _onState(PlayerState s) {
    if (_current == null || _phase == PlaybackPhase.error) return;
    switch (s.processingState) {
      case ProcessingState.loading || ProcessingState.buffering:
        _set(PlaybackPhase.loading);
      case ProcessingState.completed:
        _set(PlaybackPhase.ended);
      case ProcessingState.ready:
        _set(s.playing ? PlaybackPhase.playing : PlaybackPhase.paused);
      case ProcessingState.idle:
        break;
    }
  }

  void _fail(Object e) {
    _error = e is PlayerException || e is PlayerInterruptedException
        ? 'This recording could not be played. The link may have expired or the file is unavailable.'
        : errorMessage(e);
    _set(PlaybackPhase.error);
  }

  @override
  Future<void> play(RecordingItem item) async {
    final gen = ++_gen;
    _current = item;
    _pos = Duration.zero;
    _dur = item.duration;
    _error = null;
    _set(PlaybackPhase.loading);
    try {
      await _p.stop();
      final url = await _repo.url(item.id);
      if (gen != _gen || _disposed) return; // another recording was started
      await _p.setUrl(url.toString());
      if (gen != _gen || _disposed) return;
      unawaited(_p.play());
    } catch (e) {
      if (gen == _gen && !_disposed) _fail(e);
    }
  }

  @override
  void pause() => unawaited(_p.pause());

  @override
  void resume() {
    if (_phase == PlaybackPhase.ended) {
      unawaited(_p.seek(Duration.zero));
    }
    unawaited(_p.play());
  }

  @override
  void seek(Duration to) {
    final d = duration;
    var t = to < Duration.zero ? Duration.zero : to;
    if (d != null && t > d) t = d;
    unawaited(_p.seek(t));
  }

  @override
  void setVolume(double v) {
    unawaited(_p.setVolume(v.clamp(0, 1)));
    notifyListeners();
  }

  @override
  void stop() {
    _gen++;
    _current = null;
    _pos = Duration.zero;
    _dur = null;
    _error = null;
    unawaited(_p.stop());
    _set(PlaybackPhase.idle);
  }

  @override
  void dispose() {
    _disposed = true;
    _gen++;
    for (final s in _subs) {
      unawaited(s.cancel());
    }
    unawaited(_p.dispose());
    super.dispose();
  }
}
