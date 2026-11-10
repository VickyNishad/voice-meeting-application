import 'package:flutter/foundation.dart';
import 'package:flutter_foreground_task/flutter_foreground_task.dart';

import '../core/logging/log.dart';
import 'background_keeper.dart';

/// dart:io platforms: Android gets the foreground service; iOS and desktop get
/// the no-op (flutter_foreground_task's iOS mode is a 30 s/15 min background
/// fetch, which cannot keep a meeting connection alive — not used).
BackgroundKeeper createPlatformBackgroundKeeper() =>
    (!kIsWeb && defaultTargetPlatform == TargetPlatform.android) ? AndroidBackgroundKeeper() : const NoopBackgroundKeeper();

const int _serviceId = 4201;

/// Android: flutter_foreground_task v10 foreground service of type
/// mediaPlayback (declared in AndroidManifest.xml). The service only holds the
/// process; the Dart app logic (presence, auto-join, WebRTC playback) keeps
/// running in the main isolate.
class AndroidBackgroundKeeper implements BackgroundKeeper {
  bool _initialized = false;
  bool _askedNotificationPermission = false;

  @override
  bool get supported => true;

  void _init() {
    if (_initialized) return;
    _initialized = true;
    FlutterForegroundTask.init(
      androidNotificationOptions: AndroidNotificationOptions(
        channelId: 'voicemeeting_background',
        channelName: 'Background listening',
        channelDescription: 'Shown while VoiceMeeting keeps listening for your meeting in the background.',
        channelImportance: NotificationChannelImportance.LOW,
        priority: NotificationPriority.LOW,
        onlyAlertOnce: true,
      ),
      iosNotificationOptions: const IOSNotificationOptions(showNotification: false),
      foregroundTaskOptions: ForegroundTaskOptions(
        eventAction: ForegroundTaskEventAction.nothing(),
        // A restarted service would have no Dart app logic behind it (the main
        // isolate lives in the activity's engine) — never auto-start it.
        autoRunOnBoot: false,
        autoRunOnMyPackageReplaced: false,
        allowAutoRestart: false,
        // Keeps the CPU awake (partial wake lock) so the meeting-presence
        // connection keeps working with the screen off. Battery cost: see docs.
        allowWakeLock: true,
        allowWifiLock: false,
        // stopWithTask is declared in the manifest (android:stopWithTask), NOT
        // here: the plugin's option stops the service as soon as the activity
        // pauses, i.e. exactly when the app goes to the background.
      ),
    );
  }

  Future<void> _ensureNotificationPermission() async {
    if (_askedNotificationPermission) return;
    _askedNotificationPermission = true;
    try {
      final p = await FlutterForegroundTask.checkNotificationPermission();
      if (p == NotificationPermission.denied) {
        // Android 13+ runtime prompt (granted automatically below 13). If the
        // User refuses, the service still runs without a visible notification.
        final r = await FlutterForegroundTask.requestNotificationPermission();
        vmLog('background keeper: notification permission ${r.name}');
      }
    } catch (e) {
      vmLog('background keeper: notification permission check failed: $e');
    }
  }

  @override
  Future<bool> start(BackgroundStatus status) async {
    _init();
    await _ensureNotificationPermission();
    final text = backgroundNotificationText(status);
    if (await FlutterForegroundTask.isRunningService) {
      // E.g. Dart hot restart while the service survived: adopt it.
      await update(status);
      return true;
    }
    final r = await FlutterForegroundTask.startService(
      serviceId: _serviceId,
      serviceTypes: const [ForegroundServiceTypes.mediaPlayback],
      notificationTitle: text.title,
      notificationText: text.text,
      callback: backgroundKeeperTaskCallback,
    );
    if (r is ServiceRequestFailure) {
      // ForegroundServiceStartNotAllowedException when not in the foreground.
      vmLog('background keeper: start failed: ${r.error}');
      return false;
    }
    return true;
  }

  @override
  Future<void> update(BackgroundStatus status) async {
    final text = backgroundNotificationText(status);
    final r = await FlutterForegroundTask.updateService(notificationTitle: text.title, notificationText: text.text);
    if (r is ServiceRequestFailure) vmLog('background keeper: update failed: ${r.error}');
  }

  @override
  Future<void> stop() async {
    final r = await FlutterForegroundTask.stopService();
    if (r is ServiceRequestFailure) vmLog('background keeper: stop failed: ${r.error}');
  }

  @override
  Future<bool> isRunning() => FlutterForegroundTask.isRunningService;

  @override
  Future<bool> notificationsAllowed() async =>
      await FlutterForegroundTask.checkNotificationPermission() == NotificationPermission.granted;

  @override
  Future<bool> isIgnoringBatteryOptimizations() => FlutterForegroundTask.isIgnoringBatteryOptimizations;

  @override
  Future<bool> openBatteryOptimizationSettings() => FlutterForegroundTask.openIgnoreBatteryOptimizationSettings();
}

/// Entry point of the service's (separate) task isolate. Must be top-level.
@pragma('vm:entry-point')
void backgroundKeeperTaskCallback() {
  FlutterForegroundTask.setTaskHandler(_KeepAliveTaskHandler());
}

/// Minimal: the service only holds the process. If the system ever started
/// the service by itself (no app UI/isolate behind it), stop it rather than
/// show a notification that claims the app is listening.
class _KeepAliveTaskHandler extends TaskHandler {
  @override
  Future<void> onStart(DateTime timestamp, TaskStarter starter) async {
    if (starter == TaskStarter.system) await FlutterForegroundTask.stopService();
  }

  @override
  void onRepeatEvent(DateTime timestamp) {}

  @override
  Future<void> onDestroy(DateTime timestamp, bool isTimeout) async {}
}
