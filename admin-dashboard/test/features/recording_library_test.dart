import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/features/recordings/recording_library_screen.dart';
import 'package:voicemeeting_admin/features/recordings/recording_list.dart';
import 'package:voicemeeting_admin/features/recordings/recording_models.dart';
import 'package:voicemeeting_admin/features/recordings/recording_player.dart';

import '../../tool/preview/recording_library_preview.dart' show SampleRecordingSource, sampleRecordings;

RecordingItem _rec(String id, RecordingKind kind, {RecordingStatus status = RecordingStatus.ready, String? user}) =>
    RecordingItem(
      id: id,
      kind: kind,
      meetingId: 'M-$id',
      status: status,
      createdAt: DateTime(2026, 11, 9, 10),
      startedAt: DateTime(2026, 11, 9, 10),
      durationMs: 65000,
      sizeBytes: 1040000,
      userId: kind == RecordingKind.ptt ? 'u-$id' : null,
      userDisplayName: user,
      publicUserId: kind == RecordingKind.ptt ? 'USR-$id' : null,
      pttSegmentId: kind == RecordingKind.ptt ? 'S-$id' : null,
    );

class _Source implements RecordingSource {
  _Source(this.kind, this.items, {this.total});
  final RecordingKind kind;
  List<RecordingItem> items;
  final int? total;
  final queries = <RecordingQuery>[];
  Object? fail;

  @override
  Future<RecordingPage> list(RecordingQuery q) async {
    queries.add(q);
    if (fail != null) throw fail!;
    return RecordingPage(items: items, total: total ?? items.length, page: q.page, pageSize: q.pageSize);
  }
}

class _Player extends RecordingPlayer {
  RecordingItem? _current;
  PlaybackPhase _phase = PlaybackPhase.idle;
  String? _error;
  int stops = 0;

  @override
  RecordingItem? get current => _current;
  @override
  PlaybackPhase get phase => _phase;
  @override
  Duration get position => const Duration(seconds: 12);
  @override
  Duration? get duration => _current?.duration;
  @override
  double get volume => 1;
  @override
  String? get error => _error;

  @override
  Future<void> play(RecordingItem item) async {
    _current = item;
    _phase = PlaybackPhase.playing;
    notifyListeners();
  }

  void failWith(String msg) {
    _phase = PlaybackPhase.error;
    _error = msg;
    notifyListeners();
  }

  @override
  void pause() {
    _phase = PlaybackPhase.paused;
    notifyListeners();
  }

  @override
  void resume() {
    _phase = PlaybackPhase.playing;
    notifyListeners();
  }

  @override
  void seek(Duration to) {}
  @override
  void setVolume(double v) {}

  @override
  void stop() {
    stops++;
    _current = null;
    _phase = PlaybackPhase.idle;
    notifyListeners();
  }
}

class _Harness {
  _Harness({List<RecordingItem>? complete, List<RecordingItem>? ptt, int? completeTotal})
    : complete = _Source(
        RecordingKind.complete,
        complete ?? [_rec('c1', RecordingKind.complete), _rec('c2', RecordingKind.complete)],
        total: completeTotal,
      ),
      ptt = _Source(
        RecordingKind.ptt,
        ptt ??
            [
              _rec('p1', RecordingKind.ptt, user: 'Rahul Bose'),
              _rec('p2', RecordingKind.ptt, user: 'Priya Menon', status: RecordingStatus.processing),
            ],
      );

  final _Source complete;
  final _Source ptt;
  final player = _Player();
  final downloads = <String>[];
  final deleted = <String>[];

  Future<void> pump(WidgetTester tester, {Widget? child}) async {
    tester.view.physicalSize = const Size(1440, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          recordingPlayerProvider.overrideWithValue(player),
          completeRecordingSourceProvider.overrideWithValue(complete),
          pttRecordingSourceProvider.overrideWithValue(ptt),
          recordingDownloadProvider.overrideWithValue((r) async => downloads.add(r.id)),
          // Mirrors the real action: the backend deletes, then the lists reload.
          recordingDeleteProvider.overrideWith(
            (ref) => (r) async {
              deleted.add(r.id);
              complete.items = complete.items.where((x) => x.id != r.id).toList();
              ref.read(recordingsVersionProvider.notifier).bump();
            },
          ),
        ],
        child: MaterialApp(home: Scaffold(body: child ?? const RecordingLibraryScreen())),
      ),
    );
    await tester.pumpAndSettle();
  }
}

void main() {
  testWidgets('tabs are separate: each lists only its own kind from its own source', (tester) async {
    final h = _Harness();
    await h.pump(tester);
    expect(find.text('Meeting M-c1'), findsOneWidget);
    expect(find.text('Rahul Bose'), findsNothing);

    await tester.tap(find.byKey(const Key('tab-PTT')));
    await tester.pumpAndSettle();
    expect(find.text('Rahul Bose'), findsOneWidget);
    expect(find.text('Meeting M-c1'), findsNothing);

    expect(h.complete.queries.every((q) => q.kind == RecordingKind.complete), isTrue);
    expect(h.ptt.queries.every((q) => q.kind == RecordingKind.ptt), isTrue);
  });

  testWidgets('search is debounced and sent to the source (server-side), page reset to 1', (tester) async {
    final h = _Harness();
    await h.pump(tester);
    final before = h.complete.queries.length;
    await tester.enterText(find.byKey(const Key('recordings-search-COMPLETE')), 'M-c');
    await tester.pump(const Duration(milliseconds: 100));
    await tester.enterText(find.byKey(const Key('recordings-search-COMPLETE')), 'M-c2');
    await tester.pump(const Duration(milliseconds: 100));
    expect(h.complete.queries.length, before, reason: 'no request while typing');
    await tester.pump(RecordingTabView.searchDebounce);
    await tester.pumpAndSettle();
    expect(h.complete.queries.length, before + 1, reason: 'one request after the pause');
    expect(h.complete.queries.last.search, 'M-c2');
    expect(h.complete.queries.last.page, 1);
  });

  testWidgets('date preset, status and sort go into the query', (tester) async {
    final h = _Harness();
    await h.pump(tester);
    await tester.tap(find.byKey(const Key('date-last7')));
    await tester.pumpAndSettle();
    expect(h.complete.queries.last.preset, DatePreset.last7);
    final (from, _) = h.complete.queries.last.range(DateTime(2026, 11, 9, 15));
    expect(from, DateTime(2026, 11, 3));

    await tester.tap(find.byKey(const Key('recordings-status')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Failed').last);
    await tester.pumpAndSettle();
    expect(h.complete.queries.last.status, RecordingStatus.failed);
    expect(h.complete.queries.last.preset, DatePreset.last7, reason: 'filters combine');

    await tester.tap(find.byKey(const Key('recordings-sort')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Oldest first').last);
    await tester.pumpAndSettle();
    expect(h.complete.queries.last.sort, RecordingSort.oldest);
  });

  testWidgets('pagination requests the next page from the source', (tester) async {
    final h = _Harness(complete: [for (var i = 0; i < 20; i++) _rec('c$i', RecordingKind.complete)], completeTotal: 45);
    await h.pump(tester);
    expect(find.text('Showing 1–20 of 45'), findsOneWidget);
    await tester.ensureVisible(find.byKey(const Key('recordings-next')));
    await tester.tap(find.byKey(const Key('recordings-next')));
    await tester.pumpAndSettle();
    expect(h.complete.queries.last.page, 2);
    expect(find.text('Showing 21–40 of 45'), findsOneWidget);
  });

  testWidgets('empty states for both tabs, and the filtered empty state', (tester) async {
    final h = _Harness(complete: const [], ptt: const []);
    await h.pump(tester);
    expect(find.text('No complete meeting recordings available yet.'), findsOneWidget);
    await tester.tap(find.byKey(const Key('tab-PTT')));
    await tester.pumpAndSettle();
    expect(find.text('No individual PTT recordings available yet.'), findsOneWidget);

    await tester.tap(find.byKey(const Key('date-today')).last);
    await tester.pumpAndSettle();
    expect(find.text('No recordings match your filters.'), findsOneWidget);
    await tester.tap(find.text('Clear filters'));
    await tester.pumpAndSettle();
    expect(h.ptt.queries.last.preset, DatePreset.all);
  });

  testWidgets('loading skeleton, then error with retry', (tester) async {
    final h = _Harness();
    h.complete.fail = Exception('down');
    await h.pump(tester);
    expect(find.byKey(const Key('recordings-error')), findsOneWidget);
    h.complete.fail = null;
    await tester.tap(find.byKey(const Key('recordings-retry')));
    await tester.pumpAndSettle();
    expect(find.text('Meeting M-c1'), findsOneWidget);
  });

  testWidgets('only Ready recordings can be played or downloaded; one plays at a time', (tester) async {
    final h = _Harness();
    await h.pump(tester);
    await tester.tap(find.byKey(const Key('tab-PTT')));
    await tester.pumpAndSettle();

    // Processing: play and download disabled.
    await tester.tap(find.byKey(const Key('play-p2')));
    await tester.pump();
    expect(h.player.current, isNull);
    final dl = tester.widget<IconButton>(find.byKey(const Key('download-p2')));
    expect(dl.onPressed, isNull);

    await tester.tap(find.byKey(const Key('play-p1')));
    await tester.pumpAndSettle();
    expect(h.player.current?.id, 'p1');
    expect(find.byKey(const Key('player-panel')), findsOneWidget);

    // Starting another recording replaces the first.
    await tester.tap(find.byKey(const Key('tab-COMPLETE')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('play-c1')));
    await tester.pumpAndSettle();
    expect(h.player.current?.id, 'c1');

    await tester.tap(find.byKey(const Key('download-c1')));
    await tester.pumpAndSettle();
    expect(h.downloads, ['c1']);
  });

  testWidgets('player keeps its own metadata across tab switches and shows playback errors', (tester) async {
    final h = _Harness();
    await h.pump(tester);
    await tester.tap(find.byKey(const Key('tab-PTT')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('play-p1')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('tab-COMPLETE')));
    await tester.pumpAndSettle();
    expect(
      find.descendant(of: find.byKey(const Key('player-panel')), matching: find.text('Rahul Bose')),
      findsOneWidget,
    );

    h.player.failWith('Recording unavailable: the playback link expired.');
    await tester.pump();
    expect(find.byKey(const Key('player-error')), findsOneWidget);
    expect(find.text('Recording unavailable: the playback link expired.'), findsOneWidget);
  });

  testWidgets('details show only fields that exist', (tester) async {
    final h = _Harness();
    await h.pump(tester);
    await tester.tap(find.byKey(const Key('details-c1')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('recording-details')), findsOneWidget);
    Finder inPanel(String t) => find.descendant(of: find.byKey(const Key('recording-details')), matching: find.text(t));
    expect(inPanel('MEETING ID'), findsOneWidget);
    expect(inPanel('FILE SIZE'), findsOneWidget);
    expect(inPanel('PARTICIPANTS'), findsNothing, reason: 'participant count not provided');
    expect(inPanel('USER'), findsNothing);
  });

  testWidgets('leaving the library stops playback', (tester) async {
    final h = _Harness();
    await h.pump(tester);
    await tester.tap(find.byKey(const Key('play-c1')));
    await tester.pumpAndSettle();
    await h.pump(tester, child: const SizedBox());
    expect(h.player.stops, greaterThan(0));
    expect(h.player.current, isNull);
  });

  testWidgets('delete asks for confirmation, then the list reloads without the recording', (tester) async {
    final h = _Harness();
    await h.pump(tester);
    await tester.tap(find.byKey(const Key('details-c1')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('details-delete')));
    await tester.pumpAndSettle();
    expect(find.text('Delete this recording?'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(h.deleted, isEmpty, reason: 'cancel deletes nothing');

    await tester.tap(find.byKey(const Key('details-delete')));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Delete'));
    await tester.pumpAndSettle();
    expect(h.deleted, ['c1']);
    expect(find.byKey(const Key('recording-details')), findsNothing);
    expect(find.text('Meeting M-c1'), findsNothing);
    expect(find.text('Meeting M-c2'), findsOneWidget);
  });

  testWidgets('rows show readable recording and meeting codes', (tester) async {
    RecordingItem withCodes(RecordingItem r, String code, String meeting) => RecordingItem(
      id: r.id,
      kind: r.kind,
      meetingId: r.meetingId,
      status: r.status,
      createdAt: r.createdAt,
      startedAt: r.startedAt,
      durationMs: r.durationMs,
      sizeBytes: r.sizeBytes,
      userId: r.userId,
      userDisplayName: r.userDisplayName,
      publicUserId: r.publicUserId,
      pttSegmentId: r.pttSegmentId,
      code: code,
      meetingCode: meeting,
    );
    final h = _Harness(
      complete: [
        withCodes(_rec('c1', RecordingKind.complete), 'MTG-ADM100001-20261116-1430', 'MTG-ADM100001-20261116-1430'),
      ],
      ptt: [
        withCodes(
          _rec('p1', RecordingKind.ptt, user: 'Rahul Bose'),
          'PTT-USR100001-20261116-143205',
          'MTG-ADM100001-20261116-1430',
        ),
      ],
    );
    await h.pump(tester);
    expect(find.text('MTG-ADM100001-20261116-1430'), findsOneWidget, reason: 'complete rows name the meeting');
    await tester.tap(find.byKey(const Key('tab-PTT')));
    await tester.pumpAndSettle();
    expect(find.text('Rahul Bose'), findsOneWidget);
    expect(find.text('PTT-USR100001-20261116-143205'), findsOneWidget, reason: 'PTT rows show the recording code');
    expect(find.text('MTG-ADM100001-20261116-1430'), findsOneWidget, reason: 'PTT rows show the meeting code');
  });

  testWidgets('each row has a delete button with confirmation (Admin side)', (tester) async {
    final h = _Harness();
    await h.pump(tester);
    expect(find.byKey(const Key('delete-c1')), findsOneWidget);
    await tester.tap(find.byKey(const Key('delete-c1')));
    await tester.pumpAndSettle();
    expect(find.text('Delete this recording?'), findsOneWidget);
    expect(find.textContaining('permanently deletes'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(h.deleted, isEmpty, reason: 'cancel deletes nothing');

    await tester.tap(find.byKey(const Key('delete-c1')));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Delete'));
    await tester.pumpAndSettle();
    expect(h.deleted, ['c1']);
    expect(find.text('Recording deleted.'), findsOneWidget);
    expect(find.text('Meeting M-c1'), findsNothing);
  });

  test('preview sample data is clearly marked and filtered/paged like a server', () async {
    for (final k in RecordingKind.values) {
      final all = sampleRecordings(k);
      expect(all.every((r) => r.id.startsWith('SAMPLE-') && r.meetingId.startsWith('SAMPLE-')), isTrue);
      expect(all.every((r) => r.kind == k), isTrue);
    }
    final src = SampleRecordingSource(RecordingKind.ptt);
    final page = await src.list(const RecordingQuery(kind: RecordingKind.ptt, search: 'usr-100001'));
    expect(page.items, isNotEmpty);
    expect(page.items.every((r) => r.publicUserId == 'USR-100001'), isTrue);
    final p2 = await src.list(const RecordingQuery(kind: RecordingKind.ptt, page: 2));
    expect(p2.items.length, 20);
    expect(p2.total, 134);
  });
}
