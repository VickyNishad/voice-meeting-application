import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../core/logging/log.dart';
import '../features/auth/session_controller.dart';
import '../features/meeting/meeting_controller.dart';
import '../features/meeting/meeting_presence.dart';
import '../features/meeting/ptt_contract.dart';
import 'background_keeper_stub.dart' if (dart.library.io) 'background_keeper_android.dart' as platform;

/// What the ongoing background notification says. See
/// docs/platform/android-background.md.
enum BackgroundStatus { waitingForHost, inMeeting }

/// Title + text of the ongoing notification for a [BackgroundStatus].
class BackgroundNotificationText {
  const BackgroundNotificationText(this.title, this.text);
  final String title;
  final String text;

  @override
  bool operator ==(Object other) => other is BackgroundNotificationText && other.title == title && other.text == text;

  @override
  int get hashCode => Object.hash(title, text);

  @override
  String toString() => '$title — $text';
}

/// The status shown while signed in. Pure; unit-tested.
///
/// "In meeting" while the controller is joining/connected/reconnecting (the
/// app is attached to the LISTEN room and plays Host audio); otherwise the app
/// is waiting for the Host to start (or for the network to come back).
BackgroundStatus backgroundStatusFor(MeetingPresence presence, MeetingState meeting) =>
    meeting.inMeeting ? BackgroundStatus.inMeeting : BackgroundStatus.waitingForHost;

/// Notification copy for [status]. Pure; unit-tested.
BackgroundNotificationText backgroundNotificationText(BackgroundStatus status) => switch (status) {
  BackgroundStatus.waitingForHost => const BackgroundNotificationText('VoiceMeeting', 'Waiting for Host'),
  BackgroundStatus.inMeeting => const BackgroundNotificationText('VoiceMeeting', 'In meeting — listening'),
};

/// Keeps the app process alive while backgrounded (Android: a mediaPlayback
/// foreground service with an ongoing notification). The Dart app logic keeps
/// running in the main isolate; this only holds the process.
abstract class BackgroundKeeper {
  /// False on platforms where this is a no-op (web, iOS, desktop).
  bool get supported;

  /// Starts the keep-alive. Must be called while the app is in the foreground
  /// (Android 12+ forbids starting a foreground service from the background).
  /// Returns whether it is running afterwards.
  Future<bool> start(BackgroundStatus status);

  /// Updates the notification. No-op if not running.
  Future<void> update(BackgroundStatus status);

  /// Stops the keep-alive (sign-out).
  Future<void> stop();

  /// Whether the keep-alive is currently running (it can be stopped by the
  /// user or the system behind the app's back).
  Future<bool> isRunning();

  /// Android 13+: whether the ongoing notification may be shown. If not, the
  /// service still runs; the notification is only visible in the system's
  /// active-apps (Task Manager) list.
  Future<bool> notificationsAllowed();

  /// Whether the OS exempts the app from battery optimisation.
  Future<bool> isIgnoringBatteryOptimizations();

  /// Opens the system battery-optimisation settings so the User can exempt the
  /// app themselves. Never requested silently (Google Play policy restricts
  /// REQUEST_IGNORE_BATTERY_OPTIMIZATIONS). Returns false if not possible.
  Future<bool> openBatteryOptimizationSettings();
}

/// Web / iOS / desktop: nothing to keep alive (or not possible), do nothing.
class NoopBackgroundKeeper implements BackgroundKeeper {
  const NoopBackgroundKeeper();

  @override
  bool get supported => false;

  @override
  Future<bool> start(BackgroundStatus status) async => false;

  @override
  Future<void> update(BackgroundStatus status) async {}

  @override
  Future<void> stop() async {}

  @override
  Future<bool> isRunning() async => false;

  @override
  Future<bool> notificationsAllowed() async => false;

  @override
  Future<bool> isIgnoringBatteryOptimizations() async => true;

  @override
  Future<bool> openBatteryOptimizationSettings() async => false;
}

/// The platform implementation: Android -> flutter_foreground_task, anything
/// else -> [NoopBackgroundKeeper]. Never imports dart:io / the plugin on web.
BackgroundKeeper createPlatformBackgroundKeeper() => platform.createPlatformBackgroundKeeper();

/// Drives a [BackgroundKeeper] from the session and meeting state. All keeper
/// calls are serialised. Platform-free; unit-tested with a fake keeper.
class BackgroundKeeperCoordinator {
  BackgroundKeeperCoordinator(this.keeper, {required bool Function() isForeground}) : _isForeground = isForeground;

  final BackgroundKeeper keeper;
  final bool Function() _isForeground;

  bool _signedIn = false;
  BackgroundStatus _status = BackgroundStatus.waitingForHost;
  bool _running = false;
  BackgroundStatus? _shown;
  bool _recheck = false;
  Future<void> _queue = Future<void>.value();

  /// Completes when all scheduled keeper calls have finished (tests).
  Future<void> get idle => _queue;

  bool get running => _running;

  void setSignedIn(bool signedIn) {
    if (_signedIn == signedIn) return;
    _signedIn = signedIn;
    _schedule();
  }

  void setStatus(BackgroundStatus status) {
    if (_status == status) return;
    _status = status;
    _schedule();
  }

  /// The app came to the foreground: start if a previous start was not
  /// possible, and re-check that the service is still running.
  void onResumed() {
    _recheck = true;
    _schedule();
  }

  /// Provider disposed: stop the service.
  void dispose() {
    _signedIn = false;
    _schedule();
  }

  void _schedule() {
    _queue = _queue.then((_) => _sync()).catchError((Object e) => vmLog('background keeper: $e'));
  }

  Future<void> _sync() async {
    if (!_signedIn) {
      if (_running) {
        _running = false;
        _shown = null;
        await keeper.stop();
      }
      return;
    }
    if (_running && _recheck) {
      _recheck = false;
      if (!await keeper.isRunning()) {
        vmLog('background keeper: service no longer running, restarting');
        _running = false;
        _shown = null;
      }
    }
    if (!_running) {
      if (!_isForeground()) return; // retried on the next resume
      final status = _status;
      _running = await keeper.start(status);
      if (!_running) {
        vmLog('background keeper: start not possible now; will retry on resume');
        return;
      }
      _shown = status;
    }
    if (_shown != _status) {
      final status = _status;
      await keeper.update(status);
      _shown = status;
    }
  }
}

/// The platform keeper; override in tests.
final backgroundKeeperImplProvider = Provider<BackgroundKeeper>((ref) => createPlatformBackgroundKeeper());

/// Watch once at the app root (`ref.watch(backgroundKeeperProvider)`).
///
/// While signed in, keeps the app alive in the background (Android foreground
/// service, started only while the app is in the foreground; retried on the
/// next resume), with a low-importance ongoing notification "Waiting for Host"
/// / "In meeting — listening". Stops on sign-out. No-op on web/iOS/desktop.
final backgroundKeeperProvider = Provider<BackgroundKeeperCoordinator>((ref) {
  final keeper = ref.watch(backgroundKeeperImplProvider);
  final coordinator = BackgroundKeeperCoordinator(
    keeper,
    isForeground: () {
      final s = WidgetsBinding.instance.lifecycleState;
      return s == null || s == AppLifecycleState.resumed;
    },
  );
  if (!keeper.supported) return coordinator;

  ref.listen(sessionProvider, (_, s) => coordinator.setSignedIn(s.signedIn), fireImmediately: true);
  void status() =>
      coordinator.setStatus(backgroundStatusFor(ref.read(meetingPresenceProvider), ref.read(meetingControllerProvider)));
  ref.listen<MeetingPresence>(meetingPresenceProvider, (_, _) => status());
  ref.listen<MeetingState>(meetingControllerProvider, (_, _) => status(), fireImmediately: true);

  final lifecycle = AppLifecycleListener(
    onStateChange: (s) {
      if (s == AppLifecycleState.resumed) coordinator.onResumed();
    },
  );
  ref.onDispose(() {
    lifecycle.dispose();
    coordinator.dispose();
  });
  return coordinator;
});
