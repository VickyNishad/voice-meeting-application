// VISUAL PREVIEW of the Recording Library with SAMPLE DATA ONLY (Phase B).
//
// Not part of the app: lives outside lib/, is never routed from the dashboard,
// and talks to no backend, database, storage or recording pipeline. Built with
//   flutter build web -t tool/preview/recording_library_preview.dart
//
// Every sample ID starts with "SAMPLE-" and the screen carries a banner, so
// sample data can never be mistaken for real recordings. Audio is simulated
// (a timer moves the progress; no sound is played or downloaded).
//
// Query parameters (for screenshots):
//   tab=ptt            open the Individual PTT tab
//   state=loading|empty|error
//   q=<text>           initial search;  date=today|last7|last30
//   status=COMPLETED|PROCESSING|PENDING|FAILED;  sort=newest|oldest|longest|shortest
//   play=<n>           start playing the n-th Ready item of the tab
//   phase=paused|loading|error   player state after play
//   details=<n>        open details of the n-th item
import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:voicemeeting_admin/app/theme/app_theme.dart';
import 'package:voicemeeting_admin/core/errors/api_exception.dart';
import 'package:voicemeeting_admin/core/models/models.dart';
import 'package:voicemeeting_admin/features/auth/session_controller.dart';
import 'package:voicemeeting_admin/features/meetings/live/meeting_theme.dart';
import 'package:voicemeeting_admin/features/recordings/recording_details.dart';
import 'package:voicemeeting_admin/features/recordings/recording_library_screen.dart';
import 'package:voicemeeting_admin/features/recordings/recording_models.dart';
import 'package:voicemeeting_admin/features/recordings/recording_player.dart';
import 'package:voicemeeting_admin/features/shell/app_shell.dart';

final _q = Uri.base.queryParameters;

// ------------------------------------------------------------- sample data

const _names = [
  'Rahul Bose',
  'Priya Menon',
  'Amit Verma',
  'Diya Patel',
  'Kabir Mehta',
  'Ananya Iyer',
  'Rohan Gupta',
  'Meera Nair',
  'Vikram Singh',
  'Isha Reddy',
  'Arjun Das',
  'Neha Joshi',
];

final _now = DateTime(2026, 11, 9, 18, 30);

/// Deterministic sample recordings (same on every load).
List<RecordingItem> sampleRecordings(RecordingKind kind) {
  final rnd = Random(kind == RecordingKind.complete ? 7 : 11);
  RecordingStatus status(int i) => switch (i) {
    1 => RecordingStatus.processing,
    5 => RecordingStatus.pending,
    8 => RecordingStatus.failed,
    _ => RecordingStatus.ready,
  };
  if (kind == RecordingKind.complete) {
    return [
      for (var i = 0; i < 46; i++)
        () {
          final start = _now.subtract(Duration(hours: 5 + i * 19, minutes: rnd.nextInt(50)));
          final dur = Duration(minutes: 12 + rnd.nextInt(70), seconds: rnd.nextInt(60));
          final st = status(i);
          return RecordingItem(
            id: 'SAMPLE-R${(1000 + i).toString()}',
            kind: kind,
            meetingId: 'SAMPLE-M${(500 - i).toString().padLeft(4, '0')}',
            status: st,
            createdAt: start,
            startedAt: start,
            endedAt: st == RecordingStatus.ready || st == RecordingStatus.failed ? start.add(dur) : null,
            durationMs: st == RecordingStatus.ready ? dur.inMilliseconds : null,
            // ~16 kB/s Opus mono.
            sizeBytes: st == RecordingStatus.ready ? dur.inSeconds * 16000 + rnd.nextInt(90000) : null,
            participantCount: 3 + rnd.nextInt(60),
          );
        }(),
    ];
  }
  return [
    for (var i = 0; i < 134; i++)
      () {
        final start = _now.subtract(Duration(minutes: 7 + i * 41 + rnd.nextInt(20)));
        final dur = Duration(seconds: 3 + rnd.nextInt(55), milliseconds: rnd.nextInt(1000));
        final st = status(i);
        final u = (i * 5 + 3) % _names.length;
        return RecordingItem(
          id: 'SAMPLE-R${(5000 + i).toString()}',
          kind: kind,
          meetingId: 'SAMPLE-M${(500 - i ~/ 9).toString().padLeft(4, '0')}',
          status: st,
          createdAt: start,
          startedAt: start,
          endedAt: start.add(dur),
          userId: 'sample-user-$u',
          userDisplayName: _names[u],
          publicUserId: 'USR-${100001 + u}',
          pttSegmentId: 'SAMPLE-S${(9000 + i).toString()}',
          durationMs: st == RecordingStatus.ready ? dur.inMilliseconds : null,
          sizeBytes: st == RecordingStatus.ready ? dur.inSeconds * 16000 + rnd.nextInt(9000) : null,
        );
      }(),
  ];
}

/// Plays the server's role for the preview: filters, sorts and pages sample
/// data, with a short latency so loading states are visible.
class SampleRecordingSource implements RecordingSource {
  SampleRecordingSource(this.kind, {this.mode});
  final RecordingKind kind;
  final String? mode;
  late final _all = sampleRecordings(kind);

  @override
  Future<RecordingPage> list(RecordingQuery q) async {
    if (mode == 'loading') return Completer<RecordingPage>().future; // never completes
    await Future<void>.delayed(const Duration(milliseconds: 350));
    if (mode == 'error') {
      throw const ApiException(code: 'SAMPLE', message: 'Sample error: the recordings service did not respond.');
    }
    if (mode == 'empty') return RecordingPage(items: const [], total: 0, page: 1, pageSize: q.pageSize);
    final (from, to) = q.range(_now);
    final s = q.search.toLowerCase();
    var items = _all.where((r) {
      if (q.status != null && r.status != q.status) return false;
      if (from != null && r.when.isBefore(from)) return false;
      if (to != null && !r.when.isBefore(to)) return false;
      if (s.isEmpty) return true;
      return [
        r.meetingId,
        r.userDisplayName,
        r.publicUserId,
        r.pttSegmentId,
      ].whereType<String>().any((f) => f.toLowerCase().contains(s));
    }).toList();
    int dur(RecordingItem r) => r.durationMs ?? -1;
    items.sort(switch (q.sort) {
      RecordingSort.newest => (a, b) => b.when.compareTo(a.when),
      RecordingSort.oldest => (a, b) => a.when.compareTo(b.when),
      RecordingSort.longest => (a, b) => dur(b).compareTo(dur(a)),
      RecordingSort.shortest => (a, b) => dur(a).compareTo(dur(b)),
    });
    final start = (q.page - 1) * q.pageSize;
    final total = items.length;
    items = items.skip(start).take(q.pageSize).toList();
    return RecordingPage(items: items, total: total, page: q.page, pageSize: q.pageSize);
  }
}

/// Simulated player: no audio, a timer advances the position.
class SimulatedPlayer extends RecordingPlayer {
  SimulatedPlayer({this.forcePhase});

  /// Freeze in a state for screenshots (paused, loading, error).
  final String? forcePhase;

  /// Sample IDs whose "playback URL" fails, to show the unavailable state.
  static const unavailable = {'SAMPLE-R1003', 'SAMPLE-R5004'};

  RecordingItem? _current;
  PlaybackPhase _phase = PlaybackPhase.idle;
  Duration _pos = Duration.zero;
  double _volume = 0.8;
  String? _error;
  Timer? _tick;
  int _gen = 0;

  @override
  RecordingItem? get current => _current;
  @override
  PlaybackPhase get phase => _phase;
  @override
  Duration get position => _pos;
  @override
  Duration? get duration => _current?.duration;
  @override
  double get volume => _volume;
  @override
  String? get error => _error;

  @override
  Future<void> play(RecordingItem item) async {
    final gen = ++_gen;
    _tick?.cancel();
    _current = item;
    _pos = Duration.zero;
    _error = null;
    _phase = PlaybackPhase.loading;
    notifyListeners();
    if (forcePhase == 'loading') return;
    await Future<void>.delayed(const Duration(milliseconds: 600));
    if (gen != _gen) return; // another recording was started meanwhile
    if (forcePhase == 'error' || unavailable.contains(item.id)) {
      _phase = PlaybackPhase.error;
      _error = 'Recording unavailable: the playback link could not be loaded. Try again later.';
      notifyListeners();
      return;
    }
    if (forcePhase == 'paused') {
      _pos = (item.duration ?? Duration.zero) * 0.38;
      _phase = PlaybackPhase.paused;
      notifyListeners();
      return;
    }
    _pos = (item.duration ?? Duration.zero) * 0.22;
    resume();
  }

  @override
  void pause() {
    _tick?.cancel();
    _phase = PlaybackPhase.paused;
    notifyListeners();
  }

  @override
  void resume() {
    _phase = PlaybackPhase.playing;
    _tick?.cancel();
    _tick = Timer.periodic(const Duration(milliseconds: 250), (_) {
      final d = duration ?? Duration.zero;
      _pos += const Duration(milliseconds: 250);
      if (_pos >= d) {
        _pos = d;
        _tick?.cancel();
        _phase = PlaybackPhase.ended;
      }
      notifyListeners();
    });
    notifyListeners();
  }

  @override
  void seek(Duration to) {
    final d = duration ?? Duration.zero;
    _pos = to < Duration.zero ? Duration.zero : (to > d ? d : to);
    notifyListeners();
  }

  @override
  void setVolume(double v) {
    _volume = v;
    notifyListeners();
  }

  @override
  void stop() {
    _gen++;
    _tick?.cancel();
    _current = null;
    _phase = PlaybackPhase.idle;
    _pos = Duration.zero;
    notifyListeners();
  }
}

// ------------------------------------------------------------- preview app

class _PreviewSession extends SessionController {
  @override
  SessionState build() => SessionState.signedIn(
    AdminAccount(
      id: 'sample-admin',
      role: Role.admin,
      username: 'ADM-100001',
      displayName: 'Sample Admin',
      status: 'ACTIVE',
      mustChangePassword: false,
      createdAt: DateTime(2026),
    ),
  );
}

/// Banner that labels everything on screen as sample data.
class SampleBanner extends StatelessWidget {
  const SampleBanner({super.key});

  @override
  Widget build(BuildContext context) {
    return Container(
      key: const Key('sample-banner'),
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(
        color: const Color(0x1AF59E0B),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: const Color(0x66F59E0B)),
      ),
      child: const Row(
        children: [
          Icon(Icons.science_outlined, color: Color(0xFFF59E0B), size: 18),
          SizedBox(width: 10),
          Text(
            'DESIGN PREVIEW · SAMPLE DATA',
            style: TextStyle(color: Color(0xFFF59E0B), fontSize: 12, fontWeight: FontWeight.w700, letterSpacing: 0.8),
          ),
          SizedBox(width: 12),
          Expanded(
            child: Text(
              'These are not real recordings. Playback and downloads are simulated; nothing is connected to the backend.',
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: MeetingColors.textSec, fontSize: 12.5),
            ),
          ),
        ],
      ),
    );
  }
}

/// Applies the screenshot query parameters after the first frame.
class _Driver extends ConsumerStatefulWidget {
  const _Driver();

  @override
  ConsumerState<_Driver> createState() => _DriverState();
}

class _DriverState extends ConsumerState<_Driver> {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      final kind = _q['tab'] == 'ptt' ? RecordingKind.ptt : RecordingKind.complete;
      final items = sampleRecordings(kind)..sort((a, b) => b.when.compareTo(a.when));
      final play = int.tryParse(_q['play'] ?? '');
      if (play != null) {
        final ready = items.where((r) => r.status.playable && !SimulatedPlayer.unavailable.contains(r.id)).toList();
        final pick = _q['phase'] == 'error'
            ? items.firstWhere((r) => SimulatedPlayer.unavailable.contains(r.id))
            : ready[play.clamp(0, ready.length - 1)];
        unawaited(ref.read(recordingPlayerProvider).play(pick));
      }
      final details = int.tryParse(_q['details'] ?? '');
      if (details != null && mounted) {
        await Future<void>.delayed(const Duration(milliseconds: 500));
        if (mounted) unawaited(showRecordingDetails(context, items[details.clamp(0, items.length - 1)]));
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final kind = _q['tab'] == 'ptt' ? RecordingKind.ptt : RecordingKind.complete;
    final preset = switch (_q['date']) {
      'today' => DatePreset.today,
      'last7' => DatePreset.last7,
      'last30' => DatePreset.last30,
      _ => DatePreset.all,
    };
    return RecordingLibraryScreen(
      banner: const SampleBanner(),
      initialTab: kind,
      initialQuery: RecordingQuery(
        kind: kind,
        search: _q['q'] ?? '',
        preset: preset,
        status: RecordingStatus.fromApi(_q['status'] ?? ''),
        sort: RecordingSort.values.firstWhere((s) => s.name == _q['sort'], orElse: () => RecordingSort.newest),
      ),
    );
  }
}

void main() {
  final mode = _q['state'];
  final router = GoRouter(
    initialLocation: '/recordings',
    // Other menu items do nothing in the preview.
    redirect: (_, s) => s.uri.path == '/recordings' ? null : '/recordings',
    routes: [
      ShellRoute(
        builder: (context, state, child) => AppShell(location: '/recordings', child: child),
        routes: [GoRoute(path: '/recordings', builder: (_, _) => const _Driver())],
      ),
    ],
  );
  runApp(
    ProviderScope(
      overrides: [
        sessionProvider.overrideWith(_PreviewSession.new),
        recordingPlayerProvider.overrideWithValue(SimulatedPlayer(forcePhase: _q['phase'])),
        completeRecordingSourceProvider.overrideWithValue(SampleRecordingSource(RecordingKind.complete, mode: mode)),
        pttRecordingSourceProvider.overrideWithValue(SampleRecordingSource(RecordingKind.ptt, mode: mode)),
        recordingDownloadProvider.overrideWithValue((item) async {
          throw ApiException(
            code: 'SAMPLE',
            message: 'Preview only: downloads are simulated (${item.id} is sample data).',
          );
        }),
        recordingDeleteProvider.overrideWithValue((item) async {
          throw ApiException(code: 'SAMPLE', message: 'Preview only: nothing was deleted (${item.id} is sample data).');
        }),
      ],
      child: MaterialApp.router(
        title: 'Recording Library — preview',
        debugShowCheckedModeBanner: false,
        theme: AppTheme.light(),
        routerConfig: router,
      ),
    ),
  );
}
