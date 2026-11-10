import 'dart:ui';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'app_theme.dart';
import 'theme_controller.dart';
import 'vm_themes.dart';
import 'vm_tokens.dart';

/// Compact glass pill (palette icon + the active theme's two dots) that opens
/// a sheet with the eight themes. Selecting a theme applies it instantly and
/// saves it on the device.
///
/// Deliberately not an IconButton/TextButton: screens (e.g. Login) assert on
/// their own buttons; this control is announced as "Change theme".
class ThemePicker extends ConsumerWidget {
  const ThemePicker({super.key});

  static const pickerKey = Key('themePicker');

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final t = context.vm;
    final selected = vmThemeById(ref.watch(themeControllerProvider));
    return Semantics(
      button: true,
      label: 'Change theme',
      value: selected.name,
      excludeSemantics: true,
      child: Tooltip(
        message: 'Theme',
        child: DecoratedBox(
          decoration: BoxDecoration(borderRadius: BorderRadius.circular(999), boxShadow: t.pillShadow),
          child: ClipRRect(
            borderRadius: BorderRadius.circular(999),
            child: BackdropFilter(
              filter: ImageFilter.blur(sigmaX: 9, sigmaY: 9), // CSS blur(18px)
              child: Material(
                color: t.pillBg,
                shape: StadiumBorder(side: BorderSide(color: t.pillBorder)),
                child: InkWell(
                  key: pickerKey,
                  customBorder: const StadiumBorder(),
                  onTap: () => showThemeSheet(context),
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(minHeight: 48, minWidth: 48),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 12),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Icon(Icons.palette_outlined, size: 16, color: t.textSecondary),
                          const SizedBox(width: 8),
                          ThemeDots(selected),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// Opens the theme list as a bottom sheet.
Future<void> showThemeSheet(BuildContext context) {
  return showModalBottomSheet<void>(
    context: context,
    showDragHandle: true,
    isScrollControlled: true,
    constraints: const BoxConstraints(maxWidth: 440),
    builder: (_) => const _ThemeSheet(),
  );
}

/// The prototype's theme-pill dots: base colour + overlapping accent colour.
class ThemeDots extends StatelessWidget {
  const ThemeDots(this.theme, {super.key});

  final VmTokens theme;

  @override
  Widget build(BuildContext context) {
    final ring = context.vm.textMuted.withValues(alpha: 0.5);
    Widget dot(Color c) => Container(
      width: 12,
      height: 12,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: c,
        border: Border.all(color: ring),
      ),
    );
    return SizedBox(
      width: 20,
      height: 12,
      child: Stack(
        children: [
          dot(theme.bgBase),
          Positioned(left: 8, child: dot(theme.accentPrimary)),
        ],
      ),
    );
  }
}

class _ThemeSheet extends ConsumerWidget {
  const _ThemeSheet();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final t = context.vm;
    final selectedId = vmThemeById(ref.watch(themeControllerProvider)).id;
    Widget header(String text) => Padding(
      padding: const EdgeInsets.fromLTRB(20, 12, 20, 6),
      child: Text(
        text.toUpperCase(),
        style: TextStyle(fontSize: 10, fontWeight: FontWeight.w600, letterSpacing: 1.4, color: t.textSecondary),
      ),
    );
    Widget row(VmTokens theme) => _ThemeRow(
      theme: theme,
      selected: theme.id == selectedId,
      onTap: () {
        ref.read(themeControllerProvider.notifier).select(theme.id);
        Navigator.of(context).pop();
      },
    );
    return SafeArea(
      child: SingleChildScrollView(
        padding: const EdgeInsets.only(bottom: 12),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(20, 0, 20, 4),
              child: Text(
                'Theme',
                style: TextStyle(
                  fontFamily: AppTheme.font,
                  fontSize: 17,
                  fontWeight: FontWeight.w600,
                  color: t.textPrimary,
                ),
              ),
            ),
            header('Dark'),
            for (final theme in vmThemes.where((x) => x.isDark)) row(theme),
            header('Light'),
            for (final theme in vmThemes.where((x) => !x.isDark)) row(theme),
          ],
        ),
      ),
    );
  }
}

class _ThemeRow extends StatelessWidget {
  const _ThemeRow({required this.theme, required this.selected, required this.onTap});

  final VmTokens theme;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final t = context.vm;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 2),
      child: Material(
        color: selected ? t.rowHover : t.rowBg,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(12),
          side: BorderSide(color: selected ? t.accentPrimary : t.rowBorder),
        ),
        child: InkWell(
          key: Key('theme-${theme.id}'),
          borderRadius: BorderRadius.circular(12),
          onTap: onTap,
          child: Semantics(
            selected: selected,
            button: true,
            child: ConstrainedBox(
              constraints: const BoxConstraints(minHeight: 48),
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 12),
                child: Row(
                  children: [
                    ThemeDots(theme),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Text(
                        theme.name,
                        style: TextStyle(fontSize: 13.5, fontWeight: FontWeight.w500, color: t.textPrimary),
                      ),
                    ),
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                      decoration: BoxDecoration(
                        borderRadius: BorderRadius.circular(999),
                        border: Border.all(color: t.glassBorder),
                      ),
                      child: Text(
                        theme.isDark ? 'Dark' : 'Light',
                        style: TextStyle(fontSize: 10.5, fontWeight: FontWeight.w500, color: t.textSecondary),
                      ),
                    ),
                    SizedBox(
                      width: 28,
                      child: selected ? Icon(Icons.check_rounded, size: 18, color: t.accentPrimary) : null,
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
