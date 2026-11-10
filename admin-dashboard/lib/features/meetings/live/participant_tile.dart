import 'package:flutter/material.dart';

import '../meetings_repository.dart';
import 'meeting_theme.dart';
import 'participant_view.dart';

/// Animated equaliser shown only while a participant is speaking (one cheap
/// animation per *speaking* participant; idle tiles do not animate).
class SpeakingIndicator extends StatefulWidget {
  const SpeakingIndicator({super.key, this.color = MeetingColors.accent, this.size = 14});

  final Color color;
  final double size;

  @override
  State<SpeakingIndicator> createState() => _SpeakingIndicatorState();
}

class _SpeakingIndicatorState extends State<SpeakingIndicator> with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(vsync: this, duration: const Duration(milliseconds: 900))
    ..repeat(reverse: true);

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Semantics(
      label: 'Speaking',
      child: SizedBox(
        width: widget.size,
        height: widget.size,
        child: AnimatedBuilder(
          animation: _c,
          builder: (_, _) => Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              for (final phase in const [0.0, 0.5, 0.25])
                Container(
                  width: widget.size / 5,
                  height: widget.size * (0.35 + 0.65 * ((_c.value + phase) % 1.0)),
                  decoration: BoxDecoration(color: widget.color, borderRadius: BorderRadius.circular(2)),
                ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Circular avatar with initials; a cyan ring while speaking.
class ParticipantAvatar extends StatelessWidget {
  const ParticipantAvatar({super.key, required this.name, required this.speaking, this.size = 56, this.host = false});

  final String name;
  final bool speaking;
  final double size;
  final bool host;

  @override
  Widget build(BuildContext context) {
    return AnimatedContainer(
      duration: const Duration(milliseconds: 180),
      width: size,
      height: size,
      padding: const EdgeInsets.all(2),
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        border: Border.all(color: speaking ? MeetingColors.accent : Colors.transparent, width: 2),
      ),
      child: DecoratedBox(
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          gradient: LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: host
                ? const [MeetingColors.accent, MeetingColors.accent2]
                : const [Color(0xFF1E2532), Color(0xFF2A3344)],
          ),
        ),
        child: Center(
          child: Text(
            initialsOf(name),
            style: TextStyle(
              color: host ? MeetingColors.bg : MeetingColors.text,
              fontWeight: FontWeight.w600,
              fontSize: size * 0.32,
            ),
          ),
        ),
      ),
    );
  }
}

/// Small status line: mic icon + label, coloured by state.
class StatusBadge extends StatelessWidget {
  const StatusBadge({super.key, required this.status});

  final ParticipantStatus status;

  @override
  Widget build(BuildContext context) {
    final (icon, color) = switch (status) {
      ParticipantStatus.speaking => (Icons.mic, MeetingColors.accent),
      ParticipantStatus.mutedByHost => (Icons.mic_off, MeetingColors.muted),
      ParticipantStatus.mutedByAll => (Icons.mic_off, MeetingColors.muted),
      ParticipantStatus.listening => (Icons.headphones, MeetingColors.textMuted),
    };
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (status == ParticipantStatus.speaking)
          const SpeakingIndicator(size: 12)
        else
          Icon(icon, size: 13, color: color),
        const SizedBox(width: 5),
        Flexible(
          child: Text(
            status.label,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: color, fontSize: 11.5, fontWeight: FontWeight.w500),
          ),
        ),
      ],
    );
  }
}

/// One User in the gallery.
class ParticipantTile extends StatelessWidget {
  const ParticipantTile({super.key, required this.participant, required this.status});

  final Participant participant;
  final ParticipantStatus status;

  @override
  Widget build(BuildContext context) {
    final speaking = status == ParticipantStatus.speaking;
    return Semantics(
      container: true,
      label: '${participant.displayName}, ${participant.publicUserId}, ${status.label}',
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 180),
        decoration: meetingCard(highlight: speaking),
        padding: const EdgeInsets.fromLTRB(10, 12, 10, 10),
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            ParticipantAvatar(name: participant.displayName, speaking: speaking),
            const SizedBox(height: 10),
            Text(
              participant.displayName,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(color: MeetingColors.text, fontWeight: FontWeight.w600, fontSize: 13.5),
            ),
            const SizedBox(height: 2),
            Text(
              participant.publicUserId,
              maxLines: 1,
              style: const TextStyle(color: MeetingColors.textMuted, fontSize: 11),
            ),
            const SizedBox(height: 8),
            StatusBadge(status: status),
          ],
        ),
      ),
    );
  }
}

/// The Host's own tile: gradient avatar, HOST badge, microphone state. The
/// Host is unaffected by global User mute.
class HostParticipantTile extends StatelessWidget {
  const HostParticipantTile({super.key, required this.name, required this.audioOn, required this.micOn});

  final String name;

  /// The Host's audio connection is up.
  final bool audioOn;

  /// The Host's microphone is published (confirmed by LiveKit).
  final bool micOn;

  @override
  Widget build(BuildContext context) {
    final speaking = audioOn && micOn;
    final (icon, label, color) = !audioOn
        ? (Icons.headset_off, 'Audio not connected', MeetingColors.textMuted)
        : micOn
        ? (Icons.mic, 'Microphone on', MeetingColors.accent)
        : (Icons.mic_off, 'Microphone off', MeetingColors.textSec);
    return Semantics(
      container: true,
      label: 'Host, $name, $label',
      child: AnimatedContainer(
        key: const Key('host-tile'),
        duration: const Duration(milliseconds: 180),
        decoration: meetingCard(highlight: speaking).copyWith(
          gradient: const LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: [Color(0xFF0E1B26), Color(0xFF141533)],
          ),
          border: Border.all(
            color: speaking ? MeetingColors.accent : MeetingColors.accent2.withValues(alpha: 0.55),
            width: 1.5,
          ),
        ),
        padding: const EdgeInsets.fromLTRB(10, 12, 10, 10),
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            ParticipantAvatar(name: name, speaking: speaking, host: true),
            const SizedBox(height: 10),
            Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                Flexible(
                  child: Text(
                    name,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(color: MeetingColors.text, fontWeight: FontWeight.w600, fontSize: 13.5),
                  ),
                ),
                const SizedBox(width: 6),
                const HostBadge(),
              ],
            ),
            const SizedBox(height: 10),
            Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (speaking) const SpeakingIndicator(size: 12) else Icon(icon, size: 13, color: color),
                const SizedBox(width: 5),
                Flexible(
                  child: Text(
                    label,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(color: color, fontSize: 11.5, fontWeight: FontWeight.w500),
                  ),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class HostBadge extends StatelessWidget {
  const HostBadge({super.key});

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(6),
        gradient: const LinearGradient(colors: [MeetingColors.accent, MeetingColors.accent2]),
      ),
      child: const Text(
        'HOST',
        style: TextStyle(color: MeetingColors.bg, fontSize: 9.5, fontWeight: FontWeight.w800, letterSpacing: 0.8),
      ),
    );
  }
}
