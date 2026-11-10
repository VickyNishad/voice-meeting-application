import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../app/theme/app_theme.dart';

/// Building blocks for detail pages (user details, profile, meetings): a
/// header card with avatar, titled section cards, label/value grids and
/// action rows, laid out in one or two columns.

String initialsOf(String name) {
  final parts = name.trim().split(RegExp(r'\s+')).where((p) => p.isNotEmpty).toList();
  if (parts.isEmpty) return '?';
  final first = parts.first.characters.first;
  final last = parts.length > 1 ? parts.last.characters.first : '';
  return (first + last).toUpperCase();
}

/// Round avatar with initials: soft brand tint (grey when muted).
class InitialsAvatar extends StatelessWidget {
  const InitialsAvatar(this.name, {super.key, this.size = 64, this.muted = false});

  final String name;
  final double size;

  /// Grey instead of the brand gradient (deleted / deactivated accounts).
  final bool muted;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Container(
      width: size,
      height: size,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: muted ? scheme.surfaceContainerHighest : scheme.primaryContainer,
        border: Border.all(color: (muted ? scheme.outline : scheme.primary).withValues(alpha: 0.18)),
      ),
      child: Text(
        initialsOf(name),
        style: TextStyle(
          color: muted ? scheme.onSurfaceVariant : scheme.onPrimaryContainer,
          fontSize: size * 0.36,
          fontWeight: FontWeight.w600,
        ),
      ),
    );
  }
}

/// Small rounded label, e.g. a role ("Super Admin").
class Pill extends StatelessWidget {
  const Pill(this.label, {super.key, this.icon, this.color});

  final String label;
  final IconData? icon;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final c = color ?? Theme.of(context).colorScheme.primary;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: Space.xs, vertical: 3),
      decoration: BoxDecoration(color: c.withValues(alpha: 0.08), borderRadius: BorderRadius.circular(999)),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (icon != null) ...[Icon(icon, size: 14, color: c), const SizedBox(width: 5)],
          Text(
            label,
            style: TextStyle(color: c, fontSize: 12, fontWeight: FontWeight.w600),
          ),
        ],
      ),
    );
  }
}

/// Identity card at the top of a detail page.
class ProfileHeaderCard extends StatelessWidget {
  const ProfileHeaderCard({
    super.key,
    required this.name,
    this.subtitle,
    this.badges = const [],
    this.actions = const [],
    this.muted = false,
  });

  final String name;
  final String? subtitle;
  final List<Widget> badges;
  final List<Widget> actions;
  final bool muted;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final scheme = Theme.of(context).colorScheme;
    final narrow = MediaQuery.sizeOf(context).width < 700;
    final identity = Row(
      children: [
        InitialsAvatar(name, size: narrow ? 48 : 56, muted: muted),
        const SizedBox(width: Space.md),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(name, style: text.titleLarge, overflow: TextOverflow.ellipsis),
              if (badges.isNotEmpty) ...[const SizedBox(height: 6), Wrap(spacing: 6, runSpacing: 6, children: badges)],
              if (subtitle != null) ...[
                const SizedBox(height: 6),
                Text(subtitle!, style: text.bodySmall?.copyWith(color: scheme.onSurfaceVariant)),
              ],
            ],
          ),
        ),
      ],
    );
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(Space.lg),
        child: narrow || actions.isEmpty
            ? Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  identity,
                  if (actions.isNotEmpty) ...[
                    const SizedBox(height: 16),
                    Wrap(spacing: 8, runSpacing: 8, children: actions),
                  ],
                ],
              )
            : Row(
                children: [
                  Expanded(child: identity),
                  const SizedBox(width: 16),
                  Wrap(spacing: 8, runSpacing: 8, children: actions),
                ],
              ),
      ),
    );
  }
}

/// Card with an icon title, optional description and trailing widget.
class SectionCard extends StatelessWidget {
  const SectionCard({
    super.key,
    required this.icon,
    required this.title,
    required this.child,
    this.subtitle,
    this.trailing,
    this.danger = false,
  });

  final IconData icon;
  final String title;
  final String? subtitle;
  final Widget? trailing;
  final Widget child;

  /// Red accent for irreversible actions.
  final bool danger;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final text = Theme.of(context).textTheme;
    final accent = danger ? scheme.error : scheme.primary;
    return Card(
      shape: danger
          ? RoundedRectangleBorder(
              borderRadius: Radii.card,
              side: BorderSide(color: scheme.error.withValues(alpha: 0.35)),
            )
          : null,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(Space.lg, Space.md, Space.md, Space.md),
            child: Row(
              children: [
                Container(
                  width: 32,
                  height: 32,
                  decoration: BoxDecoration(color: accent.withValues(alpha: 0.08), borderRadius: Radii.control),
                  child: Icon(icon, size: 18, color: accent),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(title, style: text.titleSmall?.copyWith(fontSize: 15, color: danger ? scheme.error : null)),
                      if (subtitle != null)
                        Text(subtitle!, style: text.bodySmall?.copyWith(color: scheme.onSurfaceVariant)),
                    ],
                  ),
                ),
                ?trailing,
              ],
            ),
          ),
          Divider(height: 1, color: scheme.outlineVariant),
          Padding(padding: const EdgeInsets.all(Space.lg), child: child),
        ],
      ),
    );
  }
}

class InfoItem {
  const InfoItem(this.label, this.value, {this.icon, this.copyable = false, this.trailing});
  final String label;
  final String value;
  final IconData? icon;
  final bool copyable;
  final Widget? trailing;
}

/// Label/value pairs in one or two columns.
class InfoGrid extends StatelessWidget {
  const InfoGrid(this.items, {super.key, this.maxColumns = 2});

  final List<InfoItem> items;
  final int maxColumns;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, c) {
        final cols = c.maxWidth >= 520 ? maxColumns : 1;
        const gap = Space.lg;
        final w = (c.maxWidth - gap * (cols - 1)) / cols;
        return Wrap(
          spacing: gap,
          runSpacing: Space.md,
          children: [for (final it in items) SizedBox(width: w, child: _Info(it))],
        );
      },
    );
  }
}

class _Info extends StatelessWidget {
  const _Info(this.item);
  final InfoItem item;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final text = Theme.of(context).textTheme;
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (item.icon != null) ...[
          Padding(
            padding: const EdgeInsets.only(top: 2),
            child: Icon(item.icon, size: 18, color: scheme.onSurfaceVariant),
          ),
          const SizedBox(width: 10),
        ],
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                item.label.toUpperCase(),
                style: text.labelSmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                  letterSpacing: 0.8,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(height: 4),
              Row(
                children: [
                  Flexible(
                    child: SelectableText(
                      item.value,
                      style: text.bodyMedium?.copyWith(fontWeight: FontWeight.w500, color: scheme.onSurface),
                    ),
                  ),
                  if (item.copyable && item.value != '—')
                    IconButton(
                      tooltip: 'Copy ${item.label}',
                      visualDensity: VisualDensity.compact,
                      iconSize: 16,
                      icon: const Icon(Icons.copy_rounded),
                      onPressed: () {
                        Clipboard.setData(ClipboardData(text: item.value));
                        ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('${item.label} copied')));
                      },
                    ),
                  if (item.trailing != null) item.trailing!,
                ],
              ),
            ],
          ),
        ),
      ],
    );
  }
}

/// One action inside a section: what it does, and its button.
class ActionRow extends StatelessWidget {
  const ActionRow({super.key, required this.title, required this.description, required this.action});

  final String title;
  final String description;
  final Widget action;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final scheme = Theme.of(context).colorScheme;
    final info = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(title, style: text.titleSmall),
        const SizedBox(height: 2),
        Text(description, style: text.bodySmall?.copyWith(color: scheme.onSurfaceVariant)),
      ],
    );
    return LayoutBuilder(
      builder: (context, c) => c.maxWidth < 360
          ? Column(crossAxisAlignment: CrossAxisAlignment.start, children: [info, const SizedBox(height: 10), action])
          : Row(
              children: [
                Expanded(child: info),
                const SizedBox(width: 16),
                action,
              ],
            ),
    );
  }
}

/// Divider between [ActionRow]s.
class RowGap extends StatelessWidget {
  const RowGap({super.key});

  @override
  Widget build(BuildContext context) => const Padding(
    padding: EdgeInsets.symmetric(vertical: Space.sm),
    child: Divider(),
  );
}

/// Main + side column on wide screens, stacked on narrow ones.
class TwoColumn extends StatelessWidget {
  const TwoColumn({super.key, required this.main, required this.side, this.breakpoint = 980});

  final List<Widget> main;
  final List<Widget> side;
  final double breakpoint;

  static List<Widget> _spaced(List<Widget> ws) => [
    for (var i = 0; i < ws.length; i++) ...[if (i > 0) const SizedBox(height: Space.md), ws[i]],
  ];

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, c) {
        if (c.maxWidth < breakpoint) {
          return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: _spaced([...main, ...side]));
        }
        return Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(
              flex: 3,
              child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: _spaced(main)),
            ),
            const SizedBox(width: Space.md),
            Expanded(
              flex: 2,
              child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: _spaced(side)),
            ),
          ],
        );
      },
    );
  }
}
