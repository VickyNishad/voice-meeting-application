import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/core/models/models.dart';
import 'package:voicemeeting_admin/features/auth/session_controller.dart';
import 'package:voicemeeting_admin/features/meetings/host_audio.dart';
import 'package:voicemeeting_admin/features/meetings/host_controller.dart';
import 'package:voicemeeting_admin/features/meetings/live/participant_tile.dart';
import 'package:voicemeeting_admin/features/meetings/live/participant_view.dart';
import 'package:voicemeeting_admin/features/meetings/meetings_page.dart';
import 'package:voicemeeting_admin/features/meetings/meetings_repository.dart';

// Test-only data: simulated participants for UI checks (never used by the app).
Participant _p(int i, {bool muted = false}) => Participant(
  participantId: 'p$i',
  userId: 'u$i',
  publicUserId: 'USR${100000 + i}',
  displayName: 'User $i',
  joinedAt: DateTime(2026),
  muted: muted,
);

class _Repo implements MeetingsRepository {
  _Repo(this.count);

  int count;
  bool globalMute = false;
  final muted = <String>{};
  final calls = <String>[];
  bool live = true;

  Meeting get _m => Meeting(
    id: 'm1',
    status: 'LIVE',
    startedAt: DateTime.now().subtract(const Duration(minutes: 5)),
    endedAt: null,
    globalMute: globalMute,
    capacityMax: 300,
    capacityCurrent: count,
  );

  @override
  Future<Meeting?> current() async => live ? _m : null;

  @override
  Future<List<Meeting>> recent({int pageSize = 10}) async => [];

  @override
  Future<Meeting> start() async => _m;

  @override
  Future<Meeting> end(String meetingId) async {
    calls.add('end');
    live = false;
    return _m;
  }

  @override
  Future<HostConnection> hostConnection(String meetingId) async {
    calls.add('host-token');
    return const HostConnection(RoomConnection('ws://lk', 'l'), RoomConnection('ws://lk', 't'));
  }

  @override
  Future<ParticipantList> participants(String meetingId) async =>
      ParticipantList([for (var i = 1; i <= count; i++) _p(i, muted: muted.contains('u$i'))], globalMute, 300);

  @override
  Future<void> setUserMute(String meetingId, String userId, {required bool mute}) async {
    calls.add('${mute ? 'mute' : 'unmute'}:$userId');
    mute ? muted.add(userId) : muted.remove(userId);
  }

  @override
  Future<void> setGlobalMute(String meetingId, {required bool mute}) async {
    calls.add(mute ? 'mute-all' : 'unmute-all');
    globalMute = mute;
  }
}

class _Audio implements HostAudio {
  final _events = StreamController<HostAudioEvent>.broadcast();
  final calls = <String>[];

  void emit(HostAudioEvent e) => _events.add(e);

  @override
  Stream<HostAudioEvent> get events => _events.stream;

  @override
  Future<void> connect(HostConnection connection) async => calls.add('connect');

  @override
  Future<void> setMicrophone(bool on) async => calls.add(on ? 'mic-on' : 'mic-off');

  @override
  Future<void> disconnect() async => calls.add('disconnect');
}

class _Session extends SessionController {
  @override
  SessionState build() => SessionState.signedIn(
    AdminAccount(
      id: 'a1',
      role: Role.admin,
      username: 'ADM100001',
      displayName: 'Hana Host',
      status: 'ACTIVE',
      mustChangePassword: false,
      createdAt: DateTime(2026),
    ),
  );
}

Future<({ProviderContainer c, _Repo repo, _Audio audio})> _pump(
  WidgetTester tester, {
  int count = 12,
  Size size = const Size(1440, 900),
}) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  final repo = _Repo(count);
  final audio = _Audio();
  final c = ProviderContainer(
    overrides: [
      meetingsRepositoryProvider.overrideWithValue(repo),
      hostAudioFactoryProvider.overrideWithValue(() => audio),
      sessionProvider.overrideWith(_Session.new),
    ],
  );
  await tester.pumpWidget(
    UncontrolledProviderScope(
      container: c,
      child: const MaterialApp(home: Scaffold(body: MeetingsPage())),
    ),
  );
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 50));
  return (c: c, repo: repo, audio: audio);
}

/// Stops the 3 s poll and the 1 s duration timer before the test ends.
Future<void> _finish(WidgetTester tester, ProviderContainer c) async {
  await tester.pumpWidget(const SizedBox());
  c.dispose(); // stops the controller's poll timer
  await tester.pump(const Duration(seconds: 4));
}

void main() {
  group('view model', () {
    test('status comes from confirmed state only', () {
      final p = _p(1);
      expect(statusOf(p, talking: {}, globalMute: false), ParticipantStatus.listening);
      expect(statusOf(p, talking: {'user:p1'}, globalMute: true), ParticipantStatus.speaking);
      expect(statusOf(_p(1, muted: true), talking: {}, globalMute: true), ParticipantStatus.mutedByHost);
      expect(statusOf(p, talking: {}, globalMute: true), ParticipantStatus.mutedByAll);
    });

    test('search by name or User ID; speaking first; filters', () {
      final all = [for (var i = 1; i <= 20; i++) _p(i, muted: i == 3)];
      expect(visibleParticipants(all, talking: {}, globalMute: false, query: 'user 1').length, 11); // 1, 10-19
      expect(visibleParticipants(all, talking: {}, globalMute: false, query: 'usr100020').single.userId, 'u20');
      final v = visibleParticipants(all, talking: {'user:p7', 'user:p2'}, globalMute: false);
      expect(v.take(2).map((p) => p.userId), ['u2', 'u7']);
      expect(v.length, 20);
      expect(
        visibleParticipants(
          all,
          talking: {'user:p7'},
          globalMute: false,
          filter: ParticipantFilter.speaking,
        ).single.userId,
        'u7',
      );
      expect(
        visibleParticipants(all, talking: {}, globalMute: false, filter: ParticipantFilter.muted).single.userId,
        'u3',
      );
    });

    for (final n in [0, 1, 50, 150, 300]) {
      test('paging with $n participants', () {
        final all = [for (var i = 1; i <= n; i++) _p(i)];
        final first = pageOf(all, page: 0, pageSize: 30);
        final pages = n == 0 ? 1 : (n / 30).ceil();
        expect(first.pageCount, pages);
        expect(first.items.length, n < 30 ? n : 30);
        final last = pageOf(all, page: 999, pageSize: 30); // clamped
        expect(last.page, pages - 1);
        expect(last.start + last.items.length, n);
        if (n == 300) expect(first.rangeLabel, '1–30 of 300');
        if (n == 0) expect(first.rangeLabel, '0 of 0');
      });
    }

    test('initials', () {
      expect(initialsOf('Ana Maria Lopez'), 'AL');
      expect(initialsOf('bo'), 'BO');
      expect(initialsOf('  '), '?');
    });
  });

  group('live meeting screen', () {
    for (final n in [1, 50, 150, 300]) {
      testWidgets('renders $n participants with paging and only builds one page', (tester) async {
        final t = await _pump(tester, count: n, size: const Size(1920, 1080));
        expect(find.byKey(const Key('host-tile')), findsOneWidget);
        expect(find.text('$n / 300'), findsOneWidget);
        final built = tester.widgetList(find.byType(ParticipantTile)).length;
        expect(built, greaterThan(0));
        expect(built, lessThanOrEqualTo(30), reason: 'only the current page is built');
        expect(find.text('Showing 1–${n < 30 ? n : 30} of $n'), findsOneWidget);
        if (n > 30) {
          await tester.tap(find.byKey(const Key('gallery-next')));
          await tester.pump();
          expect(find.text('Showing 31–${n < 60 ? n : 60} of $n'), findsOneWidget);
          // The Host tile stays visible on every page.
          expect(find.byKey(const Key('host-tile')), findsOneWidget);
        }
        await _finish(tester, t.c);
      });
    }

    testWidgets('speaking is shown only from LiveKit media state', (tester) async {
      final t = await _pump(tester);
      expect(find.text('Speaking'), findsNothing);
      await tester.tap(find.byKey(const Key('connect-audio')));
      await tester.pump();
      t.audio.emit(const TalkingChanged({'user:p4'}));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 200));
      expect(find.text('1 speaking'), findsOneWidget);
      // Tile + panel row both mark User 4.
      expect(find.text('Speaking'), findsWidgets);
      expect(find.byType(SpeakingIndicator), findsWidgets);
      t.audio.emit(const TalkingChanged({}));
      await tester.pump();
      expect(find.text('1 speaking'), findsNothing);
      await _finish(tester, t.c);
    });

    testWidgets('individual mute and unmute from the panel, without dialogs', (tester) async {
      final t = await _pump(tester);
      await tester.tap(find.byKey(const Key('mute-u5')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));
      expect(t.repo.calls, contains('mute:u5'));
      expect(find.byType(AlertDialog), findsNothing);
      expect(find.text('Muted by host'), findsWidgets);
      await tester.tap(find.byKey(const Key('unmute-u5')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));
      expect(t.repo.calls, contains('unmute:u5'));
      await _finish(tester, t.c);
    });

    testWidgets('global mute does not touch the Host microphone', (tester) async {
      final t = await _pump(tester);
      await tester.tap(find.byKey(const Key('connect-audio')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));
      await tester.tap(find.byKey(const Key('mic-toggle')));
      await tester.pump();
      expect(t.c.read(hostControllerProvider).micOn, isTrue);

      await tester.tap(find.byKey(const Key('mute-all')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));
      expect(t.repo.calls, contains('mute-all'));
      expect(find.text('Everyone muted'), findsWidgets);
      expect(t.c.read(hostControllerProvider).micOn, isTrue, reason: 'Host mic unaffected');
      expect(t.audio.calls.where((c) => c == 'mic-off'), isEmpty);
      expect(find.text('Microphone on'), findsWidgets);

      await tester.tap(find.byKey(const Key('mute-all'))); // now "Unmute all"
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));
      expect(t.repo.calls, contains('unmute-all'));
      await _finish(tester, t.c);
    });

    testWidgets('End meeting asks for confirmation', (tester) async {
      final t = await _pump(tester);
      await tester.tap(find.byKey(const Key('end-meeting')));
      await tester.pumpAndSettle(
        const Duration(milliseconds: 100),
        EnginePhase.sendSemanticsUpdate,
        const Duration(seconds: 2),
      );
      expect(find.text('End the meeting?'), findsOneWidget);
      await tester.tap(find.widgetWithText(TextButton, 'Cancel'));
      await tester.pump(const Duration(milliseconds: 300));
      expect(t.repo.calls, isNot(contains('end')));
      await tester.tap(find.byKey(const Key('end-meeting')));
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(find.widgetWithText(FilledButton, 'End meeting').last);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(t.repo.calls, contains('end'));
      await _finish(tester, t.c);
    });

    for (final size in const [Size(1920, 1080), Size(1440, 900), Size(1366, 768), Size(1024, 768), Size(700, 800)]) {
      testWidgets('layout ${size.width.toInt()}×${size.height.toInt()} has no overflow', (tester) async {
        final t = await _pump(tester, count: 150, size: size);
        expect(tester.takeException(), isNull);
        final wide = size.width >= 960;
        expect(find.byKey(const Key('participant-panel')), wide ? findsOneWidget : findsNothing);
        expect(find.byKey(const Key('participant-grid')), findsOneWidget);
        if (!wide) {
          // Narrow: the panel replaces the gallery.
          await tester.tap(find.byKey(const Key('panel-toggle')));
          await tester.pump();
          expect(find.byKey(const Key('participant-panel')), findsOneWidget);
          expect(find.byKey(const Key('participant-grid')), findsNothing);
          expect(tester.takeException(), isNull);
        }
        await _finish(tester, t.c);
      });
    }
  });
}
