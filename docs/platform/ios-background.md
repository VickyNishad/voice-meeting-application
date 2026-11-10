# iOS background behaviour (User App)

> **Status: Untested — requires Mac + iPhone.** Everything below comes from
> reading Apple's rules and the `livekit_client` 2.13.2 / `flutter_webrtc` 1.6.3
> source. None of it has run on a device. Treat every "works" as "should work,
> needs a device check".

## 1. What is configured

`ios/Runner/Info.plist`:

| Key | Value | Why |
|---|---|---|
| `NSMicrophoneUsageDescription` | "VoiceMeeting uses the microphone only while you hold the Push-to-Talk button during a meeting." | Required before any mic access. |
| `UIBackgroundModes` | `audio` only | Lets Host audio keep playing while the app is in the background **during** a meeting. |

These are **not** configured on purpose:

- `voip`: only allowed together with CallKit/PushKit (see §5).
- `remote-notification`: wait until FCM/APNs is implemented.
- `fetch` / `processing`: they don't help. iOS decides when these run (minutes to hours later, sometimes never), so they can't detect a meeting starting.

No change to `AppDelegate.swift` is needed.

## 2. Support matrix

| App state | Hears Host? | Detects meeting start? | Notes |
|---|---|---|---|
| Foreground, waiting | n/a | Yes (app is running) | Normal path. |
| Foreground, connected | Yes | n/a | Normal path. |
| **Backgrounded while CONNECTED** | Yes, with `audio` background mode *(Untested)* | n/a | WebRTC playout keeps the audio session active, so iOS keeps the app running. The mic is forced off (see §4). |
| Backgrounded while connected, but **Host not publishing / audio engine idle** | Unknown *(Untested)* | n/a | If no remote audio track is subscribed, the WebRTC engine may stop playout. LiveKit then deactivates the session, and iOS may suspend the app. Signalling then drops and the app reconnects or rejoins on resume. Needs a device check. |
| **Backgrounded while WAITING** (not connected) | n/a | **No** | No audio is playing, so iOS suspends the app within seconds. Its sockets and timers stop. Playing silence to stay alive breaks App Review Guideline 2.5.4 (background modes only for their intended purpose) and **must not be done**. |
| **App closed / swiped away** | n/a | **No** | iOS never silently relaunches a user-killed app. The only ways back in are (a) a visible push notification that the user taps (FCM/APNs pending) or (b) a CallKit incoming-call screen started by a PushKit VoIP push. The user must answer it, and it needs an Apple account and entitlements (see §5). |
| **Meeting ended while backgrounded** | Audio stops | n/a | Expected: the server ends the room, the LiveKit rooms disconnect, playout stops, LiveKit deactivates the session, and iOS suspends the app soon after. Dart code may not run until the app is resumed, so the "Meeting ended" UI appears when the user returns. *(Untested)* |
| Silent (Ring/Silent) switch on | Should still hear Host *(Untested)* | n/a | See §3: both categories LiveKit uses ignore the switch. |
| Screen locked while connected | Same as backgrounded while connected *(Untested)* | n/a | |

## 3. Audio session: how LiveKit configures it

Paths are under `%LOCALAPPDATA%\Pub\Cache\hosted\pub.dev\livekit_client-2.13.2\`.

- LiveKit owns the `AVAudioSession`. flutter_webrtc's own audio management is turned off when the LiveKit plugin loads (`lib/src/livekit.dart`, lines 35-36).
- The default mode is `AudioSessionManagementMode.automatic` (`lib/src/audio/audio_manager.dart:82`). In this mode the native `LKAudioEngineObserver` (`shared_swift/LiveKitPlugin.swift`, around lines 960-1220) configures and activates the session when the WebRTC audio engine starts. It deactivates the session when both playout and recording stop.
- In automatic mode the **category follows the engine state** (`selectCategoryByEngineState`, `effectiveConfigurationLocked`, `LiveKitPlugin.swift` ~1104-1121):
  - **Recording (PTT held):** `playAndRecord` with `allowBluetooth`, `allowBluetoothA2DP` and `allowAirPlay`. The mode is `videoChat` (speaker preferred, the default) or `voiceChat` (`lib/src/audio/audio_session_policy.dart:34-45`).
  - **Playout only (listening to Host):** `playback` with `mixWithOthers`, mode `spokenAudio`.
  - Until Dart pushes a policy, the session is never left on the default `soloAmbient` category, which the silent switch mutes. A built-in `playAndRecord` preset stands in (`defaultRecordingConfigurationLocked`, ~1124-1143).
- `playback` and `playAndRecord` are both categories that ignore the silent switch and keep playing in the background when `UIBackgroundModes: audio` is set. `soloAmbient`/`ambient` would be muted and stopped, and LiveKit does not use them here.
- The app's `stopTalking()` calls `unpublishAllTracks(stopOnUnpublish: true)` (`lib/features/meeting/voice_transport.dart`). Recording stops on PTT release, so the session goes back to `playback`. The orange mic indicator should then go away.

### Recommendation for Dart owners

**No change is needed for background playback.** The defaults should already
keep Host audio playing in the background and with the silent switch on. Check
this on a device first (§6).

Optional settings, only if the device test shows a problem. All are
`@experimental` in 2.13.2. Verified names:

1. **Audio glitch or Bluetooth route jump on every PTT press/release.** Switching between `playback` and `playAndRecord` makes Bluetooth headsets change profile (A2DP ↔ HFP). If that is unacceptable, pin one category for the whole meeting:
   ```dart
   await AudioManager.instance.setAudioSessionOptions(
     const AudioSessionOptions.communication(), // playAndRecord, videoChat, BT/A2DP/AirPlay
   );
   ```
   This switches LiveKit to `AudioSessionManagementMode.manual` and applies the config immediately (`audio_manager.dart:195`, `LiveKitPlugin.swift` `handleConfigureNativeAudio` ~340-395). In manual mode LiveKit **does not deactivate** the session when the meeting ends. The app must then call `AudioManager.instance.deactivateAudioSession()` on leave, and may call `setAudioSessionManagementMode(AudioSessionManagementMode.automatic)` to hand control back. Trade-off: the session keeps a record-capable category for the whole meeting (no recording happens while the track is unpublished).
2. **Earpiece instead of speaker:** `AudioManager.instance.setSpeakerOutputPreferred(false)` (also exposed as `Hardware.instance.setPreferSpeakerOutput`).
3. **Mute/unmute system sound.** This only applies if the app ever mutes instead of unpublishing: `AudioManager.instance.setMicrophoneMuteMode(MicrophoneMuteMode.inputMixer)`. The default `voiceProcessing` mode plays the platform mute sound (`audio_manager.dart:427-452`). The current unpublish-based PTT does not need this.
4. **Other apps' audio:** in playout-only mode `mixWithOthers` is set, so music from other apps keeps playing alongside the Host. To silence or duck it, use `AudioSessionOptions.mediaPlayback(apple: AppleAudioSessionConfiguration.media.copyWith(categoryOptions: ValueOrAbsent.value({AppleAudioCategoryOption.duckOthers})))`. This also requires manual mode (point 1) and is a product decision, not a requirement.

## 4. Microphone in the background

- The meeting page's `didChangeAppLifecycleState` calls `onBackground()` on any state other than `resumed`. This forces PTT off, so the app never records in the background.
- iOS also refuses to start recording from the background in most cases. The LiveKit plugin will not show the mic permission prompt unless the app is active (`LiveKitPlugin.swift` `handleEnsureMicrophoneAccess` ~547-600). The permission must be granted in the foreground (the app's `prepareMicrophone()` does this).

## 5. Required Apple setup for later push work (not done)

All of this needs a paid Apple Developer account and a Mac with Xcode.

**Visible push notification (FCM → APNs), the recommended path:**

1. In the Apple Developer portal, create an **APNs Auth Key (.p8)**. Note the Key ID and Team ID.
2. Upload the key to Firebase (Project settings → Cloud Messaging → Apple app configuration).
3. In Xcode, add the **Push Notifications** capability to Runner. This adds `aps-environment` to `Runner.entitlements`.
4. In Xcode, add the **Background Modes → Remote notifications** capability. This is when `remote-notification` gets added to `UIBackgroundModes`. Note that silent/data-only pushes are throttled and not delivered after a force-quit, so meeting start must use a **visible alert**.
5. Add `firebase_messaging` and ask for notification permission at runtime.
6. Tapping the notification opens the app, which then joins the meeting in the foreground.

**CallKit + PushKit (only if a ringing call screen is a product requirement):**

1. Create a VoIP Services certificate or use the APNs key with the `.voip` push topic.
2. Add `voip` to `UIBackgroundModes` and the Push Notifications capability.
3. Every VoIP push **must** report a CallKit incoming call immediately. iOS 13+ kills the app and may stop delivering VoIP pushes if it doesn't.
4. The user has to answer the call. On answer, use LiveKit's CallKit flow: `AudioSessionManagementMode.externalCallSystem` plus `AudioManager.instance.setEngineAvailability(...)` toggled in `provider(didActivate:)` / `didDeactivate` (`audio_manager.dart:209-237`).
5. App Review checks that VoIP pushes are only used for real calls. A "meeting started" broadcast to many Users may not count as a call and could be rejected. Product and legal should decide before building this.

## 6. Real-device test checklist (Mac + iPhone)

Record iOS version, device model, and headset type for each run.

- [ ] Fresh install: the mic permission prompt shows the new text and appears only on first PTT preparation.
- [ ] Join a meeting, press the Home button: Host audio keeps playing for 5+ minutes.
- [ ] Same with the screen locked.
- [ ] Silent switch ON, in foreground and background: Host audio is still audible.
- [ ] Hold PTT, then background the app: the mic stops (no orange/red indicator) and the Host stops receiving the User.
- [ ] After PTT release in the foreground: the orange mic indicator goes away (session back to `playback`).
- [ ] PTT press/release with AirPods or another Bluetooth headset: check for audible glitches or route changes (decides recommendation 1 in §3).
- [ ] Host stops publishing for over 1 minute while the User is backgrounded: does the app stay alive or get suspended, and does it recover on resume?
- [ ] Host ends the meeting while the User is backgrounded: audio stops, and the "Meeting ended" state shows on resume.
- [ ] Network switch (Wi-Fi ↔ cellular) while backgrounded and connected: reconnect behaviour.
- [ ] Incoming phone call while connected: the session is interrupted, and Host audio comes back after the call.
- [ ] Another music app playing while connected: confirm the mixing behaviour is acceptable.
- [ ] Background while WAITING for a meeting, then start the meeting: confirm the app does **not** notice until it is opened (expected limitation).
- [ ] Swipe-kill the app: confirm nothing happens when a meeting starts (expected until push is implemented).
- [ ] Xcode console: no `[LiveKit] ... failed to configure audio session` errors.
