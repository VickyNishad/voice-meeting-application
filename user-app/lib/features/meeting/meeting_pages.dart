import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/theme/theme_picker.dart';
import '../../app/theme/vm_tokens.dart';
import '../auth/login_style.dart';
import '../auth/session_controller.dart';
import 'meeting_controller.dart';
import 'meeting_presence.dart';
import 'ptt_contract.dart';
import 'ptt_style.dart';
import 'today_recordings.dart';

/// Visible text of each screen phase (also used by tests).
abstract final class PttCopy {
  static const waitingForHost = 'Waiting for Host...';
  static const connecting = 'Connecting...';
  static const reconnecting = 'Reconnecting...';
  static const offline = 'Offline — retrying';
  static const listening = 'Listening to the host';
  static const talking = 'You are talking';
  static const requesting = 'Turning on microphone…';
  static const globalMute = 'The host has muted everyone';
  static const mutedByHost = 'The host has muted you';
  static const noMic = 'Microphone unavailable';
  static const enableAudio = 'Tap to enable audio';
}

/// Whether Space hold-to-talk is offered (web and desktop keyboards only).
bool get spaceToTalkPlatform =>
    kIsWeb ||
    defaultTargetPlatform == TargetPlatform.windows ||
    defaultTargetPlatform == TargetPlatform.macOS ||
    defaultTargetPlatform == TargetPlatform.linux;

/// The single signed-in screen. Waiting for the Host, connecting, connected,
/// reconnecting and offline are states of this screen ([pttScreenPhase]);
/// joining is automatic (meetingPresenceProvider), so there is no Join or Leave.
class PttScreen extends ConsumerStatefulWidget {
  const PttScreen({super.key});

  @override
  ConsumerState<PttScreen> createState() => _PttScreenState();
}

class _PttScreenState extends ConsumerState<PttScreen> with WidgetsBindingObserver {
  late final MeetingController _ctl;
  bool _keyboard = false;

  /// Space is held and produced the (single) press() of this hold.
  bool _spaceHeld = false;

  /// Whether the PTT button is currently enabled (from the last build).
  bool _enabled = false;

  @override
  void initState() {
    super.initState();
    _ctl = ref.read(meetingControllerProvider.notifier);
    WidgetsBinding.instance.addObserver(this);
    _keyboard = spaceToTalkPlatform;
    if (_keyboard) HardwareKeyboard.instance.addHandler(_onKey);
  }

  @override
  void dispose() {
    if (_keyboard) HardwareKeyboard.instance.removeHandler(_onKey);
    WidgetsBinding.instance.removeObserver(this);
    // Never leave the microphone on when the screen goes away.
    if (_spaceHeld) {
      _spaceHeld = false;
      unawaited(_ctl.release());
    }
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState s) {
    // Never keep the microphone on when the app is not in the foreground
    // (also covers window blur / hidden tab on web and desktop).
    // Resuming re-checks the meeting inside meetingPresenceProvider itself.
    if (s != AppLifecycleState.resumed) {
      _spaceHeld = false;
      unawaited(_ctl.onBackground());
      unawaited(ref.read(recordingPlaybackProvider.notifier).stop());
    }
  }

  /// Space hold-to-talk. Ignored while a text input or another control has
  /// focus (Space activates focused buttons), and while the button is disabled.
  /// Key repeats never press again: one hold = exactly one press().
  bool _onKey(KeyEvent e) {
    if (e.logicalKey != LogicalKeyboardKey.space || !mounted) return false;
    switch (e) {
      case KeyDownEvent():
        if (_spaceHeld) return true;
        if (_otherControlFocused() || !_enabled) return false;
        _spaceHeld = true;
        unawaited(_ctl.press());
        return true;
      case KeyRepeatEvent():
        return _spaceHeld;
      case KeyUpEvent():
        if (!_spaceHeld) return false;
        _spaceHeld = false;
        unawaited(_ctl.release());
        return true;
    }
    return false;
  }

  static bool _otherControlFocused() {
    final node = FocusManager.instance.primaryFocus;
    if (node == null || node is FocusScopeNode) return false;
    return true; // a text field, button or other focusable control
  }

  @override
  Widget build(BuildContext context) {
    final vm = context.vm;
    final presence = ref.watch(meetingPresenceProvider);
    final st = ref.watch(meetingControllerProvider);
    final user = ref.watch(sessionProvider.select((s) => s.user));
    final phase = pttScreenPhase(presence, st);
    final hostSpeaking = showHostSpeaking(st);
    var notice = presence is PresenceLive ? presence.recordingNotice.trim() : '';
    // Never show an unfilled configuration placeholder to Users.
    if (notice.contains('CHANGE_ME')) notice = '';
    final blocked = st.globalMute || st.mutedByHost || !st.micAvailable;
    _enabled = phase == PttScreenPhase.connected && !blocked;

    final logout = GlassPill(
      key: const Key('logout'),
      icon: Icons.logout,
      label: 'Log Out',
      onPressed: () async {
        await ref.read(recordingPlaybackProvider.notifier).stop();
        await ref.read(sessionProvider.notifier).logout();
      },
    );
    final body = _Body(
      phase: phase,
      st: st,
      enabled: _enabled,
      hostSpeaking: hostSpeaking,
      notice: notice,
      identity: user == null ? null : '${user.displayName} · ${user.publicUserId}',
    );

    return AnnotatedRegion<SystemUiOverlayStyle>(
      value: vm.isDark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark,
      child: Scaffold(
        backgroundColor: vm.bgBase,
        body: ObsidianBackdrop(
          child: Stack(
            fit: StackFit.expand,
            children: [
              SafeArea(
                child: LayoutBuilder(
                  builder: (context, box) {
                    final w = box.maxWidth;
                    final variant = RecordingsCardVariant.forScreenWidth(w);
                    if (variant == RecordingsCardVariant.web || variant == RecordingsCardVariant.fullscreen) {
                      // Web / large tablet: the card floats top-left, the button
                      // stays centred on the whole screen.
                      return Stack(
                        children: [
                          Positioned.fill(
                            child: Padding(padding: const EdgeInsets.only(top: 64), child: body),
                          ),
                          Positioned(
                            left: 16,
                            top: 16,
                            width: variant.width(w),
                            child: TodayRecordingsCard(variant: variant),
                          ),
                          Positioned(
                            right: 16,
                            top: 16,
                            child: Row(
                              mainAxisSize: MainAxisSize.min,
                              children: [const ThemePicker(), const SizedBox(width: 8), logout],
                            ),
                          ),
                        ],
                      );
                    }
                    // Phone / small tablet: card top-left above the button, Log Out to its right.
                    return Column(
                      children: [
                        Padding(
                          padding: const EdgeInsets.fromLTRB(16, 16, 16, 0),
                          child: Row(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Flexible(
                                child: Align(
                                  alignment: Alignment.topLeft,
                                  child: ConstrainedBox(
                                    constraints: BoxConstraints(maxWidth: variant.width(w)),
                                    child: TodayRecordingsCard(variant: variant),
                                  ),
                                ),
                              ),
                              const SizedBox(width: 12),
                              Column(
                                crossAxisAlignment: CrossAxisAlignment.end,
                                children: [logout, const SizedBox(height: 8), const ThemePicker()],
                              ),
                            ],
                          ),
                        ),
                        Expanded(child: body),
                      ],
                    );
                  },
                ),
              ),
              if (hostSpeaking)
                const Positioned.fill(
                  child: SafeArea(
                    child: Padding(padding: EdgeInsets.all(4), child: HostSpeakingBorder()),
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _Body extends ConsumerWidget {
  const _Body({
    required this.phase,
    required this.st,
    required this.enabled,
    required this.hostSpeaking,
    required this.notice,
    required this.identity,
  });

  final PttScreenPhase phase;
  final MeetingState st;
  final bool enabled;
  final bool hostSpeaking;
  final String notice;
  final String? identity;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final vm = context.vm;
    final ctl = ref.read(meetingControllerProvider.notifier);
    final connected = phase == PttScreenPhase.connected;
    final blocked = st.globalMute || st.mutedByHost || !st.micAvailable;
    // TALKING only once the server granted and the mic is published.
    final talking = connected && st.talk == TalkState.talking;
    final waiting = connected && st.talk == TalkState.requesting;

    final String title;
    String? sub;
    switch (phase) {
      case PttScreenPhase.waitingForHost:
        title = PttCopy.waitingForHost;
        sub = 'You will be connected automatically when your host starts the meeting.';
      case PttScreenPhase.connecting:
        title = PttCopy.connecting;
      case PttScreenPhase.reconnecting:
        title = PttCopy.reconnecting;
        sub = 'Your microphone is off until the connection is back.';
      case PttScreenPhase.offline:
        title = PttCopy.offline;
        sub = 'Check your internet connection.';
      case PttScreenPhase.connected:
        if (talking) {
          title = PttCopy.talking;
        } else if (waiting) {
          title = PttCopy.requesting;
        } else if (st.globalMute) {
          title = PttCopy.globalMute;
        } else if (st.mutedByHost) {
          title = PttCopy.mutedByHost;
        } else if (!st.micAvailable) {
          title = PttCopy.noMic;
        } else {
          title = PttCopy.listening;
        }
        sub = 'Your microphone is only on while you hold the button.';
    }
    final idleLabel = switch (phase) {
      PttScreenPhase.waitingForHost => 'WAITING',
      PttScreenPhase.connecting || PttScreenPhase.reconnecting => 'CONNECTING',
      PttScreenPhase.offline => 'OFFLINE',
      PttScreenPhase.connected => blocked ? 'MUTED' : 'PUSH TO TALK',
    };
    final (chipTitle, chipText, chipColor) = switch (phase) {
      PttScreenPhase.waitingForHost => (null, 'Waiting for Host', vm.textMuted),
      PttScreenPhase.connecting => (null, 'Connecting', vm.accentSecondary),
      PttScreenPhase.connected => ('LIVE', 'Connected', vm.accentPrimary),
      PttScreenPhase.reconnecting => ('LIVE', 'Reconnecting', vm.accentSecondary),
      PttScreenPhase.offline => (null, 'Offline', vm.error),
    };
    final screen = MediaQuery.sizeOf(context);

    return LayoutBuilder(
      builder: (context, box) {
        // Prototype sizes (stage/core/icon), scaled down only when space is short.
        final base = screen.width <= 560
            ? PttSizes.phone
            : screen.width >= 1280 && screen.height >= 760
            ? PttSizes.large
            : PttSizes.web;
        final k = math.min(1.0, math.min((box.maxWidth - 32) / base.stage, box.maxHeight * 0.55 / base.stage));
        final sizes = base.scaled(k.clamp(0.5, 1.0));
        return SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 16),
          child: ConstrainedBox(
            constraints: BoxConstraints(minHeight: math.max(0, box.maxHeight - 24)),
            child: Center(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 400),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    HostSpeakingIndicator(active: hostSpeaking),
                    const SizedBox(height: 8),
                    Semantics(
                      button: true,
                      enabled: enabled,
                      label: 'Hold to talk',
                      child: Listener(
                        onPointerDown: enabled ? (_) => ctl.press() : null,
                        onPointerUp: (_) => ctl.release(),
                        onPointerCancel: (_) => ctl.release(),
                        child: PttButton(
                          key: const Key('ptt'),
                          talking: talking,
                          waiting: waiting,
                          enabled: enabled,
                          idleLabel: idleLabel,
                          sizes: sizes,
                        ),
                      ),
                    ),
                    const SizedBox(height: 8),
                    Semantics(
                      liveRegion: true,
                      child: Text(
                        title,
                        key: const Key('status'),
                        textAlign: TextAlign.center,
                        style: TextStyle(color: vm.textPrimary, fontSize: 17, fontWeight: FontWeight.w600),
                      ),
                    ),
                    if (st.message != null) ...[
                      const SizedBox(height: 6),
                      Text(
                        st.message!,
                        key: const Key('message'),
                        textAlign: TextAlign.center,
                        style: TextStyle(color: vm.error, fontSize: 13),
                      ),
                    ] else if (sub != null) ...[
                      const SizedBox(height: 6),
                      Text(
                        sub,
                        textAlign: TextAlign.center,
                        style: TextStyle(color: vm.textSecondary, fontSize: 13),
                      ),
                    ],
                    const SizedBox(height: 12),
                    StatusChip(key: const Key('statusChip'), title: chipTitle, text: chipText, color: chipColor),
                    if (st.audioBlocked) ...[
                      const SizedBox(height: 16),
                      SizedBox(
                        width: 260,
                        child: GlassButton(
                          key: const Key('enableAudio'),
                          label: PttCopy.enableAudio,
                          onPressed: () => unawaited(ctl.enableAudio()),
                        ),
                      ),
                    ],
                    if (notice.isNotEmpty) ...[
                      const SizedBox(height: 16),
                      Row(
                        key: const Key('recordingNotice'),
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Padding(
                            padding: const EdgeInsets.only(top: 1),
                            child: Icon(Icons.info_outline, size: 14, color: vm.textMuted),
                          ),
                          const SizedBox(width: 6),
                          Flexible(
                            child: Text(notice, style: TextStyle(color: vm.textMuted, fontSize: 11.5)),
                          ),
                        ],
                      ),
                    ],
                    if (identity != null) ...[
                      const SizedBox(height: 12),
                      Text(
                        identity!,
                        textAlign: TextAlign.center,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(color: vm.textMuted, fontSize: 11.5),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ),
        );
      },
    );
  }
}
