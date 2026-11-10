import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:just_audio/just_audio.dart' as ja;

import '../../core/errors/api_exception.dart';
import '../../core/network/api_client.dart';
import '../../di/providers.dart';
import '../../app/theme/vm_tokens.dart';
import '../auth/session_controller.dart';
import 'meeting_controller.dart';

// =============================================================================
// Data: the signed-in User's own PTT recordings of today (backend-enforced
// ownership). Nothing here is sample data; every row comes from the API.
// =============================================================================

enum RecordingStatus { pending, processing, completed, failed, unknown }

RecordingStatus _status(Object? s) => switch (s) {
  'PENDING' => RecordingStatus.pending,
  'PROCESSING' => RecordingStatus.processing,
  'COMPLETED' => RecordingStatus.completed,
  'FAILED' => RecordingStatus.failed,
  _ => RecordingStatus.unknown,
};

DateTime? _date(Object? v) => v is String ? DateTime.tryParse(v)?.toLocal() : null;

/// One recording row of GET /api/v1/recordings.
class RecordingItem {
  const RecordingItem({
    required this.id,
    required this.status,
    this.rawStatus = '',
    this.meetingId,
    this.durationMs,
    this.startedAt,
    this.createdAt,
  });

  factory RecordingItem.fromJson(Map<String, dynamic> j) => RecordingItem(
    id: j['id'] as String? ?? '',
    meetingId: j['meetingId'] as String?,
    status: _status(j['status']),
    rawStatus: j['status'] is String ? j['status'] as String : '',
    durationMs: (j['durationMs'] as num?)?.toInt(),
    startedAt: _date(j['startedAt']),
    createdAt: _date(j['createdAt']),
  );

  final String id;
  final String? meetingId;
  final RecordingStatus status;
  final String rawStatus;
  final int? durationMs;

  /// Local time.
  final DateTime? startedAt;
  final DateTime? createdAt;

  bool get playable => status == RecordingStatus.completed && id.isNotEmpty;

  Duration? get duration => durationMs == null ? null : Duration(milliseconds: durationMs!);

  /// Primary line: "Push-to-talk · HH:mm" (local start time).
  String get title {
    final t = startedAt ?? createdAt;
    return t == null ? 'Push-to-talk' : 'Push-to-talk · ${formatHm(t)}';
  }

  /// Secondary line: the processing status, nothing else.
  String get statusLabel => switch (status) {
    RecordingStatus.completed => 'Ready',
    RecordingStatus.pending || RecordingStatus.processing => 'Processing…',
    RecordingStatus.failed => 'Failed',
    RecordingStatus.unknown => rawStatus,
  };
}

class RecordingsPage {
  const RecordingsPage(this.items, this.total);
  final List<RecordingItem> items;
  final int total;
}

String formatHm(DateTime t) => '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}';

/// "m:ss" (whole seconds, rounded).
String formatClock(Duration d) {
  final s = (d.inMilliseconds / 1000).round();
  return '${s ~/ 60}:${(s % 60).toString().padLeft(2, '0')}';
}

const _months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/// "Nov 10".
String formatMonthDay(DateTime t) => '${_months[t.month - 1]} ${t.day}';

/// Start of [now]'s local day, as a UTC RFC 3339 timestamp.
String startOfLocalDayUtc(DateTime now) {
  final local = now.toLocal();
  return DateTime(local.year, local.month, local.day).toUtc().toIso8601String();
}

class RecordingsRepository {
  RecordingsRepository(this._api, this._apiBaseUrl);

  final ApiClient _api;
  final String _apiBaseUrl;

  /// The caller's own PTT recordings since the start of the local day, newest first.
  Future<RecordingsPage> today(DateTime now) {
    final path = Uri(
      path: '/api/v1/recordings',
      queryParameters: {'type': 'PTT', 'from': startOfLocalDayUtc(now), 'sort': 'newest', 'pageSize': '50'},
    ).toString();
    return _api.get(path, (d) {
      final m = asMap(d);
      final raw = m['items'];
      final items = raw is List
          ? raw.whereType<Map<String, dynamic>>().map(RecordingItem.fromJson).toList()
          : const <RecordingItem>[];
      return RecordingsPage(items, (m['total'] as num?)?.toInt() ?? items.length);
    });
  }

  /// A short-lived playback URL: relative to the API origin, or absolute (presigned).
  Future<String> downloadUrl(String id) =>
      _api.post('/api/v1/recordings/${Uri.encodeComponent(id)}/download-url', null, (d) {
        final url = asMap(d)['url'];
        if (url is! String || url.isEmpty) {
          throw const ApiException(code: ApiException.invalidResponse, message: 'Unexpected response from server');
        }
        return Uri.parse(_apiBaseUrl).resolve(url).toString();
      });
}

final recordingsRepositoryProvider = Provider<RecordingsRepository>(
  (ref) => RecordingsRepository(ref.watch(apiClientProvider), ref.watch(appConfigProvider).apiBaseUrl),
);

/// Current time (tests pin it).
final recordingsClockProvider = Provider<DateTime Function()>((ref) => DateTime.now);

class TodayRecordingsState {
  const TodayRecordingsState({this.items, this.total = 0, this.loading = false, this.error});

  /// Null until the first successful load.
  final List<RecordingItem>? items;
  final int total;
  final bool loading;
  final String? error;
}

class TodayRecordingsController extends Notifier<TodayRecordingsState> {
  Future<void>? _inflight;

  @override
  TodayRecordingsState build() {
    Future<void>.microtask(refresh);
    return const TodayRecordingsState(loading: true);
  }

  /// Re-reads today's list; concurrent calls share one request.
  Future<void> refresh() => _inflight ??= _load().whenComplete(() => _inflight = null);

  Future<void> _load() async {
    if (!ref.mounted) return;
    final prev = state;
    state = TodayRecordingsState(items: prev.items, total: prev.total, loading: true);
    try {
      final page = await ref.read(recordingsRepositoryProvider).today(ref.read(recordingsClockProvider)());
      if (!ref.mounted) return;
      state = TodayRecordingsState(items: page.items, total: page.total);
    } catch (e) {
      if (!ref.mounted) return;
      state = TodayRecordingsState(
        items: prev.items,
        total: prev.total,
        error: e is ApiException ? e.message : 'Could not load recordings.',
      );
    }
  }
}

final todayRecordingsProvider = NotifierProvider.autoDispose<TodayRecordingsController, TodayRecordingsState>(
  TodayRecordingsController.new,
);

/// Whether the panel is collapsed. Remembered in memory only (per app run).
class RecordingsPanelCollapsed extends Notifier<bool> {
  @override
  bool build() => false;

  void toggle() => state = !state;
}

final recordingsPanelCollapsedProvider = NotifierProvider<RecordingsPanelCollapsed, bool>(RecordingsPanelCollapsed.new);

// =============================================================================
// Playback: one recording at a time, never while the User talks.
// =============================================================================

/// The audio player behind playback (just_audio in the app, a fake in tests).
abstract class RecordingPlayer {
  Stream<Duration> get positionStream;

  /// Emits when the loaded audio played to the end.
  Stream<void> get completedStream;

  /// Loads [url]; returns its duration when known.
  Future<Duration?> load(String url);

  /// Starts or resumes (does not wait for the end of playback).
  void play();
  Future<void> pause();
  Future<void> stop();
  Future<void> dispose();
}

class JustAudioRecordingPlayer implements RecordingPlayer {
  final _p = ja.AudioPlayer();

  @override
  Stream<Duration> get positionStream => _p.positionStream;

  @override
  Stream<void> get completedStream => _p.playerStateStream
      .map((s) => s.processingState == ja.ProcessingState.completed)
      .distinct()
      .where((done) => done);

  @override
  Future<Duration?> load(String url) => _p.setUrl(url);

  @override
  void play() => unawaited(_p.play().catchError((Object _) {}));

  @override
  Future<void> pause() => _p.pause();

  @override
  Future<void> stop() => _p.stop();

  @override
  Future<void> dispose() => _p.dispose();
}

final recordingPlayerFactoryProvider = Provider<RecordingPlayer Function()>((ref) => JustAudioRecordingPlayer.new);

class PlaybackState {
  const PlaybackState({
    this.activeId,
    this.playing = false,
    this.loading = false,
    this.position = Duration.zero,
    this.total,
    this.errorId,
    this.error,
  });

  final String? activeId;
  final bool playing;
  final bool loading;
  final Duration position;
  final Duration? total;

  /// The row whose last play attempt failed, and why.
  final String? errorId;
  final String? error;

  PlaybackState copyWith({bool? playing, Duration? position}) => PlaybackState(
    activeId: activeId,
    playing: playing ?? this.playing,
    loading: loading,
    position: position ?? this.position,
    total: total,
  );
}

class RecordingPlaybackController extends Notifier<PlaybackState> {
  RecordingPlayer? _player;
  StreamSubscription<Duration>? _pos;
  StreamSubscription<void>? _done;
  int _gen = 0;

  @override
  PlaybackState build() {
    // Never play while the User talks: any PTT press stops playback.
    ref.listen(meetingControllerProvider.select((m) => m.talk), (_, talk) {
      if (talk != TalkState.idle) unawaited(stop());
    });
    ref.listen(sessionProvider.select((s) => s.signedIn), (_, signedIn) {
      if (!signedIn) unawaited(stop());
    });
    ref.onDispose(() {
      _gen++;
      unawaited(_pos?.cancel());
      unawaited(_done?.cancel());
      final p = _player;
      _player = null;
      if (p != null) unawaited(p.stop().whenComplete(p.dispose).catchError((Object _) {}));
    });
    return const PlaybackState();
  }

  bool get _talking => ref.read(meetingControllerProvider).talk != TalkState.idle;

  RecordingPlayer _ensurePlayer() {
    final existing = _player;
    if (existing != null) return existing;
    final p = ref.read(recordingPlayerFactoryProvider)();
    _player = p;
    _pos = p.positionStream.listen((d) {
      if (ref.mounted && state.activeId != null && !state.loading) state = state.copyWith(position: d);
    });
    _done = p.completedStream.listen((_) {
      if (ref.mounted) unawaited(stop());
    });
    return p;
  }

  /// Play / pause [r]. Only COMPLETED recordings play; another active one stops.
  Future<void> toggle(RecordingItem r) async {
    if (!r.playable) return;
    final p = _player;
    if (state.activeId == r.id && !state.loading && p != null) {
      if (state.playing) {
        state = state.copyWith(playing: false);
        await _safe(p.pause);
      } else if (!_talking) {
        state = state.copyWith(playing: true);
        p.play();
      }
      return;
    }
    if (_talking) return;
    await stop();
    final gen = ++_gen;
    state = PlaybackState(activeId: r.id, loading: true, total: r.duration);
    try {
      final url = await ref.read(recordingsRepositoryProvider).downloadUrl(r.id);
      if (!ref.mounted || gen != _gen) return;
      final player = _ensurePlayer();
      final d = await player.load(url);
      if (!ref.mounted || gen != _gen) return;
      if (_talking) {
        await stop();
        return;
      }
      state = PlaybackState(activeId: r.id, playing: true, total: d ?? r.duration);
      player.play();
    } catch (e) {
      if (!ref.mounted || gen != _gen) return;
      await _safe(() => _player?.stop() ?? Future<void>.value());
      state = PlaybackState(errorId: r.id, error: e is ApiException ? e.message : 'Could not play this recording.');
    }
  }

  /// Stops any playback (PTT press, background, logout, panel collapsed).
  Future<void> stop() async {
    _gen++;
    final p = _player;
    if (ref.mounted && (state.activeId != null || state.errorId != null)) state = const PlaybackState();
    if (p != null) await _safe(p.stop);
  }

  static Future<void> _safe(Future<void> Function() f) async {
    try {
      await f();
    } catch (_) {}
  }
}

final recordingPlaybackProvider = NotifierProvider.autoDispose<RecordingPlaybackController, PlaybackState>(
  RecordingPlaybackController.new,
);

// =============================================================================
// Widget: collapsible glass card "TODAY'S RECORDINGS" (design reference
// code.txt, .todo-*). No checkbox, rename or delete: Users cannot change
// server recordings (BR-REC-05), and rows come only from the API.
// =============================================================================

/// Card size for the screen width, as in the design reference.
enum RecordingsCardVariant {
  /// Phones (<= 560 px): 168 px, "TODAY'S", no date, ~3 rows.
  phone,

  /// Small tablets / narrow windows: 222 px, list 176 px.
  narrow,

  /// Web / tablet: 264 px, list 224 px.
  web,

  /// Large / fullscreen: min(292, width - 135) px, list 260 px.
  fullscreen;

  static RecordingsCardVariant forScreenWidth(double w) => w <= 560
      ? phone
      : w < 960
      ? narrow
      : w < 1280
      ? web
      : fullscreen;

  double width(double screenWidth) => switch (this) {
    phone => 168,
    narrow => 222,
    web => 264,
    fullscreen => math.min(292, screenWidth - 135),
  };

  double get listMaxHeight => switch (this) {
    phone => 140,
    narrow => 176,
    web => 224,
    fullscreen => 260,
  };
}

class TodayRecordingsCard extends ConsumerStatefulWidget {
  const TodayRecordingsCard({super.key, required this.variant});

  final RecordingsCardVariant variant;

  /// How often the list refreshes while the panel is expanded.
  static const refreshEvery = Duration(seconds: 60);

  @override
  ConsumerState<TodayRecordingsCard> createState() => _TodayRecordingsCardState();
}

class _TodayRecordingsCardState extends ConsumerState<TodayRecordingsCard> {
  Timer? _timer;
  late final AppLifecycleListener _lifecycle;

  @override
  void initState() {
    super.initState();
    _lifecycle = AppLifecycleListener(onResume: _refresh);
    if (!ref.read(recordingsPanelCollapsedProvider)) _startTimer();
  }

  @override
  void dispose() {
    _timer?.cancel();
    _lifecycle.dispose();
    super.dispose();
  }

  void _startTimer() {
    _timer?.cancel();
    _timer = Timer.periodic(TodayRecordingsCard.refreshEvery, (_) => _refresh());
  }

  void _refresh() {
    if (mounted) unawaited(ref.read(todayRecordingsProvider.notifier).refresh());
  }

  void _toggle() {
    final collapsed = ref.read(recordingsPanelCollapsedProvider);
    ref.read(recordingsPanelCollapsedProvider.notifier).toggle();
    if (collapsed) {
      // Shown again.
      _refresh();
      _startTimer();
    } else {
      _timer?.cancel();
      _timer = null;
      unawaited(ref.read(recordingPlaybackProvider.notifier).stop());
    }
  }

  @override
  Widget build(BuildContext context) {
    final collapsed = ref.watch(recordingsPanelCollapsedProvider);
    final list = ref.watch(todayRecordingsProvider);
    final playback = ref.watch(recordingPlaybackProvider);
    ref.listen(meetingControllerProvider.select((m) => m.phase), (prev, next) {
      if (prev != next && (next == MeetingPhase.idle || next == MeetingPhase.connected) && !collapsed) _refresh();
    });
    final now = ref.watch(recordingsClockProvider)();
    final phone = widget.variant == RecordingsCardVariant.phone;
    final vm = context.vm;

    return Container(
      key: const Key('recordingsCard'),
      clipBehavior: Clip.antiAlias,
      decoration: BoxDecoration(
        color: vm.surfaceCard,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: vm.glassBorder),
        boxShadow: vm.cardShadow,
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          _Header(
            phone: phone,
            date: formatMonthDay(now),
            count: list.items == null ? null : list.total,
            collapsed: collapsed,
            onToggle: _toggle,
          ),
          if (!collapsed) ...[
            Divider(height: 1, thickness: 1, color: vm.glassBorder),
            _Body(
              list: list,
              playback: playback,
              phone: phone,
              maxHeight: widget.variant.listMaxHeight,
              onRetry: _refresh,
            ),
          ],
        ],
      ),
    );
  }
}

class _Header extends StatelessWidget {
  const _Header({
    required this.phone,
    required this.date,
    required this.count,
    required this.collapsed,
    required this.onToggle,
  });

  final bool phone;
  final String date;
  final int? count;
  final bool collapsed;
  final VoidCallback onToggle;

  @override
  Widget build(BuildContext context) {
    final reduced = MediaQuery.disableAnimationsOf(context);
    final vm = context.vm;
    return Padding(
      padding: EdgeInsets.fromLTRB(phone ? 9 : 11, 2, 2, 2),
      child: Row(
        children: [
          Container(
            width: 6,
            height: 6,
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              color: vm.accentPrimary,
              boxShadow: [BoxShadow(color: vm.accentPrimary, blurRadius: 8)],
            ),
          ),
          const SizedBox(width: 6),
          Flexible(
            child: Text.rich(
              TextSpan(
                children: [
                  TextSpan(text: phone ? "TODAY'S" : "TODAY'S RECORDINGS"),
                  if (!phone)
                    TextSpan(
                      text: ' · $date',
                      style: TextStyle(color: vm.textMuted, fontSize: 9, fontWeight: FontWeight.w500, letterSpacing: 0),
                    ),
                ],
              ),
              key: const Key('recordingsTitle'),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                color: vm.textPrimary,
                fontSize: phone ? 9 : 10,
                fontWeight: FontWeight.w700,
                letterSpacing: phone ? 0.9 : 1.0,
              ),
            ),
          ),
          const SizedBox(width: 6),
          if (count != null)
            Container(
              key: const Key('recordingsCount'),
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
              decoration: BoxDecoration(
                color: vm.accentPrimary.withValues(alpha: 0.14),
                borderRadius: BorderRadius.circular(999),
                border: Border.all(color: vm.accentPrimary.withValues(alpha: 0.28)),
              ),
              child: Text(
                '$count',
                style: TextStyle(color: vm.accentPrimary, fontSize: 9, fontWeight: FontWeight.w600),
              ),
            ),
          IconButton(
            key: const Key('recordingsToggle'),
            tooltip: collapsed ? 'Show recordings' : 'Hide recordings',
            constraints: const BoxConstraints(minWidth: 32, minHeight: 32),
            padding: EdgeInsets.zero,
            iconSize: 16,
            color: vm.textSecondary,
            onPressed: onToggle,
            icon: AnimatedRotation(
              turns: collapsed ? 0.5 : 0,
              duration: reduced ? Duration.zero : const Duration(milliseconds: 200),
              child: const Icon(Icons.keyboard_arrow_up_rounded),
            ),
          ),
        ],
      ),
    );
  }
}

class _Body extends ConsumerWidget {
  const _Body({
    required this.list,
    required this.playback,
    required this.phone,
    required this.maxHeight,
    required this.onRetry,
  });

  final TodayRecordingsState list;
  final PlaybackState playback;
  final bool phone;
  final double maxHeight;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final items = list.items;
    final vm = context.vm;
    final Widget? errorRow = list.error == null
        ? null
        : Padding(
            key: const Key('recordingsError'),
            padding: const EdgeInsets.fromLTRB(10, 4, 4, 4),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    list.error!,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: vm.error, fontSize: 10.5),
                  ),
                ),
                TextButton(
                  key: const Key('recordingsRetry'),
                  onPressed: onRetry,
                  style: TextButton.styleFrom(
                    foregroundColor: vm.accentPrimary,
                    visualDensity: VisualDensity.compact,
                    padding: const EdgeInsets.symmetric(horizontal: 8),
                    minimumSize: const Size(40, 32),
                    textStyle: const TextStyle(fontSize: 10.5, fontWeight: FontWeight.w600),
                  ),
                  child: const Text('Retry'),
                ),
              ],
            ),
          );

    if (items == null) {
      return errorRow ??
          Padding(
            padding: const EdgeInsets.all(12),
            child: Center(
              child: SizedBox.square(
                dimension: 14,
                child: CircularProgressIndicator(strokeWidth: 1.6, color: vm.accentPrimary),
              ),
            ),
          );
    }
    final ctl = ref.read(recordingPlaybackProvider.notifier);
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        ?errorRow,
        if (items.isEmpty)
          Padding(
            padding: const EdgeInsets.fromLTRB(8, 12, 8, 12),
            child: Text(
              'No recordings today',
              key: const Key('recordingsEmpty'),
              textAlign: TextAlign.center,
              style: TextStyle(color: vm.textMuted, fontSize: 10.5),
            ),
          )
        else
          ConstrainedBox(
            constraints: BoxConstraints(maxHeight: maxHeight),
            child: ListView.separated(
              key: const Key('recordingsList'),
              shrinkWrap: true,
              padding: const EdgeInsets.all(6),
              itemCount: items.length,
              separatorBuilder: (_, _) => const SizedBox(height: 5),
              itemBuilder: (_, i) =>
                  _RecordingRow(item: items[i], playback: playback, phone: phone, onPlay: () => ctl.toggle(items[i])),
            ),
          ),
      ],
    );
  }
}

class _RecordingRow extends StatelessWidget {
  const _RecordingRow({required this.item, required this.playback, required this.phone, required this.onPlay});

  final RecordingItem item;
  final PlaybackState playback;
  final bool phone;
  final VoidCallback onPlay;

  @override
  Widget build(BuildContext context) {
    final error = playback.errorId == item.id ? playback.error : null;
    final vm = context.vm;
    final failed = item.status == RecordingStatus.failed;
    final active = playback.activeId == item.id;
    return Container(
      key: ValueKey('recording-${item.id}'),
      padding: const EdgeInsets.fromLTRB(8, 6, 8, 6),
      decoration: BoxDecoration(
        color: active ? vm.accentPrimary.withValues(alpha: 0.10) : vm.rowBg,
        borderRadius: BorderRadius.circular(11),
        border: Border.all(color: active ? vm.accentPrimary.withValues(alpha: 0.32) : vm.rowBorder),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            item.title,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: vm.textPrimary, fontSize: phone ? 10 : 11, fontWeight: FontWeight.w500),
          ),
          const SizedBox(height: 3),
          Row(
            children: [
              Expanded(
                child: Text(
                  error ?? item.statusLabel,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: error != null || failed ? vm.error : vm.textMuted, fontSize: 8.5),
                ),
              ),
              const SizedBox(width: 4),
              if (item.playable)
                _PlayPill(item: item, playback: playback, onPressed: onPlay)
              else if (item.duration != null)
                Text(
                  formatClock(item.duration!),
                  style: TextStyle(
                    color: vm.textMuted,
                    fontSize: 8.5,
                    fontFeatures: [const FontFeature.tabularFigures()],
                  ),
                ),
            ],
          ),
        ],
      ),
    );
  }
}

/// "▶ 0:14"; while this row plays: equalizer bars and the remaining time.
class _PlayPill extends StatelessWidget {
  const _PlayPill({required this.item, required this.playback, required this.onPressed});

  final RecordingItem item;
  final PlaybackState playback;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    final active = playback.activeId == item.id;
    final playing = active && playback.playing;
    final vm = context.vm;
    final loading = active && playback.loading;
    final total = (active ? playback.total : null) ?? item.duration;
    final String time;
    if (active && total != null && !loading) {
      final left = total - playback.position;
      time = formatClock(left.isNegative ? Duration.zero : left);
    } else {
      time = total == null ? '' : formatClock(total);
    }
    final fg = active ? vm.accentPrimary : vm.textSecondary;
    return Semantics(
      button: true,
      label: playing ? 'Pause recording' : 'Play recording',
      value: time,
      excludeSemantics: true,
      child: Material(
        type: MaterialType.transparency,
        child: InkWell(
          key: Key('play-${item.id}'),
          onTap: onPressed,
          borderRadius: BorderRadius.circular(999),
          child: Ink(
            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
            decoration: BoxDecoration(
              color: active ? vm.accentPrimary.withValues(alpha: 0.14) : vm.rowBg,
              borderRadius: BorderRadius.circular(999),
              border: Border.all(color: active ? vm.accentPrimary.withValues(alpha: 0.45) : vm.glassBorder),
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (loading)
                  SizedBox.square(
                    dimension: 9,
                    child: CircularProgressIndicator(strokeWidth: 1.2, color: vm.accentPrimary),
                  )
                else if (playing)
                  const EqualizerBars(key: Key('eqBars'))
                else
                  Icon(Icons.play_arrow_rounded, size: 10, color: fg),
                if (time.isNotEmpty) ...[
                  const SizedBox(width: 4),
                  Text(
                    time,
                    style: TextStyle(
                      color: fg,
                      fontSize: 8.5,
                      fontWeight: FontWeight.w600,
                      fontFeatures: const [FontFeature.tabularFigures()],
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// Three dancing cyan bars (static when reduced motion is requested).
class EqualizerBars extends StatefulWidget {
  const EqualizerBars({super.key});

  @override
  State<EqualizerBars> createState() => _EqualizerBarsState();
}

class _EqualizerBarsState extends State<EqualizerBars> with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(vsync: this, duration: const Duration(milliseconds: 1200));
  bool _reduced = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _reduced = MediaQuery.disableAnimationsOf(context);
    if (_reduced) {
      _c.stop();
    } else if (!_c.isAnimating) {
      unawaited(_c.repeat());
    }
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return RepaintBoundary(
      child: CustomPaint(
        size: const Size(9, 9),
        painter: _EqPainter(_c, animated: !_reduced, color: context.vm.accentPrimary),
      ),
    );
  }
}

class _EqPainter extends CustomPainter {
  _EqPainter(this.t, {required this.animated, required this.color}) : super(repaint: t);

  final Color color;

  final Animation<double> t;
  final bool animated;

  static const _heights = [4.0, 9.0, 6.0];
  static const _delays = [0.0, 0.15, 0.28];

  @override
  void paint(Canvas canvas, Size size) {
    final paint = Paint()..color = color;
    for (var i = 0; i < 3; i++) {
      // 0.6 s up, 0.6 s down (the reference's alternate 0.6 s animation).
      final phase = (t.value + _delays[i]) % 1.0;
      final tri = phase < 0.5 ? phase * 2 : 2 - phase * 2;
      final k = animated ? 0.35 + 0.65 * Curves.easeInOut.transform(tri) : 1.0;
      final h = _heights[i] * k * size.height / 9;
      canvas.drawRRect(
        RRect.fromRectAndRadius(Rect.fromLTWH(i * 3.5, size.height - h, 2, h), const Radius.circular(1)),
        paint,
      );
    }
  }

  @override
  bool shouldRepaint(_EqPainter old) => old.animated != animated || old.color != color;
}
