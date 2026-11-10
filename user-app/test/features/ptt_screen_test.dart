import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_user/app/theme/vm_themes.dart';
import 'package:voicemeeting_user/app/theme/vm_tokens.dart';
import 'package:voicemeeting_user/core/models/models.dart';
import 'package:voicemeeting_user/features/auth/session_controller.dart';
import 'package:voicemeeting_user/features/meeting/meeting_controller.dart';
import 'package:voicemeeting_user/features/meeting/meeting_pages.dart';
import 'package:voicemeeting_user/features/meeting/meeting_presence.dart';
import 'package:voicemeeting_user/features/meeting/ptt_contract.dart';
import 'package:voicemeeting_user/features/meeting/today_recordings.dart';

class _FakeMeeting extends MeetingController {
  _FakeMeeting(this.initial);

  final MeetingState initial;
  int presses = 0;
  int releases = 0;
  int backgrounds = 0;
  int enableAudioCalls = 0;

  @override
  MeetingState build() => initial;

  @override
  Future<void> press() async => presses++;

  @override
  Future<void> release() async => releases++;

  @override
  Future<void> onBackground() async => backgrounds++;

  @override
  Future<void> enableAudio() async => enableAudioCalls++;
}

class _FakePresence extends MeetingPresenceController {
  _FakePresence(this.initial);

  final MeetingPresence initial;
  int refreshes = 0;

  @override
  MeetingPresence build() => initial;

  @override
  Future<void> refresh() async => refreshes++;
}

class _FakeSession extends SessionController {
  int logouts = 0;

  @override
  SessionState build() => const SessionState.signedIn(
    UserAccount(id: 'u1', publicUserId: 'USR100001', displayName: 'Uma', status: 'ACTIVE'),
    mustChangePassword: false,
  );

  @override
  Future<void> logout() async => logouts++;
}

const _live = PresenceLive('m1');
const _connected = MeetingState(phase: MeetingPhase.connected, meetingId: 'm1');

class _Harness {
  late _FakeMeeting meeting;
  late _FakePresence presence;
  late _FakeSession session;
}

Future<_Harness> _pump(
  WidgetTester tester, {
  MeetingPresence presence = _live,
  MeetingState meeting = _connected,
  Size size = const Size(390, 844),
  double textScale = 1,
  bool reducedMotion = false,
  VmTokens tokens = VmTokens.obsidian,
  Widget? extra,
}) async {
  tester.view
    ..physicalSize = size
    ..devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  final h = _Harness()
    ..meeting = _FakeMeeting(meeting)
    ..presence = _FakePresence(presence)
    ..session = _FakeSession();
  await tester.pumpWidget(
    ProviderScope(
      key: UniqueKey(),
      overrides: [
        meetingControllerProvider.overrideWith(() => h.meeting),
        meetingPresenceProvider.overrideWith(() => h.presence),
        sessionProvider.overrideWith(() => h.session),
        // The Today's Recordings card is covered by today_recordings_test.dart.
        recordingsRepositoryProvider.overrideWithValue(_NoRecordings()),
      ],
      child: MaterialApp(
        theme: ThemeData(brightness: tokens.isDark ? Brightness.dark : Brightness.light, extensions: [tokens]),
        builder: (context, child) => MediaQuery(
          data: MediaQuery.of(
            context,
          ).copyWith(textScaler: TextScaler.linear(textScale), disableAnimations: reducedMotion),
          child: extra == null
              ? child!
              : Stack(
                  children: [
                    child!,
                    Overlay(initialEntries: [OverlayEntry(builder: (_) => extra)]),
                  ],
                ),
        ),
        home: const PttScreen(),
      ),
    ),
  );
  await tester.pump();
  return h;
}

String _status(WidgetTester tester) => tester.widget<Text>(find.byKey(const Key('status'))).data!;

bool _pttEnabled(WidgetTester tester) {
  final l = tester.widget<Listener>(
    find.ancestor(of: find.byKey(const Key('ptt')), matching: find.byType(Listener)).first,
  );
  return l.onPointerDown != null;
}

void main() {
  group('phase labels', () {
    final cases = <(String, MeetingPresence, MeetingState, String)>[
      ('no meeting', const PresenceNoMeeting(), const MeetingState(), PttCopy.waitingForHost),
      ('unknown at startup', const PresenceUnknown(), const MeetingState(), PttCopy.connecting),
      ('live, not joined yet', _live, const MeetingState(), PttCopy.connecting),
      ('joining', _live, const MeetingState(phase: MeetingPhase.joining), PttCopy.connecting),
      ('connected', _live, _connected, PttCopy.listening),
      ('reconnecting', _live, const MeetingState(phase: MeetingPhase.reconnecting), PttCopy.reconnecting),
      ('offline', const PresenceOffline(), const MeetingState(), PttCopy.offline),
    ];
    for (final (name, presence, meeting, label) in cases) {
      testWidgets(name, (tester) async {
        await _pump(tester, presence: presence, meeting: meeting);
        expect(_status(tester), label);
        expect(find.text('Log Out'), findsOneWidget);
        // No Join / Leave / consent: joining is automatic.
        expect(find.text('Join meeting'), findsNothing);
        expect(find.text('Leave'), findsNothing);
        expect(find.byType(AlertDialog), findsNothing);
      });
    }
  });

  testWidgets('connected talking states', (tester) async {
    await _pump(tester, meeting: _connected.copyWith(talk: TalkState.talking));
    expect(_status(tester), PttCopy.talking);
  });

  testWidgets('PTT is enabled only when connected and not blocked', (tester) async {
    for (final (presence, meeting, expected) in <(MeetingPresence, MeetingState, bool)>[
      (_live, _connected, true),
      (const PresenceNoMeeting(), const MeetingState(), false),
      (_live, const MeetingState(phase: MeetingPhase.joining), false),
      (_live, const MeetingState(phase: MeetingPhase.reconnecting), false),
      (const PresenceOffline(), const MeetingState(), false),
      (_live, _connected.copyWith(globalMute: true), false),
      (_live, _connected.copyWith(mutedByHost: true), false),
      (_live, _connected.copyWith(micAvailable: false), false),
    ]) {
      await _pump(tester, presence: presence, meeting: meeting);
      expect(_pttEnabled(tester), expected, reason: '$presence ${meeting.phase} gm=${meeting.globalMute}');
    }
  });

  testWidgets('press and release reach the controller', (tester) async {
    final h = await _pump(tester);
    final g = await tester.startGesture(tester.getCenter(find.byKey(const Key('ptt'))));
    await tester.pump();
    expect(h.meeting.presses, 1);
    await g.up();
    await tester.pump();
    expect(h.meeting.releases, 1);
  });

  testWidgets('pressing a disabled button does not call press()', (tester) async {
    final h = await _pump(tester, presence: const PresenceNoMeeting(), meeting: const MeetingState());
    final g = await tester.startGesture(tester.getCenter(find.byKey(const Key('ptt'))));
    await g.up();
    await tester.pump();
    expect(h.meeting.presses, 0);
  });

  testWidgets('leaving the foreground stops talk', (tester) async {
    final h = await _pump(tester);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    expect(h.meeting.backgrounds, greaterThanOrEqualTo(1));
    final n = h.meeting.backgrounds;
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    expect(h.meeting.backgrounds, n);
  });

  testWidgets('Log Out calls the session controller', (tester) async {
    final h = await _pump(tester);
    await tester.tap(find.byKey(const Key('logout')));
    expect(h.session.logouts, 1);
  });

  group('host speaking', () {
    testWidgets('border and waveform shown when the Host is speaking', (tester) async {
      await _pump(tester, meeting: _connected.copyWith(hostSpeaking: true));
      expect(showHostSpeaking(_connected.copyWith(hostSpeaking: true)), isTrue);
      expect(find.byKey(const Key('hostBorder')), findsOneWidget);
      expect(find.byKey(const Key('hostWaveform')), findsOneWidget);
      expect(find.bySemanticsLabel('Host is speaking'), findsOneWidget);
      expect(find.text('Host speaking'), findsOneWidget);
      // Animated (not reduced motion).
      expect(tester.hasRunningAnimations, isTrue);
    });

    for (final (name, st) in <(String, MeetingState)>[
      ('not speaking', _connected),
      ('while this User talks', _connected.copyWith(hostSpeaking: true, talk: TalkState.talking)),
      ('while requesting', _connected.copyWith(hostSpeaking: true, talk: TalkState.requesting)),
      ('while reconnecting', const MeetingState(phase: MeetingPhase.reconnecting, hostSpeaking: true)),
    ]) {
      testWidgets('hidden $name', (tester) async {
        await _pump(tester, meeting: st);
        expect(find.byKey(const Key('hostBorder')), findsNothing);
        expect(find.byKey(const Key('hostWaveform')), findsNothing);
        expect(find.bySemanticsLabel('Host is speaking'), findsNothing);
      });
    }

    testWidgets('PTT button does not move when the indicator appears', (tester) async {
      await _pump(tester);
      final before = tester.getCenter(find.byKey(const Key('ptt')));
      await _pump(tester, meeting: _connected.copyWith(hostSpeaking: true));
      expect(tester.getCenter(find.byKey(const Key('ptt'))), before);
    });

    testWidgets('reduced motion: static border and bars, no running animation', (tester) async {
      await _pump(tester, meeting: _connected.copyWith(hostSpeaking: true), reducedMotion: true);
      await tester.pump(const Duration(seconds: 1));
      expect(find.byKey(const Key('hostBorder')), findsOneWidget);
      expect(find.byKey(const Key('hostWaveform')), findsOneWidget);
      expect(find.bySemanticsLabel('Host is speaking'), findsOneWidget);
      expect(tester.hasRunningAnimations, isFalse);
    });
  });

  testWidgets('audio blocked: one tap enables audio', (tester) async {
    final h = await _pump(tester, meeting: _connected.copyWith(audioBlocked: true));
    expect(find.text(PttCopy.enableAudio), findsOneWidget);
    await tester.tap(find.text(PttCopy.enableAudio));
    expect(h.meeting.enableAudioCalls, 1);
  });

  testWidgets('no audio button when playback is allowed', (tester) async {
    await _pump(tester);
    expect(find.text(PttCopy.enableAudio), findsNothing);
  });

  testWidgets('recording notice is informational text, never a gate', (tester) async {
    await _pump(tester, presence: const PresenceLive('m1', recordingNotice: 'This meeting is recorded.'));
    expect(find.text('This meeting is recorded.'), findsOneWidget);
    expect(find.byType(AlertDialog), findsNothing);
    expect(_pttEnabled(tester), isTrue);
  });

  testWidgets('empty recording notice is not shown', (tester) async {
    await _pump(tester);
    expect(find.byKey(const Key('recordingNotice')), findsNothing);
  });

  testWidgets('controller message is shown', (tester) async {
    await _pump(tester, meeting: _connected.copyWith(message: 'The host has muted you.'));
    expect(find.text('The host has muted you.'), findsOneWidget);
  });

  group('responsive, no overflow', () {
    const sizes = [Size(320, 568), Size(390, 844), Size(1024, 768), Size(1920, 1080)];
    for (final size in sizes) {
      for (final scale in const [1.0, 1.3]) {
        testWidgets('${size.width.toInt()}x${size.height.toInt()} @ $scale', (tester) async {
          // Busiest screen: host speaking, message, audio button, notice.
          await _pump(
            tester,
            size: size,
            textScale: scale,
            presence: const PresenceLive(
              'm1',
              recordingNotice: 'This meeting may be recorded for quality and training purposes.',
            ),
            meeting: _connected.copyWith(
              hostSpeaking: true,
              audioBlocked: true,
              message: 'Microphone access was denied. You can listen, but not talk.',
            ),
          );
          _expectNoOverflow(tester);
          // Talking state (timer label in the cap) at the same size.
          await _pump(
            tester,
            size: size,
            textScale: scale,
            meeting: _connected.copyWith(talk: TalkState.talking),
          );
          await tester.pump(const Duration(milliseconds: 300));
          _expectNoOverflow(tester);
          final r = tester.getRect(find.byKey(const Key('ptt')));
          expect(r.width, lessThanOrEqualTo(size.width));
          // Waiting state.
          await _pump(
            tester,
            size: size,
            textScale: scale,
            presence: const PresenceNoMeeting(),
            meeting: const MeetingState(),
          );
          _expectNoOverflow(tester);
        });
      }
    }
  });

  group('themes', () {
    final light = vmThemes.firstWhere((t) => !t.isDark);
    final dark = vmThemes.firstWhere((t) => t.isDark && t.id != VmTokens.obsidian.id);
    for (final tokens in [VmTokens.obsidian, dark, light]) {
      for (final size in const [Size(320, 568), Size(1920, 1080)]) {
        testWidgets('${tokens.name} at ${size.width.toInt()}x${size.height.toInt()} renders without overflow', (
          tester,
        ) async {
          await _pump(
            tester,
            tokens: tokens,
            size: size,
            textScale: 1.3,
            meeting: _connected.copyWith(talk: TalkState.talking, audioBlocked: true),
          );
          await tester.pump(const Duration(milliseconds: 300));
          _expectNoOverflow(tester);
          // The screen uses the theme's tokens.
          expect(tester.widget<Scaffold>(find.byType(Scaffold)).backgroundColor, tokens.bgBase);
          expect(find.byKey(const Key('waveRing')), findsOneWidget);
        });
      }
    }

    testWidgets('all themes render the idle screen', (tester) async {
      for (final tokens in vmThemes) {
        await _pump(tester, tokens: tokens);
        _expectNoOverflow(tester);
        expect(_status(tester), PttCopy.listening);
      }
    });
  });

  group('PTT button visuals', () {
    testWidgets('wave ring and TALKING only while talking (not while requesting)', (tester) async {
      await _pump(tester, meeting: _connected.copyWith(talk: TalkState.talking));
      expect(find.byKey(const Key('waveRing')), findsOneWidget);
      expect(find.text('TALKING'), findsOneWidget);
      expect(find.byKey(const Key('pttTimer')), findsOneWidget);
      expect(tester.hasRunningAnimations, isTrue);

      await _pump(tester, meeting: _connected.copyWith(talk: TalkState.requesting));
      expect(find.byKey(const Key('waveRing')), findsNothing);
      expect(find.text('TALKING'), findsNothing);
      expect(_status(tester), PttCopy.requesting);

      await _pump(tester);
      expect(find.byKey(const Key('waveRing')), findsNothing);
      expect(find.text('PUSH TO TALK'), findsOneWidget);
    });

    testWidgets('reduced motion: wave ring is static', (tester) async {
      await _pump(tester, meeting: _connected.copyWith(talk: TalkState.talking), reducedMotion: true);
      await tester.pump(const Duration(milliseconds: 500));
      expect(find.byKey(const Key('waveRing')), findsOneWidget);
      expect(tester.hasRunningAnimations, isFalse);
    });

    BoxDecoration core(WidgetTester tester) =>
        tester.widget<AnimatedContainer>(find.byKey(const Key('pttCore'))).decoration! as BoxDecoration;

    testWidgets('hover changes the core to the hover gradient', (tester) async {
      await _pump(tester);
      expect(core(tester).gradient, VmTokens.obsidian.pttCore);
      final mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
      await mouse.addPointer(location: Offset.zero);
      addTearDown(mouse.removePointer);
      await mouse.moveTo(tester.getCenter(find.byKey(const Key('ptt'))));
      await tester.pump();
      expect(core(tester).gradient, VmTokens.obsidian.pttCoreHover);
      await mouse.moveTo(Offset.zero);
      await tester.pump();
      expect(core(tester).gradient, VmTokens.obsidian.pttCore);
    });

    testWidgets('no hover state while disabled', (tester) async {
      await _pump(tester, presence: const PresenceNoMeeting(), meeting: const MeetingState());
      final mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
      await mouse.addPointer(location: Offset.zero);
      addTearDown(mouse.removePointer);
      await mouse.moveTo(tester.getCenter(find.byKey(const Key('ptt'))));
      await tester.pump();
      expect(core(tester).gradient, VmTokens.obsidian.pttCore);
    });
  });

  group('Space hold-to-talk (desktop / web)', () {
    _desktopTest('down → one press(), repeats ignored, up → one release()', (tester) async {
      final h = await _pump(tester);
      await tester.sendKeyDownEvent(LogicalKeyboardKey.space);
      await tester.sendKeyRepeatEvent(LogicalKeyboardKey.space);
      await tester.sendKeyRepeatEvent(LogicalKeyboardKey.space);
      expect(h.meeting.presses, 1);
      expect(h.meeting.releases, 0);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.space);
      expect(h.meeting.presses, 1);
      expect(h.meeting.releases, 1);
    });

    _desktopTest('ignored while the button is disabled', (tester) async {
      final h = await _pump(tester, meeting: _connected.copyWith(mutedByHost: true));
      await tester.sendKeyDownEvent(LogicalKeyboardKey.space);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.space);
      expect(h.meeting.presses, 0);
      expect(h.meeting.releases, 0);
    });

    _desktopTest('ignored while a text field has focus', (tester) async {
      final h = await _pump(
        tester,
        extra: const Positioned(
          left: 0,
          bottom: 0,
          width: 200,
          child: Material(child: TextField(key: Key('field'))),
        ),
      );
      await tester.showKeyboard(find.byKey(const Key('field')));
      await tester.sendKeyDownEvent(LogicalKeyboardKey.space);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.space);
      expect(h.meeting.presses, 0);
    });

    _desktopTest('window blur (inactive) while held releases the mic', (tester) async {
      final h = await _pump(tester);
      await tester.sendKeyDownEvent(LogicalKeyboardKey.space);
      expect(h.meeting.presses, 1);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      expect(h.meeting.backgrounds, greaterThanOrEqualTo(1));
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      // The late key-up does not press or release again.
      await tester.sendKeyUpEvent(LogicalKeyboardKey.space);
      expect(h.meeting.presses, 1);
      // A new hold works normally.
      await tester.sendKeyDownEvent(LogicalKeyboardKey.space);
      expect(h.meeting.presses, 2);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.space);
    });

    _desktopTest('leaving the screen while held releases the mic', (tester) async {
      final h = await _pump(tester);
      await tester.sendKeyDownEvent(LogicalKeyboardKey.space);
      expect(h.meeting.presses, 1);
      await tester.pumpWidget(const SizedBox());
      expect(h.meeting.releases, 1);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.space);
      expect(h.meeting.releases, 1);
    });
  });

  testWidgets('Space does nothing on phones', (tester) async {
    final h = await _pump(tester);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.space);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.space);
    expect(h.meeting.presses, 0);
  });

  testWidgets('theme picker sits next to Log Out', (tester) async {
    await _pump(tester, size: const Size(1280, 800));
    final picker = tester.getRect(find.byKey(const Key('themePicker')));
    final logout = tester.getRect(find.byKey(const Key('logout')));
    expect((picker.center.dy - logout.center.dy).abs(), lessThan(4));
    expect(picker.right, lessThanOrEqualTo(logout.left));
  });
}

void _expectNoOverflow(WidgetTester tester) {
  final ex = tester.takeException();
  expect(ex, isNull);
}

/// No recordings today (no network in widget tests).
class _NoRecordings implements RecordingsRepository {
  @override
  Future<RecordingsPage> today(DateTime now) async => const RecordingsPage([], 0);

  @override
  Future<String> downloadUrl(String id) async => throw UnimplementedError();
}

/// A widget test on a desktop platform (Space hold-to-talk is web/desktop only).
void _desktopTest(String name, WidgetTesterCallback body) =>
    testWidgets(name, body, variant: TargetPlatformVariant.only(TargetPlatform.windows));
