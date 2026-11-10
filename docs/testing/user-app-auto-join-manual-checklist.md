# User App: auto-join, background and PTT screen, real-device manual checklist

Status: **nothing in this checklist has been run yet.** Every row starts as **NOT RUN**.
Set a row to PASS only after you have watched the expected result happen on a real
device and saved the evidence. Use FAIL when something different happened, and write
down what you saw. Emulator results do not count as PASS for background, battery, network
or OEM rows; mark those "emulator only" in the Notes and leave the Result NOT RUN.

Automated coverage (for orientation only, it does not replace any row): `flutter analyze` and
`flutter test` in `user-app/` cover the controller, presence, Space-key and theme logic with
fakes. They never touch a real microphone, LiveKit server, OS lifecycle or battery manager.

Related docs (this checklist must agree with them):
- `docs/platform/android-background.md`: the foreground service (FGS) design and its limits.
- `docs/platform/ios-background.md`: iOS limits. Everything on iOS is **Untested** and needs a Mac + iPhone.
- `docs/setup/firebase-push-setup.md`: FCM is **not configured**. No row here may expect a push notification.
- `docs/setup/local-development.md`: ports, `adb reverse`, `LIVEKIT_NODE_IP`.

Known limitations, stated up front (these are not bugs if you observe them):
- **Android, swiped from Recents:** the service stops by design (`android:stopWithTask="true"`
  in the manifest). The app stops listening until the User opens it again. Both
  `android-background.md` and `firebase-push-setup.md` §3 say the same.
- **Android, process killed by the system, or force-stopped:** nothing runs. Nothing restarts it
  (`allowAutoRestart: false`, `START_NOT_STICKY`), and FCM is not configured.
- **Android, "Don't keep activities" / activity destroyed while backgrounded:** same as swiped.
- **iOS, backgrounded while waiting, or swiped away:** the app does not notice a meeting starting
  until it is opened again.
- **Android 13+ with notifications denied:** the service still runs (expected, to be verified),
  but no notification is shown.
- **The microphone is never used in the background.** Any lifecycle state other than `resumed`
  (including web window blur / hidden tab) forces PTT off.

---

## 0. Environment setup

Record these for every test session: date, tester, build date of the APK (or `flutter --version`
plus the command used to build it), device model, OS version, OEM skin, and network (Wi-Fi or
cellular). Use the Neon database from `.env` (no local Postgres, no Mailpit; mail goes through
Gmail SMTP).

### 0.1 Backend services (on the PC)

```bash
cd /d/VoiceMeeting
docker compose --profile app up -d          # redis (56380), livekit (57880 ws, 57881/tcp, 57882/udp), backend (58080)
docker compose ps                           # all running / healthy
curl http://localhost:58080/readyz          # backend readiness (DB + Redis)
# only for the recording rows (16, 17):
docker compose --profile recording up -d egress
```

- **Backend:** `http://localhost:58080`. Note that the Docker backend publishes its port on
  `127.0.0.1` only, so it is reachable from the PC, from the emulator (`10.0.2.2` or `adb reverse`)
  and from a USB phone via `adb reverse`, but **not** from a phone over Wi-Fi at the PC's LAN IP.
- **Admin Dashboard:** `http://localhost:58100`:
  `cd admin-dashboard && flutter run -d chrome --web-port 58100 --dart-define=API_BASE_URL=http://localhost:58080 --dart-define=APP_ENV=local`.
  **The Admin starts and ends meetings from the dashboard.** Its participant list is the
  evidence for the "no duplicate participant" rows.
- **User App on web (web rows only):** `http://localhost:58200`:
  `cd user-app && flutter run -d chrome --web-port 58200 --dart-define=API_BASE_URL=http://localhost:58080 --dart-define=APP_ENV=local`.
- **LiveKit logs:** `docker compose logs -f livekit` (evidence for the participant and publish rows).
- **Backend logs:** `docker compose logs -f backend`.
- **Redis CLI:** `docker compose exec redis redis-cli`.
- **LiveKit media from a device:** `LIVEKIT_NODE_IP` in `.env` must be the PC's LAN IP
  (then `docker compose up -d livekit`). Allow 58080, 57880, 57881/tcp and 57882/udp through
  Windows Firewall on the private network. Phone and PC on the same Wi-Fi.

### 0.2 Android APK: pick one setup per row

- **Existing debug APK:** `user-app/build/app/outputs/flutter-apk/app-debug.apk`.
  It was built with `API_BASE_URL=http://10.0.2.2:58080`, so **it works on the emulator only.**
  The LiveKit URL comes from the backend (`LIVEKIT_URL` in `.env`, today `ws://localhost:57880`),
  so even on the emulator you need `adb reverse tcp:57880 tcp:57880` for the meeting audio.
- **Setup U (real phone over USB, simplest):** use the `adb reverse` method from
  `docs/setup/local-development.md`:
  ```bash
  adb reverse tcp:58080 tcp:58080
  adb reverse tcp:57880 tcp:57880
  cd user-app
  flutter build apk --debug --dart-define=API_BASE_URL=http://localhost:58080 --dart-define=APP_ENV=local
  adb install -r build/app/outputs/flutter-apk/app-debug.apk
  ```
  **Do not use Setup U for rows 5, 6a, 6b, 11 or any "unplugged" step:** the USB tunnel keeps the
  API and signalling reachable when Wi-Fi or Airplane mode is switched, and it disappears when the
  cable is unplugged.
- **Setup L (real phone over Wi-Fi):** rebuild with the PC's LAN IP:
  ```bash
  cd user-app
  flutter build apk --debug --dart-define=API_BASE_URL=http://<PC-LAN-IP>:58080 --dart-define=APP_ENV=local
  adb install -r build/app/outputs/flutter-apk/app-debug.apk
  ```
  This also needs (a) the backend reachable on the LAN IP (the Docker backend binds 127.0.0.1, so
  run the backend natively listening on all interfaces at 58080, or use a local, uncommitted
  compose override), and (b) `LIVEKIT_URL=ws://<PC-LAN-IP>:57880` in `.env`, then restart the
  backend so it hands that URL to the app. Check from the phone's browser that
  `http://<PC-LAN-IP>:58080/readyz` answers before starting. If login fails with a cleartext
  error, record FAIL (setup) and stop.
- Package: `com.example.voicemeeting_user`.
- Logcat: `adb logcat | grep -i -E "ForegroundService|flutter|livekit|\[vm\]"` (the app logs
  PTT steps with the `[vm]` prefix, e.g. `press seq=…`, `granted by server`, `microphone published`).
- Process alive?: `adb shell pidof com.example.voicemeeting_user`.
- Service running?: `adb shell dumpsys activity services com.example.voicemeeting_user`.

### 0.3 Test accounts

- **Admin A** with **User A1**, and if possible **User A2** (a second device or the web app).
- **Admin B** with **User B1**, for tenant isolation.
- Every User signs in on the device once in the foreground. Grant the microphone permission
  when asked, and the notification permission (Android 13+) unless the row says otherwise.

### 0.4 Reference timings (from the code, for judging "within the expected delay")

| What | Value |
|---|---|
| Presence poll, SSE healthy | every 60 s (SSE is the primary signal; detection should take about 1–2 s) |
| Presence poll, SSE unavailable or failing | every 10 s |
| Poll error backoff | 2 s doubling, up to 30 s |
| PTT grant wait (client waits to see the LiveKit publish permission) | 3 s |
| Echo tail (Host activity ignored after own PTT release) | 800 ms |
| Host-speaking hold | 400 ms |
| Today's Recordings refresh | 60 s |

### 0.5 What the screen shows (for reading the results)

| Phase | Status chip | Button label |
|---|---|---|
| No live meeting | "Waiting for Host" | WAITING |
| Joining | "Connecting" | CONNECTING |
| Connected | "LIVE · Connected" | PUSH TO TALK (or MUTED) |
| Reconnecting | "LIVE · Reconnecting" | CONNECTING |
| Server unreachable | "Offline" | OFFLINE |

While PTT is held and **before** the server grant: "Turning on microphone…" and a small spinner
on the button, never TALKING. Only after the grant and the microphone is published: the wave ring,
the ripples and "● TALKING mm:ss" appear, and the status reads "You are talking".

---

## 1. Core auto-join scenarios

Legend: **Result** is one of PASS / FAIL / NOT RUN.

| # | Scenario | Steps | Expected result | Evidence to capture | Result | Notes |
|---|---|---|---|---|---|---|
| 1 | **App open, Admin starts meeting** | 1. User A1 signed in, app in the foreground, screen shows "Waiting for Host...". 2. Admin A clicks Start meeting in the dashboard. 3. The Host speaks. 4. Variant: the Host starts the meeting but does not publish audio for 30 s, then speaks. | The app joins with no tap. The chip goes Waiting for Host → Connecting → **"LIVE · Connected"**. "Connected" appears only after the LiveKit rooms are connected (never immediately on the Start click), and the Host is audible through speaker/headset as soon as the Host speaks. Detection takes about 1–2 s (SSE). The PTT button is disabled until "Connected". Variant 4: record whether "Connected" shows before any Host audio exists (the code sets Connected when both rooms are connected, not when the Host track is subscribed). | Screen recording showing the dashboard Start click and the phone together, with audio. Timestamps of the click, of "Connected" and of the first Host audio. LiveKit log line for A1's listen and talk identities joining. | NOT RUN | |
| 2 | **App backgrounded (Android FGS) + start** | 1. Signed in. The notification shade shows "VoiceMeeting — Waiting for Host". 2. Press Home, turn the screen off, wait 5 min (repeat with 30 min). 3. The Admin starts the meeting and speaks. 4. Repeat after `adb shell dumpsys deviceidle force-idle`, then `adb shell dumpsys deviceidle unforce`. | The notification changes to "VoiceMeeting — In meeting — listening". The Host is audible with the screen off. The mic stays off while in the background (no mic indicator, no talk track in LiveKit). This works under forced Doze. | Photo or video of the shade, a note that audio was heard, logcat, `pidof` before and after, `dumpsys activity services` output. | NOT RUN | Setup U is acceptable while the cable stays in; use Setup L for long screen-off runs. |
| 3a | **Swiped from Recents (Android)** | 1. Signed in, waiting. 2. Swipe the app away in Recents. 3. The Admin starts a meeting. 4. Reopen the app. 5. Repeat step 2 while already connected to a meeting. | **By design** the service and the notification disappear and nothing listens: the meeting start is **not** detected and there is no audio (expected "nothing runs"). On reopen the app auto-joins. If swiped during a meeting, the audio stops and the notification disappears. Record any OEM where the notification stays behind (stale) or the process keeps running. | Shade before and after the swipe, `pidof`, `dumpsys activity services`, a screen recording of the reopen and auto-join. | NOT RUN | |
| 3b | **Process killed by the system** | 1. Signed in, waiting, backgrounded. 2. Kill the process: wait for a real low-memory or OEM kill, or use an OEM task killer, or `adb shell am kill com.example.voicemeeting_user` (only works if the system considers it killable), or on a rooted/emulator device `adb shell kill <pid>`. 3. The Admin starts a meeting. 4. Reopen the app. | **Nothing runs** (expected): the service is **not** restarted, no notification, no audio, no detection. If the system restarts the service anyway, it must stop itself immediately: no stale "Waiting for Host" notification. On reopen the app restores the session and auto-joins. | `pidof` before and after, logcat around the kill, the shade, and the kill method used. | NOT RUN | |
| 3c | **Force-stopped** | 1. Settings → Apps → VoiceMeeting → Force stop. 2. The Admin starts a meeting. 3. Reopen the app. | **Nothing runs** (expected, platform rule): no notification, no detection, no audio. On reopen the app restores the session and auto-joins. | Screenshot of Force stop, `pidof` (empty), recording of the reopen. | NOT RUN | |
| 4 | **App reopened during an active meeting (no duplicate participant)** | 1. A1 connected to a live meeting. 2. Background the app and bring it back. 3. Swipe it away and reopen it (3a). 4. Kill it (3b) and reopen it. 5. After each path, look at the Admin dashboard participant list. | After every path A1 appears **exactly once** in the Admin dashboard participant list, and LiveKit shows at most one listen identity and at most one talk identity for A1. The old participant is replaced and does not linger as a second User (a stale entry may remain only until LiveKit's departure timeout, then must be gone). | Screenshot of the dashboard participant list after each path (with time). `docker compose logs livekit` lines for participant joined/left with identities. | NOT RUN | |
| 5 | **Network lost and restored** | Setup L only. 1. A1 connected. Hold PTT until TALKING shows. 2. Turn on Airplane mode (or Wi-Fi off) for about 20 s, still holding. 3. Release, restore the network. 4. Repeat with a 2-minute outage. | While offline the chip shows **"LIVE · Reconnecting"** (or "Offline" if the server stays unreachable) and **the mic is forced off** at once: TALKING and the wave ring disappear, the status says "Your microphone is off until the connection is back.". After restore it shows **"LIVE · Connected"** again and the Host is audible without any tap. The mic stays off until PTT is pressed again (holding through the outage does not resume talking). A1 is still one participant (see 4). | Screen recording showing Reconnecting → Connected, timestamps, LiveKit logs (A1's track unpublished at disconnect and not republished on reconnect), dashboard participant list. | NOT RUN | |
| 6a | **Battery optimisation on (stock Android)** | Setup L only. 1. Default settings (app "Optimised"). Check `adb shell dumpsys deviceidle whitelist`: the app must NOT be listed. 2. Unplug, screen off, background for 1 h. 3. The Admin starts a meeting. 4. Exempt the app manually in the battery settings and repeat. | Stock Android: the meeting start is detected and the Host is audible after 1 h. Exempt: the same. | `pidof` before and after (re-plug only after step 3), idle time, whether audio was heard, battery settings screenshot. | NOT RUN | |
| 6b | **Battery optimisation on (aggressive OEM: Xiaomi, Samsung, Huawei, ...)** | Same as 6a on an aggressive-OEM device, with the OEM battery saver at its default. Repeat after exempting the app (and after "Autostart" / "No restrictions" if the OEM offers it). | OEM-dependent. Record whether the process was killed and after how long. If it was killed, that is the known limitation (same as 3b), recorded as FAIL with the note "OEM kill, known limitation", never as PASS. | OEM skin version, `pidof`, time survived. | NOT RUN | Leave NOT RUN if no OEM device is available. |
| 7 | **iOS background audio (real iPhone)** | Run every item in `docs/platform/ios-background.md` §6, in particular: join, then Home → Host still audible 5+ min; screen locked; silent switch on; PTT held, then background → mic stops; backgrounded while WAITING, then start → **not** detected until opened (expected); swipe-kill → nothing happens (expected). | As written in ios-background.md §6. | Xcode console, screen recording, iOS version, device, headset used. | NOT RUN | **Untested — requires Mac + iPhone.** Do not mark PASS from Android or simulator results. |
| 8 | **Host speaking + User PTT at the same time** | 1. A1 connected. The Host speaks continuously, using speakers (not a headset) so that echo is possible. Confirm the green screen border and the "Host speaking" pill show. 2. A1 holds PTT and talks for about 5 s, then releases. 3. Repeat with the Host silent while A1 talks loudly near the Host's machine. | Step 1: border and pill appear within about 400 ms of the Host speaking. Step 2: from the moment PTT is pressed (already during "Turning on microphone…") the border and pill are **hidden**, and stay hidden while held. For about **800 ms after release** Host activity is still ignored (echo tail); after that, real Host speech lights the indicator again. Step 3: the indicator is **never lit by A1's own voice** coming back through the Host's microphone. The PTT button does not move when the pill appears or disappears. The Host hears A1 while PTT is held. | 60 fps screen recording with audio of the release moment (to measure the 800 ms tail), and a note of what the Host heard. | NOT RUN | |
| 9 | **Meeting ended while backgrounded** | 1. A1 connected, app backgrounded (Android). 2. The Admin ends the meeting in the dashboard. 3. Then the Admin starts a new meeting while A1 is still backgrounded. 4. Bring the app to the foreground. | Audio stops. The notification returns to "VoiceMeeting — Waiting for Host" and the service keeps running. The new meeting start is detected and auto-joined in the background (notification back to "In meeting — listening", Host audible). On resume the screen shows the current state, never a stale "Connected" for the ended meeting. (iOS: see row 7, Untested.) | Shade before and after, recording, logcat. | NOT RUN | |

---

## 2. Additional scenarios

| # | Scenario | Steps | Expected result | Evidence to capture | Result | Notes |
|---|---|---|---|---|---|---|
| 10a | **Web autoplay: first load after login** | 1. Open `http://localhost:58200` in a fresh tab and log in by typing the credentials (a user gesture). 2. The Admin starts a meeting. | The page has user activation, so audio starts automatically. No "Tap to enable audio" button appears and the Host is audible. | Screen recording with audio, browser name and version. | NOT RUN | |
| 10b | **Web autoplay: reload with a saved session (tap-to-enable fallback)** | 1. Signed in on web. 2. Reload the tab (F5) and **do not click or press keys** on the page. 3. The Admin starts a meeting. 4. Tap "Tap to enable audio". | Step 3: the app auto-joins ("Connected") but shows the **"Tap to enable audio"** button and no Host audio plays (browser autoplay policy). Step 4: one tap → the button disappears and the Host is audible. | Screen recording, console screenshot after the tap (no AudioContext "suspended" errors). | NOT RUN | Test in Chrome and in one other browser (Edge or Firefox). |
| 10c | **Web: Spacebar hold-to-talk** | Web (Chrome), connected, nothing focused (click once on empty background first). 1. Hold Space for 5 s, then release. 2. Hold Space for 10 s (key auto-repeat runs). 3. Tap Space briefly once, then tap it again. 4. Click into a browser-native field (address bar) and press Space. 5. Click a control in the app (theme picker, Log Out hover not click, recordings card play/collapse button) so it has focus, then hold Space. 6. With the Host muting A1 (or global mute), hold Space. 7. While "Waiting for Host" or "Reconnecting", hold Space. | 1–2: exactly **one** PTT press per hold: one `press seq=` line in the console/backend log per hold, regardless of key repeat; TALKING appears only after the grant; release of Space stops talking at once. 3: a tap is a short press + release, never a toggle: the mic is off after each tap, and the second tap does not "turn off" anything left on. 4: nothing happens in the app. 5: Space is **ignored** for PTT while an app control has focus (it may activate that control instead); record what the focused control did. 6–7: Space does nothing (button disabled), and the mic never opens. | Screen recording with the console open (`[vm]` lines), backend log of `/ptt/start` calls (count per hold), LiveKit log of track published/unpublished. | NOT RUN | Note in Notes if Space stays ignored after using a control until the user clicks elsewhere (focus stays on the control). |
| 10d | **Web: tab switch / window blur while holding Space** | 1. Web, connected, hold Space until TALKING shows. 2. While still holding, press Ctrl+Tab (or Alt+Tab to another window). 3. Release Space in the other tab/window. 4. Return to the app tab. 5. Repeat, but release Space only after returning. 6. Repeat with the mouse: hold the PTT button, drag the pointer outside the browser window, release. | Step 2: the mic turns off **immediately** on tab switch / blur (TALKING and wave ring gone, LiveKit shows A1's track unpublished), even though Space is still physically held. Steps 4–5: on return the mic is still off; releasing Space later does not start or toggle anything; a new hold works normally. Step 6: the mic turns off when the pointer is released or cancelled; it never stays on. | Screen recording (both tabs), LiveKit log timestamps, `[vm] let go: appBackgrounded` in the console. | NOT RUN | |
| 11 | **Offline app restart keeps the session** | Setup L only. 1. Signed in. 2. Airplane mode on. 3. Swipe the app away and open it again (still offline). 4. Network back on. 5. The Admin starts a meeting. | Step 3: the app does **not** show the login screen. It stays signed in and shows "Offline" (Offline — retrying), retrying with backoff (2 s up to 30 s). Step 4: it recovers to "Waiting for Host" without any user action. Step 5: it auto-joins. | Screen recording of steps 3–5, logcat. | NOT RUN | Also run on web: stop the backend (`docker compose stop backend`), reload, start it again. |
| 12 | **Tenant isolation** | 1. User B1 (of Admin B) is signed in on a device, in the foreground, and in a second run backgrounded. 2. Admin A starts a meeting. 3. Then Admin B starts a meeting. | Step 2: B1 stays on "Waiting for Host...". It does not join, there is no audio, and B1 does not appear in Admin A's participant list or LiveKit room. Step 3: B1 joins **only** Admin B's meeting. | Both Admins' dashboard participant lists, LiveKit logs with room names and identities, B1's screen. | NOT RUN | |
| 13 | **SSE fallback (stop Redis → poll)** | 1. A1 signed in, waiting, foreground. 2. `docker compose stop redis`. 3. Wait about 30 s so the SSE stream fails and the app switches to the 10 s poll. 4. The Admin starts a meeting. 5. `docker compose start redis`, wait 30 s, end and start a new meeting. | Step 4: the meeting start is **still detected within about 10 s** (poll), and the app auto-joins. If the backend itself refuses meeting start or join without Redis, record that as a finding (FAIL with a note) rather than an app bug. Step 5: SSE resumes and detection is back to about 1–2 s. | Timestamps of start and join, backend logs (SSE errors), browser network tab (web) or logcat. | NOT RUN | PTT leases also depend on Redis: do not test PTT in step 4. |
| 14 | **PTT never publishes without a grant** | 1. A1 connected. Watch `docker compose logs -f livekit` and `docker compose logs -f backend`. 2. Press and hold PTT, then release. 3. The Admin mutes A1, then A1 holds PTT. 4. The Admin uses global mute, then A1 holds PTT. 5. A1 holds PTT while the network is cut (row 5). 6. Hold PTT and release within ~100 ms (a quick tap). | Step 2: for A1's talk identity the LiveKit log shows the permission (canPublish) update **before** any `track published`; the button shows the spinner and "Turning on microphone…" until then, and TALKING only after. Steps 3–4: **no** `track published` for A1; the app shows "The host has muted you" / "The host has muted everyone" and the button is disabled. Step 5: no publish. Step 6: no audio track stays published after release. In no log is there a published audio track for A1 without a preceding grant, and the OS mic indicator (Android green dot) is never on while not holding. | LiveKit and backend log excerpts with timestamps for every step, screenshot of the mic indicator. | NOT RUN | |
| 15 | **Notification permission denied (Android 13+)** | 1. Fresh install (`adb uninstall com.example.voicemeeting_user`, then install). 2. Sign in and **deny** the notification prompt. 3. Run row 2 (background + start). | No notification in the shade. The app is listed in the system "active apps" (FGS Task Manager) list. The service is still running (`dumpsys`). Row 2 still works: the meeting is detected and the Host is audible. | Screenshot of the empty shade and of the active-apps list, `dumpsys` output, note on whether audio was heard. | NOT RUN | android-background.md: "expected — verify". |
| 16 | **Today's Recordings shows only own recordings** | 1. Egress profile up, recording enabled. A1 and A2 each make several PTT recordings today in Admin A's meeting; Admin B's user B1 makes one in Admin B's meeting. 2. Open the Today's Recordings card on A1. 3. Same on A2. 4. If a recording from yesterday exists for A1, confirm it is absent. 5. Make a new recording on A1 and wait. | A1 sees **only A1's** recordings from today (since local midnight), newest first. Never A2's, the Host's, or B1's. The count matches A1's recordings for today in the Admin dashboard. The card has **no** checkbox, rename or delete actions. Completed items play; pending/processing ones show their status and do not play. A new recording appears within about 60 s. | Screenshots of A1's card, A2's card and the dashboard recordings list, with times. | NOT RUN | |
| 17 | **Recording playback stops when PTT is pressed** | 1. A1 connected, a completed recording in the card. 2. Play it. 3. While it plays, press and hold PTT (touch; on web also Space). 4. While holding, try to press play. 5. Also: play a recording, then background the app; play, then collapse the card; play, then Log Out. | Step 3: playback stops **at the moment of the press** (before the grant), so the recording is never sent into the meeting through the mic. Step 4: play does nothing while PTT is held. Step 5: playback stops in each case. | Screen recording with audio; the Host notes whether any recording audio was heard. | NOT RUN | |
| 18 | **All 8 themes: visual check (Android and web)** | On an Android phone and on web (desktop width and a narrow window ≤ 560 px), open the theme picker and select, one by one: Original Obsidian, Obsidian Cyan, Midnight Gold, Abyssal Violet, Daylight Porcelain, Alabaster Sage, Lavender Crystal, Warm Coral Paper. For each, view: the login screen, "Waiting for Host...", Connected, TALKING (wave ring), Host speaking (border + pill), the Today's Recordings card (expanded and collapsed), an error message, "Tap to enable audio" (web). On web also hover the PTT button. | The whole screen switches at once, with no hard-coded leftover colours (e.g. dark text on a dark background in light themes or vice versa). All text is readable. The status bar icons are light on dark themes and dark on light themes (Android). The Host-speaking green stays distinguishable from the accent. Hover glow on web appears only when the button is enabled and not pressed; no hover effect on touch devices. | One screenshot per theme per state (Android and web). | NOT RUN | |
| 19 | **Theme persists across restart** | 1. Select a non-default theme (e.g. Daylight Porcelain). 2. Android: swipe the app away and reopen it; also reboot the phone and reopen. 3. Web: reload the tab; close and reopen the browser. 4. Log out and in again. 5. Select Original Obsidian and restart. | The chosen theme is applied from the first frame after every restart (no flash of the default theme) and survives logout/login. Step 5: the default comes back. Persistence is per device/browser (shared preferences key `vm.themeId`), not per account. | Screen recording of the cold start, screenshot after each restart. | NOT RUN | |

---

## 3. Scenarios that can only be verified on real devices

Rows 2, 3a, 3b, 3c, 4 (swipe/kill paths), 5, 6a, 6b, 9, 11 (Android), 15: Android OS lifecycle,
FGS, Doze, OEM battery managers, airplane mode. Row 7: **Untested — requires Mac + iPhone.**
Rows 1, 8, 14, 17: real microphone, speaker echo and LiveKit media. Rows 10a–10d: real browser
autoplay and focus/blur behaviour (Chrome plus one other browser). Rows 18–19: visual and
persistence checks on a real phone and browser.

---

## 4. Sign-off

| Platform | Device / OS | Tester | Date | Rows PASS | Rows FAIL | Rows NOT RUN |
|---|---|---|---|---|---|---|
| Android (stock) | | | | | | |
| Android (aggressive OEM) | | | | | | |
| iOS | — | — | — | — | — | all (Untested — requires Mac + iPhone) |
| Web (Chrome) | | | | | | |
| Web (Edge or Firefox) | | | | | | |

Do not report background auto-join, Spacebar PTT, or any theme as "verified" for a platform or
state that is not PASS here.
