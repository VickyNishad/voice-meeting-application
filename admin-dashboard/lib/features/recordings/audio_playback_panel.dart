import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../meetings/live/meeting_theme.dart';
import 'recording_list.dart';
import 'recording_models.dart';
import 'recording_player.dart';

/// Persistent bottom player. Shows the player's own copy of the recording's
/// metadata, so it stays correct while tabs, filters and pages change.
class AudioPlaybackPanel extends ConsumerWidget {
  const AudioPlaybackPanel({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final p = ref.watch(recordingPlayerProvider);
    return ListenableBuilder(
      listenable: p,
      builder: (context, _) {
        final it = p.current;
        return AnimatedSize(
          duration: const Duration(milliseconds: 220),
          curve: Curves.easeOutCubic,
          alignment: Alignment.bottomCenter,
          child: it == null ? const SizedBox(width: double.infinity) : _Panel(p: p, it: it),
        );
      },
    );
  }
}

class _Panel extends StatelessWidget {
  const _Panel({required this.p, required this.it});
  final RecordingPlayer p;
  final RecordingItem it;

  @override
  Widget build(BuildContext context) {
    final ptt = it.kind == RecordingKind.ptt;
    final total = p.duration ?? it.duration ?? Duration.zero;
    final pos = p.position > total ? total : p.position;
    final busy = p.phase == PlaybackPhase.loading;
    final err = p.phase == PlaybackPhase.error;
    final wide = MediaQuery.sizeOf(context).width >= 1200;

    final info = Row(
      children: [
        Container(
          width: 44,
          height: 44,
          decoration: BoxDecoration(
            color: MeetingColors.accent.withValues(alpha: 0.12),
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: MeetingColors.accent.withValues(alpha: 0.25)),
          ),
          child: Icon(
            ptt ? Icons.record_voice_over_outlined : Icons.graphic_eq_rounded,
            color: MeetingColors.accent,
            size: 22,
          ),
        ),
        const SizedBox(width: 12),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                ptt ? (it.userDisplayName ?? 'PTT recording') : 'Meeting ${_short(it.meetingId)}',
                key: const Key('player-title'),
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(color: MeetingColors.text, fontSize: 14, fontWeight: FontWeight.w600),
              ),
              const SizedBox(height: 2),
              Text(
                ptt
                    ? 'Individual PTT · ${it.publicUserId ?? ''} · Meeting ${_short(it.meetingId)}'
                    : 'Complete meeting recording',
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(color: MeetingColors.textMuted, fontSize: 12),
              ),
            ],
          ),
        ),
      ],
    );

    final controls = Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Row(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            IconButton(
              tooltip: 'Back 10 seconds',
              onPressed: err || busy ? null : () => p.seek(pos - const Duration(seconds: 10)),
              icon: const Icon(Icons.replay_10_rounded),
            ),
            const SizedBox(width: 6),
            _MainButton(p: p, it: it),
            const SizedBox(width: 6),
            IconButton(
              tooltip: 'Forward 10 seconds',
              onPressed: err || busy ? null : () => p.seek(pos + const Duration(seconds: 10)),
              icon: const Icon(Icons.forward_10_rounded),
            ),
          ],
        ),
        if (err)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Text(
              p.error ?? 'This recording cannot be played.',
              key: const Key('player-error'),
              textAlign: TextAlign.center,
              style: const TextStyle(color: MeetingColors.live, fontSize: 12.5),
            ),
          )
        else
          Row(
            children: [
              _Time(busy ? '--:--' : formatClock(pos)),
              Expanded(
                child: SliderTheme(
                  data: SliderTheme.of(context).copyWith(
                    trackHeight: 3,
                    activeTrackColor: MeetingColors.accent,
                    inactiveTrackColor: MeetingColors.surfaceHigh,
                    thumbColor: MeetingColors.accent,
                    overlayColor: MeetingColors.accent.withValues(alpha: 0.12),
                    thumbShape: const RoundSliderThumbShape(enabledThumbRadius: 6),
                  ),
                  child: Slider(
                    key: const Key('player-seek'),
                    value: total.inMilliseconds == 0 ? 0 : pos.inMilliseconds / total.inMilliseconds,
                    onChanged: busy || total == Duration.zero
                        ? null
                        : (v) => p.seek(Duration(milliseconds: (v * total.inMilliseconds).round())),
                  ),
                ),
              ),
              _Time(formatClock(total)),
            ],
          ),
      ],
    );

    final side = Row(
      mainAxisAlignment: MainAxisAlignment.end,
      children: [
        Icon(
          p.volume == 0 ? Icons.volume_off_rounded : Icons.volume_up_rounded,
          size: 19,
          color: MeetingColors.textSec,
        ),
        SizedBox(
          width: 110,
          child: SliderTheme(
            data: SliderTheme.of(context).copyWith(
              trackHeight: 2,
              activeTrackColor: MeetingColors.textSec,
              inactiveTrackColor: MeetingColors.surfaceHigh,
              thumbColor: MeetingColors.text,
              thumbShape: const RoundSliderThumbShape(enabledThumbRadius: 5),
            ),
            child: Slider(key: const Key('player-volume'), value: p.volume, onChanged: p.setVolume),
          ),
        ),
        RecordingDownloadAction(item: it, inPlayer: true),
        IconButton(
          key: const Key('player-close'),
          tooltip: 'Close player',
          icon: const Icon(Icons.close_rounded, size: 20),
          onPressed: p.stop,
        ),
      ],
    );

    return Container(
      key: const Key('player-panel'),
      padding: const EdgeInsets.fromLTRB(20, 12, 16, 12),
      decoration: const BoxDecoration(
        color: MeetingColors.bgElevated,
        border: Border(top: BorderSide(color: MeetingColors.borderStrong)),
        boxShadow: [BoxShadow(color: Color(0x66000000), blurRadius: 24, offset: Offset(0, -6))],
      ),
      child: SafeArea(
        top: false,
        child: wide
            ? Row(
                children: [
                  Expanded(flex: 4, child: info),
                  const SizedBox(width: 20),
                  Expanded(flex: 6, child: controls),
                  const SizedBox(width: 20),
                  Expanded(flex: 4, child: side),
                ],
              )
            : Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Row(
                    children: [
                      Expanded(child: info),
                      RecordingDownloadAction(item: it, inPlayer: true),
                      IconButton(
                        tooltip: 'Close player',
                        icon: const Icon(Icons.close_rounded, size: 20),
                        onPressed: p.stop,
                      ),
                    ],
                  ),
                  controls,
                ],
              ),
      ),
    );
  }
}

class _MainButton extends StatelessWidget {
  const _MainButton({required this.p, required this.it});
  final RecordingPlayer p;
  final RecordingItem it;

  @override
  Widget build(BuildContext context) {
    final (icon, tip, action) = switch (p.phase) {
      PlaybackPhase.playing => (Icons.pause_rounded, 'Pause', p.pause),
      PlaybackPhase.paused => (Icons.play_arrow_rounded, 'Resume', p.resume),
      PlaybackPhase.ended => (Icons.replay_rounded, 'Play again', () => p.play(it)),
      PlaybackPhase.error => (Icons.refresh_rounded, 'Try again', () => p.play(it)),
      _ => (Icons.play_arrow_rounded, 'Play', null),
    };
    return Tooltip(
      message: p.phase == PlaybackPhase.loading ? 'Loading…' : tip,
      child: Material(
        color: MeetingColors.accent,
        shape: const CircleBorder(),
        child: InkWell(
          key: const Key('player-toggle'),
          customBorder: const CircleBorder(),
          onTap: action,
          child: SizedBox.square(
            dimension: 46,
            child: p.phase == PlaybackPhase.loading
                ? const Padding(
                    padding: EdgeInsets.all(13),
                    child: CircularProgressIndicator(strokeWidth: 2.2, color: MeetingColors.bg),
                  )
                : Icon(icon, color: MeetingColors.bg, size: 26),
          ),
        ),
      ),
    );
  }
}

class _Time extends StatelessWidget {
  const _Time(this.t);
  final String t;

  @override
  Widget build(BuildContext context) => SizedBox(
    width: 52,
    child: Text(
      t,
      textAlign: TextAlign.center,
      style: const TextStyle(color: MeetingColors.textSec, fontSize: 12, fontFeatures: [FontFeature.tabularFigures()]),
    ),
  );
}

String _short(String id) => id.length <= 12 ? id : '${id.substring(0, 8)}…';
