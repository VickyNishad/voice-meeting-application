import 'dart:async';

import 'package:flutter/material.dart';

import '../host_controller.dart';
import 'meeting_theme.dart';

/// Compact top bar: brand, LIVE, duration, participants / capacity, who is
/// speaking, and the Host's audio connection status.
class MeetingHeader extends StatelessWidget {
  const MeetingHeader({
    super.key,
    required this.startedAt,
    required this.participantCount,
    required this.capacityMax,
    required this.speakingCount,
    required this.audio,
  });

  final DateTime startedAt;
  final int participantCount;
  final int capacityMax;
  final int speakingCount;
  final AudioPhase audio;

  @override
  Widget build(BuildContext context) {
    return Container(
      height: 56,
      padding: const EdgeInsets.symmetric(horizontal: 16),
      decoration: const BoxDecoration(
        color: MeetingColors.bgElevated,
        border: Border(bottom: BorderSide(color: MeetingColors.border)),
      ),
      child: Row(
        children: [
          Container(
            width: 8,
            height: 8,
            decoration: const BoxDecoration(
              shape: BoxShape.circle,
              color: MeetingColors.accent,
              boxShadow: [BoxShadow(color: MeetingColors.accent, blurRadius: 8)],
            ),
          ),
          const SizedBox(width: 8),
          const Text(
            'VoiceMeeting',
            style: TextStyle(color: MeetingColors.text, fontWeight: FontWeight.w700, fontSize: 15, letterSpacing: -0.2),
          ),
          const SizedBox(width: 14),
          const _LivePill(),
          const SizedBox(width: 10),
          MeetingTimer(startedAt: startedAt),
          const SizedBox(width: 12),
          // Secondary facts scroll (never overflow) on narrow widths.
          Expanded(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              reverse: true,
              child: Row(
                spacing: 8,
                children: [
                  _Fact(
                    key: const Key('participant-count'),
                    icon: Icons.people_alt_outlined,
                    text: '$participantCount / $capacityMax',
                    tooltip: '$participantCount of $capacityMax Users connected',
                  ),
                  if (speakingCount > 0)
                    _Fact(
                      icon: Icons.graphic_eq,
                      text: '$speakingCount speaking',
                      color: MeetingColors.accent,
                      tooltip: 'Users whose audio is arriving now',
                    ),
                  MeetingStatusIndicator(audio: audio),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _LivePill extends StatelessWidget {
  const _LivePill();

  @override
  Widget build(BuildContext context) {
    return Semantics(
      label: 'Meeting is live',
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
        decoration: BoxDecoration(
          color: MeetingColors.live.withValues(alpha: 0.16),
          borderRadius: BorderRadius.circular(6),
          border: Border.all(color: MeetingColors.live.withValues(alpha: 0.6)),
        ),
        child: const Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(Icons.circle, size: 7, color: MeetingColors.live),
            SizedBox(width: 5),
            Text(
              'LIVE',
              style: TextStyle(color: MeetingColors.live, fontWeight: FontWeight.w800, fontSize: 11, letterSpacing: 1),
            ),
          ],
        ),
      ),
    );
  }
}

/// Meeting duration (rebuilds only itself, once per second).
class MeetingTimer extends StatefulWidget {
  const MeetingTimer({super.key, required this.startedAt});

  final DateTime startedAt;

  @override
  State<MeetingTimer> createState() => _MeetingTimerState();
}

class _MeetingTimerState extends State<MeetingTimer> {
  late final Timer _t = Timer.periodic(const Duration(seconds: 1), (_) => setState(() {}));

  @override
  void dispose() {
    _t.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final d = DateTime.now().difference(widget.startedAt);
    return Text(
      formatDuration(d.isNegative ? Duration.zero : d),
      key: const Key('meeting-duration'),
      style: const TextStyle(color: MeetingColors.textSec, fontSize: 13, fontFeatures: [FontFeature.tabularFigures()]),
    );
  }
}

/// "05:07" or "1:02:03".
String formatDuration(Duration d) {
  String two(int n) => n.toString().padLeft(2, '0');
  final h = d.inHours;
  final m = d.inMinutes.remainder(60);
  final s = d.inSeconds.remainder(60);
  return h > 0 ? '$h:${two(m)}:${two(s)}' : '${two(m)}:${two(s)}';
}

class _Fact extends StatelessWidget {
  const _Fact({
    super.key,
    required this.icon,
    required this.text,
    required this.tooltip,
    this.color = MeetingColors.textSec,
  });

  final IconData icon;
  final String text;
  final String tooltip;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: tooltip,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
        decoration: BoxDecoration(
          color: MeetingColors.surface,
          borderRadius: BorderRadius.circular(8),
          border: Border.all(color: MeetingColors.border),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 14, color: color),
            const SizedBox(width: 6),
            Text(
              text,
              style: TextStyle(color: color, fontSize: 12, fontWeight: FontWeight.w600),
            ),
          ],
        ),
      ),
    );
  }
}

/// The Host's audio connection (the states the Host audio client reports).
class MeetingStatusIndicator extends StatelessWidget {
  const MeetingStatusIndicator({super.key, required this.audio});

  final AudioPhase audio;

  @override
  Widget build(BuildContext context) {
    final (label, color) = switch (audio) {
      AudioPhase.on => ('Audio connected', MeetingColors.ok),
      AudioPhase.connecting => ('Connecting…', MeetingColors.muted),
      AudioPhase.failed => ('Connection failed', MeetingColors.live),
      AudioPhase.off => ('Audio not connected', MeetingColors.textMuted),
    };
    return _Fact(
      key: const Key('audio-status'),
      icon: Icons.circle,
      text: label,
      color: color,
      tooltip: 'Your audio connection',
    );
  }
}
