import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../shared/layout.dart';
import '../../shared/widgets.dart';
import '../meetings/live/meeting_theme.dart';
import 'recording_details.dart';
import 'recording_models.dart';
import 'recording_theme.dart';
import 'recording_player.dart';

/// One tab of the library: its own filters, paging and requests. Each tab
/// talks only to the source of its own [kind], so the lists never mix.
class RecordingTabView extends ConsumerStatefulWidget {
  const RecordingTabView({super.key, required this.kind, this.onTotal, this.initialQuery});

  final RecordingQuery? initialQuery;

  final RecordingKind kind;

  /// Reports the total of the current (filtered) result for the header.
  final ValueChanged<int?>? onTotal;

  static const searchDebounce = Duration(milliseconds: 350);

  @override
  ConsumerState<RecordingTabView> createState() => _RecordingTabViewState();
}

class _RecordingTabViewState extends ConsumerState<RecordingTabView> {
  late RecordingQuery _query = widget.initialQuery ?? RecordingQuery(kind: widget.kind);
  late final _search = TextEditingController(text: _query.search);
  Timer? _debounce;
  RecordingPage? _page;
  Object? _error;
  bool _loading = true;
  int _request = 0;

  RecordingSource get _source =>
      ref.read(widget.kind == RecordingKind.complete ? completeRecordingSourceProvider : pttRecordingSourceProvider);

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _search.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    final id = ++_request;
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final p = await _source.list(_query);
      // A newer request (typing, paging) supersedes this one.
      if (!mounted || id != _request) return;
      setState(() {
        _page = p;
        _loading = false;
      });
      widget.onTotal?.call(p.total);
    } catch (e) {
      if (!mounted || id != _request) return;
      setState(() {
        _error = e;
        _loading = false;
      });
    }
  }

  void _apply(RecordingQuery q) {
    _query = q;
    _load();
  }

  void _onSearch(String v) {
    _debounce?.cancel();
    _debounce = Timer(RecordingTabView.searchDebounce, () => _apply(_query.copyWith(search: v.trim(), page: 1)));
  }

  Future<void> _pickRange() async {
    final now = DateTime.now();
    final r = await showDateRangePicker(
      context: context,
      firstDate: DateTime(now.year - 5),
      lastDate: now,
      initialDateRange: _query.from == null ? null : DateTimeRange(start: _query.from!, end: _query.to ?? now),
      builder: (context, child) => Theme(data: recordingTheme(Theme.of(context)), child: child!),
    );
    if (r != null) _apply(_query.copyWith(preset: DatePreset.custom, from: r.start, to: r.end, page: 1));
  }

  void _clearFilters() {
    _search.clear();
    _apply(RecordingQuery(kind: widget.kind, sort: _query.sort));
  }

  @override
  Widget build(BuildContext context) {
    // Reload (keeping the current rows visible) after a delete.
    ref.listen(recordingsVersionProvider, (_, _) => _load());
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _Toolbar(
          kind: widget.kind,
          query: _query,
          search: _search,
          onSearch: _onSearch,
          onPreset: (p) => p == DatePreset.custom
              ? _pickRange()
              : _apply(
                  RecordingQuery(
                    kind: widget.kind,
                    search: _query.search,
                    preset: p,
                    status: _query.status,
                    sort: _query.sort,
                  ),
                ),
          onStatus: (s) => _apply(_query.copyWith(status: s, clearStatus: s == null, page: 1)),
          onSort: (s) => _apply(_query.copyWith(sort: s, page: 1)),
        ),
        const SizedBox(height: 14),
        _body(),
      ],
    );
  }

  Widget _body() {
    final page = _page;
    if (_error != null && page == null) return _ErrorState(error: _error!, onRetry: _load);
    if (page == null) return const RecordingLoadingState();
    if (page.items.isEmpty && !_loading) {
      return RecordingEmptyState(kind: widget.kind, filtered: _query.filtered, onClear: _clearFilters);
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (_error != null) ...[_ErrorState(error: _error!, onRetry: _load, compact: true), const SizedBox(height: 10)],
        Stack(
          children: [
            AnimatedOpacity(
              opacity: _loading ? 0.55 : 1,
              duration: const Duration(milliseconds: 150),
              child: _RecordingTable(kind: widget.kind, items: page.items),
            ),
            if (_loading)
              const Positioned(
                left: 0,
                right: 0,
                top: 0,
                child: LinearProgressIndicator(minHeight: 2, key: Key('recordings-refreshing')),
              ),
          ],
        ),
        const SizedBox(height: 12),
        _Pager(
          page: page,
          onPage: (n) => _apply(_query.copyWith(page: n)),
        ),
      ],
    );
  }
}

// ----------------------------------------------------------------- toolbar

class _Toolbar extends StatelessWidget {
  const _Toolbar({
    required this.kind,
    required this.query,
    required this.search,
    required this.onSearch,
    required this.onPreset,
    required this.onStatus,
    required this.onSort,
  });

  final RecordingKind kind;
  final RecordingQuery query;
  final TextEditingController search;
  final ValueChanged<String> onSearch;
  final ValueChanged<DatePreset> onPreset;
  final ValueChanged<RecordingStatus?> onStatus;
  final ValueChanged<RecordingSort> onSort;

  @override
  Widget build(BuildContext context) {
    final hint = kind == RecordingKind.complete
        ? 'Search by meeting ID'
        : 'Search user name, User ID, meeting or segment ID';
    String rangeLabel() {
      if (query.preset != DatePreset.custom || query.from == null) return 'Custom';
      String d(DateTime t) => '${t.day} ${_months[t.month - 1]}';
      return '${d(query.from!)} – ${d(query.to ?? query.from!)}';
    }

    final field = TextField(
      key: Key('recordings-search-${kind.api}'),
      controller: search,
      onChanged: onSearch,
      style: const TextStyle(color: MeetingColors.text, fontSize: 13.5),
      decoration: InputDecoration(
        hintText: hint,
        prefixIcon: const Icon(Icons.search, size: 20),
        suffixIcon: ValueListenableBuilder(
          valueListenable: search,
          builder: (context, v, _) => v.text.isEmpty
              ? const SizedBox.shrink()
              : IconButton(
                  tooltip: 'Clear search',
                  icon: const Icon(Icons.close, size: 18),
                  onPressed: () {
                    search.clear();
                    onSearch('');
                  },
                ),
        ),
      ),
    );
    final filters = <Widget>[
      _Segmented<DatePreset>(
        keyPrefix: 'date',
        value: query.preset,
        options: [
          (DatePreset.all, 'All time'),
          (DatePreset.today, 'Today'),
          (DatePreset.last7, '7 days'),
          (DatePreset.last30, '30 days'),
          (DatePreset.custom, rangeLabel()),
        ],
        icons: const {DatePreset.custom: Icons.date_range_outlined},
        onChanged: onPreset,
      ),
      _Dropdown<RecordingStatus?>(
        key: const Key('recordings-status'),
        icon: Icons.filter_list,
        value: query.status,
        items: [(null, 'All statuses'), for (final s in RecordingStatus.values) (s, s.label)],
        onChanged: onStatus,
      ),
      _Dropdown<RecordingSort>(
        key: const Key('recordings-sort'),
        icon: Icons.swap_vert,
        value: query.sort,
        items: [for (final s in RecordingSort.values) (s, s.label)],
        onChanged: (s) => onSort(s ?? RecordingSort.newest),
      ),
    ];
    // One row on wide screens (search takes the free space); wraps on narrow ones.
    return LayoutBuilder(
      builder: (context, c) => c.maxWidth >= 1040
          ? Row(
              children: [
                Expanded(child: field),
                for (final w in filters) Padding(padding: const EdgeInsets.only(left: 10), child: w),
              ],
            )
          : Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,

              children: [
                field,
                const SizedBox(height: 10),
                Wrap(spacing: 10, runSpacing: 10, children: filters),
              ],
            ),
    );
  }
}

const _months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

class _Segmented<T> extends StatelessWidget {
  const _Segmented({
    required this.keyPrefix,
    required this.value,
    required this.options,
    required this.onChanged,
    this.icons = const {},
  });

  final String keyPrefix;
  final T value;
  final List<(T, String)> options;
  final Map<T, IconData> icons;
  final ValueChanged<T> onChanged;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.all(3),
      decoration: BoxDecoration(
        color: MeetingColors.bgElevated,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: MeetingColors.border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          for (final (v, label) in options)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 1),
              child: Material(
                color: v == value ? MeetingColors.accent.withValues(alpha: 0.14) : Colors.transparent,
                borderRadius: BorderRadius.circular(8),
                child: InkWell(
                  key: Key('$keyPrefix-${(v as Enum).name}'),
                  borderRadius: BorderRadius.circular(8),
                  onTap: () => onChanged(v),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 8),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (icons[v] != null) ...[
                          Icon(icons[v], size: 15, color: v == value ? MeetingColors.accent : MeetingColors.textSec),
                          const SizedBox(width: 5),
                        ],
                        Text(
                          label,
                          style: TextStyle(
                            fontSize: 12.5,
                            fontWeight: v == value ? FontWeight.w600 : FontWeight.w500,
                            color: v == value ? MeetingColors.accent : MeetingColors.textSec,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

class _Dropdown<T> extends StatelessWidget {
  const _Dropdown({super.key, required this.icon, required this.value, required this.items, required this.onChanged});

  final IconData icon;
  final T value;
  final List<(T, String)> items;
  final ValueChanged<T?> onChanged;

  @override
  Widget build(BuildContext context) {
    final label = items.firstWhere((e) => e.$1 == value, orElse: () => items.first).$2;
    return PopupMenuButton<int>(
      tooltip: '',
      color: MeetingColors.surfaceHigh,
      position: PopupMenuPosition.under,
      onSelected: (i) => onChanged(items[i].$1),
      itemBuilder: (_) => [
        for (var i = 0; i < items.length; i++)
          PopupMenuItem(
            value: i,
            height: 40,
            child: Row(
              children: [
                SizedBox(
                  width: 22,
                  child: items[i].$1 == value ? const Icon(Icons.check, size: 16, color: MeetingColors.accent) : null,
                ),
                Text(items[i].$2, style: const TextStyle(color: MeetingColors.text, fontSize: 13)),
              ],
            ),
          ),
      ],
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        decoration: BoxDecoration(
          color: MeetingColors.bgElevated,
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: MeetingColors.border),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, size: 17, color: MeetingColors.textSec),
            const SizedBox(width: 8),
            Text(
              label,
              style: const TextStyle(color: MeetingColors.text, fontSize: 13, fontWeight: FontWeight.w500),
            ),
            const SizedBox(width: 4),
            const Icon(Icons.expand_more, size: 18, color: MeetingColors.textMuted),
          ],
        ),
      ),
    );
  }
}

// ----------------------------------------------------------------- table

class _Col {
  const _Col(this.label, this.flex, {this.minWidth = 0});
  final String label;
  final int flex;

  /// Hidden below this list width.
  final double minWidth;
}

class _RecordingTable extends ConsumerWidget {
  const _RecordingTable({required this.kind, required this.items});

  final RecordingKind kind;
  final List<RecordingItem> items;

  static const _complete = [
    _Col('Meeting', 26),
    _Col('Date & time', 18),
    _Col('Duration', 10),
    _Col('Participants', 11, minWidth: 820),
    _Col('Size', 9, minWidth: 720),
    _Col('Status', 12),
  ];

  static const _ptt = [
    _Col('User', 24),
    _Col('Recording ID', 19, minWidth: 900),
    _Col('Meeting', 16, minWidth: 780),
    _Col('Date & time', 17),
    _Col('Duration', 9),
    _Col('Size', 9, minWidth: 980),
    _Col('Status', 12),
  ];

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final player = ref.watch(recordingPlayerProvider);
    return LayoutBuilder(
      builder: (context, c) {
        final all = kind == RecordingKind.complete ? _complete : _ptt;
        final shown = [for (final col in all) c.maxWidth >= col.minWidth];
        return Container(
          decoration: meetingCard(radius: 14),
          clipBehavior: Clip.antiAlias,
          child: Column(
            children: [
              // Header row.
              Container(
                color: MeetingColors.bgElevated,
                padding: const EdgeInsets.fromLTRB(16, 12, 12, 12),
                child: Row(
                  children: [
                    const SizedBox(width: 50),
                    for (var i = 0; i < all.length; i++)
                      if (shown[i])
                        Expanded(
                          flex: all[i].flex,
                          child: Text(
                            all[i].label.toUpperCase(),
                            style: const TextStyle(
                              color: MeetingColors.textMuted,
                              fontSize: 11,
                              fontWeight: FontWeight.w700,
                              letterSpacing: 0.8,
                            ),
                          ),
                        ),
                    const SizedBox(width: 148),
                  ],
                ),
              ),
              ListenableBuilder(
                listenable: player,
                builder: (context, _) => ListView.separated(
                  shrinkWrap: true,
                  physics: const NeverScrollableScrollPhysics(),
                  itemCount: items.length,
                  separatorBuilder: (_, _) => const Divider(height: 1, color: MeetingColors.border),
                  itemBuilder: (context, i) => RecordingListItem(
                    key: ValueKey(items[i].id),
                    item: items[i],
                    shown: shown,
                    flexes: [for (final col in all) col.flex],
                    active: player.current?.id == items[i].id,
                    playing: player.current?.id == items[i].id && player.phase == PlaybackPhase.playing,
                  ),
                ),
              ),
            ],
          ),
        );
      },
    );
  }
}

class RecordingListItem extends ConsumerStatefulWidget {
  const RecordingListItem({
    super.key,
    required this.item,
    required this.shown,
    required this.flexes,
    required this.active,
    required this.playing,
  });

  final RecordingItem item;
  final List<bool> shown;
  final List<int> flexes;
  final bool active;
  final bool playing;

  @override
  ConsumerState<RecordingListItem> createState() => _RecordingListItemState();
}

class _RecordingListItemState extends ConsumerState<RecordingListItem> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final it = widget.item;
    final player = ref.read(recordingPlayerProvider);
    final ready = it.status.playable;
    final cells = it.kind == RecordingKind.complete
        ? <Widget>[
            _Primary(
              title: it.meetingCode ?? 'Meeting ${_shortId(it.meetingId)}',
              subtitle: 'Complete recording',
              icon: Icons.graphic_eq_rounded,
            ),
            _DateCell(it.when),
            _Text(formatClock(it.duration), mono: true),
            _Text(it.participantCount == null ? '—' : '${it.participantCount}'),
            _Text(formatBytes(it.sizeBytes)),
            Align(alignment: Alignment.centerLeft, child: RecordingStatusBadge(it.status)),
          ]
        : <Widget>[
            Row(
              children: [
                InitialsAvatar(it.userDisplayName ?? '?', size: 32),
                const SizedBox(width: 10),
                Expanded(
                  child: _Primary(title: it.userDisplayName ?? 'User', subtitle: it.publicUserId ?? '—'),
                ),
              ],
            ),
            _Text(it.code ?? _shortId(it.pttSegmentId ?? it.id), mono: true),
            _Text(it.meetingCode ?? _shortId(it.meetingId), mono: true),
            _DateCell(it.when),
            _Text(formatClock(it.duration), mono: true),
            _Text(formatBytes(it.sizeBytes)),
            Align(alignment: Alignment.centerLeft, child: RecordingStatusBadge(it.status)),
          ];
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 120),
        decoration: BoxDecoration(
          color: widget.active
              ? MeetingColors.accent.withValues(alpha: 0.07)
              : _hover
              ? MeetingColors.surfaceHigh
              : Colors.transparent,
          border: Border(left: BorderSide(color: widget.active ? MeetingColors.accent : Colors.transparent, width: 3)),
        ),
        padding: const EdgeInsets.fromLTRB(13, 10, 12, 10),
        child: Row(
          children: [
            _PlayButton(
              key: Key('play-${it.id}'),
              enabled: ready,
              playing: widget.playing,
              onTap: () {
                if (widget.playing) {
                  player.pause();
                } else if (widget.active && player.phase == PlaybackPhase.paused) {
                  player.resume();
                } else {
                  player.play(it);
                }
              },
            ),
            const SizedBox(width: 14),
            for (var i = 0; i < cells.length; i++)
              if (widget.shown[i]) Expanded(flex: widget.flexes[i], child: cells[i]),
            SizedBox(
              width: 148,
              child: Row(
                mainAxisAlignment: MainAxisAlignment.end,
                children: [
                  RecordingDownloadAction(item: it),
                  RecordingDeleteAction(item: it),
                  IconButton(
                    key: Key('details-${it.id}'),
                    tooltip: 'Recording details',
                    icon: const Icon(Icons.info_outline, size: 19),
                    onPressed: () => showRecordingDetails(context, it),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

String _shortId(String id) => id.length <= 12 ? id : '${id.substring(0, 8)}…';

class _Primary extends StatelessWidget {
  const _Primary({required this.title, required this.subtitle, this.icon});
  final String title;
  final String subtitle;
  final IconData? icon;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        Text(
          title,
          overflow: TextOverflow.ellipsis,
          style: const TextStyle(color: MeetingColors.text, fontSize: 13.5, fontWeight: FontWeight.w600),
        ),
        const SizedBox(height: 2),
        Text(
          subtitle,
          overflow: TextOverflow.ellipsis,
          style: const TextStyle(color: MeetingColors.textMuted, fontSize: 12),
        ),
      ],
    );
  }
}

class _DateCell extends StatelessWidget {
  const _DateCell(this.t);
  final DateTime t;

  @override
  Widget build(BuildContext context) {
    String two(int v) => v.toString().padLeft(2, '0');
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        Text(
          '${t.day} ${_months[t.month - 1]} ${t.year}',
          style: const TextStyle(color: MeetingColors.text, fontSize: 13),
        ),
        const SizedBox(height: 2),
        Text('${two(t.hour)}:${two(t.minute)}', style: const TextStyle(color: MeetingColors.textMuted, fontSize: 12)),
      ],
    );
  }
}

class _Text extends StatelessWidget {
  const _Text(this.text, {this.mono = false});
  final String text;
  final bool mono;

  @override
  Widget build(BuildContext context) => Text(
    text,
    overflow: TextOverflow.ellipsis,
    style: TextStyle(
      color: MeetingColors.textSec,
      fontSize: 13,
      fontFeatures: mono ? const [FontFeature.tabularFigures()] : null,
    ),
  );
}

class _PlayButton extends StatelessWidget {
  const _PlayButton({super.key, required this.enabled, required this.playing, required this.onTap});
  final bool enabled;
  final bool playing;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: !enabled ? 'Not available for playback' : (playing ? 'Pause' : 'Play'),
      child: Material(
        shape: const CircleBorder(),
        color: playing
            ? MeetingColors.accent
            : enabled
            ? MeetingColors.accent.withValues(alpha: 0.12)
            : MeetingColors.surfaceHigh,
        child: InkWell(
          customBorder: const CircleBorder(),
          onTap: enabled ? onTap : null,
          child: SizedBox.square(
            dimension: 36,
            child: Icon(
              playing ? Icons.pause_rounded : Icons.play_arrow_rounded,
              size: 20,
              color: playing
                  ? MeetingColors.bg
                  : enabled
                  ? MeetingColors.accent
                  : MeetingColors.textMuted,
            ),
          ),
        ),
      ),
    );
  }
}

/// Download button; disabled unless the recording is ready.
class RecordingDownloadAction extends ConsumerWidget {
  const RecordingDownloadAction({super.key, required this.item, this.label = false, this.inPlayer = false});
  final RecordingItem item;
  final bool label;

  /// The copy in the player bar (separate key from the list row's).
  final bool inPlayer;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final ok = item.status.playable;
    Future<void> go() async {
      try {
        await ref.read(recordingDownloadProvider)(item);
      } catch (e) {
        if (context.mounted) {
          ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(errorMessage(e))));
        }
      }
    }

    if (label) {
      return OutlinedButton.icon(
        key: Key('download-detail-${item.id}'),
        onPressed: ok ? go : null,
        icon: const Icon(Icons.download_rounded, size: 18),
        label: const Text('Download'),
      );
    }
    return IconButton(
      key: Key(inPlayer ? 'player-download' : 'download-${item.id}'),
      tooltip: ok ? 'Download' : 'Not available for download',
      icon: const Icon(Icons.download_rounded, size: 19),
      onPressed: ok ? go : null,
    );
  }
}

/// Delete button for a recording row (Admin and Super Admin only: the provider
/// is null where deleting is not offered, and the backend enforces the role).
/// Disabled while the recording is still being produced.
class RecordingDeleteAction extends ConsumerWidget {
  const RecordingDeleteAction({super.key, required this.item});
  final RecordingItem item;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final onDelete = ref.watch(recordingDeleteProvider);
    if (onDelete == null) return const SizedBox.shrink();
    final busy = item.status == RecordingStatus.processing || item.status == RecordingStatus.pending;
    return IconButton(
      key: Key('delete-${item.id}'),
      tooltip: busy ? 'Available when processing has finished' : 'Delete recording',
      icon: const Icon(Icons.delete_outline_rounded, size: 19),
      color: MeetingColors.live,
      onPressed: busy ? null : () => deleteRecordingWithConfirmation(context, onDelete, item),
    );
  }
}

/// Asks for confirmation, deletes, and reports the outcome. Returns true when
/// the recording was deleted.
Future<bool> deleteRecordingWithConfirmation(BuildContext context, RecordingDelete onDelete, RecordingItem item) async {
  final who = item.kind == RecordingKind.ptt
      ? 'the PTT recording of ${item.userDisplayName ?? 'this User'}'
      : 'the complete recording of this meeting';
  final ok = await confirm(
    context,
    title: 'Delete this recording?',
    message:
        'This permanently deletes $who from the server for everyone who can access it, '
        'including the audio file. This cannot be undone.',
    confirmLabel: 'Delete',
    destructive: true,
  );
  if (!ok || !context.mounted) return false;
  final messenger = ScaffoldMessenger.of(context);
  try {
    await onDelete(item);
    messenger.showSnackBar(const SnackBar(content: Text('Recording deleted.')));
    return true;
  } catch (e) {
    messenger.showSnackBar(SnackBar(content: Text(errorMessage(e))));
    return false;
  }
}

// ----------------------------------------------------------------- states

class RecordingLoadingState extends StatelessWidget {
  const RecordingLoadingState({super.key});

  @override
  Widget build(BuildContext context) {
    Widget bar(double w) => Container(
      width: w,
      height: 10,
      decoration: BoxDecoration(color: MeetingColors.surfaceHigh, borderRadius: BorderRadius.circular(5)),
    );
    return Container(
      key: const Key('recordings-loading'),
      decoration: meetingCard(radius: 14),
      child: Column(
        children: [
          for (var i = 0; i < 6; i++) ...[
            if (i > 0) const Divider(height: 1, color: MeetingColors.border),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 16),
              child: Row(
                children: [
                  Container(
                    width: 36,
                    height: 36,
                    decoration: const BoxDecoration(color: MeetingColors.surfaceHigh, shape: BoxShape.circle),
                  ),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [bar(180 - i * 12.0), const SizedBox(height: 8), bar(110)],
                    ),
                  ),
                  bar(90),
                  const SizedBox(width: 40),
                  bar(60),
                  const SizedBox(width: 40),
                  bar(70),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class RecordingEmptyState extends StatelessWidget {
  const RecordingEmptyState({super.key, required this.kind, required this.filtered, required this.onClear});
  final RecordingKind kind;
  final bool filtered;
  final VoidCallback onClear;

  @override
  Widget build(BuildContext context) {
    final text = filtered
        ? 'No recordings match your filters.'
        : kind == RecordingKind.complete
        ? 'No complete meeting recordings available yet.'
        : 'No individual PTT recordings available yet.';
    return Container(
      key: const Key('recordings-empty'),
      padding: const EdgeInsets.symmetric(vertical: 56, horizontal: 24),
      decoration: meetingCard(radius: 14),
      child: Column(
        children: [
          Container(
            width: 64,
            height: 64,
            decoration: BoxDecoration(
              color: MeetingColors.accent.withValues(alpha: 0.08),
              shape: BoxShape.circle,
              border: Border.all(color: MeetingColors.accent.withValues(alpha: 0.25)),
            ),
            child: Icon(
              filtered ? Icons.search_off_rounded : Icons.library_music_outlined,
              color: MeetingColors.accent,
              size: 28,
            ),
          ),
          const SizedBox(height: 16),
          Text(
            text,
            textAlign: TextAlign.center,
            style: const TextStyle(color: MeetingColors.text, fontSize: 15, fontWeight: FontWeight.w600),
          ),
          const SizedBox(height: 6),
          Text(
            filtered
                ? 'Try a different search or date range.'
                : 'Recordings appear here after a recorded meeting ends and processing finishes.',
            textAlign: TextAlign.center,
            style: const TextStyle(color: MeetingColors.textSec, fontSize: 13),
          ),
          if (filtered) ...[
            const SizedBox(height: 16),
            OutlinedButton(onPressed: onClear, child: const Text('Clear filters')),
          ],
        ],
      ),
    );
  }
}

class _ErrorState extends StatelessWidget {
  const _ErrorState({required this.error, required this.onRetry, this.compact = false});
  final Object error;
  final VoidCallback onRetry;
  final bool compact;

  @override
  Widget build(BuildContext context) {
    return Container(
      key: const Key('recordings-error'),
      padding: EdgeInsets.symmetric(vertical: compact ? 12 : 40, horizontal: 20),
      decoration: BoxDecoration(
        color: MeetingColors.live.withValues(alpha: 0.06),
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: MeetingColors.live.withValues(alpha: 0.3)),
      ),
      child: Row(
        mainAxisAlignment: compact ? MainAxisAlignment.start : MainAxisAlignment.center,
        children: [
          const Icon(Icons.error_outline, color: MeetingColors.live),
          const SizedBox(width: 12),
          Flexible(
            child: Text(
              'Recordings could not be loaded. ${errorMessage(error)}',
              style: const TextStyle(color: MeetingColors.text, fontSize: 13.5),
            ),
          ),
          const SizedBox(width: 12),
          FilledButton(key: const Key('recordings-retry'), onPressed: onRetry, child: const Text('Retry')),
        ],
      ),
    );
  }
}

class _Pager extends StatelessWidget {
  const _Pager({required this.page, required this.onPage});
  final RecordingPage page;
  final ValueChanged<int> onPage;

  @override
  Widget build(BuildContext context) {
    final first = page.total == 0 ? 0 : (page.page - 1) * page.pageSize + 1;
    final last = (first + page.items.length - 1).clamp(0, page.total);
    return Row(
      mainAxisAlignment: MainAxisAlignment.end,
      children: [
        Text(
          'Showing $first–$last of ${page.total}',
          key: const Key('recordings-range'),
          style: const TextStyle(color: MeetingColors.textSec, fontSize: 12.5),
        ),
        const SizedBox(width: 8),
        IconButton(
          key: const Key('recordings-prev'),
          tooltip: 'Previous page',
          onPressed: page.page > 1 ? () => onPage(page.page - 1) : null,
          icon: const Icon(Icons.chevron_left),
        ),
        Text('${page.page} / ${page.pageCount}', style: const TextStyle(color: MeetingColors.text, fontSize: 12.5)),
        IconButton(
          key: const Key('recordings-next'),
          tooltip: 'Next page',
          onPressed: page.page < page.pageCount ? () => onPage(page.page + 1) : null,
          icon: const Icon(Icons.chevron_right),
        ),
      ],
    );
  }
}
