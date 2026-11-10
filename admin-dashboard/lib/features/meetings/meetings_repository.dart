import '../../core/network/api_client.dart';

/// A meeting as returned to its Host (Admin).
class Meeting {
  const Meeting({
    required this.id,
    required this.status,
    required this.startedAt,
    required this.endedAt,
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
      startedAt: DateTime.parse(j['startedAt'] as String).toLocal(),
      endedAt: j['endedAt'] == null ? null : DateTime.parse(j['endedAt'] as String).toLocal(),
      globalMute: j['globalMute'] as bool? ?? false,
      capacityMax: (cap['max'] as num?)?.toInt() ?? 0,
      capacityCurrent: (cap['current'] as num?)?.toInt() ?? 0,
    );
  }

  final String id;
  final String status;
  final DateTime startedAt;
  final DateTime? endedAt;
  final bool globalMute;
  final int capacityMax;
  final int capacityCurrent;

  bool get live => status == 'LIVE';
}

/// A User connected to the meeting.
class Participant {
  const Participant({
    required this.participantId,
    required this.userId,
    required this.publicUserId,
    required this.displayName,
    required this.joinedAt,
    required this.muted,
  });

  factory Participant.fromJson(Map<String, dynamic> j) => Participant(
    participantId: j['participantId'] as String,
    userId: j['userId'] as String,
    publicUserId: j['publicUserId'] as String? ?? '',
    displayName: j['displayName'] as String? ?? '',
    joinedAt: DateTime.parse(j['joinedAt'] as String).toLocal(),
    muted: j['muted'] as bool? ?? false,
  );

  final String participantId;
  final String userId;
  final String publicUserId;
  final String displayName;
  final DateTime joinedAt;
  final bool muted;

  /// The User's LiveKit identity (one per meeting session).
  String get identity => 'user:$participantId';
}

class ParticipantList {
  const ParticipantList(this.items, this.globalMute, this.capacityMax);

  factory ParticipantList.fromJson(Map<String, dynamic> j) {
    final cap = j['capacity'] is Map<String, dynamic>
        ? j['capacity'] as Map<String, dynamic>
        : const <String, dynamic>{};
    final items = j['items'] is List ? j['items'] as List : const <Object?>[];
    return ParticipantList(
      items.whereType<Map<String, dynamic>>().map(Participant.fromJson).toList(),
      j['globalMute'] as bool? ?? false,
      (cap['max'] as num?)?.toInt() ?? 0,
    );
  }

  final List<Participant> items;
  final bool globalMute;
  final int capacityMax;
}

class RoomConnection {
  const RoomConnection(this.url, this.token);

  factory RoomConnection.fromJson(Map<String, dynamic> j) => RoomConnection(j['url'] as String, j['token'] as String);

  final String url;
  final String token;
}

/// Host connection: LISTEN (the Host speaks to everyone) and TALK (the Host
/// hears Users while the server lets them talk).
class HostConnection {
  const HostConnection(this.listen, this.talk);

  factory HostConnection.fromJson(Map<String, dynamic> j) => HostConnection(
    RoomConnection.fromJson(j['listen'] as Map<String, dynamic>),
    RoomConnection.fromJson(j['talk'] as Map<String, dynamic>),
  );

  final RoomConnection listen;
  final RoomConnection talk;
}

/// Meeting endpoints available to an Admin (Host).
class MeetingsRepository {
  MeetingsRepository(this._api);

  final ApiClient _api;

  /// The Admin's LIVE meeting, or null.
  Future<Meeting?> current() => _api.get('/api/v1/meetings/current', (d) {
    final m = asMap(d)['meeting'];
    return m is Map<String, dynamic> ? Meeting.fromJson(m) : null;
  });

  Future<List<Meeting>> recent({int pageSize = 10}) => _api.get('/api/v1/meetings', (d) {
    final items = asMap(d)['items'];
    return items is List ? items.whereType<Map<String, dynamic>>().map(Meeting.fromJson).toList() : <Meeting>[];
  }, query: {'page': 1, 'pageSize': pageSize});

  Future<Meeting> start() => _api.post('/api/v1/meetings', null, (d) => Meeting.fromJson(asMap(d)));

  Future<Meeting> end(String meetingId) =>
      _api.post('/api/v1/meetings/$meetingId/end', null, (d) => Meeting.fromJson(asMap(d)));

  Future<HostConnection> hostConnection(String meetingId) =>
      _api.post('/api/v1/meetings/$meetingId/host-token', null, (d) => HostConnection.fromJson(asMap(d)));

  Future<ParticipantList> participants(String meetingId) =>
      _api.get('/api/v1/meetings/$meetingId/participants', (d) => ParticipantList.fromJson(asMap(d)));

  Future<void> setUserMute(String meetingId, String userId, {required bool mute}) =>
      _api.post('/api/v1/meetings/$meetingId/participants/$userId/${mute ? 'mute' : 'unmute'}', null, ignore);

  Future<void> setGlobalMute(String meetingId, {required bool mute}) =>
      _api.post('/api/v1/meetings/$meetingId/${mute ? 'mute-all' : 'unmute-all'}', null, ignore);
}
