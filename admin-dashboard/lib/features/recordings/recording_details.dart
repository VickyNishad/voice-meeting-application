import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../shared/widgets.dart';
import '../meetings/live/meeting_theme.dart';
import 'recording_list.dart';
import 'recording_models.dart';
import 'recording_theme.dart';
import 'recording_player.dart';

/// Restrained status pill; a spinner marks recordings still being processed.
class RecordingStatusBadge extends StatelessWidget {
  const RecordingStatusBadge(this.status, {super.key});
  final RecordingStatus status;

  @override
  Widget build(BuildContext context) {
    final color = switch (status) {
      RecordingStatus.ready => MeetingColors.ok,
      RecordingStatus.processing => MeetingColors.accent,
      RecordingStatus.pending => MeetingColors.textSec,
      RecordingStatus.failed => MeetingColors.live,
    };
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.1),
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: color.withValues(alpha: 0.3)),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          // Static icon, not a spinner: a page of processing rows would otherwise
          // repaint continuously.
          if (status == RecordingStatus.processing)
            Icon(Icons.autorenew_rounded, size: 11, color: color)
          else
            Container(
              width: 6,
              height: 6,
              decoration: BoxDecoration(color: color, shape: BoxShape.circle),
            ),
          const SizedBox(width: 6),
          Flexible(
            child: Text(
              status.label,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(color: color, fontSize: 11.5, fontWeight: FontWeight.w600),
            ),
          ),
        ],
      ),
    );
  }
}

/// Right-side details sheet. Shows only fields that are present.
Future<void> showRecordingDetails(BuildContext context, RecordingItem item) {
  return showGeneralDialog<void>(
    context: context,
    barrierDismissible: true,
    barrierLabel: 'Close details',
    barrierColor: const Color(0x99000000),
    transitionDuration: const Duration(milliseconds: 220),
    pageBuilder: (context, _, _) => Theme(
      data: recordingTheme(Theme.of(context)),
      child: Align(
        alignment: Alignment.centerRight,
        child: RecordingDetailsPanel(item: item),
      ),
    ),
    transitionBuilder: (context, a, _, child) => SlideTransition(
      position: Tween(
        begin: const Offset(0.08, 0),
        end: Offset.zero,
      ).animate(CurvedAnimation(parent: a, curve: Curves.easeOutCubic)),
      child: FadeTransition(opacity: a, child: child),
    ),
  );
}

class RecordingDetailsPanel extends ConsumerWidget {
  const RecordingDetailsPanel({super.key, required this.item});
  final RecordingItem item;

  Future<void> _delete(BuildContext context, RecordingDelete onDelete) async {
    final ok = await confirm(
      context,
      title: 'Delete this recording?',
      message: 'The recording is removed from the server for everyone who can access it. This cannot be undone.',
      confirmLabel: 'Delete',
      destructive: true,
    );
    if (!ok || !context.mounted) return;
    final messenger = ScaffoldMessenger.of(context);
    try {
      await onDelete(item);
      if (context.mounted) Navigator.of(context).pop();
      messenger.showSnackBar(const SnackBar(content: Text('Recording deleted.')));
    } catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(errorMessage(e))));
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final it = item;
    final player = ref.read(recordingPlayerProvider);
    final onDelete = ref.watch(recordingDeleteProvider);
    String dt(DateTime? t) {
      if (t == null) return '—';
      String two(int v) => v.toString().padLeft(2, '0');
      return '${t.year}-${two(t.month)}-${two(t.day)} ${two(t.hour)}:${two(t.minute)}:${two(t.second)}';
    }

    final ptt = it.kind == RecordingKind.ptt;
    final rows = <(String, String?, bool)>[
      if (ptt) ('PTT segment ID', it.pttSegmentId, true),
      if (ptt) ('User', it.userDisplayName, false),
      if (ptt) ('User ID', it.publicUserId, true),
      ('Meeting ID', it.meetingId, true),
      ('Recording ID', it.id, true),
      (ptt ? 'Started' : 'Meeting started', it.startedAt == null ? null : dt(it.startedAt), false),
      (ptt ? 'Ended' : 'Meeting ended', it.endedAt == null ? null : dt(it.endedAt), false),
      ('Duration', it.duration == null ? null : formatClock(it.duration), false),
      if (!ptt) ('Participants', it.participantCount?.toString(), false),
      ('File size', it.sizeBytes == null ? null : formatBytes(it.sizeBytes), false),
    ];
    return Material(
      key: const Key('recording-details'),
      color: MeetingColors.bgElevated,
      child: SafeArea(
        child: SizedBox(
          width: 420,
          height: double.infinity,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Container(
                padding: const EdgeInsets.fromLTRB(24, 20, 12, 20),
                decoration: const BoxDecoration(
                  border: Border(bottom: BorderSide(color: MeetingColors.border)),
                ),
                child: Row(
                  children: [
                    Container(
                      width: 44,
                      height: 44,
                      decoration: BoxDecoration(
                        color: MeetingColors.accent.withValues(alpha: 0.12),
                        borderRadius: BorderRadius.circular(12),
                      ),
                      child: Icon(
                        ptt ? Icons.record_voice_over_outlined : Icons.graphic_eq_rounded,
                        color: MeetingColors.accent,
                      ),
                    ),
                    const SizedBox(width: 14),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            ptt ? 'Individual PTT recording' : 'Complete meeting recording',
                            style: const TextStyle(
                              color: MeetingColors.text,
                              fontSize: 16,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          const SizedBox(height: 6),
                          RecordingStatusBadge(it.status),
                        ],
                      ),
                    ),
                    IconButton(
                      tooltip: 'Close',
                      icon: const Icon(Icons.close),
                      onPressed: () => Navigator.of(context).pop(),
                    ),
                  ],
                ),
              ),
              Expanded(
                child: ListView(
                  padding: const EdgeInsets.all(24),
                  children: [
                    if (ptt)
                      const _Note(
                        icon: Icons.hearing_outlined,
                        text:
                            'By design, a PTT recording contains only the Host and this User. That is enforced by the '
                            'backend recording pipeline, not by this screen.',
                      ),
                    if (it.status == RecordingStatus.failed)
                      const _Note(
                        icon: Icons.error_outline,
                        color: MeetingColors.live,
                        text: 'Recording failed. It cannot be played or downloaded.',
                      ),
                    if (it.status == RecordingStatus.processing || it.status == RecordingStatus.pending)
                      const _Note(
                        icon: Icons.hourglass_top_rounded,
                        text: 'Still processing. Playback and download become available when it is ready.',
                      ),
                    for (final (label, value, copy) in rows)
                      if (value != null) _Field(label: label, value: value, copyable: copy),
                  ],
                ),
              ),
              Container(
                padding: const EdgeInsets.all(20),
                decoration: const BoxDecoration(
                  border: Border(top: BorderSide(color: MeetingColors.border)),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: FilledButton.icon(
                            key: const Key('details-play'),
                            onPressed: it.status.playable
                                ? () {
                                    player.play(it);
                                    Navigator.of(context).pop();
                                  }
                                : null,
                            icon: const Icon(Icons.play_arrow_rounded),
                            label: const Text('Play'),
                          ),
                        ),
                        const SizedBox(width: 10),
                        Expanded(child: RecordingDownloadAction(item: it, label: true)),
                      ],
                    ),
                    if (onDelete != null) ...[
                      const SizedBox(height: 10),
                      TextButton.icon(
                        key: const Key('details-delete'),
                        style: TextButton.styleFrom(foregroundColor: MeetingColors.live),
                        icon: const Icon(Icons.delete_outline_rounded, size: 18),
                        label: const Text('Delete recording'),
                        onPressed: () => _delete(context, onDelete),
                      ),
                    ],
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _Note extends StatelessWidget {
  const _Note({required this.icon, required this.text, this.color = MeetingColors.accent});
  final IconData icon;
  final String text;
  final Color color;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: const EdgeInsets.only(bottom: 18),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.07),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: color.withValues(alpha: 0.22)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(icon, size: 18, color: color),
          const SizedBox(width: 10),
          Expanded(
            child: Text(text, style: const TextStyle(color: MeetingColors.textSec, fontSize: 12.5, height: 1.4)),
          ),
        ],
      ),
    );
  }
}

class _Field extends StatelessWidget {
  const _Field({required this.label, required this.value, required this.copyable});
  final String label;
  final String value;
  final bool copyable;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label.toUpperCase(),
            style: const TextStyle(
              color: MeetingColors.textMuted,
              fontSize: 10.5,
              fontWeight: FontWeight.w700,
              letterSpacing: 0.8,
            ),
          ),
          const SizedBox(height: 4),
          Row(
            children: [
              Expanded(
                child: SelectableText(value, style: const TextStyle(color: MeetingColors.text, fontSize: 13.5)),
              ),
              if (copyable)
                IconButton(
                  tooltip: 'Copy $label',
                  visualDensity: VisualDensity.compact,
                  iconSize: 15,
                  icon: const Icon(Icons.copy_rounded),
                  onPressed: () => Clipboard.setData(ClipboardData(text: value)),
                ),
            ],
          ),
        ],
      ),
    );
  }
}
