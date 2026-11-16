# Open blockers (as of 2026-11-14)

These are open and must not be reported as done until the stated evidence exists.

| # | Blocker | Current state | Needed to close |
|---|---|---|---|
| B-1 | **Real Android / iOS device testing** | Only automated tests, an Android emulator build and web runs. iOS has never been built (no Mac). Background and closed-app behaviour is unverified. | Run [docs/testing/user-app-auto-join-manual-checklist.md](../testing/user-app-auto-join-manual-checklist.md) on real Android phones (several vendors) and an iPhone (needs a Mac, Xcode, Apple Developer account). |
| B-2 | **Firebase setup and push notifications** | Not implemented. No Firebase project, `google-services.json`, `GoogleService-Info.plist`, APNs key or service account exists. Without it, nothing reacts to a meeting start while the app is closed. | Provide the items in [docs/setup/firebase-push-setup.md](../setup/firebase-push-setup.md) §1, then implement device registration and sending (§2). |
| B-3 | **Recording pipeline (Phase 7)** | **Implemented 2026-11-16** (ADR-0008): recording starts automatically with every meeting; per-PTT (Host + that User only) and COMPLETE recordings; verified end to end on DEV (isolation 0 % foreign audio). Remaining: crash-safe spooling, multi-instance lock, capacity/long-meeting measurements, real-device verification. | Measure capacity and long meetings; add spooling and a Redis lock before running several backend instances. |
| B-4 (L-1) | **Recording consent text and legal approval** | `RECORDING_CONSENT_NOTICE` is still the placeholder. UAT and PROD refuse to start until it is replaced (by design). | Legal review and approval of the wording, then set it in `.env.uat` / `.env.prod` (see docs/risks.md L-1). |
