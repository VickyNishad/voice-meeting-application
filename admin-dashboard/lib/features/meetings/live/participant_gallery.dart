import 'package:flutter/material.dart';

import '../meetings_repository.dart';
import 'meeting_theme.dart';
import 'participant_tile.dart';
import 'participant_view.dart';

/// Search field shared by the gallery and the management panel.
class ParticipantSearch extends StatelessWidget {
  const ParticipantSearch({super.key, required this.onChanged, this.hint = 'Search name or User ID'});

  final ValueChanged<String> onChanged;
  final String hint;

  @override
  Widget build(BuildContext context) {
    return TextField(
      onChanged: onChanged,
      style: const TextStyle(color: MeetingColors.text, fontSize: 13),
      decoration: InputDecoration(
        hintText: hint,
        prefixIcon: const Icon(Icons.search, size: 18),
        contentPadding: const EdgeInsets.symmetric(vertical: 10, horizontal: 10),
      ),
    );
  }
}

/// Gallery of participant tiles. Paged: only the current page (≤ [pageSize]
/// tiles) is built, and the grid itself builds lazily. The Host tile is the
/// first cell of every page so it is always visible.
class ParticipantGallery extends StatefulWidget {
  const ParticipantGallery({
    super.key,
    required this.participants,
    required this.talking,
    required this.globalMute,
    required this.hostTile,
    this.pageSize = 30,
  });

  final List<Participant> participants;
  final Set<String> talking;
  final bool globalMute;
  final Widget hostTile;
  final int pageSize;

  @override
  State<ParticipantGallery> createState() => _ParticipantGalleryState();
}

class _ParticipantGalleryState extends State<ParticipantGallery> {
  int _page = 0;
  String _query = '';
  ParticipantFilter _filter = ParticipantFilter.all;

  /// Columns for a width: ~200 px tiles, 1 to 6 columns.
  static int columnsFor(double width) => (width / 200).floor().clamp(1, 6);

  @override
  Widget build(BuildContext context) {
    final visible = visibleParticipants(
      widget.participants,
      talking: widget.talking,
      globalMute: widget.globalMute,
      query: _query,
      filter: _filter,
    );
    final page = pageOf(visible, page: _page, pageSize: widget.pageSize);
    final speakingCount = widget.participants.where((p) => widget.talking.contains(p.identity)).length;
    final mutedCount = widget.participants
        .where((p) => statusOf(p, talking: widget.talking, globalMute: widget.globalMute).muted)
        .length;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 8),
          child: Wrap(
            spacing: 10,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              SizedBox(
                width: 240,
                child: ParticipantSearch(
                  onChanged: (q) => setState(() {
                    _query = q;
                    _page = 0;
                  }),
                ),
              ),
              for (final (f, label) in [
                (ParticipantFilter.all, 'All ${widget.participants.length}'),
                (ParticipantFilter.speaking, 'Speaking $speakingCount'),
                (ParticipantFilter.muted, 'Muted $mutedCount'),
              ])
                ChoiceChip(
                  label: Text(label),
                  selected: _filter == f,
                  onSelected: (_) => setState(() {
                    _filter = f;
                    _page = 0;
                  }),
                  labelStyle: TextStyle(
                    color: _filter == f ? MeetingColors.bg : MeetingColors.textSec,
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                  ),
                  selectedColor: MeetingColors.accent,
                  backgroundColor: MeetingColors.surface,
                  side: const BorderSide(color: MeetingColors.border),
                  showCheckmark: false,
                ),
            ],
          ),
        ),
        Expanded(
          child: LayoutBuilder(
            builder: (context, c) {
              final cols = columnsFor(c.maxWidth - 32);
              return GridView.builder(
                key: const Key('participant-grid'),
                padding: const EdgeInsets.fromLTRB(16, 4, 16, 12),
                gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
                  crossAxisCount: cols,
                  mainAxisExtent: 172,
                  mainAxisSpacing: 12,
                  crossAxisSpacing: 12,
                ),
                itemCount: page.items.length + 1,
                itemBuilder: (context, i) {
                  if (i == 0) return widget.hostTile;
                  final p = page.items[i - 1];
                  return ParticipantTile(
                    key: ValueKey(p.participantId),
                    participant: p,
                    status: statusOf(p, talking: widget.talking, globalMute: widget.globalMute),
                  );
                },
              );
            },
          ),
        ),
        _Pager(
          page: page,
          empty: visible.isEmpty && widget.participants.isNotEmpty
              ? 'No participants match.'
              : widget.participants.isEmpty
              ? 'No Users have joined yet.'
              : null,
          onPage: (p) => setState(() => _page = p),
        ),
      ],
    );
  }
}

class _Pager extends StatelessWidget {
  const _Pager({required this.page, required this.onPage, this.empty});

  final GalleryPage page;
  final ValueChanged<int> onPage;
  final String? empty;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
      child: Row(
        children: [
          Expanded(
            child: Text(
              empty ?? 'Showing ${page.rangeLabel}',
              key: const Key('gallery-range'),
              style: const TextStyle(color: MeetingColors.textSec, fontSize: 12),
            ),
          ),
          Text(
            'Page ${page.page + 1} of ${page.pageCount}',
            style: const TextStyle(color: MeetingColors.textMuted, fontSize: 12),
          ),
          const SizedBox(width: 6),
          IconButton(
            key: const Key('gallery-prev'),
            tooltip: 'Previous page',
            onPressed: page.page > 0 ? () => onPage(page.page - 1) : null,
            icon: const Icon(Icons.chevron_left),
          ),
          IconButton(
            key: const Key('gallery-next'),
            tooltip: 'Next page',
            onPressed: page.page < page.pageCount - 1 ? () => onPage(page.page + 1) : null,
            icon: const Icon(Icons.chevron_right),
          ),
        ],
      ),
    );
  }
}
