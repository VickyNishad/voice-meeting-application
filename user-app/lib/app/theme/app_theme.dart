import 'package:flutter/material.dart';

import 'vm_themes.dart';
import 'vm_tokens.dart';

/// Central theme definition, built from the design tokens of the selected
/// theme ([VmTokens], see vm_themes.dart). Feature code reads `context.vm`
/// or Theme.of(context) values, never hardcoded colours.
abstract final class AppTheme {
  static const String font = 'Poppins';

  /// Backwards-compatible entry point: the default Original Obsidian theme.
  static ThemeData obsidian() => fromTokens(VmTokens.obsidian);

  /// Theme for a registry id (unknown ids → Original Obsidian).
  static ThemeData byId(String? id) => fromTokens(vmThemeById(id));

  static ThemeData fromTokens(VmTokens t) {
    final brightness = t.isDark ? Brightness.dark : Brightness.light;
    final scheme = ColorScheme.fromSeed(seedColor: t.accentPrimary, brightness: brightness).copyWith(
      primary: t.accentPrimary,
      onPrimary: t.onAccent,
      secondary: t.accentSecondary,
      onSecondary: t.onAccent,
      surface: t.bgElevated,
      onSurface: t.textPrimary,
      onSurfaceVariant: t.textSecondary,
      surfaceContainerLowest: t.bgBase,
      surfaceContainerLow: t.bgBase,
      surfaceContainer: t.bgElevated,
      surfaceContainerHigh: t.wellBg,
      surfaceContainerHighest: t.inputFocusBg,
      outline: t.textMuted,
      outlineVariant: t.glassBorder,
      error: t.error,
      onError: t.isDark ? t.bgBase : t.bgElevated,
      scrim: t.overlayBg,
    );
    final base = ThemeData(useMaterial3: true, brightness: brightness, colorScheme: scheme, fontFamily: font);
    final radius12 = BorderRadius.circular(12);
    return base.copyWith(
      scaffoldBackgroundColor: t.bgBase,
      canvasColor: t.bgBase,
      visualDensity: VisualDensity.standard,
      // Minimum 48dp interactive targets for accessibility.
      materialTapTargetSize: MaterialTapTargetSize.padded,
      extensions: [t],
      textTheme: base.textTheme.apply(bodyColor: t.textPrimary, displayColor: t.textPrimary, fontFamily: font),
      iconTheme: IconThemeData(color: t.textSecondary),
      dividerTheme: DividerThemeData(color: t.rowBorder, thickness: 1),
      textSelectionTheme: TextSelectionThemeData(
        cursorColor: t.accentPrimary,
        selectionColor: t.accentPrimary.withValues(alpha: 0.3),
        selectionHandleColor: t.accentPrimary,
      ),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: t.wellBg,
        labelStyle: TextStyle(color: t.textSecondary),
        hintStyle: TextStyle(color: t.textMuted),
        prefixIconColor: t.textMuted,
        suffixIconColor: t.textMuted,
        border: OutlineInputBorder(
          borderRadius: radius12,
          borderSide: BorderSide(color: t.inputBorder),
        ),
        enabledBorder: OutlineInputBorder(
          borderRadius: radius12,
          borderSide: BorderSide(color: t.inputBorder),
        ),
        focusedBorder: OutlineInputBorder(
          borderRadius: radius12,
          borderSide: BorderSide(color: t.accentPrimary),
        ),
        errorBorder: OutlineInputBorder(
          borderRadius: radius12,
          borderSide: BorderSide(color: t.error),
        ),
        focusedErrorBorder: OutlineInputBorder(
          borderRadius: radius12,
          borderSide: BorderSide(color: t.error),
        ),
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: t.glassStrong,
        surfaceTintColor: Colors.transparent,
        titleTextStyle: TextStyle(fontFamily: font, fontSize: 18, fontWeight: FontWeight.w600, color: t.textPrimary),
        contentTextStyle: TextStyle(fontFamily: font, fontSize: 14, color: t.textSecondary),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(20),
          side: BorderSide(color: t.glassBorder),
        ),
      ),
      bottomSheetTheme: BottomSheetThemeData(
        backgroundColor: t.glassStrong,
        surfaceTintColor: Colors.transparent,
        modalBarrierColor: t.overlayBg,
        shape: RoundedRectangleBorder(
          borderRadius: const BorderRadius.vertical(top: Radius.circular(22)),
          side: BorderSide(color: t.glassBorder),
        ),
      ),
      snackBarTheme: SnackBarThemeData(
        behavior: SnackBarBehavior.floating,
        backgroundColor: t.glassStrong,
        contentTextStyle: TextStyle(fontFamily: font, fontSize: 13, color: t.textPrimary),
        actionTextColor: t.accentPrimary,
        shape: RoundedRectangleBorder(
          borderRadius: radius12,
          side: BorderSide(color: t.glassBorder),
        ),
      ),
      cardTheme: CardThemeData(
        elevation: 0,
        color: t.surfaceCard,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(16),
          side: BorderSide(color: t.glassBorder),
        ),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(backgroundColor: t.accentPrimary, foregroundColor: t.onAccent),
      ),
      textButtonTheme: TextButtonThemeData(style: TextButton.styleFrom(foregroundColor: t.accentPrimary)),
      progressIndicatorTheme: ProgressIndicatorThemeData(color: t.accentPrimary),
      tooltipTheme: TooltipThemeData(
        decoration: BoxDecoration(
          color: t.glassStrong,
          borderRadius: BorderRadius.circular(8),
          border: Border.all(color: t.glassBorder),
        ),
        textStyle: TextStyle(fontFamily: font, fontSize: 12, color: t.textPrimary),
      ),
      scrollbarTheme: ScrollbarThemeData(thumbColor: WidgetStatePropertyAll(t.scrollThumb)),
    );
  }
}
