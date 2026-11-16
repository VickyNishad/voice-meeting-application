import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/network/api_client.dart';
import '../../di/providers.dart';
import 'recording_models.dart';

/// Recording library API (`/api/v1/recordings…`). Filtering, search, sorting
/// and paging are server-side; visibility (own tenant, Super Admin platform)
/// is enforced by the backend.
class RecordingsRepository {
  RecordingsRepository(this._api, this._apiBase);

  final ApiClient _api;
  final Uri _apiBase;

  Future<RecordingPage> list(RecordingQuery q) {
    final (from, to) = q.range(DateTime.now());
    return _api.get(
      '/api/v1/recordings',
      (d) {
        final m = asMap(d);
        final raw = m['items'];
        return RecordingPage(
          items: raw is List ? raw.whereType<Map<String, dynamic>>().map(recordingFromJson).toList() : const [],
          total: (m['total'] as num?)?.toInt() ?? 0,
          page: (m['page'] as num?)?.toInt() ?? q.page,
          pageSize: (m['pageSize'] as num?)?.toInt() ?? q.pageSize,
        );
      },
      query: {
        'type': q.kind.api,
        'page': q.page,
        'pageSize': q.pageSize,
        'sort': q.sort.name,
        if (q.search.isNotEmpty) 'q': q.search,
        if (q.status != null) 'status': q.status!.api,
        if (from != null) 'from': from.toUtc().toIso8601String(),
        if (to != null) 'to': to.toUtc().toIso8601String(),
      },
    );
  }

  /// Short-lived signed URL (absolute) for playback, or for a file download.
  Future<Uri> url(String id, {bool download = false}) => _api.post(
    '/api/v1/recordings/$id/download-url${download ? '?download=true' : ''}',
    null,
    (d) => _apiBase.resolve(asMap(d)['url'] as String),
  );

  Future<void> delete(String id) => _api.delete('/api/v1/recordings/$id', {'confirm': true}, (_) {});
}

final recordingsRepositoryProvider = Provider<RecordingsRepository>(
  (ref) => RecordingsRepository(ref.watch(apiClientProvider), Uri.parse(ref.watch(appConfigProvider).apiBaseUrl)),
);

/// Maps an API `Recording`; fields absent from the response stay null and are
/// not shown.
RecordingItem recordingFromJson(Map<String, dynamic> j) {
  DateTime? t(String k) => j[k] == null ? null : DateTime.parse(j[k] as String).toLocal();
  int? i(String k) => (j[k] as num?)?.toInt();
  return RecordingItem(
    id: j['id'] as String,
    kind: j['type'] == 'PTT' ? RecordingKind.ptt : RecordingKind.complete,
    meetingId: j['meetingId'] as String,
    status: RecordingStatus.fromApi(j['status'] as String? ?? '') ?? RecordingStatus.pending,
    createdAt: t('createdAt') ?? DateTime.now(),
    userId: j['userId'] as String?,
    userDisplayName: j['userDisplayName'] as String?,
    publicUserId: j['publicUserId'] as String?,
    pttSegmentId: j['pttSegmentId'] as String?,
    durationMs: i('durationMs'),
    sizeBytes: i('sizeBytes'),
    startedAt: t('startedAt'),
    endedAt: t('endedAt'),
    participantCount: i('participantCount'),
    failureReason: j['failureReason'] as String?,
    code: j['code'] as String?,
    meetingCode: j['meetingCode'] as String?,
  );
}

/// Data source for one tab.
class ApiRecordingSource implements RecordingSource {
  ApiRecordingSource(this._repo);
  final RecordingsRepository _repo;

  @override
  Future<RecordingPage> list(RecordingQuery query) => _repo.list(query);
}
