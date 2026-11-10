import 'package:flutter/material.dart';

/// Design tokens shared by every dashboard screen (Admin and Super Admin).
/// Screens use these constants and Theme.of(context) values, never ad-hoc
/// numbers or colours. The live meeting screen and the Recording Library keep
/// their approved dark themes, but use the same spacing, radii and control
/// heights.

/// Spacing scale (4-pt grid).
abstract final class Space {
  static const double xxs = 4;
  static const double xs = 8;
  static const double sm = 12;
  static const double md = 16;
  static const double lg = 20;
  static const double xl = 24;
  static const double xxl = 32;
}

/// Corner radii.
abstract final class Radii {
  /// Badges, small chips, code tags.
  static const double sm = 6;

  /// Buttons, inputs, menus, banners.
  static const double md = 8;

  /// Cards and panels.
  static const double lg = 12;

  /// Dialogs and sheets.
  static const double xl = 14;

  static const control = BorderRadius.all(Radius.circular(md));
  static const card = BorderRadius.all(Radius.circular(lg));
  static const dialog = BorderRadius.all(Radius.circular(xl));
}

/// Control heights. Standard is used everywhere unless a screen needs a
/// compact control (dense toolbars, table rows) or one large primary action.
abstract final class ControlSize {
  static const double compact = 32;
  static const double standard = 40;
  static const double large = 44;
  static const double iconSize = 18;

  /// Horizontal padding inside buttons.
  static const double buttonPadding = 16;
}

/// Semantic status colours (badges, stat tiles, banners) as a ThemeExtension,
/// so light and dark surfaces resolve them from one place.
@immutable
class StatusColors extends ThemeExtension<StatusColors> {
  const StatusColors({
    required this.success,
    required this.successContainer,
    required this.warning,
    required this.warningContainer,
    required this.danger,
    required this.dangerContainer,
    required this.info,
    required this.infoContainer,
    required this.neutral,
    required this.neutralContainer,
  });

  final Color success;
  final Color successContainer;
  final Color warning;
  final Color warningContainer;
  final Color danger;
  final Color dangerContainer;
  final Color info;
  final Color infoContainer;
  final Color neutral;
  final Color neutralContainer;

  static const light = StatusColors(
    success: Color(0xFF15803D),
    successContainer: Color(0xFFF0FDF4),
    warning: Color(0xFFB45309),
    warningContainer: Color(0xFFFFFBEB),
    danger: Color(0xFFDC2626),
    dangerContainer: Color(0xFFFEF2F2),
    info: Color(0xFF4F46E5),
    infoContainer: Color(0xFFEEF2FF),
    neutral: Color(0xFF64748B),
    neutralContainer: Color(0xFFF1F5F9),
  );

  static const dark = StatusColors(
    success: Color(0xFF4ADE80),
    successContainer: Color(0xFF0F2A1B),
    warning: Color(0xFFFBBF24),
    warningContainer: Color(0xFF3B2A0B),
    danger: Color(0xFFF87171),
    dangerContainer: Color(0xFF3F1214),
    info: Color(0xFF818CF8),
    infoContainer: Color(0xFF1E1B4B),
    neutral: Color(0xFF94A3B8),
    neutralContainer: Color(0xFF1A263B),
  );

  static StatusColors of(BuildContext context) =>
      Theme.of(context).extension<StatusColors>() ?? (Theme.of(context).brightness == Brightness.dark ? dark : light);

  @override
  StatusColors copyWith({
    Color? success,
    Color? successContainer,
    Color? warning,
    Color? warningContainer,
    Color? danger,
    Color? dangerContainer,
    Color? info,
    Color? infoContainer,
    Color? neutral,
    Color? neutralContainer,
  }) => StatusColors(
    success: success ?? this.success,
    successContainer: successContainer ?? this.successContainer,
    warning: warning ?? this.warning,
    warningContainer: warningContainer ?? this.warningContainer,
    danger: danger ?? this.danger,
    dangerContainer: dangerContainer ?? this.dangerContainer,
    info: info ?? this.info,
    infoContainer: infoContainer ?? this.infoContainer,
    neutral: neutral ?? this.neutral,
    neutralContainer: neutralContainer ?? this.neutralContainer,
  );

  @override
  StatusColors lerp(ThemeExtension<StatusColors>? other, double t) {
    if (other is! StatusColors) return this;
    Color l(Color a, Color b) => Color.lerp(a, b, t)!;
    return StatusColors(
      success: l(success, other.success),
      successContainer: l(successContainer, other.successContainer),
      warning: l(warning, other.warning),
      warningContainer: l(warningContainer, other.warningContainer),
      danger: l(danger, other.danger),
      dangerContainer: l(dangerContainer, other.dangerContainer),
      info: l(info, other.info),
      infoContainer: l(infoContainer, other.infoContainer),
      neutral: l(neutral, other.neutral),
      neutralContainer: l(neutralContainer, other.neutralContainer),
    );
  }
}
