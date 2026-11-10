import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/features/meeting/meeting_controller.dart';
import 'package:voicemeeting_user/features/meeting/ptt_contract.dart';
import 'package:voicemeeting_user/platform/background_keeper.dart';

class FakeKeeper implements BackgroundKeeper {
  final calls = <String>[];
  bool allowStart = true;
  bool running = false;

  @override
  bool get supported => true;

  @override
  Future<bool> start(BackgroundStatus status) async {
    calls.add('start:${status.name}');
    running = allowStart;
    return allowStart;
  }

  @override
  Future<void> update(BackgroundStatus status) async => calls.add('update:${status.name}');

  @override
  Future<void> stop() async {
    calls.add('stop');
    running = false;
  }

  @override
  Future<bool> isRunning() async => running;

  @override
  Future<bool> notificationsAllowed() async => true;

  @override
  Future<bool> isIgnoringBatteryOptimizations() async => false;

  @override
  Future<bool> openBatteryOptimizationSettings() async => true;
}

void main() {
  group('status mapping', () {
    test('in meeting while joining / connected / reconnecting', () {
      for (final p in [MeetingPhase.joining, MeetingPhase.connected, MeetingPhase.reconnecting]) {
        expect(
          backgroundStatusFor(const PresenceLive('m1'), MeetingState(phase: p)),
          BackgroundStatus.inMeeting,
          reason: p.name,
        );
      }
    });

    test('waiting for Host otherwise, whatever the presence', () {
      const presences = <MeetingPresence>[
        PresenceUnknown(),
        PresenceNoMeeting(),
        PresenceLive('m1'),
        PresenceOffline(),
      ];
      for (final p in [MeetingPhase.idle, MeetingPhase.disconnected, MeetingPhase.ended]) {
        for (final pr in presences) {
          expect(backgroundStatusFor(pr, MeetingState(phase: p)), BackgroundStatus.waitingForHost);
        }
      }
    });

    test('notification copy', () {
      expect(
        backgroundNotificationText(BackgroundStatus.waitingForHost),
        const BackgroundNotificationText('VoiceMeeting', 'Waiting for Host'),
      );
      expect(
        backgroundNotificationText(BackgroundStatus.inMeeting),
        const BackgroundNotificationText('VoiceMeeting', 'In meeting — listening'),
      );
    });
  });

  group('no-op path', () {
    tearDown(() => debugDefaultTargetPlatformOverride = null);

    for (final tp in [TargetPlatform.iOS, TargetPlatform.windows, TargetPlatform.macOS, TargetPlatform.linux]) {
      test('${tp.name} gets the no-op keeper', () async {
        debugDefaultTargetPlatformOverride = tp;
        final k = createPlatformBackgroundKeeper();
        expect(k, isA<NoopBackgroundKeeper>());
        expect(k.supported, isFalse);
      });
    }

    test('no-op keeper does nothing and never claims to run', () async {
      const k = NoopBackgroundKeeper();
      expect(await k.start(BackgroundStatus.inMeeting), isFalse);
      await k.update(BackgroundStatus.waitingForHost);
      await k.stop();
      expect(await k.isRunning(), isFalse);
      expect(await k.openBatteryOptimizationSettings(), isFalse);
    });

    test('android gets the real keeper', () {
      debugDefaultTargetPlatformOverride = TargetPlatform.android;
      expect(createPlatformBackgroundKeeper().supported, isTrue);
    });
  });

  group('coordinator', () {
    late FakeKeeper keeper;
    late bool foreground;
    late BackgroundKeeperCoordinator c;

    setUp(() {
      keeper = FakeKeeper();
      foreground = true;
      c = BackgroundKeeperCoordinator(keeper, isForeground: () => foreground);
    });

    test('signed out: never starts', () async {
      c.setStatus(BackgroundStatus.inMeeting);
      c.onResumed();
      await c.idle;
      expect(keeper.calls, isEmpty);
    });

    test('sign-in starts, status changes update, sign-out stops', () async {
      c.setSignedIn(true);
      await c.idle;
      c.setStatus(BackgroundStatus.inMeeting);
      c.setStatus(BackgroundStatus.inMeeting);
      await c.idle;
      c.setStatus(BackgroundStatus.waitingForHost);
      await c.idle;
      c.setSignedIn(false);
      await c.idle;
      expect(keeper.calls, ['start:waitingForHost', 'update:inMeeting', 'update:waitingForHost', 'stop']);
      expect(c.running, isFalse);
    });

    test('signed in while backgrounded: starts on the next resume with the current status', () async {
      foreground = false;
      c.setSignedIn(true);
      c.setStatus(BackgroundStatus.inMeeting);
      await c.idle;
      expect(keeper.calls, isEmpty);
      foreground = true;
      c.onResumed();
      await c.idle;
      expect(keeper.calls, ['start:inMeeting']);
    });

    test('start refused by the OS: retried on resume', () async {
      keeper.allowStart = false;
      c.setSignedIn(true);
      await c.idle;
      keeper.allowStart = true;
      c.onResumed();
      await c.idle;
      expect(keeper.calls, ['start:waitingForHost', 'start:waitingForHost']);
      expect(c.running, isTrue);
    });

    test('service gone behind our back: restarted on resume', () async {
      c.setSignedIn(true);
      await c.idle;
      keeper.running = false;
      c.onResumed();
      await c.idle;
      expect(keeper.calls, ['start:waitingForHost', 'start:waitingForHost']);
    });

    test('status changes while start is pending are applied after it', () async {
      c.setSignedIn(true);
      c.setStatus(BackgroundStatus.inMeeting);
      await c.idle;
      // Both syncs were queued before the first ran; the first starts with the
      // latest status, so no extra update is needed.
      expect(keeper.calls, ['start:inMeeting']);
    });

    test('dispose stops a running service', () async {
      c.setSignedIn(true);
      await c.idle;
      c.dispose();
      await c.idle;
      expect(keeper.calls.last, 'stop');
    });
  });

  test('provider on an unsupported platform is inert (does not touch session/meeting)', () {
    final container = ProviderContainer(
      overrides: [backgroundKeeperImplProvider.overrideWithValue(const NoopBackgroundKeeper())],
    );
    addTearDown(container.dispose);
    final c = container.read(backgroundKeeperProvider);
    expect(c.keeper.supported, isFalse);
    expect(c.running, isFalse);
  });
}
