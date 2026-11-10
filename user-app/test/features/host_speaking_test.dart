import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/features/meeting/host_speaking.dart';

/// Manual clock: timers fire only when [elapse] passes their deadline.
class FakeClock {
  Duration now = Duration.zero;
  final List<_FakeTimer> _timers = [];

  Timer create(Duration d, void Function() cb) {
    final t = _FakeTimer(now + d, cb);
    _timers.add(t);
    return t;
  }

  void elapse(Duration d) {
    final target = now + d;
    while (true) {
      final due = _timers.where((t) => t.active && t.deadline <= target).toList()
        ..sort((a, b) => a.deadline.compareTo(b.deadline));
      if (due.isEmpty) break;
      final t = due.first;
      now = t.deadline;
      t.fire();
    }
    now = target;
  }

  int get pending => _timers.where((t) => t.active).length;
}

class _FakeTimer implements Timer {
  _FakeTimer(this.deadline, this._cb);
  final Duration deadline;
  final void Function() _cb;
  bool _active = true;

  void fire() {
    _active = false;
    _cb();
  }

  @override
  void cancel() => _active = false;
  @override
  bool get isActive => _active;
  @override
  int get tick => 0;
  bool get active => _active;
}

const ms = Duration(milliseconds: 1);

void main() {
  late FakeClock clock;
  late List<bool> emitted;
  late HostSpeakingDetector d;

  setUp(() {
    clock = FakeClock();
    emitted = [];
    d = HostSpeakingDetector(onChanged: emitted.add, timerFactory: clock.create);
  });

  group('HostSpeakingDetector', () {
    test('true is reported immediately', () {
      d.update(true);
      expect(emitted, [true]);
      expect(d.speaking, isTrue);
    });

    test('false only after the 400 ms hold', () {
      d.update(true);
      d.update(false);
      clock.elapse(ms * 399);
      expect(emitted, [true]);
      clock.elapse(ms);
      expect(emitted, [true, false]);
      expect(d.speaking, isFalse);
    });

    test('short pauses do not flicker', () {
      d.update(true);
      for (var i = 0; i < 5; i++) {
        d.update(false);
        clock.elapse(ms * 300);
        d.update(true);
      }
      expect(emitted, [true]);
      expect(clock.pending, 0);
    });

    test('repeated false does not extend or restart the hold', () {
      d.update(true);
      d.update(false);
      clock.elapse(ms * 200);
      d.update(false);
      clock.elapse(ms * 200);
      expect(emitted, [true, false]);
    });

    test('forceOff reports false at once and cancels the hold', () {
      d.update(true);
      d.update(false);
      d.forceOff();
      expect(emitted, [true, false]);
      clock.elapse(ms * 1000);
      expect(emitted, [true, false]);
      expect(clock.pending, 0);
    });

    test('no duplicate emissions', () {
      d.update(false);
      d.forceOff();
      expect(emitted, isEmpty);
      d.update(true);
      d.update(true);
      expect(emitted, [true]);
      d.forceOff();
      d.forceOff();
      d.update(false);
      clock.elapse(ms * 1000);
      expect(emitted, [true, false]);
    });

    test('speaking again after forceOff is reported again', () {
      d.update(true);
      d.forceOff();
      d.update(true);
      expect(emitted, [true, false, true]);
    });

    test('dispose stops a pending hold and later updates', () {
      d.update(true);
      d.update(false);
      d.dispose();
      clock.elapse(ms * 1000);
      d.update(true);
      d.forceOff();
      expect(emitted, [true]);
    });
  });

  group('isHostSpeaking', () {
    const host = SpeakerSample(identity: 'host:a1', audioSubscribed: true, audioMuted: false);

    test('Host with subscribed, unmuted audio while playback allowed', () {
      expect(isHostSpeaking([host], canPlay: true), isTrue);
    });

    test('ignores Users, the guard and this User', () {
      const user = SpeakerSample(identity: 'user:u1', audioSubscribed: true, audioMuted: false);
      const guard = SpeakerSample(identity: 'guard:g', audioSubscribed: true, audioMuted: false);
      const self = SpeakerSample(identity: 'user:me', audioSubscribed: false, audioMuted: false);
      expect(isHostSpeaking([user, guard, self], canPlay: true), isFalse);
      expect(isHostSpeaking([user, host], canPlay: true), isTrue);
    });

    test('prefix must be at the start', () {
      const fake = SpeakerSample(identity: 'user:host:x', audioSubscribed: true, audioMuted: false);
      expect(isHostSpeaking([fake], canPlay: true), isFalse);
    });

    test('false when not subscribed, muted, or playback blocked', () {
      expect(
        isHostSpeaking([const SpeakerSample(identity: 'host:a', audioSubscribed: false, audioMuted: false)], canPlay: true),
        isFalse,
      );
      expect(
        isHostSpeaking([const SpeakerSample(identity: 'host:a', audioSubscribed: true, audioMuted: true)], canPlay: true),
        isFalse,
      );
      expect(isHostSpeaking([host], canPlay: false), isFalse);
      expect(isHostSpeaking(const [], canPlay: true), isFalse);
    });
  });

  group('ReconnectAggregator', () {
    test('reconnecting when either room starts; reconnected only when both are back', () {
      final r = ReconnectAggregator();
      expect(r.reconnectingStarted('listen'), isTrue);
      expect(r.reconnectingStarted('talk'), isNull); // no duplicate
      expect(r.reconnected('listen'), isNull); // talk still reconnecting
      expect(r.reconnected('talk'), isFalse);
      expect(r.reconnecting, isFalse);
    });

    test('repeated reconnecting of one room is reported once', () {
      final r = ReconnectAggregator();
      expect(r.reconnectingStarted('talk'), isTrue);
      expect(r.reconnectingStarted('talk'), isNull);
      expect(r.reconnected('talk'), isFalse);
      expect(r.reconnected('talk'), isNull);
    });

    test('reconnected without a prior reconnecting (signal resume) is ignored', () {
      final r = ReconnectAggregator();
      expect(r.reconnected('listen'), isNull);
      expect(r.reconnecting, isFalse);
    });
  });
}
