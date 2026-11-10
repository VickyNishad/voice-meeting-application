# E9 — Audio routing against modified clients: results

Date: 2026-11-07 · Code: `poc/audio-routing/` · Status: **complete for functional isolation; not a
capacity test.**

## Question

Can a User hear another User, or publish where it must not, when the client is modified? Which
LiveKit design guarantees "Users hear the Host only" **without trusting the Flutter client**?

## Method

- LiveKit server `v1.13.11` (local Docker, single node). Clients: Go bots on
  `server-sdk-go v2.19.0` / `pion/webrtc v4.2.23` — **not** the Flutter app.
- "Modified" bots ignore all app conventions: auto-subscribe on, call `SetSubscribed(true)` on
  every publication they see, never restrict their own track, attempt to publish wherever they
  are connected.
- Each publisher sends a distinct 60 s Opus tone (20 ms frames, ≈50 RTP packets/s).
- **Measurement:** RTP packets actually received by each bot from each publisher over 6 s.
  "Heard" = > 50 packets (> 1 s of audio). No inference from SDK state or error messages.
- Every scenario was run **3 times**; results were identical in pass/fail and within ±5 % in
  packet counts. Raw output of run 1 is reproduced below.

## Designs tested

| ID | Design |
|---|---|
| V1 | One room. Users publish with publisher-side subscription permissions restricted to the Host (original design). |
| V2 | One room. User tokens `canSubscribe=false`; server forces subscription to the Host track via `RoomService.UpdateSubscriptions`. |
| V3 | **Split rooms.** LISTEN room: only the Host may publish; Users `canPublish=false, canSubscribe=true`. TALK room: Users `canPublish=true (microphone only), canSubscribe=false`; Host `canSubscribe=true`; hidden recorder `canSubscribe=true`. |
| V4 | Server-enforced Host mute in the TALK room via `RoomService.UpdateParticipant`. |
| V5 | Source restriction `canPublishSources=[microphone]`. |

## Results (run 1; runs 2–3 identical)

| Scenario | Check | Result | Evidence (packets received) |
|---|---|---|---|
| V1 | Host hears honest User A | PASS | host←A 287 |
| V1 | Modified client cannot hear honest User A | PASS | evil←A 0 |
| V1 | Honest User A does not hear a modified client | PASS | A←evil 0 (only because A's app chose not to subscribe) |
| V1 | **Two modified clients cannot hear each other** | **FAIL** | **evil2←evil 275** — a modified publisher can open its own track |
| V2 | **Server can subscribe a `canSubscribe=false` User to the Host** | **FAIL** | **A←host 0**; API returned no error (silent no-op) |
| V2 | Host hears User A | PASS | host←A 349 |
| V2 | Modified client cannot hear User A | PASS | evil←A 0 |
| V3 | Users hear the Host (listen room) | PASS | A←host 798, B←host 798 |
| V3 | Host hears all Users simultaneously (talk room) | PASS | host←A 927, host←B 865, host←evil 798 |
| V3 | Hidden recorder receives every User track | PASS | rec←A 927, rec←B 865 |
| V3 | Modified client cannot hear Users (talk room) | PASS | evil←A 0, evil←B 0 |
| V3 | Honest Users never hear each other | PASS | A←B 0, B←A 0 |
| V3 | Modified client cannot publish into the listen room | PASS | publish refused (timeout); A←evil 0 |
| V3 | Two modified clients cannot reach each other | PASS | evil←evil 0 |
| V4 | Host received User A before mute | PASS | 148 |
| V4 | Server mute stops User A's audio at the Host | PASS | 0 packets in 4 s after mute; API latency 8 ms |
| V4 | Muted User cannot re-publish | PASS | publish refused |
| V4 | Server unmute restores publishing | PASS | 149 packets after unmute |
| V5 | Non-microphone source (screen-share audio) rejected | PASS | publish refused |

## Findings

1. **V1 is not server-enforced.** Isolation depends on each publisher's client setting its own
   subscription permissions. A modified client can make its audio available to other modified
   clients. Honest clients are protected (they neither leak nor subscribe), so the practical
   exposure is *colluding modified clients* — but the requirement "do not trust client-side
   subscription restrictions" is **not met**.
2. **V2 does not work:** with `canSubscribe=false` the server-side `UpdateSubscriptions` call is
   accepted but no media is delivered. There is no single-room configuration in which the server
   alone decides per-subscriber which tracks are receivable.
3. **V3 meets the requirement using server-issued grants only.** Users cannot subscribe in the
   room where Users speak, and cannot publish in the room where they listen. No client
   cooperation is required; modified clients gained nothing in any check.
4. **Server-enforced mute works** (V4): revoking `canPublish` stops media at the SFU within the
   observation window and blocks re-publishing; only the server can restore it.
5. **Source restriction works** (V5): `canPublishSources=[microphone]` prevents alternative audio
   sources.

## Limitations — what this does NOT show

- **No capacity evidence.** 1 Host + up to 3 Users per room. V3 doubles signalling connections per
  User (two rooms ⇒ two WebRTC sessions). CPU, memory and bandwidth at 300 Users are unmeasured
  (E2/E8).
- Single LiveKit node; multi-node/region behaviour untested.
- Refused publishes surfaced to the bot as a client-side timeout (10 s). The *security* property was
  verified by receivers getting 0 packets; the UX of refusal (fast error) must be designed in the
  app (the app should not attempt to publish without permission).
- Mute latency measured as API latency (8 ms) plus a 1 s settle window; precise media-stop latency
  at the Host was not measured with sub-second resolution.
- Flutter `livekit_client` behaviour with two simultaneous rooms on Android/iOS/Web is **not yet
  verified** (Phase 5/6). Browser limits on concurrent peer connections are not expected to bite at
  2 rooms but must be tested.
- Synthetic tones only; no network impairment.

## Conclusion

Audio isolation is **not** marked complete. V3 (split listen/talk rooms) is the only tested design
that is server-enforced; it is proposed in [ADR-0003](../adr/0003-audio-isolation-split-rooms.md)
pending approval and capacity measurement.

## Reproduce

```bash
docker compose up -d livekit redis
cd poc
# generate tones (see poc/README.md), then:
go run ./audio-routing --env-file ../.env            # all scenarios
go run ./audio-routing --env-file ../.env --only v3  # one scenario
```
