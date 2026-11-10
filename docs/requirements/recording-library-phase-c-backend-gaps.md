# Recording Library — backend requirements (Phase C)

Recorded 2026-11-09 when the Phase B visual preview was approved; updated 2026-11-09 when Phase C
(recording API + dashboard integration) was approved and implemented.

## Status

| # | Requirement | Status |
|---|---|---|
| 1 | Participant count in Complete Meeting recording metadata | **Done** — `participantCount` = distinct Users who joined the meeting (COMPLETE only). |
| 2 | User name and User ID in Individual PTT recording metadata | **Done** — `userDisplayName`, `publicUserId` (PTT only). |
| 3 | Unique PTT segment ID | **Done** — `pttSegmentId` (= `ptt_events.id`, unique per PTT recording). |
| 4 | Server-side search, filtering and sorting | **Done** — `GET /recordings` adds `q` (meeting / recording / segment ID, User name, User ID; LIKE wildcards escaped), `status`, `sort=newest|oldest|longest|shortest`, besides `type`, `from`, `to`, `meetingId`, `userId`, paging. |
| 5 | Recording pipeline | **Open (Phase 7).** Nothing produces recordings yet, so the library shows its empty state in real use. Approach not final: `docs/architecture/05-recording-design-and-poc-plan.md`. |
| 6 | Four recording endpoints | **Done** — list, details, delete (`{"confirm": true}`, audited `recording.delete`, storage object removed after commit, retried on failure), download-url. |
| 7 | Time-limited playback/download authorization | **Done** — local: `download-url` returns a signed path (HMAC, key derived from `JWT_SIGNING_KEY`, lifetime `RECORDING_URL_TTL`, default 5 min) served by public `GET /recordings/{id}/content` with Range support. The recording is re-checked on every request (deleted / not ready / missing file → refused). **S3 (2026-11-10):** UAT/production use S3RecordingStorage with presigned GET URLs (same TTL); not yet verified against a real AWS bucket. |
| 8 | Strict per-tenant recording access | **Done** — Admin: own tenant only; Super Admin: platform; User: own PTT only (filters overridden); anything else → 404. Users can never delete. Integration tests: `tests/integration/recordings_api_test.go`. |

## Remaining related items

- Recording pipeline and its ADR (5); PTT audio isolation verified only at PoC scale (`docs/risks.md` T-4).
- Verify S3 storage against a real AWS bucket with an IAM role (7).
- Recorder availability (T-22), storage purge retry worker for failed object deletions (T-8),
  recording consent wording (L-1).
