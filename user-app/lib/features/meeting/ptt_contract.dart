// Shared contract of the User App's single Push-to-Talk screen (Lead-owned).
//
// Owners:
//   * meeting presence + auto-join  → meeting_presence.dart, meeting_controller.dart (Auto-join agent)
//   * audio + host speaking          → voice_transport.dart, host_speaking.dart (Audio agent)
//   * screen                         → meeting_pages.dart, ptt_style.dart (UI agent)
// Change this file only through the Lead so all owners stay in agreement.

import 'meeting_controller.dart';

/// What the single PTT screen shows. Derived (never stored) from the meeting
/// presence and the meeting connection, by [pttScreenPhase].
enum PttScreenPhase {
  /// Signed in, no live meeting for this User's Admin: "Waiting for Host...".
  waitingForHost,

  /// A live meeting exists and the app is joining / connecting media.
  connecting,

  /// Media connected: both LiveKit rooms (LISTEN + TALK) joined; Host audio
  /// plays as soon as the Host publishes. Only state where PTT is allowed.
  connected,

  /// LiveKit or the network is restoring a dropped connection (mic forced off).
  reconnecting,

  /// The server could not be reached; meeting state unknown (mic forced off).
  offline,
}

/// What the app currently knows about its Admin's meeting, independent of
/// whether it is connected to it.
sealed class MeetingPresence {
  const MeetingPresence();
}

/// Not yet known (startup) — show [PttScreenPhase.connecting]-style progress.
class PresenceUnknown extends MeetingPresence {
  const PresenceUnknown();
}

/// No live meeting for this User's Admin.
class PresenceNoMeeting extends MeetingPresence {
  const PresenceNoMeeting();
}

/// A live meeting exists. [recordingNotice] is the configured, informational
/// recording notice (shown on the screen; never a join gate).
class PresenceLive extends MeetingPresence {
  const PresenceLive(this.meetingId, {this.recordingNotice = ''});
  final String meetingId;
  final String recordingNotice;
}

/// The server cannot be reached (network or backend down). Retrying.
class PresenceOffline extends MeetingPresence {
  const PresenceOffline();
}

/// The screen phase for [presence] and [meeting]. Pure; unit-tested.
PttScreenPhase pttScreenPhase(MeetingPresence presence, MeetingState meeting) {
  switch (meeting.phase) {
    case MeetingPhase.connected:
      return PttScreenPhase.connected;
    case MeetingPhase.reconnecting:
      return PttScreenPhase.reconnecting;
    case MeetingPhase.joining:
      return PttScreenPhase.connecting;
    case MeetingPhase.idle:
    case MeetingPhase.disconnected:
    case MeetingPhase.ended:
      return switch (presence) {
        PresenceOffline() => PttScreenPhase.offline,
        PresenceLive() => PttScreenPhase.connecting, // auto-join is about to (re)join
        PresenceUnknown() => PttScreenPhase.connecting,
        PresenceNoMeeting() => PttScreenPhase.waitingForHost,
      };
  }
}

/// Whether the green Host-speaking border/waveform is shown: real Host audio
/// activity, only while connected, and hidden while this User holds PTT.
bool showHostSpeaking(MeetingState m) =>
    m.hostSpeaking && m.phase == MeetingPhase.connected && m.talk == TalkState.idle;

// ---------------------------------------------------------------------------
// Backend realtime contract (SSE), implemented by the Backend agent and
// consumed by the Auto-join agent. Events are HINTS: on any event (and on
// every (re)connect) the client re-reads GET /meetings/current, which stays
// the source of truth — so duplicate or missed events are harmless.
//
//   POST /api/v1/meetings/events/ticket            (User token)
//        → {ticket, expiresAt}   single-use, ~60 s, bound to the User session
//   GET  /api/v1/meetings/events?ticket=<ticket>   (no Authorization header:
//        browsers' EventSource cannot send one)
//        → text/event-stream for the caller's own Admin only:
//          event: meeting
//          id: <meetingId>:<status>
//          data: {"type":"meeting.started"|"meeting.ended","meetingId":"…","status":"LIVE"|"ENDED"}
//          ": ping" comment every ~25 s; stream closes if the session is revoked.
// ---------------------------------------------------------------------------
