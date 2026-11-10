import 'dart:async';
import 'dart:math';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/errors/api_exception.dart';
import '../../core/logging/log.dart';
import '../../di/providers.dart';
import '../auth/session_controller.dart';
import 'meeting_controller.dart';
import 'meeting_events_client.dart';
import 'meeting_repository.dart';
import 'ptt_contract.dart';

/// Retry and polling intervals of [MeetingPresenceController] (tests shorten them).
class PresenceTiming {
  const PresenceTiming({
    this.pollWithoutStream = const Duration(seconds: 10),
    this.pollWithStream = const Duration(seconds: 60),
    this.pollErrorBase = const Duration(seconds: 2),
    this.streamRetryBase = const Duration(seconds: 1),
    this.streamUnavailableRetry = const Duration(minutes: 5),
    this.joinRetryBase = const Duration(seconds: 2),
    this.maxBackoff = const Duration(seconds: 30),
  });

  /// GET /meetings/current while the event stream is down.
  final Duration pollWithoutStream;

  /// GET /meetings/current while the event stream is healthy (safety net only).
  final Duration pollWithStream;

  /// First retry after a failed poll; doubles up to [maxBackoff], never stops.
  final Duration pollErrorBase;

  /// First reconnect of a dropped event stream (always with a new ticket).
  final Duration streamRetryBase;

  /// The backend has no event stream (404): poll only, look again this late.
  final Duration streamUnavailableRetry;

  /// First retry of a failed (re)join while the meeting is still live.
  final Duration joinRetryBase;

  final Duration maxBackoff;
}

final presenceTimingProvider = Provider<PresenceTiming>((ref) => const PresenceTiming());

/// Tracks the signed-in User's Admin meeting and joins it automatically.
///
/// Sources: the realtime event stream (SSE, ptt_contract.dart) and a polling
/// fallback that never stops. Every event, every stream (re)connect and every
/// poll re-reads GET /meetings/current, the single source of truth, so missed
/// or duplicate events are harmless.
///
/// Auto-join (fully automatic, no confirmation; the recording notice is
/// informational): while the meeting is LIVE and the [MeetingController] is
/// idle / ended / disconnected, join it — one join at a time, retried with
/// backoff while the meeting stays live. A dropped media connection is first
/// left to LiveKit (reconnecting); if the transport gives up, the meeting is
/// rejoined with backoff (the server reuses the open session). When the
/// meeting is gone, an ended/disconnected controller is reset to idle, so the
/// screen returns to "Waiting for Host...".
///
/// Runs only while signed in (and past any forced password change); resets on
/// sign-out or a different User. While the session itself is offline (restored
/// without reaching the server) the presence is [PresenceOffline] and
/// [refresh] retries the session.
class MeetingPresenceController extends Notifier<MeetingPresence> {
  late MeetingRepository _repo;
  late MeetingEventsConnector _connector;
  late PresenceTiming _t;
  late String _baseUrl;
  final _rand = Random();

  /// Incremented on every rebuild/dispose: async work of an older generation stops.
  int _gen = 0;
  bool _active = false;

  Timer? _pollTimer;
  int _pollFailures = 0;
  Future<void>? _refreshing;
  bool _refreshAgain = false;

  StreamSubscription<MeetingStreamSignal>? _stream;
  Timer? _streamTimer;
  bool _streamHealthy = false;
  int _streamFailures = 0;

  bool _joinInFlight = false;
  Timer? _joinRetry;
  int _joinFailures = 0;
  bool _reconcileQueued = false;

  AppLifecycleListener? _lifecycle;

  @override
  MeetingPresence build() {
    _repo = ref.watch(meetingRepositoryProvider);
    _connector = ref.watch(meetingEventsConnectorProvider);
    _t = ref.watch(presenceTimingProvider);
    _baseUrl = ref.watch(appConfigProvider).apiBaseUrl;
    final s = ref.watch(
      sessionProvider.select(
        (s) => (signedIn: s.signedIn, user: s.user?.id, offline: s.offline, mustChange: s.mustChangePassword),
      ),
    );
    final gen = ++_gen;
    ref.onDispose(() => _stop(gen));
    _resetCounters();

    if (!s.signedIn) {
      _active = false;
      // Signed out (e.g. the session expired): never stay in a meeting.
      Future<void>.microtask(() {
        if (gen != _gen) return;
        final m = ref.read(meetingControllerProvider);
        if (m.phase != MeetingPhase.idle) unawaited(ref.read(meetingControllerProvider.notifier).leave());
      });
      return const PresenceUnknown();
    }
    _attachLifecycle();
    if (s.offline) {
      _active = false;
      return const PresenceOffline();
    }
    if (s.mustChange) {
      _active = false; // the backend blocks meetings until the password is changed
      return const PresenceUnknown();
    }
    _active = true;
    ref.listen(meetingControllerProvider, _onMeetingChanged);
    Future<void>.microtask(() {
      if (gen != _gen) return;
      unawaited(refresh());
      _openStream(gen);
    });
    return const PresenceUnknown();
  }

  /// Re-checks the server now (app resumed, user pulled to refresh, network back).
  Future<void> refresh() {
    if (!_active) {
      if (state is PresenceOffline) return ref.read(sessionProvider.notifier).retryOffline();
      return Future<void>.value();
    }
    final pending = _refreshing;
    if (pending != null) {
      _refreshAgain = true;
      return pending;
    }
    final gen = _gen;
    final f = _readCurrent(gen).whenComplete(() {
      if (gen != _gen) return;
      _refreshing = null;
      if (_refreshAgain) {
        _refreshAgain = false;
        unawaited(refresh());
      }
    });
    _refreshing = f;
    return f;
  }

  // ---- GET /meetings/current ---------------------------------------------------

  Future<void> _readCurrent(int gen) async {
    try {
      final cur = await _repo.current();
      if (gen != _gen) return;
      _pollFailures = 0;
      final m = cur.meeting;
      _set(m != null && m.live ? PresenceLive(m.id, recordingNotice: cur.consentNotice) : const PresenceNoMeeting());
    } on ApiException catch (e) {
      if (gen != _gen) return;
      _pollFailures++;
      vmLog('presence: current failed ${e.code} ${e.statusCode}');
      if (_unreachable(e)) _set(const PresenceOffline());
      // Other errors (e.g. 401 → the session handles it) keep the last known state.
    } catch (e) {
      if (gen != _gen) return;
      _pollFailures++;
      vmLog('presence: current failed $e');
    }
    _reconcile(fresh: true);
    _schedulePoll(gen);
  }

  static bool _unreachable(ApiException e) =>
      e.code == ApiException.networkError ||
      e.code == ApiException.timeout ||
      (e.statusCode != null && e.statusCode! >= 500) ||
      (e.code == ApiException.invalidResponse && e.statusCode == null);

  void _set(MeetingPresence next) {
    final cur = state;
    final same = switch ((cur, next)) {
      (final PresenceLive a, final PresenceLive b) => a.meetingId == b.meetingId && a.recordingNotice == b.recordingNotice,
      _ => cur.runtimeType == next.runtimeType,
    };
    if (!same) state = next;
  }

  void _schedulePoll(int gen) {
    if (gen != _gen || !_active) return;
    _pollTimer?.cancel();
    final Duration d;
    if (_pollFailures > 0) {
      d = _backoff(_t.pollErrorBase, _pollFailures);
    } else {
      d = _streamHealthy ? _t.pollWithStream : _t.pollWithoutStream;
    }
    _pollTimer = Timer(d, () {
      if (gen == _gen) unawaited(refresh());
    });
  }

  // ---- realtime event stream ---------------------------------------------------

  Future<void> _openStream(int gen) async {
    _streamTimer = null;
    if (gen != _gen || !_active || _stream != null) return;
    final String ticket;
    try {
      ticket = await _repo.eventsTicket();
    } on ApiException catch (e) {
      if (gen != _gen) return;
      _streamDown(gen, unavailable: e.statusCode == 404 || e.statusCode == 405);
      return;
    } catch (_) {
      if (gen != _gen) return;
      _streamDown(gen);
      return;
    }
    if (gen != _gen || !_active) return;
    final base = _baseUrl.endsWith('/') ? _baseUrl.substring(0, _baseUrl.length - 1) : _baseUrl;
    final url = Uri.parse('$base/api/v1/meetings/events').replace(queryParameters: {'ticket': ticket});
    _stream = _connector
        .open(url)
        .listen(
          (signal) {
            if (gen != _gen) return;
            if (signal is MeetingStreamOpened) {
              _streamHealthy = true;
              _streamFailures = 0;
            }
            unawaited(refresh()); // (re)connect or event: re-read the source of truth
          },
          onError: (Object e) {
            if (gen != _gen) return;
            _stream = null;
            _streamDown(gen, unavailable: e is MeetingStreamUnavailable);
          },
          onDone: () {
            if (gen != _gen || _stream == null) return;
            _stream = null;
            _streamDown(gen);
          },
          cancelOnError: true,
        );
  }

  void _streamDown(int gen, {bool unavailable = false}) {
    _streamHealthy = false;
    unawaited(_stream?.cancel());
    _stream = null;
    _streamFailures++;
    final d = unavailable ? _t.streamUnavailableRetry : _backoff(_t.streamRetryBase, _streamFailures);
    vmLog('presence: event stream down (unavailable=$unavailable), retry in ${d.inMilliseconds} ms');
    _streamTimer?.cancel();
    _streamTimer = Timer(d, () => _openStream(gen));
    unawaited(refresh()); // something may have happened while the stream was down
  }

  // ---- automatic join -----------------------------------------------------------

  void _onMeetingChanged(MeetingState? prev, MeetingState next) {
    if (!_active) return;
    if (prev?.phase != MeetingPhase.disconnected && next.phase == MeetingPhase.disconnected) {
      // The transport gave up (beyond LiveKit's own reconnection): rejoin with backoff.
      _joinFailures++;
      _scheduleJoinRetry();
    }
    if (prev?.phase != next.phase && next.phase == MeetingPhase.ended) {
      unawaited(refresh());
    }
    _queueReconcile();
  }

  void _queueReconcile() {
    if (_reconcileQueued) return;
    _reconcileQueued = true;
    final gen = _gen;
    scheduleMicrotask(() {
      _reconcileQueued = false;
      if (gen == _gen) _reconcile();
    });
  }

  /// Brings the meeting connection in line with the presence. [fresh]: the
  /// presence was just read from the server.
  void _reconcile({bool fresh = false}) {
    if (!_active) return;
    final p = state;
    final m = ref.read(meetingControllerProvider);
    switch (p) {
      case PresenceLive(:final meetingId):
        switch (m.phase) {
          case MeetingPhase.joining:
          case MeetingPhase.reconnecting:
            return;
          case MeetingPhase.connected:
            if (m.meetingId == meetingId) {
              _joinFailures = 0;
              _joinRetry?.cancel();
              _joinRetry = null;
              return;
            }
          case MeetingPhase.ended:
            // The controller saw this meeting end; the presence may be older. Ask the server.
            if (m.meetingId == meetingId && !fresh) {
              unawaited(refresh());
              return;
            }
          case MeetingPhase.idle:
          case MeetingPhase.disconnected:
            break;
        }
        _requestJoin(meetingId);
      case PresenceNoMeeting():
        _joinRetry?.cancel();
        _joinRetry = null;
        _joinFailures = 0;
        if (m.phase == MeetingPhase.ended || m.phase == MeetingPhase.disconnected) {
          ref.read(meetingControllerProvider.notifier).dismiss(); // back to "Waiting for Host..."
        }
      case PresenceOffline():
      case PresenceUnknown():
        break;
    }
  }

  void _requestJoin(String meetingId) {
    if (_joinInFlight || _joinRetry != null) return;
    unawaited(_join(meetingId));
  }

  Future<void> _join(String meetingId) async {
    final gen = _gen;
    _joinInFlight = true;
    final ctl = ref.read(meetingControllerProvider.notifier);
    try {
      final m = ref.read(meetingControllerProvider);
      if (m.phase == MeetingPhase.connected && m.meetingId != meetingId) {
        vmLog('presence: switching from meeting ${m.meetingId} to $meetingId');
        await ctl.leave();
      }
      if (gen != _gen) return;
      if (!ref.read(meetingControllerProvider).inMeeting) {
        vmLog('presence: auto-joining $meetingId');
        await ctl.join(meetingId);
      }
    } catch (e) {
      vmLog('presence: join failed $e');
    } finally {
      if (gen == _gen) _joinInFlight = false;
    }
    if (gen != _gen) return;
    final after = ref.read(meetingControllerProvider);
    if (after.phase == MeetingPhase.connected && after.meetingId == meetingId) {
      _joinFailures = 0;
      return;
    }
    if (after.inMeeting) return;
    _joinFailures++;
    _scheduleJoinRetry();
    unawaited(refresh()); // perhaps the meeting just ended
  }

  void _scheduleJoinRetry() {
    if (_joinRetry != null) return;
    final gen = _gen;
    final d = _backoff(_t.joinRetryBase, _joinFailures);
    vmLog('presence: next join attempt in ${d.inMilliseconds} ms');
    _joinRetry = Timer(d, () {
      if (gen != _gen) return;
      _joinRetry = null;
      _reconcile();
    });
  }

  // ---- helpers ------------------------------------------------------------------

  /// base · 2^(n-1), capped, with ±20 % jitter.
  Duration _backoff(Duration base, int n) {
    final exp = base.inMicroseconds * pow(2, max(0, n - 1));
    final capped = min(exp.toDouble(), _t.maxBackoff.inMicroseconds.toDouble());
    final jitter = 0.8 + _rand.nextDouble() * 0.4;
    return Duration(microseconds: (capped * jitter).round());
  }

  void _attachLifecycle() {
    if (_lifecycle != null) return;
    try {
      _lifecycle = AppLifecycleListener(onResume: () => unawaited(refresh()));
    } catch (_) {
      // No Flutter binding (plain unit tests): the screen's lifecycle handling still applies.
    }
  }

  void _resetCounters() {
    _pollFailures = 0;
    _refreshing = null;
    _refreshAgain = false;
    _streamHealthy = false;
    _streamFailures = 0;
    _joinInFlight = false;
    _joinFailures = 0;
    _reconcileQueued = false;
  }

  void _stop(int gen) {
    if (gen == _gen) _gen++;
    _active = false;
    _pollTimer?.cancel();
    _pollTimer = null;
    _streamTimer?.cancel();
    _streamTimer = null;
    _joinRetry?.cancel();
    _joinRetry = null;
    unawaited(_stream?.cancel());
    _stream = null;
    _lifecycle?.dispose();
    _lifecycle = null;
  }
}

final meetingPresenceProvider = NotifierProvider<MeetingPresenceController, MeetingPresence>(
  MeetingPresenceController.new,
);
