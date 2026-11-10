import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'meeting_events_io.dart' if (dart.library.js_interop) 'meeting_events_web.dart' as platform;

/// One signal from the realtime meeting stream (contract: ptt_contract.dart).
///
/// Events are hints only: the consumer re-reads GET /meetings/current on every
/// signal, so their payload is not interpreted here.
sealed class MeetingStreamSignal {
  const MeetingStreamSignal();
}

/// The stream is open (HTTP 200 / EventSource open).
class MeetingStreamOpened extends MeetingStreamSignal {
  const MeetingStreamOpened();
}

/// A server-sent event (`event: meeting`, or an unnamed message).
class MeetingStreamEvent extends MeetingStreamSignal {
  const MeetingStreamEvent(this.type, this.data);
  final String type;
  final String data;
}

/// The backend has no event stream (404/405): use polling only for a while.
class MeetingStreamUnavailable implements Exception {
  const MeetingStreamUnavailable();
  @override
  String toString() => 'MeetingStreamUnavailable';
}

/// The stream failed or was refused (non-200, network error, idle timeout).
class MeetingStreamFailed implements Exception {
  const MeetingStreamFailed(this.reason);
  final String reason;
  @override
  String toString() => 'MeetingStreamFailed($reason)';
}

/// Opens GET /api/v1/meetings/events?ticket=… . The returned stream emits
/// [MeetingStreamOpened] once, then [MeetingStreamEvent]s; it ends with done
/// (server closed) or an error ([MeetingStreamUnavailable] /
/// [MeetingStreamFailed]). Cancelling the subscription closes the connection.
/// A closed stream is never reopened here: the ticket is single-use, so the
/// caller fetches a new ticket and opens a new stream.
abstract class MeetingEventsConnector {
  Stream<MeetingStreamSignal> open(Uri url);
}

class PlatformMeetingEventsConnector implements MeetingEventsConnector {
  const PlatformMeetingEventsConnector();
  @override
  Stream<MeetingStreamSignal> open(Uri url) => platform.openMeetingEvents(url);
}

/// Tests override this with a fake.
final meetingEventsConnectorProvider = Provider<MeetingEventsConnector>(
  (ref) => const PlatformMeetingEventsConnector(),
);

/// Incremental parser of the `text/event-stream` format (one line at a time,
/// line terminators already removed). Used by the dio implementation; public
/// for unit tests.
class SseLineParser {
  String _event = '';
  final _data = StringBuffer();
  bool _hasData = false;

  /// Feeds one line; returns a complete event when [line] is the blank line
  /// that ends it.
  MeetingStreamEvent? add(String line) {
    if (line.isEmpty) {
      final out = _hasData ? MeetingStreamEvent(_event.isEmpty ? 'message' : _event, _data.toString()) : null;
      _event = '';
      _data.clear();
      _hasData = false;
      return out;
    }
    if (line.startsWith(':')) return null; // comment, e.g. ": ping"
    final i = line.indexOf(':');
    final field = i < 0 ? line : line.substring(0, i);
    var value = i < 0 ? '' : line.substring(i + 1);
    if (value.startsWith(' ')) value = value.substring(1);
    switch (field) {
      case 'event':
        _event = value;
      case 'data':
        if (_hasData) _data.write('\n');
        _data.write(value);
        _hasData = true;
    }
    return null;
  }
}
