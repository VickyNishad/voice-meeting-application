import 'package:flutter/material.dart';

import 'tokens.dart';

export 'tokens.dart';

/// Brand palette (2026-11-09): deep navy chrome, indigo primary, cyan accent —
/// the same indigo/cyan identity as the live meeting screen and the User App,
/// on calm slate neutrals. All pairs used for text meet WCAG AA contrast.
abstract final class Brand {
  /// The one background colour of the whole app (2026-11-19): sidebar, page
  /// header, page canvas, sign-in screen, Recording Library and live meeting
  /// all sit on this same solid dark colour. Regions are separated by
  /// [navyBorder] lines, not by different shades or gradients.
  static const background = Color(0xFF07090E);

  // Chrome (sidebar).
  static const navy = Color(0xFF0B1220);
  static const navyRaised = Color(0xFF131C2E);
  static const navyBorder = Color(0xFF1E293B);
  static const navyText = Color(0xFF94A3B8);
  static const navyTextStrong = Color(0xFFF1F5F9);

  static const chromeText = Color(0xFFB4BCDF);
  static const chromeTextDim = Color(0xFF8B93C9);

  // Accents.
  static const indigo = Color(0xFF4F46E5);
  static const indigoSoft = Color(0xFFEEF2FF);
  static const indigoDeep = Color(0xFF3730A3);
  static const indigoLight = Color(0xFF818CF8);
  static const cyan = Color(0xFF06B6D4);
  static const cyanDeep = Color(0xFF0E7490);
  static const cyanSoft = Color(0xFFECFEFF);

  // Status.
  static const success = Color(0xFF16A34A);
  static const successSoft = Color(0xFFF0FDF4);
  static const warning = Color(0xFFB45309);
  static const warningSoft = Color(0xFFFFFBEB);
  static const warningDeep = Color(0xFF92400E);
  static const danger = Color(0xFFDC2626);
  static const dangerSoft = Color(0xFFFEF2F2);
  static const dangerDeep = Color(0xFF991B1B);

  // Neutrals (light).
  static const canvas = Color(0xFFEEF2F9);
  static const surface = Colors.white;
  static const ink = Color(0xFF0F172A);
  static const inkSec = Color(0xFF475569);
  static const inkMuted = Color(0xFF64748B);
  static const line = Color(0xFFE2E8F0);
  static const lineStrong = Color(0xFFCBD5E1);

  /// Brand mark gradient (logo tile, primary highlights).
  static const markGradient = LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [indigo, cyan],
  );
}

/// Central theme definition. Feature code must use Theme.of(context) values,
/// never hardcoded colours or text styles.
abstract final class AppTheme {
  /// App-wide font (bundled asset, see pubspec.yaml).
  static const font = 'Poppins';

  static ThemeData light() => _build(_lightScheme, canvas: Brand.canvas);

  /// The theme the app uses (always dark, on [Brand.background]).
  static ThemeData dark() => _build(_darkScheme, canvas: Brand.background);

  static const _lightScheme = ColorScheme(
    brightness: Brightness.light,
    primary: Brand.indigo,
    onPrimary: Colors.white,
    primaryContainer: Brand.indigoSoft,
    onPrimaryContainer: Brand.indigoDeep,
    secondary: Brand.cyanDeep,
    onSecondary: Colors.white,
    secondaryContainer: Brand.cyanSoft,
    onSecondaryContainer: Color(0xFF155E75),
    tertiary: Brand.warning,
    onTertiary: Colors.white,
    tertiaryContainer: Brand.warningSoft,
    onTertiaryContainer: Brand.warningDeep,
    error: Brand.danger,
    onError: Colors.white,
    errorContainer: Brand.dangerSoft,
    onErrorContainer: Brand.dangerDeep,
    surface: Brand.surface,
    onSurface: Brand.ink,
    onSurfaceVariant: Brand.inkMuted,
    surfaceContainerLowest: Colors.white,
    surfaceContainerLow: Color(0xFFF8FAFC),
    surfaceContainer: Color(0xFFF1F5F9),
    surfaceContainerHigh: Color(0xFFEDF1F7),
    surfaceContainerHighest: Color(0xFFE8EDF4),
    outline: Brand.lineStrong,
    outlineVariant: Brand.line,
    inverseSurface: Brand.navy,
    onInverseSurface: Brand.navyTextStrong,
    inversePrimary: Brand.indigoLight,
    shadow: Color(0xFF0F172A),
    surfaceTint: Colors.transparent,
  );

  static const _darkScheme = ColorScheme(
    brightness: Brightness.dark,
    primary: Brand.indigoLight,
    onPrimary: Color(0xFF1E1B4B),
    primaryContainer: Color(0xFF312E81),
    onPrimaryContainer: Color(0xFFE0E7FF),
    secondary: Color(0xFF22D3EE),
    onSecondary: Color(0xFF083344),
    secondaryContainer: Color(0xFF0E3A47),
    onSecondaryContainer: Color(0xFFCFFAFE),
    tertiary: Color(0xFFFBBF24),
    onTertiary: Color(0xFF451A03),
    tertiaryContainer: Color(0xFF3B2A0B),
    onTertiaryContainer: Color(0xFFFDE68A),
    error: Color(0xFFF87171),
    onError: Color(0xFF450A0A),
    errorContainer: Color(0xFF3F1214),
    onErrorContainer: Color(0xFFFECACA),
    surface: Color(0xFF0F1626),
    onSurface: Color(0xFFF1F5F9),
    onSurfaceVariant: Color(0xFF94A3B8),
    surfaceContainerLowest: Color(0xFF0A101C),
    surfaceContainerLow: Color(0xFF111A2B),
    surfaceContainer: Color(0xFF152033),
    surfaceContainerHigh: Color(0xFF1A263B),
    surfaceContainerHighest: Color(0xFF1F2C44),
    outline: Color(0xFF334155),
    outlineVariant: Color(0xFF1E293B),
    inverseSurface: Color(0xFFF1F5F9),
    onInverseSurface: Brand.ink,
    inversePrimary: Brand.indigo,
    shadow: Colors.black,
    surfaceTint: Colors.transparent,
  );

  static ThemeData _build(ColorScheme scheme, {required Color canvas}) {
    final base = ThemeData(
      useMaterial3: true,
      colorScheme: scheme,
      brightness: scheme.brightness,
      fontFamily: AppTheme.font,
    );
    final text = base.textTheme
        .copyWith(
          headlineSmall: base.textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.w700, letterSpacing: -0.4),
          titleLarge: base.textTheme.titleLarge?.copyWith(fontWeight: FontWeight.w700, letterSpacing: -0.2),
          titleMedium: base.textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w600),
          titleSmall: base.textTheme.titleSmall?.copyWith(fontWeight: FontWeight.w600),
          labelLarge: base.textTheme.labelLarge?.copyWith(fontWeight: FontWeight.w600),
        )
        .apply(bodyColor: scheme.onSurface, displayColor: scheme.onSurface);
    const radius = Radii.control;
    const buttonShape = RoundedRectangleBorder(borderRadius: radius);
    const buttonPadding = EdgeInsets.symmetric(horizontal: ControlSize.buttonPadding);
    const buttonMin = Size(64, ControlSize.standard);
    const buttonText = TextStyle(fontFamily: font, fontWeight: FontWeight.w600, fontSize: 14, height: 1.2);
    // Visual size 40 px everywhere. The hit area is not padded to 48 px on this
    // pointer-first dashboard (well above the WCAG 2.2 24 px minimum).
    const tap = MaterialTapTargetSize.shrinkWrap;
    OutlineInputBorder border(Color c, [double w = 1]) => OutlineInputBorder(
      borderRadius: radius,
      borderSide: BorderSide(color: c, width: w),
    );
    final light = scheme.brightness == Brightness.light;
    final inputTheme = InputDecorationTheme(
      filled: true,
      fillColor: light ? Colors.white : scheme.surfaceContainerLow,
      isDense: true,
      // About 40 px tall single-line fields.
      contentPadding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
      border: border(scheme.outline),
      enabledBorder: border(scheme.outline),
      focusedBorder: border(scheme.primary, 1.5),
      errorBorder: border(scheme.error),
      focusedErrorBorder: border(scheme.error, 1.5),
      labelStyle: TextStyle(fontFamily: font, fontSize: 14, color: scheme.onSurfaceVariant),
      hintStyle: TextStyle(fontFamily: font, fontSize: 14, color: scheme.onSurfaceVariant.withValues(alpha: 0.8)),
      helperStyle: TextStyle(fontFamily: font, fontSize: 12, color: scheme.onSurfaceVariant),
      helperMaxLines: 2,
      errorMaxLines: 3,
      prefixIconColor: scheme.onSurfaceVariant,
      suffixIconColor: scheme.onSurfaceVariant,
      prefixIconConstraints: const BoxConstraints(minWidth: 40, minHeight: 36),
    );

    return base.copyWith(
      scaffoldBackgroundColor: canvas,
      canvasColor: scheme.surface,
      textTheme: text,
      visualDensity: VisualDensity.standard,
      materialTapTargetSize: tap,
      extensions: [if (light) StatusColors.light else StatusColors.dark],
      dividerTheme: DividerThemeData(color: scheme.outlineVariant, thickness: 1, space: 1),
      appBarTheme: AppBarTheme(
        backgroundColor: canvas,
        foregroundColor: scheme.onSurface,
        elevation: 0,
        scrolledUnderElevation: 0,
        surfaceTintColor: Colors.transparent,
        titleTextStyle: text.titleMedium,
        shape: Border(bottom: BorderSide(color: scheme.outlineVariant)),
      ),
      // Flat cards: 1 px border, no shadow.
      cardTheme: CardThemeData(
        elevation: 0,
        color: scheme.surface,
        surfaceTintColor: Colors.transparent,
        margin: EdgeInsets.zero,
        shape: RoundedRectangleBorder(
          borderRadius: Radii.card,
          side: BorderSide(color: scheme.outlineVariant),
        ),
      ),
      inputDecorationTheme: inputTheme,
      dropdownMenuTheme: DropdownMenuThemeData(
        inputDecorationTheme: inputTheme,
        textStyle: TextStyle(fontFamily: font, fontSize: 14, color: scheme.onSurface),
        menuStyle: MenuStyle(
          shape: const WidgetStatePropertyAll(RoundedRectangleBorder(borderRadius: radius)),
          backgroundColor: WidgetStatePropertyAll(scheme.surface),
          surfaceTintColor: const WidgetStatePropertyAll(Colors.transparent),
          elevation: const WidgetStatePropertyAll(3),
        ),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(
          shape: buttonShape,
          padding: buttonPadding,
          minimumSize: buttonMin,
          tapTargetSize: tap,
          iconSize: ControlSize.iconSize,
          elevation: 0,
          textStyle: buttonText,
        ),
      ),
      elevatedButtonTheme: ElevatedButtonThemeData(
        style: ElevatedButton.styleFrom(
          shape: buttonShape,
          padding: buttonPadding,
          minimumSize: buttonMin,
          tapTargetSize: tap,
          iconSize: ControlSize.iconSize,
          elevation: 0,
          textStyle: buttonText,
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          shape: buttonShape,
          padding: buttonPadding,
          minimumSize: buttonMin,
          tapTargetSize: tap,
          iconSize: ControlSize.iconSize,
          foregroundColor: scheme.onSurface,
          side: BorderSide(color: scheme.outline),
          textStyle: buttonText,
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: TextButton.styleFrom(
          shape: buttonShape,
          padding: const EdgeInsets.symmetric(horizontal: 12),
          minimumSize: const Size(48, ControlSize.standard),
          tapTargetSize: tap,
          iconSize: ControlSize.iconSize,
          textStyle: buttonText,
        ),
      ),
      iconButtonTheme: IconButtonThemeData(
        style: IconButton.styleFrom(
          minimumSize: const Size.square(36),
          iconSize: 20,
          tapTargetSize: tap,
          shape: buttonShape,
        ),
      ),
      segmentedButtonTheme: SegmentedButtonThemeData(
        style: ButtonStyle(
          visualDensity: const VisualDensity(vertical: -2),
          tapTargetSize: tap,
          minimumSize: const WidgetStatePropertyAll(Size(0, 36)),
          padding: const WidgetStatePropertyAll(EdgeInsets.symmetric(horizontal: 14)),
          textStyle: const WidgetStatePropertyAll(
            TextStyle(fontFamily: font, fontWeight: FontWeight.w600, fontSize: 13),
          ),
          shape: const WidgetStatePropertyAll(RoundedRectangleBorder(borderRadius: radius)),
          side: WidgetStatePropertyAll(BorderSide(color: scheme.outline)),
          backgroundColor: WidgetStateProperty.resolveWith(
            (s) => s.contains(WidgetState.selected) ? scheme.primaryContainer : scheme.surface,
          ),
          foregroundColor: WidgetStateProperty.resolveWith(
            (s) => s.contains(WidgetState.selected) ? scheme.onPrimaryContainer : scheme.onSurfaceVariant,
          ),
        ),
      ),
      chipTheme: ChipThemeData(
        shape: const StadiumBorder(),
        side: BorderSide(color: scheme.outlineVariant),
        backgroundColor: scheme.surface,
        labelStyle: text.labelMedium?.copyWith(fontWeight: FontWeight.w600),
      ),
      listTileTheme: ListTileThemeData(
        shape: const RoundedRectangleBorder(borderRadius: radius),
        iconColor: scheme.onSurfaceVariant,
        selectedColor: scheme.primary,
        selectedTileColor: scheme.primaryContainer,
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: scheme.surface,
        surfaceTintColor: Colors.transparent,
        elevation: 6,
        insetPadding: const EdgeInsets.symmetric(horizontal: Space.md, vertical: Space.xl),
        shape: const RoundedRectangleBorder(borderRadius: Radii.dialog),
        titleTextStyle: text.titleLarge?.copyWith(fontSize: 18),
        contentTextStyle: text.bodyMedium?.copyWith(color: scheme.onSurfaceVariant),
        actionsPadding: const EdgeInsets.fromLTRB(Space.xl, 0, Space.xl, Space.lg),
      ),
      snackBarTheme: SnackBarThemeData(
        behavior: SnackBarBehavior.floating,
        backgroundColor: scheme.inverseSurface,
        contentTextStyle: TextStyle(fontFamily: font, color: scheme.onInverseSurface),
        shape: const RoundedRectangleBorder(borderRadius: radius),
      ),
      tooltipTheme: TooltipThemeData(
        waitDuration: const Duration(milliseconds: 400),
        decoration: BoxDecoration(color: scheme.inverseSurface, borderRadius: BorderRadius.circular(Radii.sm)),
        textStyle: TextStyle(fontFamily: font, color: scheme.onInverseSurface, fontSize: 12),
      ),
      dataTableTheme: DataTableThemeData(
        headingTextStyle: text.labelSmall?.copyWith(
          color: scheme.onSurfaceVariant,
          fontWeight: FontWeight.w600,
          letterSpacing: 0.8,
        ),
        headingRowColor: WidgetStatePropertyAll(scheme.surfaceContainerLow),
        headingRowHeight: 44,
        dataRowMinHeight: 52,
        dataRowMaxHeight: 60,
        dataTextStyle: text.bodyMedium,
        dividerThickness: 1,
      ),
      switchTheme: SwitchThemeData(trackOutlineColor: WidgetStatePropertyAll(scheme.outline.withValues(alpha: 0))),
      progressIndicatorTheme: ProgressIndicatorThemeData(color: scheme.primary),
      drawerTheme: const DrawerThemeData(backgroundColor: Brand.background, surfaceTintColor: Colors.transparent),
    );
  }
}
