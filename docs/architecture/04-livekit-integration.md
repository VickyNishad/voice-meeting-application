# LiveKit integration (Phase 2 design)

Implementation: Phase 6. Items marked **[validate]** are hypotheses to be proven in the PoC before
production code depends on them.

## 1. Rooms

- One room per meeting, name = opaque generated value stored in `meetings.livekit_room_name`
  (unique). The name contains no tenant or personal data.
- Created explicitly by the backend via `RoomService.CreateRoom` at meeting start
  (`auto_create: false` in server config, so clients cannot create rooms).
- `max_participants` = 300 Users + 1 Host + reserved slots for the recorder/Egress participants
  **[validate: whether Egress/hidden participants count toward the limit]**. This is a backstop; the
  authoritative admission control is the backend (§4).
- Room deleted (`DeleteRoom`) at meeting end, which disconnects everyone.

### 1.1 Missing rooms of a LIVE meeting (decision 2026-11-08)

Rooms use `empty_timeout=600 s` / `departure_timeout=60 s`. The hidden guard keeps them occupied,
but when it leaves (backend restart/deploy, dropped connection) and no client is connected, LiveKit
closes the rooms (`IDLE_TIMEOUT`) while the meeting is still LIVE. Observed 2026-11-08: guard left
at restart → rooms closed 60 s later → guard rejoin failed "not found" and was never retried →
reconciler skipped missing rooms → meeting LIVE but unjoinable (joins returned 200, clients could
not connect).

The meeting **stays LIVE until the Host ends it**; missing rooms are recreated (`ensureRooms`):

- Called before every User join and Host token, by the reconciler for every LIVE meeting, and on
  the `room_finished` webhook. No 200 is returned unless both rooms exist; failure → `503
  SERVICE_UNAVAILABLE` (retryable), no session admitted, meeting stays LIVE.
- Fast path: one `ListRooms` check per room, no lock. Recovery: meeting row `FOR UPDATE` (the lock
  End takes), status and rooms re-checked, then `CreateRoom` with the same names and the meeting's
  stored capacity. End and recovery serialize; an ENDED meeting is never given rooms. Audited as
  `meeting.livekit_rooms_recreated`.
- Join admission reads the meeting `FOR SHARE`, so End cannot finish between a join's status check
  and its session insert (a session can no longer survive End).
- After recreation the TALK room is re-registered for PTT enforcement and the guard rejoins
  (`Hooks.RoomsRecreated`). The guard retries failed or dropped room connections on every reconcile
  tick.
- Recordings (Phase 7): no recorder/Egress integration exists yet, so nothing is lost today. The
  recorder must subscribe to `Hooks.RoomsRecreated`: a recreated room is a new LiveKit room (new
  SID); any Egress on the old room ended with it, so the gap must be recorded as a break, never as
  a complete recording.

## 2. Identities and tokens

> **Updated 2026-11-08 for ADR-0003 (split rooms) and ADR-0005 (server-enforced PTT).**

Tokens are minted only by the backend and scoped to one room. LiveKit itself refreshes the
client's token while connected (observed validity 10 min, independent of the join token's TTL),
and the refreshed token reflects **current** permissions — see §2.1.

| Participant | Room | Identity | Grants |
|---|---|---|---|
| Host (Admin) | LISTEN | `host:<admin_id>` | `canPublish` (sources=[microphone]), `canSubscribe=false` |
| Host (Admin) | TALK | `host:<admin_id>` | `canPublish=false`, `canSubscribe=true` |
| User | LISTEN | `user:<user_id>` | `canPublish=false`, `canSubscribe=true`, `canPublishData=false` |
| User | TALK | `user:<user_id>` | **`canPublish=false`** (always at join), `canPublishSources=[microphone]`, `canSubscribe=false`, `canPublishData=false` |
| Recorder / lease guard (server) | both | `recorder:<meeting_id>` | `hidden`, `recorder`, `canSubscribe=true`, `canPublish=false` |

User publish permission is **never** in a backend-minted token. It is granted per press with
`UpdateParticipant(canPublish=true, sources=[microphone])` and revoked with
`UpdateParticipant(canPublish=false)` ([ADR-0005](../adr/0005-server-enforced-ptt.md)).

The LiveKit API key/secret exist only in the backend's environment. Tokens are never logged and
never placed in links.

### 2.1 Refreshed-token replay (PoC P6/P7)

During a grant LiveKit sends the client a refreshed token containing `canPublish=true`, valid for
10 minutes. A modified client can keep it and reconnect later with publish permission (confirmed:
96 packets reached the Host). Required mitigations:

1. **In-room lease guard** — the hidden recorder in each TALK room calls
   `PTTService.EnforcePublishLease` on every `participant_connected` and `track_published`; a User
   without an open granted lease is revoked immediately (PoC P7: 0 packets in 5 replays).
2. **Webhook reconciliation** — on `participant_joined` in either room, the backend checks for an
   open `meeting_participants` session and an ACTIVE User; otherwise `RemoveParticipant`; in TALK,
   it also revokes publish unless a lease is open.
3. **Periodic reconciler** — `ListParticipants` per live meeting; any `canPublish=true` without a
   lease is revoked; unknown identities are removed.
4. **Recording** uses only audio inside `[granted_at, ended_at]` of a lease.

## 3. Audio routing — "Users hear the Host only"

> **Update (E9, 2026-11-07):** the single-room mechanism below was tested against modified clients
> and is **not server-enforced** (a modified publisher can open its own audio to other modified
> clients). The server-side `UpdateSubscriptions` alternative delivered no media. The split
> listen/talk room design passed every isolation check and is proposed in
> [ADR-0003](../adr/0003-audio-isolation-split-rooms.md). See
> [E9 results](../poc/e9-audio-routing-results.md). The text below is kept for history.

Mechanism (defence in layers):

1. **Publisher-side subscription permissions (SFU-enforced).** Each User's client publishes its
   microphone with track subscription permissions allowing only the Host and recorder identities
   (`setTrackSubscriptionPermissions(allParticipantsAllowed=false, [host, recorder])`). The SFU
   refuses subscriptions from anyone else.
2. **Subscriber side.** User clients connect with `autoSubscribe=false` and subscribe only to the
   Host's track.
3. **Server verification.** The recorder participant observes subscriptions; the backend can check
   participant/track state through `RoomService.ListParticipants` and remove a non-conforming
   client.

**Known limitation [validate]:** layer 1 is configured by the publishing client. A modified client
could open *its own* audio to other Users (it can never read anyone else's audio, because honest
publishers restrict their tracks). If PoC review judges this insufficient, fallback designs:

- **Per-User rooms:** each User in an isolated room with the Host's audio forwarded server-side
  into every room (strong isolation; 300 forwarders per meeting — cost to measure).
- **Server-side forwarding:** Users get `canSubscribe=false`; Host audio is delivered by a
  server participant (still requires a subscription path — to evaluate).

## 4. Admission (capacity 300)

```
POST /meetings/{id}/join (User)
  1. auth: ACTIVE User, tenant = meeting.admin_id, meeting LIVE         (PostgreSQL)
  2. Redis Lua (atomic):
       if SISMEMBER(slots, user) → reuse slot (reconnect)
       elif SCARD(slots) < 300    → SADD(slots, user)
       else                       → MEETING_FULL
  3. insert meeting_participants row (one open session per User enforced by DB)
  4. mint LISTEN + TALK tokens (TALK: canPublish=false — publish only via PTT lease, ADR-0005)
Slot release: participant_left webhook / leave endpoint / deactivation / meeting end.
Reconciler: periodically compares Redis slots with RoomService.ListParticipants and DB sessions.
```

A slot reserved but never connected expires (token TTL + grace) so failed joins do not leak
capacity.

## 5. Host microphone controls and PTT (server-enforced)

| Action | Server effect |
|---|---|
| PTT start / renew / stop | ADR-0005 protocol: lease row validated by DB trigger under row locks → `UpdateParticipant` grant; stop/expiry → revoke |
| Mute User | `meeting_user_mutes` row (trigger closes the User's open lease `HOST_MUTED`) → outbox revoke; `participant_mute_events`; audit. Future starts fail `PTT_MUTED`. |
| Unmute User | delete row; event; audit. **No permission is granted** — the User may press again. |
| Global mute | `meetings.global_mute=true` (trigger closes all open leases `GLOBAL_MUTED`) → outbox revokes; starts fail `PTT_GLOBAL_MUTED`; Host unaffected |
| Global unmute | flag false; no grants issued |
| Meeting end / deactivation / disconnect | triggers close leases (`MEETING_ENDED`, `ACCOUNT_DEACTIVATED`, `DISCONNECTED`) → outbox revoke (participant gone = treated as revoked) |

Because no User holds standing publish permission, mute no longer needs to revoke 300
permissions — only the currently open leases (≤ simultaneous speakers).
**[validate]** grant/revoke latency at 300 participants and 48 simultaneous presses (G-PTT-2).

## 6. Webhooks

`POST /api/v1/webhooks/livekit`, verified with the LiveKit webhook signature (API key/secret) and
body hash. Events used: `room_started`, `room_finished`, `participant_joined`,
`participant_left`, `track_published`, `track_unpublished`, `egress_started`, `egress_updated`,
`egress_ended`. Handlers are idempotent (events can be retried or reordered).

Track **mute/unmute is not delivered as a webhook**. PTT boundaries are the server-side lease times
(`granted_at`, `ended_at`; ADR-0005), not client events. `participant_joined` drives the reconciliation in §2.1.

## 7. Configuration

Local: `docker-compose.yml` (single-port UDP mux 57882, TCP 57881). Production (Phase 9): dedicated
host networking, UDP port range, TURN/TLS on 443 for restrictive networks, raised UDP buffer sizes
(`net.core.rmem_max`), webhook URL, and Redis shared with Egress.

## 8. Phase 6 implementation notes (ADR-0006)

- Implemented in `backend/internal/livekit` (RoomService adapter, token minting, webhook
  verification), `internal/service/meeting_service.go`, `internal/guard`, workers in `app.Run`.
- **Identities:** `user:<participantId>` (per session, never reused), `host:<adminId>`,
  `guard:<meetingId>`. Rooms: `m-<meetingId>-l` (LISTEN), `m-<meetingId>-t` (TALK).
- **Admission** uses a PostgreSQL advisory lock + open-session count instead of the Redis slot set
  in §4 (strong consistency; see ADR-0006 #3).
- **Webhooks** configured in `docker-compose.yml` → `http://backend:8080/api/v1/webhooks/livekit`.
- **Guard** joins both rooms hidden without media; fast revoke via the Redis lease index.
