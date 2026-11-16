# ADR-0008: Automatic meeting recording (Phase 7 pipeline)

- Status: Accepted (implemented; verified end to end on DEV)
- Date: 2026-11-16
- Deciders: Product owner (recording starts automatically, no permission prompt)

## Decision

1. **Recording always starts with the meeting.**
   - There is no consent prompt, no record button and no setting per meeting.
   - The informational notice `RECORDING_CONSENT_NOTICE` is still shown to Users. The legal
     wording is still open: blocker L-1. UAT and PROD refuse to start while it is a placeholder.
   - `RECORDING_ENABLED` (default `true`) exists only for environments without ffmpeg.
2. **In-process recorder.** This is the PoC's leading approach (#2 implemented as #5,
   docs/architecture/05-recording-design-and-poc-plan.md); see the evidence in
   docs/poc/recording-results.md and e6-recording-failures-results.md.
   - The backend joins both rooms of every LIVE meeting as a hidden `recorder:<meetingId>`
     participant (subscribe only).
   - It captures every audio track as Opus packets, placed on the wall-clock timeline by RTP
     timestamp.
   - It is started and stopped by the same hooks as the in-room guard (meeting started, ended,
     rooms recreated). The reconciler repairs dropped connections every tick.
3. **PTT recording** (one per granted PTT segment; contains the Host plus that User only).
   - Produced about 2 s after the segment ends.
   - The User's audio is taken strictly from the server lease `[granted_at, ended_at]` (ADR-0005).
   - The Host's audio is padded by 300 ms on both sides.
   - No other User's track is ever an input, so isolation holds by construction.
4. **COMPLETE recording** (one per meeting): the Host and every User.
   - A PROCESSING row is created when the meeting starts.
   - The file is produced when the meeting ends.
5. **Files.**
   - Each source is written as an Ogg Opus timeline. Gaps are filled with 20 ms Opus silence
     frames so timing is exact.
   - The sources are mixed by **ffmpeg** (`amix`, no normalisation, limiter) into mono Opus 48 kb/s.
   - The result is stored through `RecordingStorage`: `D:\MeetingApplication\Recordings` in DEV,
     S3 in UAT/PROD.
   - Keys:
     - complete: `complete/<admin>/<meeting>/<recording>.ogg`
     - PTT: `ptt/<admin>/<meeting>/<user>/<recording>.ogg`
6. **Explicit failure status.** A recording that cannot be produced becomes FAILED with a
   user-facing `failureReason`, shown in the Recording Library. Causes:
   - no audio from the User;
   - the recorder was not yet connected;
   - mixing or storage failed;
   - a server restart during the meeting.

   PTT segments that ended before the recorder joined (no audio exists) are not recorded at all.
7. **Runtime image.** The backend image runs on Alpine with ffmpeg (was distroless), still as
   non-root UID 65532. With recording enabled, startup fails if ffmpeg is missing.

## Verification (2026-11-16)

`poc/recording-e2e`, run against the real backend image, LiveKit and a test database:
- the Host sends 440 Hz;
- User A presses PTT with 1170 Hz;
- User B presses PTT with 1630 Hz, overlapping A.

| File | Host 440 Hz | User A 1170 Hz | User B 1630 Hz |
|---|---|---|---|
| A's PTT recording (4.3 s) | 100 % | 67 % | **0 %** |
| B's PTT recording (4.3 s) | 100 % | **0 %** | 69 % |
| COMPLETE (19.6 s) | 93 % | present | present |

The files were written to the mounted recording folder and served through the signed playback URL.

## Known limits (not yet addressed)

- **Restart:** captured audio lives in the backend process. A restart during a meeting loses the
  audio before the restart, and that COMPLETE recording is marked FAILED ("interrupted").
  Persistent spooling is future work.
- **Single instance:** one backend instance per environment is assumed. Several instances would
  each record; a Redis lock per meeting would be needed.
- **Not measured with this code:** capacity (300 Users, many simultaneous speakers), long meetings
  (clock drift) and multiple concurrent meetings. E2/E8 cover the capture side only.
- **Real devices:** recording with the Flutter apps on real phones is not yet verified (blocker
  B-1). The DEV dashboard and web User App use the same server-side path.

## Update 2026-11-16: voice quality and Admin delete

- **Microphone (both apps).** Settings live in `voice_quality.dart` in each app.
  - Echo cancellation, noise suppression and automatic gain: on.
  - Platform *voice isolation*: **off** (it made voices sound robotic).
  - High-pass filter: on.
  - Opus 64 kb/s (was 48).
  - **DTX off**, which stops soft syllables and quiet voices from being cut.
  - RED (redundant audio): on.
- **Recordings.**
  - Each source passes a 70 Hz high-pass filter.
  - Sources are summed without normalisation.
  - The result is levelled with EBU R128 `loudnorm` to −16 LUFS, with a −1.5 dBTP peak ceiling.
  - Opus 64 kb/s in "audio" mode.
  - Test: a −58.8 LUFS input comes out at −16.0 LUFS. The end-to-end isolation checks are
    unchanged (0 % foreign audio).
- **Delete (Admin side only).**
  - Every row of the Recording Library has a delete button with confirmation; the details panel
    keeps its own.
  - The button is disabled while a recording is still processing.
  - The owning Admin and the Super Admin may delete; Users get 403.
  - Deleting removes the database entry and the audio file, and is audited.

## Update 2026-11-16: readable recording identifiers

Every recording has one readable identifier, used in the Recording Library, the stored file name
and the download file name (package `internal/recordingname`). Times use `RECORDING_TIME_ZONE`
(default `Asia/Kolkata`).

| | PTT recording | Complete recording |
|---|---|---|
| Code (API `code`, Recording Library) | `PTT-USR100001-20261116-143205` (User ID + time the User started talking) | `MTG-ADM100001-20261116-1430` (Admin ID + meeting start) |
| Meeting (API `meetingCode`) | `MTG-ADM100001-20261116-1430` | same |
| File on disk / S3 key | `ptt/ADM100001/2026-11-16/MTG-ADM100001-20261116-1430/USR100001_143205_ab12cd34.ogg` | `complete/ADM100001/2026-11-16/MTG-ADM100001-20261116-1430_ab12cd34.ogg` |
| Downloaded file | `PTT_USR100001_<Name>_2026-11-16_14-32-05.ogg` | `MEETING_MTG-ADM100001-20261116-1430.ogg` |

Notes:
- Stored file names contain public IDs only, never names, so renaming or anonymising a User never
  leaves personal data in file paths.
- The 8-character suffix keeps every key unique.
- Recordings made before this change keep their old ID-based paths. Their code and download name
  are still readable, because both are computed from the database.
