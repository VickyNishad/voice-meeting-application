import 'package:flutter/material.dart';
import '../../../app/theme/app_theme.dart';

/// Dark "obsidian" palette of the live meeting screen (same visual identity as
/// the User App login screen).
abstract final class MeetingColors {
  static const bg = Color(0xFF07090E);
  static const bgElevated = Color(0xFF0B0D12);
  static const surface = Color(0xFF10141D);
  static const surfaceHigh = Color(0xFF151A25);
  static const border = Color(0x1AFFFFFF);
  static const borderStrong = Color(0x29FFFFFF);
  static const accent = Color(0xFF00E5FF);
  static const accent2 = Color(0xFF6366F1);
  static const text = Color(0xFFF8FAFC);
  static const textSec = Color(0xFF94A3B8);
  static const textMuted = Color(0xFF64748B);
  static const live = Color(0xFFFF4D6A);
  static const muted = Color(0xFFF59E0B);
  static const ok = Color(0xFF22C55E);
}

/// Theme for the live meeting area: dark, cyan focus rings, compact.
ThemeData meetingTheme(ThemeData base) {
  final scheme = ColorScheme.fromSeed(seedColor: MeetingColors.accent, brightness: Brightness.dark).copyWith(
    primary: MeetingColors.accent,
    onPrimary: MeetingColors.bg,
    secondary: MeetingColors.accent2,
    surface: MeetingColors.surface,
    onSurface: MeetingColors.text,
    onSurfaceVariant: MeetingColors.textSec,
    outline: MeetingColors.borderStrong,
    outlineVariant: MeetingColors.border,
    error: MeetingColors.live,
  );
  return base.copyWith(
    colorScheme: scheme,
    scaffoldBackgroundColor: MeetingColors.bg,
    canvasColor: MeetingColors.bgElevated,
    dividerColor: MeetingColors.border,
    focusColor: MeetingColors.accent.withValues(alpha: 0.24),
    tooltipTheme: const TooltipThemeData(
      waitDuration: Duration(milliseconds: 400),
      decoration: BoxDecoration(color: MeetingColors.surfaceHigh, borderRadius: BorderRadius.all(Radius.circular(8))),
      textStyle: TextStyle(fontFamily: AppTheme.font, color: MeetingColors.text, fontSize: 12),
    ),
    inputDecorationTheme: const InputDecorationTheme(
      isDense: true,
      filled: true,
      fillColor: MeetingColors.bgElevated,
      hintStyle: TextStyle(color: MeetingColors.textMuted),
      prefixIconColor: MeetingColors.textMuted,
      border: OutlineInputBorder(
        borderRadius: BorderRadius.all(Radius.circular(10)),
        borderSide: BorderSide(color: MeetingColors.border),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.all(Radius.circular(10)),
        borderSide: BorderSide(color: MeetingColors.border),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.all(Radius.circular(10)),
        borderSide: BorderSide(color: MeetingColors.accent),
      ),
    ),
    textTheme: base.textTheme.apply(bodyColor: MeetingColors.text, displayColor: MeetingColors.text),
    iconTheme: const IconThemeData(color: MeetingColors.textSec),
  );
}

/// Card surface used by tiles and panels.
BoxDecoration meetingCard({bool highlight = false, double radius = 14}) => BoxDecoration(
  color: highlight ? const Color(0xFF0D1A22) : MeetingColors.surface,
  borderRadius: BorderRadius.circular(radius),
  border: Border.all(color: highlight ? MeetingColors.accent : MeetingColors.border, width: highlight ? 1.5 : 1),
  boxShadow: highlight ? const [BoxShadow(color: Color(0x4000E5FF), blurRadius: 18, spreadRadius: -2)] : null,
);
