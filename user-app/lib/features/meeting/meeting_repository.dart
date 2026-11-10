import '../../core/errors/api_exception.dart';
import '../../core/models/models.dart';
import '../../core/network/api_client.dart';

/// Why a press ended, as reported to the backend.
enum StopReason { released, appBackgrounded }

/// Meeting and server-enforced PTT endpoints for Users.
class MeetingRepository {
  MeetingRepository(this._api);

  final ApiClient _api;

  Future<CurrentMeeting> current() => _api.get('/api/v1/meetings/current', (d) => CurrentMeeting.fromJson(asMap(d)));

  Future<MeetingConnection> join(String meetingId) =>
      _api.post('/api/v1/meetings/$meetingId/join', null, (d) => MeetingConnection.fromJson(asMap(d)));

  Future<void> leave(String meetingId) => _api.post('/api/v1/meetings/$meetingId/leave', null, ignore);

  /// A single-use ticket (~60 s) for opening the realtime meeting event stream
  /// (GET /meetings/events?ticket=…), which cannot carry an Authorization header.
  Future<String> eventsTicket() => _api.post('/api/v1/meetings/events/ticket', null, (d) {
    final ticket = asMap(d)['ticket'];
    if (ticket is String && ticket.isNotEmpty) return ticket;
    throw const ApiException(code: ApiException.invalidResponse, message: 'Unexpected response from server');
  });

  /// Asks the server for permission to talk. The server grants LiveKit publish
  /// permission for a short lease; the app never grants itself anything.
  Future<PttLease> pttStart(String meetingId, int clientSeq) =>
      _api.post('/api/v1/meetings/$meetingId/ptt/start', {'clientSeq': clientSeq}, (d) => PttLease.fromJson(asMap(d)));

  Future<PttLease> pttRenew(String meetingId, int clientSeq) =>
      _api.post('/api/v1/meetings/$meetingId/ptt/renew', {'clientSeq': clientSeq}, (d) => PttLease.fromJson(asMap(d)));

  Future<void> pttStop(String meetingId, int clientSeq, StopReason reason) => _api.post(
    '/api/v1/meetings/$meetingId/ptt/stop',
    {'clientSeq': clientSeq, 'reason': reason == StopReason.appBackgrounded ? 'APP_BACKGROUNDED' : 'RELEASED'},
    ignore,
  );
}
