import '../auth/token_store.dart';

/// The signed-in User (GET /me, login responses).
class UserAccount {
  const UserAccount({required this.id, required this.publicUserId, required this.displayName, required this.status});

  factory UserAccount.fromJson(Map<String, dynamic> j) => UserAccount(
    id: j['id'] as String,
    publicUserId: j['publicUserId'] as String? ?? '',
    displayName: j['displayName'] as String? ?? '',
    status: j['status'] as String? ?? '',
  );

  final String id;
  final String publicUserId;
  final String displayName;
  final String status;
}

/// Login/refresh result.
class UserSession {
  const UserSession(this.tokens, this.user);

  factory UserSession.fromJson(Map<String, dynamic> j) =>
      UserSession(TokenPair.fromJson(j), UserAccount.fromJson(j['user'] as Map<String, dynamic>));

  final TokenPair tokens;
  final UserAccount user;
}

/// A meeting as seen by a User (GET /meetings/current).
class Meeting {
  const Meeting({
    required this.id,
    required this.status,
    required this.globalMute,
    required this.capacityMax,
    required this.capacityCurrent,
  });

  factory Meeting.fromJson(Map<String, dynamic> j) {
    final cap = j['capacity'] is Map<String, dynamic>
        ? j['capacity'] as Map<String, dynamic>
        : const <String, dynamic>{};
    return Meeting(
      id: j['id'] as String,
      status: j['status'] as String? ?? '',
      globalMute: j['globalMute'] as bool? ?? false,
      capacityMax: (cap['max'] as num?)?.toInt() ?? 0,
      capacityCurrent: (cap['current'] as num?)?.toInt() ?? 0,
    );
  }

  final String id;
  final String status;
  final bool globalMute;
  final int capacityMax;
  final int capacityCurrent;

  bool get live => status == 'LIVE';
}

/// GET /meetings/current for a User.
class CurrentMeeting {
  const CurrentMeeting(this.meeting, this.consentNotice, {this.mutedByHost = false});

  factory CurrentMeeting.fromJson(Map<String, dynamic> j) => CurrentMeeting(
    j['meeting'] is Map<String, dynamic> ? Meeting.fromJson(j['meeting'] as Map<String, dynamic>) : null,
    j['recordingConsentNotice'] as String? ?? '',
    mutedByHost: j['mutedByHost'] as bool? ?? false,
  );

  final Meeting? meeting;
  final String consentNotice;

  /// The Host has individually muted this User (informational; PTT start enforces it).
  final bool mutedByHost;
}

/// One LiveKit room connection.
class RoomConnection {
  const RoomConnection(this.url, this.token);

  factory RoomConnection.fromJson(Map<String, dynamic> j) => RoomConnection(j['url'] as String, j['token'] as String);

  final String url;
  final String token;
}

/// POST /meetings/{id}/join result: LISTEN (hear the Host) and TALK (PTT) rooms.
class MeetingConnection {
  const MeetingConnection({
    required this.meetingId,
    required this.participantId,
    required this.listen,
    required this.talk,
  });

  factory MeetingConnection.fromJson(Map<String, dynamic> j) => MeetingConnection(
    meetingId: j['meetingId'] as String,
    participantId: j['participantId'] as String? ?? '',
    listen: RoomConnection.fromJson(j['listen'] as Map<String, dynamic>),
    talk: RoomConnection.fromJson(j['talk'] as Map<String, dynamic>),
  );

  final String meetingId;
  final String participantId;
  final RoomConnection listen;
  final RoomConnection talk;
}

/// A server-granted PTT lease.
class PttLease {
  const PttLease({required this.clientSeq, required this.renewAfter, required this.leaseExpiresAt});

  factory PttLease.fromJson(Map<String, dynamic> j) => PttLease(
    clientSeq: (j['clientSeq'] as num).toInt(),
    renewAfter: Duration(milliseconds: (j['renewAfterMs'] as num?)?.toInt() ?? 3000),
    leaseExpiresAt: DateTime.parse(j['leaseExpiresAt'] as String),
  );

  final int clientSeq;
  final Duration renewAfter;
  final DateTime leaseExpiresAt;
}
