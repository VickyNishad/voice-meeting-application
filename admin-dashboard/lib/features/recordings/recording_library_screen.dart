import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../shared/widgets.dart';
import '../meetings/live/meeting_theme.dart';
import 'audio_playback_panel.dart';
import 'recording_list.dart';
import 'recording_models.dart';
import 'recording_theme.dart';
import 'recording_player.dart';

/// Recording Library: two strictly separate tabs (complete meetings,
/// individual PTT) in the dark media-library style, inside the dashboard's
/// light page frame, with a persistent bottom player.
///
/// Phase B: not routed in the app. Only the isolated preview
/// (tool/preview/recording_library_preview.dart) shows it.
class RecordingLibraryScreen extends ConsumerStatefulWidget {
  const RecordingLibraryScreen({super.key, this.banner, this.initialTab = RecordingKind.complete, this.initialQuery});

  final RecordingKind initialTab;

  /// Starting filters for the tab of the same kind (e.g. from a deep link).
  final RecordingQuery? initialQuery;

  /// Optional notice above the library (the preview marks its sample data).
  final Widget? banner;

  @override
  ConsumerState<RecordingLibraryScreen> createState() => _RecordingLibraryScreenState();
}

class _RecordingLibraryScreenState extends ConsumerState<RecordingLibraryScreen> {
  late RecordingKind _tab = widget.initialTab;
  final _totals = <RecordingKind, int?>{};
  late final RecordingPlayer _player;

  @override
  void initState() {
    super.initState();
    // Captured now: providers cannot be read while the page is being disposed.
    _player = ref.read(recordingPlayerProvider);
  }

  @override
  void dispose() {
    // Leaving the page (or signing out) never leaves audio playing.
    _player.stop();
    super.dispose();
  }

  void _total(RecordingKind k, int? n) {
    if (_totals[k] != n) setState(() => _totals[k] = n);
  }

  @override
  Widget build(BuildContext context) {
    final total = _totals[_tab];
    return Column(
      children: [
        Expanded(
          child: PageFrame(
            title: 'Recordings',
            child: Theme(
              data: recordingTheme(Theme.of(context)),
              child: Container(
                padding: const EdgeInsets.all(22),
                decoration: BoxDecoration(
                  color: MeetingColors.bg,
                  borderRadius: BorderRadius.circular(18),
                  border: Border.all(color: MeetingColors.border),
                  boxShadow: const [BoxShadow(color: Color(0x330F172A), blurRadius: 24, offset: Offset(0, 10))],
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    if (widget.banner != null) ...[widget.banner!, const SizedBox(height: 18)],
                    Row(
                      children: [
                        const Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                'Recording library',
                                style: TextStyle(color: MeetingColors.text, fontSize: 20, fontWeight: FontWeight.w700),
                              ),
                              SizedBox(height: 4),
                              Text(
                                'Manage and access your meeting audio recordings.',
                                style: TextStyle(color: MeetingColors.textSec, fontSize: 13),
                              ),
                            ],
                          ),
                        ),
                        if (total != null)
                          _CountChip(
                            key: const Key('recordings-total'),
                            label:
                                '${_tab == RecordingKind.complete ? 'complete' : 'PTT'} recording${total == 1 ? '' : 's'}',
                            count: total,
                          ),
                      ],
                    ),
                    const SizedBox(height: 20),
                    RecordingTypeTabs(value: _tab, onChanged: (k) => setState(() => _tab = k)),
                    const SizedBox(height: 18),
                    // Both tabs stay mounted (each keeps its filters and page) but
                    // only the selected one is visible; they never share data.
                    IndexedStack(
                      index: _tab.index,
                      sizing: StackFit.loose,
                      children: [
                        for (final k in RecordingKind.values)
                          Visibility(
                            visible: k == _tab,
                            maintainState: true,
                            child: RecordingTabView(
                              key: PageStorageKey('recordings-${k.api}'),
                              kind: k,
                              initialQuery: widget.initialQuery?.kind == k ? widget.initialQuery : null,
                              onTotal: (n) => _total(k, n),
                            ),
                          ),
                      ],
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
        Theme(data: recordingTheme(Theme.of(context)), child: const AudioPlaybackPanel()),
      ],
    );
  }
}

class _CountChip extends StatelessWidget {
  const _CountChip({super.key, required this.label, required this.count});
  final String label;
  final int count;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
      decoration: BoxDecoration(
        color: MeetingColors.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: MeetingColors.border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            '$count',
            style: const TextStyle(color: MeetingColors.accent, fontSize: 18, fontWeight: FontWeight.w700),
          ),
          const SizedBox(width: 8),
          Text(label, style: const TextStyle(color: MeetingColors.textSec, fontSize: 12.5)),
        ],
      ),
    );
  }
}

/// Primary tabs: Complete Meetings | Individual PTT.
class RecordingTypeTabs extends StatelessWidget {
  const RecordingTypeTabs({super.key, required this.value, required this.onChanged});
  final RecordingKind value;
  final ValueChanged<RecordingKind> onChanged;

  @override
  Widget build(BuildContext context) {
    Widget tab(RecordingKind k, IconData icon, String label, String hint) {
      final on = k == value;
      return Expanded(
        child: Material(
          color: on ? MeetingColors.surface : Colors.transparent,
          borderRadius: BorderRadius.circular(12),
          child: InkWell(
            key: Key('tab-${k.api}'),
            borderRadius: BorderRadius.circular(12),
            onTap: () => onChanged(k),
            child: AnimatedContainer(
              duration: const Duration(milliseconds: 180),
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: on ? MeetingColors.accent.withValues(alpha: 0.6) : Colors.transparent),
                boxShadow: on ? const [BoxShadow(color: Color(0x2600E5FF), blurRadius: 16)] : null,
              ),
              child: Row(
                children: [
                  Icon(icon, size: 20, color: on ? MeetingColors.accent : MeetingColors.textMuted),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          label,
                          style: TextStyle(
                            color: on ? MeetingColors.text : MeetingColors.textSec,
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        Text(
                          hint,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(color: MeetingColors.textMuted, fontSize: 11.5),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      );
    }

    return Container(
      padding: const EdgeInsets.all(4),
      decoration: BoxDecoration(
        color: MeetingColors.bgElevated,
        borderRadius: BorderRadius.circular(15),
        border: Border.all(color: MeetingColors.border),
      ),
      child: Row(
        children: [
          tab(RecordingKind.complete, Icons.graphic_eq_rounded, 'Complete Meetings', 'One recording per meeting'),
          const SizedBox(width: 4),
          tab(RecordingKind.ptt, Icons.record_voice_over_outlined, 'Individual PTT', 'Host + one User per segment'),
        ],
      ),
    );
  }
}
