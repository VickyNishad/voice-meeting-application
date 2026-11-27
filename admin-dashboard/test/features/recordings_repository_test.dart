import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/core/auth/token_store.dart';
import 'package:voicemeeting_admin/features/recordings/recording_models.dart';
import 'package:voicemeeting_admin/features/recordings/recordings_repository.dart';

import '../support/fake_backend.dart';

void main() {
  RecordingsRepository repo(FakeBackend b) =>
      RecordingsRepository(fakeClient(b, MemoryTokenStore()), Uri.parse('http://api.test'));

  test('list sends filters to the server and maps every field', () async {
    final b = FakeBackend()
      ..on(
        'GET',
        '/api/v1/recordings',
        (_) => ok({
          ...page([
            {
              'id': 'r1',
              'meetingId': 'm1',
              'type': 'PTT',
              'status': 'COMPLETED',
              'userId': 'u1',
              'userDisplayName': 'Rahul Bose',
              'publicUserId': 'USR-100001',
              'pttSegmentId': 's1',
              'durationMs': 12000,
              'sizeBytes': 4096,
              'startedAt': '2026-11-09T10:00:00Z',
              'endedAt': '2026-11-09T10:00:12Z',
              'createdAt': '2026-11-09T10:00:00Z',
              'expiresAt': '2026-12-09T10:00:00Z',
              'participantCount': null,
              'code': 'PTT-USR100001-20261109-153000',
              'meetingCode': 'MTG-ADM100001-20261109-1525',
              'failureReason': null,
            },
          ]),
          'total': 41,
        }),
      );
    final p = await repo(b).list(
      const RecordingQuery(
        kind: RecordingKind.ptt,
        search: 'rahul',
        preset: DatePreset.last7,
        status: RecordingStatus.ready,
        sort: RecordingSort.longest,
        page: 3,
      ),
    );
    final q = b.calls('GET', '/api/v1/recordings').single.queryParameters;
    expect(q['type'], 'PTT');
    expect(q['q'], 'rahul');
    expect(q['status'], 'COMPLETED');
    expect(q['sort'], 'longest');
    expect('${q['page']}', '3');
    expect('${q['pageSize']}', '20');
    expect(q['from'], isA<String>());
    expect(q.containsKey('to'), isFalse);

    final r = p.items.single;
    expect(p.total, 41);
    expect(
      (r.kind, r.status, r.userDisplayName, r.publicUserId, r.pttSegmentId),
      (RecordingKind.ptt, RecordingStatus.ready, 'Rahul Bose', 'USR-100001', 's1'),
    );
    expect(r.duration, const Duration(seconds: 12));
    expect(r.participantCount, isNull);
    expect(
      (r.code, r.meetingCode, r.failureReason),
      ('PTT-USR100001-20261109-153000', 'MTG-ADM100001-20261109-1525', null),
    );
  });

  test('signed URLs are resolved against the API origin; download asks for an attachment', () async {
    final b = FakeBackend()
      ..on(
        'POST',
        '/api/v1/recordings/r1/download-url?download=true',
        (_) => ok({'url': '/api/v1/recordings/r1/content?exp=1&sig=ab', 'expiresAt': '2026-11-09T10:05:00Z'}),
      );
    final u = await repo(b).url('r1', download: true);
    expect(u.toString(), 'http://api.test/api/v1/recordings/r1/content?exp=1&sig=ab');
    expect(b.calls('POST', '/api/v1/recordings/r1/download-url?download=true'), hasLength(1));
  });

  test('delete sends the explicit confirmation', () async {
    final b = FakeBackend()..on('DELETE', '/api/v1/recordings/r1', (_) => ok(null));
    await repo(b).delete('r1');
    expect(b.calls('DELETE', '/api/v1/recordings/r1').single.data, {'confirm': true});
  });
}
