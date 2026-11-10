import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/app/theme/vm_tokens.dart';
import 'package:voicemeeting_user/core/errors/api_exception.dart';
import 'package:voicemeeting_user/core/models/models.dart';
import 'package:voicemeeting_user/core/network/api_client.dart';
import 'package:voicemeeting_user/features/auth/session_controller.dart';
import 'package:voicemeeting_user/features/meeting/meeting_controller.dart';
import 'package:voicemeeting_user/features/meeting/today_recordings.dart';

// =============================================================================
// Fakes (no network, no audio).
// =============================================================================

final _now = DateTime(2026, 11, 10, 14, 30);

RecordingItem _item(
  String id,
  RecordingStatus status, {
  int? durationMs = 14000,
  DateTime? startedAt,
}) => RecordingItem(
  id: id,
  status: status,
  rawStatus: status.name.toUpperCase(),
  durationMs: durationMs,
  startedAt: startedAt ?? DateTime(2026, 11, 10, 14, 5),
);

class _FakeRepo implements RecordingsRepository {
  _FakeRepo({List<RecordingItem> items = const [], int? total})
    : _pages = [RecordingsPage(items, total ?? items.length)];

  /// Responses for successive today() calls (the last one repeats).
  final List<Object> _pages;
  int todayCalls = 0;
  final List<DateTime> todayNows = [];
  final List<String> downloadCalls = [];

  /// Ids whose download URL fails.
  final Set<String> failingIds = {};

  /// When set, today() waits for it.
  Completer<void>? gate;

  void respond(List<Object> responses) => _pages
    ..clear()
    ..addAll(responses);

  @override
  Future<RecordingsPage> today(DateTime now) async {
    todayCalls++;
    todayNows.add(now);
    final g = gate;
    if (g != null) await g.future;
    final r = _pages[(todayCalls - 1).clamp(0, _pages.length - 1)];
    if (r is RecordingsPage) return r;
    throw r;
  }

  @override
  Future<String> downloadUrl(String id) async {
    downloadCalls.add(id);
    if (failingIds.contains(id)) {
      throw const ApiException(code: 'NOT_FOUND', message: 'Recording unavailable');
    }
    return 'https://media.test/$id.ogg?sig=1';
  }
}

class _FakePlayer implements RecordingPlayer {
  final _pos = StreamController<Duration>.broadcast();
  final _done = StreamController<void>.broadcast();
  final List<String> loaded = [];
  int plays = 0;
  int pauses = 0;
  int stops = 0;
  int disposes = 0;

  @override
  Stream<Duration> get positionStream => _pos.stream;

  @override
  Stream<void> get completedStream => _done.stream;

  @override
  Future<Duration?> load(String url) async {
    loaded.add(url);
    return const Duration(seconds: 14);
  }

  @override
  void play() => plays++;

  @override
  Future<void> pause() async => pauses++;

  @override
  Future<void> stop() async => stops++;

  @override
  Future<void> dispose() async {
    disposes++;
    await _pos.close();
    await _done.close();
  }
}

class _FakeMeeting extends MeetingController {
  @override
  MeetingState build() => const MeetingState();
}

class _FakeSession extends SessionController {
  @override
  SessionState build() => const SessionState.signedIn(
    UserAccount(id: 'u1', publicUserId: 'USR100001', displayName: 'Uma', status: 'ACTIVE'),
    mustChangePassword: false,
  );
}

class _Harness {
  _Harness(this.repo, this.container, this.players);
  final _FakeRepo repo;
  final ProviderContainer container;

  /// Every player the factory created (live list).
  final List<_FakePlayer> players;
  _FakePlayer get player => players.single;
}

ProviderContainer _container(_FakeRepo repo, List<_FakePlayer> players) {
  final c = ProviderContainer(
    overrides: [
      recordingsRepositoryProvider.overrideWithValue(repo),
      recordingsClockProvider.overrideWithValue(() => _now),
      recordingPlayerFactoryProvider.overrideWithValue(() {
        final p = _FakePlayer();
        players.add(p);
        return p;
      }),
      meetingControllerProvider.overrideWith(_FakeMeeting.new),
      sessionProvider.overrideWith(_FakeSession.new),
    ],
  );
  return c;
}

Widget _app(
  ProviderContainer c, {
  required RecordingsCardVariant variant,
  required double cardWidth,
  double textScale = 1,
  bool showCard = true,
}) => UncontrolledProviderScope(
  container: c,
  child: MaterialApp(
    theme: ThemeData.dark().copyWith(extensions: const [VmTokens.obsidian]),
    builder: (context, child) => MediaQuery(
      data: MediaQuery.of(context).copyWith(textScaler: TextScaler.linear(textScale)),
      child: child!,
    ),
    home: Scaffold(
      body: Align(
        alignment: Alignment.topLeft,
        child: showCard
            ? SizedBox(
                width: cardWidth,
                child: TodayRecordingsCard(variant: variant),
              )
            : const SizedBox.shrink(),
      ),
    ),
  ),
);

Future<_Harness> _pump(
  WidgetTester tester,
  _FakeRepo repo, {
  RecordingsCardVariant variant = RecordingsCardVariant.web,
  double? cardWidth,
  Size screen = const Size(1024, 768),
  double textScale = 1,
}) async {
  tester.view
    ..physicalSize = screen
    ..devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  // Unmount any previous card first and let Riverpod flush its zero-delay
  // auto-dispose timer (else "A Timer is still pending" when re-pumping).
  await tester.pumpWidget(const SizedBox.shrink());
  await tester.pump();
  final players = <_FakePlayer>[];
  final c = _container(repo, players);
  addTearDown(c.dispose);
  final h = _Harness(repo, c, players);
  await tester.pumpWidget(
    _app(c, variant: variant, cardWidth: cardWidth ?? variant.width(screen.width), textScale: textScale),
  );
  await tester.pump(); // microtask refresh
  await tester.pump();
  return h;
}

Finder get _card => find.byKey(const Key('recordingsCard'));

Finder _inCard(Finder f) => find.descendant(of: _card, matching: f);

String _title(WidgetTester tester) =>
    tester.widget<Text>(find.byKey(const Key('recordingsTitle'))).textSpan!.toPlainText();

String? _countText(WidgetTester tester) {
  final badge = find.byKey(const Key('recordingsCount'));
  if (badge.evaluate().isEmpty) return null;
  return tester.widget<Text>(find.descendant(of: badge, matching: find.byType(Text))).data;
}

/// Pumps without settling (the equalizer animates forever while playing).
Future<void> _settleAsync(WidgetTester tester) async {
  for (var i = 0; i < 5; i++) {
    await tester.pump();
  }
}

final _three = [
  _item('r1', RecordingStatus.completed, startedAt: DateTime(2026, 11, 10, 14, 5)),
  _item('r2', RecordingStatus.completed, durationMs: 65000, startedAt: DateTime(2026, 11, 10, 11, 42)),
  _item('p1', RecordingStatus.processing, durationMs: null, startedAt: DateTime(2026, 11, 10, 9, 7)),
];

// =============================================================================
// Real repository against a fake Dio adapter.
// =============================================================================

class _CapturingAdapter implements HttpClientAdapter {
  final List<RequestOptions> requests = [];
  Object? recordingsData;
  Object? downloadData;

  @override
  Future<ResponseBody> fetch(RequestOptions options, Stream<Uint8List>? requestStream, Future<void>? cancelFuture) async {
    requests.add(options);
    final data = options.uri.path.endsWith('/download-url') ? downloadData : recordingsData;
    return ResponseBody.fromString(
      jsonEncode({'success': true, 'message': 'ok', 'data': data, 'requestId': 'r'}),
      200,
      headers: {
        Headers.contentTypeHeader: [Headers.jsonContentType],
      },
    );
  }

  @override
  void close({bool force = false}) {}
}

(RecordingsRepository, _CapturingAdapter) _realRepo() {
  final adapter = _CapturingAdapter();
  final dio = Dio(BaseOptions(baseUrl: 'https://api.example.test', validateStatus: (_) => true))
    ..httpClientAdapter = adapter;
  return (RecordingsRepository(ApiClient(dio), 'https://api.example.test'), adapter);
}

void main() {
  group('1. request and mapping', () {
    test('GET /api/v1/recordings with type=PTT, from=start of local day (UTC), newest, 50', () async {
      final (repo, adapter) = _realRepo();
      adapter.recordingsData = {'items': <Object>[], 'total': 0};
      final page = await repo.today(_now);
      expect(page.items, isEmpty);
      expect(page.total, 0);

      final req = adapter.requests.single;
      expect(req.method, 'GET');
      expect(req.uri.host, 'api.example.test');
      expect(req.uri.path, '/api/v1/recordings');
      final q = req.uri.queryParameters;
      final expectedFrom = DateTime(2026, 11, 10).toUtc().toIso8601String();
      expect(q, {'type': 'PTT', 'from': expectedFrom, 'sort': 'newest', 'pageSize': '50'});
      expect(q['from'], endsWith('Z'));
      expect(DateTime.parse(q['from']!).toLocal(), DateTime(2026, 11, 10));
      // Ownership is enforced by the backend: the app never names an owner.
      for (final k in q.keys) {
        expect(k.toLowerCase(), isNot(anyOf(contains('user'), contains('admin'), contains('owner'))));
      }
      expect(req.data, isNull);
    });

    test('startOfLocalDayUtc ignores the time of day', () {
      expect(startOfLocalDayUtc(DateTime(2026, 11, 10, 0, 0)), startOfLocalDayUtc(DateTime(2026, 11, 10, 23, 59)));
      expect(startOfLocalDayUtc(_now), DateTime(2026, 11, 10).toUtc().toIso8601String());
    });

    test('maps JSON items to RecordingItem (status, duration, startedAt local)', () async {
      final (repo, adapter) = _realRepo();
      adapter.recordingsData = {
        'items': [
          {
            'id': 'a',
            'meetingId': 'm1',
            'status': 'COMPLETED',
            'durationMs': 14250,
            'startedAt': '2026-11-10T09:05:00Z',
            'createdAt': '2026-11-10T09:05:30Z',
          },
          {'id': 'b', 'status': 'PENDING'},
          {'id': 'c', 'status': 'PROCESSING', 'durationMs': 3000.0},
          {'id': 'd', 'status': 'FAILED'},
          {'id': 'e', 'status': 'WEIRD'},
          'not-a-map',
        ],
        'total': 7,
      };
      final page = await repo.today(_now);
      expect(page.total, 7);
      expect(page.items.map((i) => i.id), ['a', 'b', 'c', 'd', 'e']);
      final a = page.items[0];
      expect(a.status, RecordingStatus.completed);
      expect(a.meetingId, 'm1');
      expect(a.durationMs, 14250);
      expect(a.duration, const Duration(milliseconds: 14250));
      expect(formatClock(a.duration!), '0:14');
      expect(a.startedAt, DateTime.utc(2026, 11, 10, 9, 5).toLocal());
      expect(a.startedAt!.isUtc, isFalse);
      expect(a.title, 'Push-to-talk · ${formatHm(DateTime.utc(2026, 11, 10, 9, 5).toLocal())}');
      expect(a.playable, isTrue);
      expect(a.statusLabel, 'Ready');
      expect(page.items[1].status, RecordingStatus.pending);
      expect(page.items[1].statusLabel, 'Processing…');
      expect(page.items[1].playable, isFalse);
      expect(page.items[2].status, RecordingStatus.processing);
      expect(page.items[2].durationMs, 3000);
      expect(page.items[3].status, RecordingStatus.failed);
      expect(page.items[3].statusLabel, 'Failed');
      expect(page.items[4].status, RecordingStatus.unknown);
      expect(page.items[4].statusLabel, 'WEIRD');
      expect(page.items.where((i) => i.playable).map((i) => i.id), ['a']);
    });

    test('total falls back to item count', () async {
      final (repo, adapter) = _realRepo();
      adapter.recordingsData = {
        'items': [
          {'id': 'a', 'status': 'COMPLETED'},
        ],
      };
      expect((await repo.today(_now)).total, 1);
    });

    test('downloadUrl POSTs and resolves relative and absolute URLs', () async {
      final (repo, adapter) = _realRepo();
      adapter.downloadData = {'url': '/media/r1.ogg?sig=1'};
      expect(await repo.downloadUrl('r 1'), 'https://api.example.test/media/r1.ogg?sig=1');
      final req = adapter.requests.single;
      expect(req.method, 'POST');
      expect(req.uri.path, '/api/v1/recordings/r%201/download-url');
      expect(req.data, isNull);

      adapter.downloadData = {'url': 'https://cdn.example.test/x.ogg?X-Sig=abc'};
      expect(await repo.downloadUrl('r1'), 'https://cdn.example.test/x.ogg?X-Sig=abc');

      adapter.downloadData = {'url': ''};
      await expectLater(
        repo.downloadUrl('r1'),
        throwsA(isA<ApiException>().having((e) => e.code, 'code', ApiException.invalidResponse)),
      );
    });
  });

  group('2-4. list states', () {
    testWidgets('loads and shows rows and the count badge', (tester) async {
      final repo = _FakeRepo(items: _three, total: 3);
      await _pump(tester, repo);
      expect(repo.todayCalls, 1);
      expect(repo.todayNows.single, _now);
      expect(find.byKey(const Key('recordingsList')), findsOneWidget);
      expect(find.text('Push-to-talk · 14:05'), findsOneWidget);
      expect(find.text('Push-to-talk · 11:42'), findsOneWidget);
      expect(find.text('Push-to-talk · 09:07'), findsOneWidget);
      expect(find.text('Ready'), findsNWidgets(2));
      expect(find.text('Processing…'), findsOneWidget);
      // Play pills with the duration.
      expect(find.descendant(of: find.byKey(const Key('play-r1')), matching: find.text('0:14')), findsOneWidget);
      expect(find.descendant(of: find.byKey(const Key('play-r2')), matching: find.text('1:05')), findsOneWidget);
      expect(find.byKey(const Key('play-p1')), findsNothing);
      expect(_countText(tester), '3');
    });

    testWidgets('count badge shows the server total', (tester) async {
      await _pump(tester, _FakeRepo(items: _three, total: 9));
      expect(_countText(tester), '9');
    });

    testWidgets('empty state', (tester) async {
      await _pump(tester, _FakeRepo());
      expect(find.text('No recordings today'), findsOneWidget);
      expect(find.byKey(const Key('recordingsEmpty')), findsOneWidget);
      expect(find.byKey(const Key('recordingsList')), findsNothing);
      expect(_countText(tester), '0');
    });

    testWidgets('loading state, then rows', (tester) async {
      final repo = _FakeRepo(items: _three)..gate = Completer<void>();
      await _pump(tester, repo);
      expect(_inCard(find.byType(CircularProgressIndicator)), findsOneWidget);
      expect(find.byKey(const Key('recordingsList')), findsNothing);
      expect(find.byKey(const Key('recordingsCount')), findsNothing);
      repo.gate!.complete();
      await _settleAsync(tester);
      expect(_inCard(find.byType(CircularProgressIndicator)), findsNothing);
      expect(find.byKey(const Key('recordingsList')), findsOneWidget);
    });

    testWidgets('error with retry; retry reloads and shows rows', (tester) async {
      final repo = _FakeRepo()
        ..respond([
          const ApiException(code: 'INTERNAL', message: 'Server unavailable'),
          RecordingsPage(_three, 3),
        ]);
      await _pump(tester, repo);
      expect(find.byKey(const Key('recordingsError')), findsOneWidget);
      expect(find.text('Server unavailable'), findsOneWidget);
      expect(find.byKey(const Key('recordingsList')), findsNothing);
      await tester.tap(find.byKey(const Key('recordingsRetry')));
      await _settleAsync(tester);
      expect(repo.todayCalls, 2);
      expect(find.byKey(const Key('recordingsError')), findsNothing);
      expect(find.text('Push-to-talk · 14:05'), findsOneWidget);
      expect(_countText(tester), '3');
    });

    testWidgets('non-API error shows a generic message', (tester) async {
      await _pump(tester, _FakeRepo()..respond([StateError('boom')]));
      expect(find.text('Could not load recordings.'), findsOneWidget);
    });
  });

  group('5-6. playback', () {
    final mixed = [
      _item('r1', RecordingStatus.completed),
      _item('r2', RecordingStatus.completed, durationMs: 65000),
      _item('pe', RecordingStatus.pending),
      _item('pr', RecordingStatus.processing),
      _item('fa', RecordingStatus.failed),
    ];

    testWidgets('only COMPLETED rows have a play control', (tester) async {
      final h = await _pump(tester, _FakeRepo(items: mixed), cardWidth: 264);
      expect(find.byKey(const Key('play-r1')), findsOneWidget);
      expect(find.byKey(const Key('play-r2')), findsOneWidget);
      for (final id in ['pe', 'pr', 'fa']) {
        expect(find.byKey(Key('play-$id')), findsNothing);
        final row = find.byKey(ValueKey('recording-$id'));
        await tester.ensureVisible(row);
        await tester.tap(row, warnIfMissed: false);
        await _settleAsync(tester);
      }
      expect(find.text('Failed'), findsOneWidget);
      // Calling the controller directly with a non-playable item is a no-op too.
      final ctl = h.container.read(recordingPlaybackProvider.notifier);
      for (final r in mixed.where((r) => !r.playable)) {
        await ctl.toggle(r);
      }
      await _settleAsync(tester);
      expect(h.repo.downloadCalls, isEmpty);
      expect(h.players, isEmpty);
      expect(h.container.read(recordingPlaybackProvider).activeId, isNull);
    });

    testWidgets('play resolves the URL, second tap pauses, one at a time', (tester) async {
      final h = await _pump(tester, _FakeRepo(items: mixed));
      await tester.tap(find.byKey(const Key('play-r1')));
      await _settleAsync(tester);
      expect(h.repo.downloadCalls, ['r1']);
      expect(h.player.loaded, ['https://media.test/r1.ogg?sig=1']);
      expect(h.player.plays, 1);
      expect(find.byKey(const Key('eqBars')), findsOneWidget);
      expect(find.descendant(of: find.byKey(const Key('play-r1')), matching: find.byKey(const Key('eqBars'))),
          findsOneWidget);
      expect(find.byWidgetPredicate((w) => w is Semantics && w.properties.label == 'Pause recording'), findsOneWidget);

      // Second tap pauses.
      await tester.tap(find.byKey(const Key('play-r1')));
      await _settleAsync(tester);
      expect(h.player.pauses, 1);
      expect(find.byKey(const Key('eqBars')), findsNothing);
      expect(h.container.read(recordingPlaybackProvider).playing, isFalse);

      // Resume, then start another: the first stops, only one plays.
      await tester.tap(find.byKey(const Key('play-r1')));
      await _settleAsync(tester);
      expect(h.player.plays, 2);
      final stopsBefore = h.player.stops;
      await tester.tap(find.byKey(const Key('play-r2')));
      await _settleAsync(tester);
      expect(h.player.stops, greaterThan(stopsBefore));
      expect(h.repo.downloadCalls, ['r1', 'r2']);
      expect(h.player.loaded.last, 'https://media.test/r2.ogg?sig=1');
      expect(h.players, hasLength(1), reason: 'one shared player');
      expect(find.byKey(const Key('eqBars')), findsOneWidget);
      expect(find.descendant(of: find.byKey(const Key('play-r2')), matching: find.byKey(const Key('eqBars'))),
          findsOneWidget);
      expect(h.container.read(recordingPlaybackProvider).activeId, 'r2');
    });

    testWidgets('a failing URL shows an inline error and does not crash', (tester) async {
      final repo = _FakeRepo(items: mixed)..failingIds.add('r2');
      final h = await _pump(tester, repo);
      await tester.tap(find.byKey(const Key('play-r2')));
      await _settleAsync(tester);
      expect(tester.takeException(), isNull);
      expect(find.text('Recording unavailable'), findsOneWidget);
      expect(find.byKey(const Key('eqBars')), findsNothing);
      expect(h.players.every((p) => p.plays == 0), isTrue);
      expect(h.container.read(recordingPlaybackProvider).errorId, 'r2');
      // Another row still plays afterwards, and the error clears.
      await tester.tap(find.byKey(const Key('play-r1')));
      await _settleAsync(tester);
      expect(find.text('Recording unavailable'), findsNothing);
      expect(h.player.plays, 1);
    });
  });

  group('7. collapse / expand', () {
    testWidgets('chevron hides and shows the list; state is kept', (tester) async {
      tester.view
        ..physicalSize = const Size(1024, 768)
        ..devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final repo = _FakeRepo(items: _three);
      final c = _container(repo, []);
      addTearDown(c.dispose);
      Future<void> show({bool card = true}) async {
        await tester.pumpWidget(_app(c, variant: RecordingsCardVariant.web, cardWidth: 264, showCard: card));
        await _settleAsync(tester);
      }

      await show();
      expect(find.byKey(const Key('recordingsList')), findsOneWidget);
      expect(find.byTooltip('Hide recordings'), findsOneWidget);

      await tester.tap(find.byKey(const Key('recordingsToggle')));
      await _settleAsync(tester);
      expect(find.byKey(const Key('recordingsList')), findsNothing);
      expect(find.text('Push-to-talk · 14:05'), findsNothing);
      expect(find.byTooltip('Show recordings'), findsOneWidget);
      expect(c.read(recordingsPanelCollapsedProvider), isTrue);
      // Header stays.
      expect(find.byKey(const Key('recordingsTitle')), findsOneWidget);

      // Kept across the card being removed and rebuilt.
      await show(card: false);
      await show();
      expect(find.byKey(const Key('recordingsList')), findsNothing);
      expect(c.read(recordingsPanelCollapsedProvider), isTrue);

      final calls = repo.todayCalls;
      await tester.tap(find.byKey(const Key('recordingsToggle')));
      await _settleAsync(tester);
      expect(find.byKey(const Key('recordingsList')), findsOneWidget);
      expect(c.read(recordingsPanelCollapsedProvider), isFalse);
      expect(repo.todayCalls, greaterThan(calls), reason: 'expanding refreshes');
    });

    testWidgets('collapsing stops playback', (tester) async {
      final h = await _pump(tester, _FakeRepo(items: _three));
      await tester.tap(find.byKey(const Key('play-r1')));
      await _settleAsync(tester);
      expect(h.container.read(recordingPlaybackProvider).playing, isTrue);
      await tester.tap(find.byKey(const Key('recordingsToggle')));
      await _settleAsync(tester);
      expect(h.container.read(recordingPlaybackProvider).activeId, isNull);
      expect(h.player.stops, greaterThanOrEqualTo(1));
    });
  });

  group('8. responsive', () {
    test('variant and width per screen width', () {
      final expected = <double, (RecordingsCardVariant, double)>{
        320: (RecordingsCardVariant.phone, 168),
        390: (RecordingsCardVariant.phone, 168),
        560: (RecordingsCardVariant.phone, 168),
        800: (RecordingsCardVariant.narrow, 222),
        1024: (RecordingsCardVariant.web, 264),
        1440: (RecordingsCardVariant.fullscreen, 292),
        1920: (RecordingsCardVariant.fullscreen, 292),
      };
      expected.forEach((w, e) {
        final v = RecordingsCardVariant.forScreenWidth(w);
        expect(v, e.$1, reason: 'variant @ $w');
        expect(v.width(w), e.$2, reason: 'width @ $w');
      });
      expect(RecordingsCardVariant.forScreenWidth(561), RecordingsCardVariant.narrow);
      expect(RecordingsCardVariant.forScreenWidth(960), RecordingsCardVariant.web);
      expect(RecordingsCardVariant.forScreenWidth(1280), RecordingsCardVariant.fullscreen);
      expect(RecordingsCardVariant.fullscreen.width(1300), 292);
      expect(RecordingsCardVariant.fullscreen.width(400), 265);
    });

    testWidgets('phone header "TODAY\'S", wide header with date', (tester) async {
      await _pump(tester, _FakeRepo(items: _three), variant: RecordingsCardVariant.phone, screen: const Size(390, 844));
      expect(_title(tester), "TODAY'S");
      expect(find.textContaining('Nov 10'), findsNothing);

      await _pump(tester, _FakeRepo(items: _three));
      expect(_title(tester), "TODAY'S RECORDINGS · Nov 10");
    });

    final rows = <int, List<RecordingItem>>{
      0: const [],
      3: _three,
      12: [
        for (var i = 0; i < 12; i++)
          _item(
            'x$i',
            RecordingStatus.values[i % 4],
            durationMs: i.isEven ? 600000 + i : null,
            startedAt: DateTime(2026, 11, 10, 8 + i % 12, i * 4),
          ),
      ],
    };
    const screens = [
      Size(320, 568),
      Size(390, 844),
      Size(560, 900),
      Size(800, 600),
      Size(1024, 768),
      Size(1440, 900),
      Size(1920, 1080),
    ];
    for (final screen in screens) {
      for (final n in rows.keys) {
        for (final scale in const [1.0, 1.3]) {
          testWidgets('${screen.width.toInt()} px, $n rows @ $scale: no overflow', (tester) async {
            final variant = RecordingsCardVariant.forScreenWidth(screen.width);
            await _pump(tester, _FakeRepo(items: rows[n]!), variant: variant, screen: screen, textScale: scale);
            expect(tester.takeException(), isNull);
            final rect = tester.getRect(_card);
            expect(rect.width, variant.width(screen.width));
            expect(rect.height, lessThan(screen.height));
            if (n == 12) {
              final list = tester.getRect(find.byKey(const Key('recordingsList')));
              expect(list.height, lessThanOrEqualTo(variant.listMaxHeight));
            }
            // Playing state at the same size (equalizer + remaining time).
            if (n == 3) {
              await tester.tap(find.byKey(const Key('play-r2')));
              await _settleAsync(tester);
              expect(tester.takeException(), isNull);
            }
          });
        }
      }
    }
  });

  group('9. read-only card', () {
    testWidgets('no checkbox, delete, rename or text field', (tester) async {
      final all = [
        ..._three,
        _item('fa', RecordingStatus.failed),
        _item('pe', RecordingStatus.pending),
      ];
      for (final variant in [RecordingsCardVariant.phone, RecordingsCardVariant.web]) {
        await _pump(tester, _FakeRepo(items: all), variant: variant);
        expect(_inCard(find.byType(Checkbox)), findsNothing);
        expect(_inCard(find.byType(CheckboxListTile)), findsNothing);
        expect(_inCard(find.byType(TextField)), findsNothing);
        expect(_inCard(find.byType(EditableText)), findsNothing);
        for (final icon in [
          Icons.delete,
          Icons.delete_outline,
          Icons.delete_rounded,
          Icons.close,
          Icons.close_rounded,
          Icons.edit,
          Icons.edit_outlined,
        ]) {
          expect(_inCard(find.byIcon(icon)), findsNothing);
        }
        // The only icon button is the collapse chevron.
        expect(_inCard(find.byType(IconButton)), findsOneWidget);
        expect(find.byKey(const Key('recordingsToggle')), findsOneWidget);
        expect(find.textContaining(RegExp('delete|rename', caseSensitive: false)), findsNothing);
      }
    });
  });
}
