import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../shared/view_cache.dart';
import '../auth/session_controller.dart';
import 'just_audio_player.dart';
import 'recording_models.dart';
import 'recordings_repository.dart';

enum PlaybackPhase { idle, loading, playing, paused, ended, error }

/// One shared player: starting a recording replaces whatever was playing, so
/// only one recording ever plays at a time.
abstract class RecordingPlayer extends ChangeNotifier {
  /// The recording in the player (its own copy of the metadata, so switching
  /// tabs or pages never shows stale or mismatched details).
  RecordingItem? get current;
  PlaybackPhase get phase;
  Duration get position;
  Duration? get duration;
  double get volume;

  /// User-facing reason when [phase] is [PlaybackPhase.error].
  String? get error;

  Future<void> play(RecordingItem item);
  void pause();
  void resume();
  void seek(Duration to);
  void setVolume(double v);

  /// Stops and clears the player (page closed, sign-out).
  void stop();
}

/// The player belongs to the signed-in account: signing out (or switching
/// account) disposes it, which stops playback.
final recordingPlayerProvider = Provider<RecordingPlayer>((ref) {
  ref.watch(sessionProvider.select((s) => s.admin?.id));
  final p = JustAudioRecordingPlayer(ref.watch(recordingsRepositoryProvider));
  ref.onDispose(p.dispose);
  return p;
});

final completeRecordingSourceProvider = Provider<RecordingSource>(
  (ref) => ApiRecordingSource(ref.watch(recordingsRepositoryProvider)),
);

final pttRecordingSourceProvider = Provider<RecordingSource>(
  (ref) => ApiRecordingSource(ref.watch(recordingsRepositoryProvider)),
);

/// Download action: asks the backend for a short-lived download URL and lets
/// the browser save it (Content-Disposition: attachment keeps the page open).
typedef RecordingDownload = Future<void> Function(RecordingItem item);

final recordingDownloadProvider = Provider<RecordingDownload>((ref) {
  final repo = ref.watch(recordingsRepositoryProvider);
  return (item) async {
    final url = await repo.url(item.id, download: true);
    if (!await launchUrl(url, webOnlyWindowName: '_self')) {
      throw StateError('The download could not be started.');
    }
  };
});

/// Delete action (owning Admin or Super Admin; the backend enforces it).
/// Null hides the Delete button.
typedef RecordingDelete = Future<void> Function(RecordingItem item);

final recordingDeleteProvider = Provider<RecordingDelete?>((ref) {
  final repo = ref.watch(recordingsRepositoryProvider);
  return (item) async {
    await repo.delete(item.id);
    final player = ref.read(recordingPlayerProvider);
    if (player.current?.id == item.id) player.stop();
    ref.read(recordingsVersionProvider.notifier).bump();
  };
});

/// Bumped after a change (delete) so both tabs reload in the background.
final recordingsVersionProvider = NotifierProvider<DataVersion, int>(DataVersion.new);
