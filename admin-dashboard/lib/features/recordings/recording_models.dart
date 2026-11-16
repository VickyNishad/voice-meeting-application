// Recording Library — data types (Phase B: UI only).
//
// Field names follow the documented API (api/openapi.yaml, schema `Recording`).
// Fields marked [needs backend] are NOT in that schema yet; the UI shows them
// only when present, so nothing is fabricated when the real API lacks them.

/// `RecordingType` in the API. The two kinds are never mixed in one list.
enum RecordingKind {
  complete('COMPLETE'),
  ptt('PTT');

  const RecordingKind(this.api);
  final String api;
}

/// Backend statuses (`PENDING`, `PROCESSING`, `COMPLETED`, `FAILED`).
enum RecordingStatus {
  pending('PENDING', 'Pending'),
  processing('PROCESSING', 'Processing'),
  ready('COMPLETED', 'Ready'),
  failed('FAILED', 'Failed');

  const RecordingStatus(this.api, this.label);
  final String api;
  final String label;

  static RecordingStatus? fromApi(String v) {
    for (final s in values) {
      if (s.api == v) return s;
    }
    return null;
  }

  /// Only finished recordings can be played or downloaded.
  bool get playable => this == ready;
}

class RecordingItem {
  const RecordingItem({
    required this.id,
    required this.kind,
    required this.meetingId,
    required this.status,
    required this.createdAt,
    this.userId,
    this.userDisplayName,
    this.publicUserId,
    this.pttSegmentId,
    this.durationMs,
    this.sizeBytes,
    this.startedAt,
    this.endedAt,
    this.participantCount,
    this.failureReason,
    this.code,
    this.meetingCode,
  });

  final String id;
  final RecordingKind kind;
  final String meetingId;
  final RecordingStatus status;
  final DateTime createdAt;

  /// PTT only.
  final String? userId;

  /// PTT only. [needs backend] — not in the `Recording` schema.
  final String? userDisplayName;

  /// PTT only. [needs backend] — not in the `Recording` schema.
  final String? publicUserId;

  /// PTT only (`ptt_event_id` in the database). [needs backend] — not exposed by the schema.
  final String? pttSegmentId;

  final int? durationMs;
  final int? sizeBytes;
  final DateTime? startedAt;
  final DateTime? endedAt;

  /// COMPLETE only. [needs backend] — not in the `Recording` schema.
  final int? participantCount;

  /// FAILED only: why the recording could not be produced (from the backend).
  final String? failureReason;

  /// Readable recording identifier from the backend, e.g. PTT-USR100001-20261116-143205.
  final String? code;

  /// Readable meeting identifier, e.g. MTG-ADM100001-20261116-1430.
  final String? meetingCode;

  Duration? get duration => durationMs == null ? null : Duration(milliseconds: durationMs!);

  /// Time the recording covers (falls back to creation time).
  DateTime get when => startedAt ?? createdAt;
}

enum DatePreset { all, today, last7, last30, custom }

enum RecordingSort {
  newest('Newest first'),
  oldest('Oldest first'),
  longest('Longest first'),
  shortest('Shortest first');

  const RecordingSort(this.label);
  final String label;
}

/// Filters for one tab. Sent to the data source; never applied to a full
/// local copy of the collection.
class RecordingQuery {
  const RecordingQuery({
    required this.kind,
    this.search = '',
    this.preset = DatePreset.all,
    this.from,
    this.to,
    this.status,
    this.sort = RecordingSort.newest,
    this.page = 1,
    this.pageSize = 20,
  });

  final RecordingKind kind;
  final String search;
  final DatePreset preset;

  /// Inclusive range for [DatePreset.custom].
  final DateTime? from;
  final DateTime? to;
  final RecordingStatus? status;
  final RecordingSort sort;
  final int page;
  final int pageSize;

  bool get filtered => search.isNotEmpty || preset != DatePreset.all || status != null;

  RecordingQuery copyWith({
    String? search,
    DatePreset? preset,
    DateTime? from,
    DateTime? to,
    RecordingStatus? status,
    bool clearStatus = false,
    RecordingSort? sort,
    int? page,
  }) => RecordingQuery(
    kind: kind,
    search: search ?? this.search,
    preset: preset ?? this.preset,
    from: from ?? this.from,
    to: to ?? this.to,
    status: clearStatus ? null : (status ?? this.status),
    sort: sort ?? this.sort,
    page: page ?? this.page,
    pageSize: pageSize,
  );

  /// Concrete date window for the request (null = unbounded).
  (DateTime?, DateTime?) range(DateTime now) {
    final today = DateTime(now.year, now.month, now.day);
    return switch (preset) {
      DatePreset.all => (null, null),
      DatePreset.today => (today, null),
      DatePreset.last7 => (today.subtract(const Duration(days: 6)), null),
      DatePreset.last30 => (today.subtract(const Duration(days: 29)), null),
      DatePreset.custom => (from, to == null ? null : DateTime(to!.year, to!.month, to!.day + 1)),
    };
  }
}

class RecordingPage {
  const RecordingPage({required this.items, required this.total, required this.page, required this.pageSize});
  final List<RecordingItem> items;
  final int total;
  final int page;
  final int pageSize;

  int get pageCount => total == 0 ? 1 : (total + pageSize - 1) ~/ pageSize;
}

/// Where recordings come from. Phase C implements this with the recordings
/// API (server-side filtering and paging); Phase B uses sample data only.
abstract interface class RecordingSource {
  Future<RecordingPage> list(RecordingQuery query);
}

String formatBytes(int? bytes) {
  if (bytes == null) return '—';
  const units = ['B', 'KB', 'MB', 'GB'];
  var v = bytes.toDouble();
  var i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return '${v.toStringAsFixed(i == 0 ? 0 : 1)} ${units[i]}';
}

String formatClock(Duration? d) {
  if (d == null) return '—';
  String two(int v) => v.toString().padLeft(2, '0');
  final h = d.inHours;
  return h > 0
      ? '$h:${two(d.inMinutes % 60)}:${two(d.inSeconds % 60)}'
      : '${two(d.inMinutes)}:${two(d.inSeconds % 60)}';
}
