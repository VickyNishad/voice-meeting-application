import 'dart:async';
import 'dart:js_interop';

import 'package:web/web.dart' as web;

import 'meeting_events_client.dart';

/// Web: the browser's EventSource. Its built-in reconnection is not used: it
/// would retry the same single-use ticket, so any error closes this stream and
/// the caller reconnects with a new ticket. (EventSource does not expose the
/// HTTP status, so a missing endpoint is reported as a failure before open.)
Stream<MeetingStreamSignal> openMeetingEvents(Uri url) {
  web.EventSource? es;
  late final StreamController<MeetingStreamSignal> out;
  var opened = false;

  void close() {
    es?.close();
    es = null;
  }

  out = StreamController<MeetingStreamSignal>(
    onListen: () {
      final source = web.EventSource(url.toString());
      es = source;
      source.onopen = ((web.Event _) {
        opened = true;
        if (!out.isClosed) out.add(const MeetingStreamOpened());
      }).toJS;
      void onMessage(web.MessageEvent e) {
        final data = e.data;
        if (!out.isClosed) {
          out.add(MeetingStreamEvent(e.type, data.isA<JSString>() ? (data as JSString).toDart : ''));
        }
      }

      source.addEventListener('meeting', onMessage.toJS);
      source.onmessage = onMessage.toJS;
      source.onerror = ((web.Event _) {
        close();
        if (out.isClosed) return;
        out.addError(MeetingStreamFailed(opened ? 'closed' : 'could not open'));
        unawaited(out.close());
      }).toJS;
    },
    onCancel: close,
  );
  return out.stream;
}
