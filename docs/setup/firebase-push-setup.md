# Firebase push (FCM) — setup requirements and architecture

Status: **Pending configuration.** Nothing Firebase-related is implemented or committed yet.
Foreground auto-join (SSE + polling) and the Android foreground service work without Firebase.
FCM is only needed to react to a meeting start when the app's **process is not running**.

## 1. What you need to provide

Nothing below may be committed to the repository. Hand them over through a secure channel;
they are referenced by path / secret store only.

| # | Item | Where it comes from | Used by | Where it goes |
|---|---|---|---|---|
| 1 | **Firebase project** (with Cloud Messaging; *Firebase Cloud Messaging API (V1)* enabled in Google Cloud) | Firebase console | all | — |
| 2 | **Android app registration** with package name — today `com.example.voicemeeting_user` (`user-app/android/app/build.gradle.kts`). Choose the final application ID first: it cannot be changed later without re-registering. | Firebase console → Add app → Android | User App (Android) | `google-services.json` → `user-app/android/app/google-services.json` (git-ignored) |
| 3 | **iOS app registration** with bundle ID — today `com.example.voicemeetingUser` | Firebase console → Add app → iOS | User App (iOS) | `GoogleService-Info.plist` → `user-app/ios/Runner/` (git-ignored) |
| 4 | **APNs authentication key** (`.p8`) with its **Key ID** and your Apple **Team ID**, uploaded to Firebase (Project settings → Cloud Messaging → Apple app configuration) | Apple Developer account (paid) | FCM → APNs delivery | Firebase console only |
| 5 | **Backend service account** with role *Firebase Cloud Messaging API Admin* (`roles/firebasecloudmessaging.admin`), JSON key — or, preferably on Google Cloud, workload identity instead of a key file | Google Cloud console → IAM | Backend (sending) | Secret store; path in `FCM_CREDENTIALS_FILE` (or `GOOGLE_APPLICATION_CREDENTIALS`) + `FCM_PROJECT_ID`. Never in `.env.example` values, never committed. |

Web push is **not** needed (a closed browser cannot join anything).

## 2. Architecture (to implement after the items above exist)

1. **Device registration** — the existing (documented, not implemented) `POST /devices` and
   `DELETE /devices/{id}` (`api/openapi.yaml`) store the FCM token in `device_tokens`
   (already in the schema: admin_id + user_id + platform + token). The app registers after
   sign-in and on token refresh; tokens are revoked on logout and on User deactivation/deletion.
2. **Sending** — the meeting-start hook (the same one that publishes the SSE event) sends an FCM
   HTTP v1 message to the active device tokens of **that Admin's Users only** (tenant-scoped query).
   Android: data message, `priority: high`, short TTL (e.g. 60 s), collapse key per meeting.
   iOS: alert notification (APNs priority 10) — iOS does not run app code silently for this.
   Invalid/unregistered tokens are revoked on the FCM response.
3. **Receiving** — see §3. The SSE + `GET /meetings/current` reconciliation stays the source of
   truth; a push is only a wake-up hint.

## 3. What FCM can and cannot do (be precise)

| App state | Android | iOS |
|---|---|---|
| Foreground | Not needed (SSE). | Not needed (SSE). |
| Backgrounded, process alive (foreground service running) | Not needed: the app already detects the start and joins. | App is suspended while *waiting*; an alert notification is shown; the user taps it to open and join. |
| Swiped from recents | The foreground service is declared `stopWithTask="true"` and **stops by design** (the app code that listens lives in the swiped activity; see docs/platform/android-background.md). Nothing listens until the app is reopened — or, with FCM, the push behaves as in the next row. | Treated as terminated: alert notification only; user taps. |
| Process killed by the system (not force-stopped) | A high-priority FCM data message wakes the app's background handler. Android 12+ allows starting a foreground service from a high-priority FCM message. **Full silent auto-join from this state is not implemented yet**: the LiveKit connection and app logic run in the main Flutter isolate, which is not running; options are (a) a high-priority notification "Meeting started — tap to listen" (one tap), or (b) moving join + audio into the service isolate (large change). Decision needed. | Alert notification only. No silent launch, no background join. |
| **Force-stopped** (Settings → Force stop) | **Nothing runs and FCM messages are not delivered** until the user opens the app again. FCM cannot wake a force-stopped app. | n/a |
| Battery optimisation / Doze | High-priority FCM messages are delivered in Doze (subject to Android's high-priority quota and app standby buckets). OEM battery savers may still block delivery — verify on real devices. | n/a |

Nothing in this table is verified yet. Every row must be tested on real devices before it is
reported as supported (see `docs/testing/user-app-auto-join-manual-checklist.md`).
