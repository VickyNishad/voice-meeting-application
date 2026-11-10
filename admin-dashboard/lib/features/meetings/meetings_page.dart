import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../app/theme/app_theme.dart';
import '../../core/errors/api_exception.dart';
import '../../shared/layout.dart';
import '../../shared/widgets.dart';
import 'host_controller.dart';
import 'live/live_meeting_view.dart';
import 'meetings_repository.dart';

/// Meetings for the Admin (Host): start a meeting, then run it from the live
/// meeting screen (gallery, management panel, controls).
class MeetingsPage extends ConsumerWidget {
  const MeetingsPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final st = ref.watch(hostControllerProvider);
    final ctl = ref.read(hostControllerProvider.notifier);
    final m = st.meeting;
    // A live meeting fills the content area with the dark meeting screen.
    if (m != null && !st.loading) return LiveMeetingView(meeting: m);
    return PageFrame(
      title: 'Meetings',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (st.error != null) ...[_ErrorWithHint(error: st.error!), const SizedBox(height: 16)],
          if (st.loading)
            const Padding(
              padding: EdgeInsets.all(32),
              child: Center(child: CircularProgressIndicator()),
            )
          else ...[
            _StartCard(busy: st.busy, onStart: ctl.start),
            const SizedBox(height: 20),
            const _History(),
          ],
        ],
      ),
    );
  }
}

class _ErrorWithHint extends StatelessWidget {
  const _ErrorWithHint({required this.error});
  final Object error;

  @override
  Widget build(BuildContext context) {
    final code = error is ApiException ? (error as ApiException).code : '';
    if (code == 'RETENTION_POLICY_REQUIRED' || code == 'RETENTION_POLICY_INVALID') {
      return NoticeBanner(
        warning: true,
        title: 'Recording retention policy required',
        message: '${errorMessage(error)} Ask your Super Admin to set your recording retention policy.',
      );
    }
    return ErrorBanner(error);
  }
}

/// "No meeting is running" hero with the Start button and how it works.
class _StartCard extends StatelessWidget {
  const _StartCard({required this.busy, required this.onStart});

  final bool busy;
  final VoidCallback onStart;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final scheme = Theme.of(context).colorScheme;
    final narrow = MediaQuery.sizeOf(context).width < 760;
    final intro = Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          width: 56,
          height: 56,
          decoration: BoxDecoration(
            gradient: Brand.markGradient,
            borderRadius: BorderRadius.circular(16),
            boxShadow: const [BoxShadow(color: Color(0x334F46E5), blurRadius: 16, offset: Offset(0, 6))],
          ),
          child: const Icon(Icons.mic_none_rounded, color: Colors.white, size: 28),
        ),
        const SizedBox(width: 18),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Container(
                    width: 8,
                    height: 8,
                    decoration: BoxDecoration(color: scheme.onSurfaceVariant, shape: BoxShape.circle),
                  ),
                  const SizedBox(width: 8),
                  Text('No meeting is running', style: text.titleLarge),
                ],
              ),
              const SizedBox(height: 6),
              Text(
                'Start a meeting to let your Users join. They see it in the VoiceMeeting app, hear you, '
                'and can talk while they hold their talk button.',
                style: text.bodyMedium?.copyWith(color: scheme.onSurfaceVariant),
              ),
            ],
          ),
        ),
      ],
    );
    final start = FilledButton.icon(
      key: const Key('start-meeting'),
      onPressed: busy ? null : onStart,
      style: FilledButton.styleFrom(
        minimumSize: const Size(0, ControlSize.large),
        padding: const EdgeInsets.symmetric(horizontal: Space.lg),
      ),
      icon: busy
          ? const SizedBox.square(dimension: 18, child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white))
          : const Icon(Icons.play_arrow_rounded),
      label: const Text('Start meeting'),
    );
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (narrow) ...[
              intro,
              const SizedBox(height: 16),
              Align(alignment: Alignment.centerLeft, child: start),
            ] else
              Row(
                children: [
                  Expanded(child: intro),
                  const SizedBox(width: 24),
                  start,
                ],
              ),
            const SizedBox(height: 22),
            Divider(color: scheme.outlineVariant),
            const SizedBox(height: 18),
            const Wrap(
              spacing: 28,
              runSpacing: 14,
              children: [
                _Step(n: 1, icon: Icons.play_circle_outline, text: 'You start the meeting'),
                _Step(n: 2, icon: Icons.phone_iphone_rounded, text: 'Users join from the app'),
                _Step(n: 3, icon: Icons.touch_app_outlined, text: 'They hold the button to talk'),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _Step extends StatelessWidget {
  const _Step({required this.n, required this.icon, required this.text});
  final int n;
  final IconData icon;
  final String text;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Container(
          width: 26,
          height: 26,
          alignment: Alignment.center,
          decoration: BoxDecoration(color: scheme.primaryContainer, shape: BoxShape.circle),
          child: Text(
            '$n',
            style: TextStyle(color: scheme.onPrimaryContainer, fontSize: 12, fontWeight: FontWeight.w700),
          ),
        ),
        const SizedBox(width: 10),
        Icon(icon, size: 18, color: scheme.onSurfaceVariant),
        const SizedBox(width: 6),
        Text(text, style: Theme.of(context).textTheme.bodyMedium),
      ],
    );
  }
}

/// Stats and table of the most recent meetings (from the meetings API).
class _History extends ConsumerStatefulWidget {
  const _History();

  @override
  ConsumerState<_History> createState() => _HistoryState();
}

class _HistoryState extends ConsumerState<_History> {
  late Future<List<Meeting>> _recent = ref.read(meetingsRepositoryProvider).recent();

  @override
  Widget build(BuildContext context) {
    return AsyncView<List<Meeting>>(
      future: _recent,
      onRetry: () => setState(() => _recent = ref.read(meetingsRepositoryProvider).recent()),
      cacheKey: 'meetings:recent',
      builder: (context, items) {
        final ended = items.where((m) => m.endedAt != null).toList();
        final avg = ended.isEmpty
            ? null
            : ended.map((m) => m.endedAt!.difference(m.startedAt)).reduce((a, b) => a + b) ~/ ended.length;
        final last = items.isEmpty ? null : items.map((m) => m.startedAt).reduce((a, b) => a.isAfter(b) ? a : b);
        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            LayoutBuilder(
              builder: (context, c) {
                final cols = c.maxWidth >= 720 ? 3 : 1;
                final w = (c.maxWidth - 16 * (cols - 1)) / cols;
                return Wrap(
                  spacing: 16,
                  runSpacing: 16,
                  children: [
                    SizedBox(
                      width: w,
                      child: _Stat(icon: Icons.event_note_outlined, label: 'Recent meetings', value: '${items.length}'),
                    ),
                    SizedBox(
                      width: w,
                      child: _Stat(icon: Icons.schedule, label: 'Last meeting', value: formatDateTime(last)),
                    ),
                    SizedBox(
                      width: w,
                      child: _Stat(
                        icon: Icons.timelapse,
                        label: 'Average length',
                        value: avg == null ? '—' : _duration(avg),
                      ),
                    ),
                  ],
                );
              },
            ),
            const SizedBox(height: 20),
            SectionCard(
              icon: Icons.history,
              title: 'Recent meetings',
              subtitle: 'Your latest ${items.isEmpty ? '' : '${items.length} '}meetings',
              child: items.isEmpty
                  ? Padding(
                      padding: const EdgeInsets.symmetric(vertical: 20),
                      child: Column(
                        children: [
                          Icon(Icons.event_busy_outlined, size: 36, color: Theme.of(context).colorScheme.outline),
                          const SizedBox(height: 8),
                          const Text('No meetings yet.'),
                        ],
                      ),
                    )
                  : WideTable(
                      child: DataTable(
                        horizontalMargin: 4,
                        columns: const [
                          DataColumn(label: Text('Started')),
                          DataColumn(label: Text('Ended')),
                          DataColumn(label: Text('Duration')),
                          DataColumn(label: Text('Status')),
                        ],
                        rows: [
                          for (final m in items)
                            DataRow(
                              cells: [
                                DataCell(Text(formatDateTime(m.startedAt))),
                                DataCell(Text(formatDateTime(m.endedAt))),
                                DataCell(Text(m.endedAt == null ? '—' : _duration(m.endedAt!.difference(m.startedAt)))),
                                DataCell(StatusChip(m.status)),
                              ],
                            ),
                        ],
                      ),
                    ),
            ),
          ],
        );
      },
    );
  }

  static String _duration(Duration d) {
    if (d.inHours > 0) return '${d.inHours} h ${d.inMinutes % 60} min';
    if (d.inMinutes > 0) return '${d.inMinutes} min';
    return '${d.inSeconds} s';
  }
}

class _Stat extends StatelessWidget {
  const _Stat({required this.icon, required this.label, required this.value});
  final IconData icon;
  final String label;
  final String value;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final text = Theme.of(context).textTheme;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(18),
        child: Row(
          children: [
            Container(
              width: 42,
              height: 42,
              decoration: BoxDecoration(color: scheme.primaryContainer, borderRadius: BorderRadius.circular(12)),
              child: Icon(icon, color: scheme.primary, size: 22),
            ),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(label, style: text.bodySmall?.copyWith(color: scheme.onSurfaceVariant)),
                  const SizedBox(height: 2),
                  Text(value, style: text.titleMedium, overflow: TextOverflow.ellipsis),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}
