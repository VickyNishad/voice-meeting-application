# Android: staying reachable in the background

Status: **implemented, build-verified, NOT yet verified on a real device.**
Nothing below marked "expected" has been observed on hardware yet.

## What we do

While a User is signed in, the app runs an Android **foreground service** (FGS)
of type `mediaPlayback` with a low-importance ongoing notification:

| App state                                   | Notification text                  |
|---------------------------------------------|------------------------------------|
| Signed in, not in a meeting (or offline)    | VoiceMeeting — Waiting for Host    |
| Joining / connected / reconnecting          | VoiceMeeting — In meeting — listening |
| Signed out                                  | (service stopped, no notification) |

- Plugin: `flutter_foreground_task` 10.0.0. Code: `lib/platform/background_keeper*.dart`;
  provider `backgroundKeeperProvider` (watched once at the app root).
- The service **only holds the process**. All app logic (presence/SSE, auto-join,
  WebRTC playback of the Host) keeps running in the normal Flutter main isolate.
  The plugin's TaskHandler isolate does nothing (it only stops the service if the
  system ever starts it on its own, see below).
- Service type `mediaPlayback` because, in the background, the User only
  *listens* to the Host. The microphone is never used in the background (the
  app forces it off when backgrounded), so the `microphone` type is **not**
  declared and `FOREGROUND_SERVICE_MICROPHONE` is not requested.
- The service is started **only while the app is in the foreground** (Android
  12+ forbids starting an FGS from the background). If it could not be started
  (signed in while backgrounded, or the OS refused), it is retried the next time
  the app comes to the foreground. On every resume we also check the service is
  still running and restart it if the user or the system stopped it.
- Tapping the notification opens the app.

Manifest (`android/app/src/main/AndroidManifest.xml`): `FOREGROUND_SERVICE`,
`FOREGROUND_SERVICE_MEDIA_PLAYBACK`, `POST_NOTIFICATIONS`, `WAKE_LOCK`, and the
plugin service with `android:foregroundServiceType="mediaPlayback"` and
`android:stopWithTask="true"`. The plugin's own manifest also merges in
`RECEIVE_BOOT_COMPLETED` and a boot receiver; we do not use auto-start on boot
(`autoRunOnBoot: false`), so that receiver does nothing for us.

Options we chose and why:

- `allowWakeLock: true` — partial CPU wake lock while the service runs, so the
  presence connection keeps working with the screen off. Costs battery for as
  long as the User is signed in. `allowWifiLock: false` (we accept slightly
  higher latency on Wi-Fi power save).
- `allowAutoRestart: false`, `autoRunOnBoot: false`, `autoRunOnMyPackageReplaced: false`
  — a service restarted by the system would have **no app logic behind it**
  (no activity → no main isolate → no presence, no audio), so it would show a
  notification claiming "Waiting for Host" while nothing is listening.
- `stopWithTask` set in the **manifest**, not in the plugin options: the
  plugin's `stopWithTask: true` option stops the service as soon as the
  activity pauses (i.e. exactly when the app is backgrounded), which would
  defeat the purpose.

### Notification permission (Android 13+)

`POST_NOTIFICATIONS` is requested via the plugin the first time the service is
started (once per app launch, only if not yet decided). If the User denies it:

- the service **still runs** and the app keeps working in the background
  (expected — verify);
- the ongoing notification is not shown in the shade; on Android 13+ the app
  still appears in the system "active apps" (FGS Task Manager) list;
- the User has no visible cue that the app is listening, and cannot tap the
  notification to return. `BackgroundKeeper.notificationsAllowed()` lets the UI
  show a hint (not wired yet).

### Battery optimisation

We do **not** request `REQUEST_IGNORE_BATTERY_OPTIMIZATIONS` and never show the
direct "allow?" system dialog: Google Play restricts that permission to apps
whose core function cannot work otherwise, and a mediaPlayback FGS already gets
most of what we need. `BackgroundKeeper.openBatteryOptimizationSettings()`
opens the system battery-optimisation list so the User can exempt the app
themselves (e.g. from a help screen on aggressive-OEM devices);
`isIgnoringBatteryOptimizations()` reports the current state. Neither is wired
into the UI yet.

## What is supported

| Scenario | What happens | Confidence |
|---|---|---|
| **App backgrounded** (Home, another app, screen off) | FGS keeps the process at foreground-service priority; the main isolate keeps running; meeting start is detected and Host audio plays. | Expected on stock Android; **to be verified on device**. |
| **Swiped from Recents** | Android destroys the Flutter activity, which destroys its Flutter engine (= our app logic). The process might survive because of the FGS, but nothing would be listening, so we declared `stopWithTask="true"`: the service and notification go away with the task. **The User no longer receives meeting starts or audio until they reopen the app.** | Stop-with-task is standard Android behaviour; to be verified. Some OEMs kill the whole process on swipe anyway. |
| **Process killed by the system** (low memory, OEM task killer) | The service dies with it. With `stopWithTask="true"` the plugin returns `START_NOT_STICKY` and we disabled its alarm-based auto-restart, so **it is not restarted**; if the system ever restarts it anyway, the TaskHandler stops it immediately. Nothing runs until the User reopens the app. A FGS process is rarely killed for memory on stock Android; OEM "battery savers" (Xiaomi, Huawei, Samsung "deep sleeping apps", ...) may kill it. | Plugin behaviour read from source; OEM behaviour varies. |
| **Activity destroyed while backgrounded** (e.g. developer option "Don't keep activities") | Same as swiped: the engine and app logic die. Not handled (would need an engine that outlives the activity — possible future work). | Known limitation. |
| **Force-stopped** (Settings → Force stop) | Nothing runs. Android also blocks alarms, jobs and **FCM delivery** to a force-stopped app until the User opens it again. Nothing any app can do. | Platform rule. |
| **Doze / App Standby** (screen off, stationary) | Apps with a running FGS are exempt from Doze's network restriction while the service runs, and our partial wake lock keeps the CPU running. | Expected; **verify with `adb shell dumpsys deviceidle force-idle`**. |
| **Battery optimisation on (default)** | Should not stop a running FGS on stock Android. On aggressive OEMs it may still be killed after some minutes — the User can exempt the app via the settings screen we can open. | OEM-dependent; verify. |
| **Android 15+ FGS timeouts** | Only apply to `dataSync`/`mediaProcessing`; `mediaPlayback` has no time limit. | Platform docs. |
| **Signed in while app is backgrounded** (e.g. session restored in background) | Service cannot start; started on the next resume. | Unit-tested logic. |

### What FCM would add later (pending Firebase configuration)

FCM is not configured. With it, the backend could send a high-priority data
message when the Host starts a meeting, which:

- reaches the app even when the process was killed or swiped away (but **not**
  when force-stopped);
- can show a "Meeting started — tap to join" notification, or wake the app
  briefly. Joining automatically and playing audio from a killed state would
  still require the User to open the app (or, at most, starting a mediaPlayback
  FGS from the high-priority message — allowed only within the FCM exemption
  window and subject to Play policy);
- would let us drop or shorten the always-on FGS (better battery), using FCM
  for "meeting started" and the FGS only while actually in a meeting.

## Real-device test checklist

Run each on at least one stock-ish device (Pixel / Android One, Android 14+) and
one aggressive-OEM device (Xiaomi / Samsung / Huawei), Android 13+ for the
permission case. Record device, Android version, result, and logcat
(`adb logcat | grep -i -E "ForegroundService|flutter"`).

1. **Backgrounded + meeting start**
   - Sign in, grant notifications, see "Waiting for Host" in the shade.
   - Press Home, turn the screen off, wait 5 min (also: 30 min).
   - Host starts the meeting and speaks.
   - Expect: notification changes to "In meeting — listening"; Host audio
     plays through speaker/headset; within the normal auto-join delay.
   - Repeat with `adb shell dumpsys deviceidle force-idle` (Doze) before the
     Host starts. Then `adb shell dumpsys deviceidle unforce`.
2. **Swiped from Recents**
   - Signed in, waiting. Swipe the app away.
   - Expect: notification disappears; Host starting a meeting does nothing on
     this device; reopening the app auto-joins.
   - Also while in a meeting: audio stops, notification disappears.
   - Note any OEM where the notification stays (stale) — report it.
3. **Battery optimisation on**
   - Default settings (app optimised). Background the app for 1 h with screen
     off, unplugged. Then Host starts a meeting.
   - Expect on stock Android: works. On OEMs: record whether the process was
     killed (`adb shell pidof com.example.voicemeeting_user`).
   - Exempt the app via the settings screen and repeat.
4. **Meeting ended while backgrounded**
   - In a meeting, background the app; Host ends the meeting.
   - Expect: audio stops; notification returns to "Waiting for Host"; service
     keeps running; a new meeting start is picked up again.
5. **Notification permission denied** (Android 13+)
   - Fresh install, deny the notification prompt.
   - Expect: no notification in the shade, app visible in the "active apps"
     list; scenario 1 still works. Record if it does not.
6. **Sign-out**
   - Sign out (foreground). Expect: notification disappears immediately.
7. **Session expiry in background**
   - Let the session expire / be revoked while backgrounded.
   - Expect: service stops (signed-out state), notification disappears.
8. **User stops the service** (Android 13+ active-apps "Stop", or Android 14+
   dismissing the notification)
   - "Stop" kills the app — reopening it must restart the service.
   - A dismissed notification: the service keeps running (Android 14+); record
     whether the notification comes back on the next status change.
