import 'dart:async';
import 'dart:convert';

import 'package:dio/dio.dart';

import 'meeting_events_client.dart';

/// Android / iOS / desktop: the event stream over dio (ResponseType.stream).
///
/// The server sends ": ping" about every 25 s, so 60 s without any bytes means
/// the connection is dead (dio applies receiveTimeout between stream chunks).
Stream<MeetingStreamSignal> openMeetingEvents(Uri url) {
  final cancel = CancelToken();
  late final StreamController<MeetingStreamSignal> out;
  StreamSubscription<String>? lines;

  Future<void> run() async {
    final dio = Dio(
      BaseOptions(
        connectTimeout: const Duration(seconds: 10),
        receiveTimeout: const Duration(seconds: 60),
        responseType: ResponseType.stream,
        validateStatus: (_) => true,
        headers: const {'Accept': 'text/event-stream', 'Cache-Control': 'no-cache'},
      ),
    );
    final Response<ResponseBody> res;
    try {
      res = await dio.getUri<ResponseBody>(url, cancelToken: cancel);
    } on DioException catch (e) {
      if (!out.isClosed) {
        out.addError(MeetingStreamFailed(e.type.name));
        await out.close();
      }
      return;
    }
    if (out.isClosed) return;
    final status = res.statusCode ?? 0;
    if (status != 200) {
      unawaited(res.data?.stream.listen((_) {}).cancel());
      out.addError(status == 404 || status == 405 ? const MeetingStreamUnavailable() : MeetingStreamFailed('http $status'));
      await out.close();
      return;
    }
    out.add(const MeetingStreamOpened());
    final parser = SseLineParser();
    lines = res.data!.stream
        .cast<List<int>>()
        .transform(utf8.decoder)
        .transform(const LineSplitter())
        .listen(
          (line) {
            final e = parser.add(line);
            if (e != null && !out.isClosed) out.add(e);
          },
          onError: (Object e) {
            if (out.isClosed) return;
            out.addError(MeetingStreamFailed(e is DioException ? e.type.name : 'stream error'));
            unawaited(out.close());
          },
          onDone: () {
            if (!out.isClosed) unawaited(out.close());
          },
          cancelOnError: true,
        );
  }

  out = StreamController<MeetingStreamSignal>(
    onListen: () => unawaited(run()),
    onCancel: () async {
      cancel.cancel();
      await lines?.cancel();
    },
  );
  return out.stream;
}
