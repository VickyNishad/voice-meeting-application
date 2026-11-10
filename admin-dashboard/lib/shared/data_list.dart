import 'package:flutter/material.dart';

import '../app/theme/app_theme.dart';

/// List-page building blocks shared by Admins, Users and other list screens:
/// stat tiles, a toolbar card with search and filters, a column-based list with
/// hover rows (table on wide screens, cards on narrow ones) and empty states.

/// Summary metric tile. [value] null shows a placeholder while loading.
class StatTile extends StatelessWidget {
  const StatTile({super.key, required this.icon, required this.label, required this.value, required this.tone});

  final IconData icon;
  final String label;
  final int? value;

  /// Accent and soft background, usually from [StatusColors].
  final (Color, Color) tone;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final scheme = Theme.of(context).colorScheme;
    final (fg, bg) = tone;
    final valueText = Text(
      value?.toString() ?? '—',
      style: text.titleLarge?.copyWith(fontWeight: FontWeight.w700, fontSize: 20),
    );
    final labelStyle = text.bodySmall?.copyWith(color: scheme.onSurfaceVariant, fontWeight: FontWeight.w500);
    return Card(
      child: LayoutBuilder(
        builder: (context, box) => box.maxWidth < 190
            // Compact (three tiles side by side on a phone): value over label.
            ? Padding(
                padding: const EdgeInsets.symmetric(horizontal: Space.sm, vertical: Space.sm - 2),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    valueText,
                    Text(
                      label,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: labelStyle?.copyWith(color: fg),
                    ),
                  ],
                ),
              )
            : _wide(fg, bg, labelStyle, valueText),
      ),
    );
  }

  Widget _wide(Color fg, Color bg, TextStyle? labelStyle, Widget valueText) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: Space.md, vertical: Space.sm + 2),
      child: Row(
        children: [
          Container(
            width: 36,
            height: 36,
            decoration: BoxDecoration(color: bg, borderRadius: Radii.control),
            child: Icon(icon, size: 20, color: fg),
          ),
          const SizedBox(width: Space.sm),
          Expanded(
            child: Text(label, overflow: TextOverflow.ellipsis, style: labelStyle),
          ),
          valueText,
        ],
      ),
    );
  }
}

/// Stat tiles in one row (stacked on narrow screens).
class StatGrid extends StatelessWidget {
  const StatGrid(this.tiles, {super.key});
  final List<Widget> tiles;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, box) {
        // Always one row (tiles switch to a compact layout when narrow).
        final cols = box.maxWidth >= 300 ? tiles.length : 1;
        final w = (box.maxWidth - Space.sm * (cols - 1)) / cols;
        return Wrap(
          spacing: Space.sm,
          runSpacing: Space.sm,
          children: [for (final t in tiles) SizedBox(width: w, child: t)],
        );
      },
    );
  }
}

/// Card holding a list: toolbar on top, divider, then the content.
class ListCard extends StatelessWidget {
  const ListCard({super.key, required this.toolbar, required this.child});
  final Widget toolbar;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Card(
      clipBehavior: Clip.antiAlias,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(padding: const EdgeInsets.all(Space.sm), child: toolbar),
          Divider(height: 1, color: Theme.of(context).colorScheme.outlineVariant),
          child,
        ],
      ),
    );
  }
}

/// Toolbar row: search on the left, filters/actions on the right; wraps on
/// narrow screens.
class ListToolbar extends StatelessWidget {
  const ListToolbar({super.key, required this.search, this.trailing = const []});
  final Widget search;
  final List<Widget> trailing;

  @override
  Widget build(BuildContext context) {
    final filters = Row(mainAxisSize: MainAxisSize.min, children: _spaced(trailing));
    return LayoutBuilder(
      builder: (context, box) {
        // Narrow: full-width search, filters below (scroll sideways if needed).
        if (box.maxWidth < 640) {
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              search,
              if (trailing.isNotEmpty) ...[
                const SizedBox(height: Space.xs),
                SingleChildScrollView(scrollDirection: Axis.horizontal, child: filters),
              ],
            ],
          );
        }
        return Row(
          children: [
            Flexible(
              child: ConstrainedBox(constraints: const BoxConstraints(maxWidth: 340), child: search),
            ),
            const SizedBox(width: Space.sm),
            const Spacer(),
            filters,
          ],
        );
      },
    );
  }

  static List<Widget> _spaced(List<Widget> ws) => [
    for (var i = 0; i < ws.length; i++) ...[if (i > 0) const SizedBox(width: Space.xs), ws[i]],
  ];
}

/// Search input with a clear button.
class SearchField extends StatelessWidget {
  const SearchField({
    super.key,
    required this.controller,
    required this.hint,
    this.onChanged,
    this.onSubmitted,
    this.fieldKey,
  });

  final TextEditingController controller;
  final String hint;
  final VoidCallback? onChanged;
  final VoidCallback? onSubmitted;
  final Key? fieldKey;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: controller,
      builder: (context, _) => TextField(
        key: fieldKey,
        controller: controller,
        onChanged: (_) => onChanged?.call(),
        onSubmitted: (_) => onSubmitted?.call(),
        decoration: InputDecoration(
          hintText: hint,
          prefixIcon: const Icon(Icons.search_rounded, size: 20),
          suffixIcon: controller.text.isEmpty
              ? null
              : IconButton(
                  tooltip: 'Clear search',
                  icon: const Icon(Icons.close_rounded, size: 18),
                  onPressed: () {
                    controller.clear();
                    onChanged?.call();
                    onSubmitted?.call();
                  },
                ),
        ),
      ),
    );
  }
}

/// One column of a [DataList].
class DataColumnSpec {
  const DataColumnSpec(this.label, {this.flex = 3});
  final String label;
  final int flex;
}

/// Column-based list: header + hover rows on wide screens, compact cards on
/// narrow ones. Rows navigate via [onTap].
class DataList<T> extends StatelessWidget {
  const DataList({
    super.key,
    required this.columns,
    required this.items,
    required this.cells,
    required this.card,
    required this.onTap,
    this.rowKey,
    this.breakpoint = 820,
  });

  final List<DataColumnSpec> columns;
  final List<T> items;

  /// One widget per column for an item (wide layout).
  final List<Widget> Function(T item) cells;

  /// Card content for an item (narrow layout).
  final Widget Function(T item) card;
  final void Function(T item) onTap;
  final Key Function(T item)? rowKey;
  final double breakpoint;

  @override
  Widget build(BuildContext context) {
    final line = Theme.of(context).colorScheme.outlineVariant;
    return LayoutBuilder(
      builder: (context, box) {
        final wide = box.maxWidth >= breakpoint;
        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (wide) _Header(columns: columns),
            for (var i = 0; i < items.length; i++) ...[
              if (i > 0 || wide) Divider(height: 1, color: line),
              _HoverRow(
                key: rowKey?.call(items[i]),
                onTap: () => onTap(items[i]),
                child: wide
                    ? Row(
                        children: [
                          for (final (j, c) in cells(items[i]).indexed)
                            Expanded(
                              flex: columns[j].flex,
                              child: Align(alignment: Alignment.centerLeft, child: c),
                            ),
                          const SizedBox(width: 28, child: Icon(Icons.chevron_right_rounded, size: 20)),
                        ],
                      )
                    : card(items[i]),
              ),
            ],
          ],
        );
      },
    );
  }
}

class _Header extends StatelessWidget {
  const _Header({required this.columns});
  final List<DataColumnSpec> columns;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final style = Theme.of(
      context,
    ).textTheme.labelSmall?.copyWith(color: scheme.onSurfaceVariant, fontWeight: FontWeight.w600, letterSpacing: 0.8);
    return Container(
      color: scheme.surfaceContainerLow,
      padding: const EdgeInsets.symmetric(horizontal: Space.md, vertical: Space.sm - 2),
      child: Row(
        children: [
          for (final c in columns)
            Expanded(
              flex: c.flex,
              child: Text(c.label.toUpperCase(), style: style),
            ),
          const SizedBox(width: 28),
        ],
      ),
    );
  }
}

class _HoverRow extends StatefulWidget {
  const _HoverRow({super.key, required this.onTap, required this.child});
  final VoidCallback onTap;
  final Widget child;

  @override
  State<_HoverRow> createState() => _HoverRowState();
}

class _HoverRowState extends State<_HoverRow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: Material(
        color: _hover ? scheme.surfaceContainerLow : Colors.transparent,
        child: InkWell(
          onTap: widget.onTap,
          child: IconTheme.merge(
            data: IconThemeData(color: _hover ? scheme.primary : scheme.outline),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: Space.md, vertical: Space.sm - 2),
              child: widget.child,
            ),
          ),
        ),
      ),
    );
  }
}

/// Name + secondary line with an initials avatar (list rows and cards).
class IdentityCell extends StatelessWidget {
  const IdentityCell({super.key, required this.avatar, required this.title, this.subtitle});
  final Widget avatar;
  final String title;
  final String? subtitle;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final scheme = Theme.of(context).colorScheme;
    return Row(
      children: [
        avatar,
        const SizedBox(width: Space.sm),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                title,
                overflow: TextOverflow.ellipsis,
                style: text.bodyMedium?.copyWith(fontWeight: FontWeight.w600),
              ),
              if (subtitle != null)
                Text(
                  subtitle!,
                  overflow: TextOverflow.ellipsis,
                  style: text.bodySmall?.copyWith(color: scheme.onSurfaceVariant),
                ),
            ],
          ),
        ),
      ],
    );
  }
}

/// Monospace-like ID tag (User ID, Admin ID) with an optional copy button.
class IdTag extends StatelessWidget {
  const IdTag(this.id, {super.key, this.onCopy});
  final String id;
  final VoidCallback? onCopy;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
          decoration: BoxDecoration(
            color: scheme.surfaceContainer,
            borderRadius: BorderRadius.circular(Radii.sm),
            border: Border.all(color: scheme.outlineVariant),
          ),
          child: Text(
            id,
            style: TextStyle(
              color: scheme.onSurface,
              fontWeight: FontWeight.w600,
              fontSize: 12,
              letterSpacing: 0.4,
              fontFeatures: const [FontFeature.tabularFigures()],
            ),
          ),
        ),
        if (onCopy != null)
          IconButton(
            tooltip: 'Copy $id',
            style: IconButton.styleFrom(minimumSize: const Size.square(28)),
            iconSize: 14,
            icon: const Icon(Icons.copy_rounded),
            onPressed: onCopy,
          ),
      ],
    );
  }
}

/// Empty list / no results.
class EmptyState extends StatelessWidget {
  const EmptyState({super.key, required this.icon, required this.title, required this.message, this.action});
  final IconData icon;
  final String title;
  final String message;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final scheme = Theme.of(context).colorScheme;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: Space.xxl, horizontal: Space.xl),
      child: Column(
        children: [
          Container(
            width: 48,
            height: 48,
            decoration: BoxDecoration(color: scheme.primaryContainer, shape: BoxShape.circle),
            child: Icon(icon, color: scheme.primary, size: 24),
          ),
          const SizedBox(height: Space.sm),
          Text(title, style: text.titleSmall),
          const SizedBox(height: Space.xxs),
          Text(
            message,
            textAlign: TextAlign.center,
            style: text.bodySmall?.copyWith(color: scheme.onSurfaceVariant),
          ),
          if (action != null) ...[const SizedBox(height: Space.md), action!],
        ],
      ),
    );
  }
}

/// "5 min ago", "3 h ago", "2 d ago", then the date; "Never" for null.
String relativeTime(DateTime? t, {DateTime? now}) {
  if (t == null) return 'Never';
  final d = (now ?? DateTime.now()).difference(t.toLocal());
  if (d.inMinutes < 1) return 'Just now';
  if (d.inMinutes < 60) return '${d.inMinutes} min ago';
  if (d.inHours < 24) return '${d.inHours} h ago';
  if (d.inDays < 7) return '${d.inDays} d ago';
  final l = t.toLocal();
  String two(int v) => v.toString().padLeft(2, '0');
  return '${l.year}-${two(l.month)}-${two(l.day)}';
}
