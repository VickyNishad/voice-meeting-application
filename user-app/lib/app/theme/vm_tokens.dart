// Design tokens of the VoiceMeeting design system (source: D:\VoiceMeeting\code.txt,
// "Complete 8-Theme Registry"). Lead-owned CONTRACT: field names mirror the
// CSS custom properties (--bg-base → bgBase, --t-ptt-core-bg → pttCore, ...).
//
// Owners: the Theme agent fills all 8 themes (vm_themes.dart) and the picker;
// the UI agent reads tokens via `context.vm` in every widget. Do not use
// hard-coded colours in widgets any more.
//
// CSS → Flutter notes: outer box-shadows → List<BoxShadow>; CSS `inset`
// shadows have no Flutter equivalent and are approximated by the widgets
// (inner gradient / border) — they are NOT stored here.

import 'package:flutter/material.dart';

@immutable
class VmTokens extends ThemeExtension<VmTokens> {
  const VmTokens({
    required this.id,
    required this.name,
    required this.isDark,
    required this.bgBase,
    required this.bgElevated,
    required this.surfaceCard,
    required this.wellBg,
    required this.accentPrimary,
    required this.accentSecondary,
    required this.textPrimary,
    required this.textSecondary,
    required this.textMuted,
    required this.borderSpecular,
    required this.loginBg,
    required this.pttBg,
    required this.glassStrong,
    required this.glassBorder,
    required this.cardShell,
    required this.cardShadow,
    required this.specularRim,
    required this.inputFocusBg,
    required this.inputBorder,
    required this.aurora1,
    required this.aurora2,
    required this.auroraCore,
    required this.dotColor,
    required this.meshColor,
    required this.orbital1,
    required this.orbital2,
    required this.vignette,
    required this.pttHairline,
    required this.pttBezel,
    required this.pttBezelShadow,
    required this.pttWellBg,
    required this.pttCore,
    required this.pttCoreHover,
    required this.pttCoreActive,
    required this.pttCoreBorder,
    required this.pttCoreShadow,
    required this.pttCoreActiveShadow,
    required this.pttMicIdle,
    required this.rowBg,
    required this.rowHover,
    required this.rowBorder,
    required this.pillBg,
    required this.pillBorder,
    required this.pillShadow,
    required this.scrollThumb,
    required this.btnShadow,
    required this.overlayBg,
    required this.homeBar,
    required this.hostSpeaking,
    required this.error,
  });

  /// Registry id, e.g. 'original-obsidian'.
  final String id;

  /// Display name, e.g. 'Original Obsidian'.
  final String name;
  final bool isDark;

  final Color bgBase; // --bg-base
  final Color bgElevated; // --bg-elevated
  final Color surfaceCard; // --surface-card
  final Color wellBg; // --well-bg
  final Color accentPrimary; // --accent-primary
  final Color accentSecondary; // --accent-secondary
  final Color textPrimary; // --text-primary
  final Color textSecondary; // --t-text-sec
  final Color textMuted; // --t-text-muted
  final Color borderSpecular; // --border-specular
  final Gradient loginBg; // --t-login-bg
  final Color pttBg; // --t-ptt-bg
  final Color glassStrong; // --t-glass-strong
  final Color glassBorder; // --t-glass-border
  final Gradient cardShell; // --t-card-shell-bg (1 px gradient frame)
  final List<BoxShadow> cardShadow; // --t-card-shadow
  final Gradient specularRim; // --t-specular-rim
  final Color inputFocusBg; // --t-input-focus-bg
  final Color inputBorder; // --t-input-border
  final Color aurora1; // --t-aurora-1
  final Color aurora2; // --t-aurora-2
  final Color auroraCore; // --t-aurora-core
  final Color dotColor; // --t-dot-color
  final Color meshColor; // --t-mesh-color
  final Color orbital1; // --t-orbital-1
  final Color orbital2; // --t-orbital-2
  final Color vignette; // --t-vignette
  final Color pttHairline; // --t-ptt-hairline
  final Gradient pttBezel; // --t-ptt-bezel-bg
  final List<BoxShadow> pttBezelShadow; // --t-ptt-bezel-shadow (outer parts)
  final Color pttWellBg; // --t-ptt-well-bg
  final Gradient pttCore; // --t-ptt-core-bg
  final Gradient pttCoreHover; // --t-ptt-core-hover-bg
  final Gradient pttCoreActive; // --t-ptt-core-active-bg
  final Color pttCoreBorder; // --t-ptt-core-border
  final List<BoxShadow> pttCoreShadow; // --t-ptt-core-shadow (outer parts)
  final List<BoxShadow> pttCoreActiveShadow; // --t-ptt-core-active-shadow (outer parts)
  final Color pttMicIdle; // --t-ptt-mic-idle
  final Color rowBg; // --t-row-bg
  final Color rowHover; // --t-row-hover
  final Color rowBorder; // --t-row-border
  final Color pillBg; // --t-pill-bg
  final Color pillBorder; // --t-pill-border
  final List<BoxShadow> pillShadow; // --t-pill-shadow
  final Color scrollThumb; // --t-scroll-thumb
  final List<BoxShadow> btnShadow; // --t-btn-shadow (outer parts)
  final Color overlayBg; // --t-overlay-bg
  final Color homeBar; // --t-home-bar

  /// Not in the prototype: product additions (host-speaking indicator, errors).
  final Color hostSpeaking;
  final Color error;

  /// Primary → secondary accent gradient (login button, wave ring, badges).
  LinearGradient get accentGradient =>
      LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: [accentPrimary, accentSecondary]);

  @override
  VmTokens copyWith() => this;

  @override
  VmTokens lerp(ThemeExtension<VmTokens>? other, double t) {
    // Themes switch instantly (no per-token interpolation needed).
    if (other is! VmTokens) return this;
    return t < 0.5 ? this : other;
  }

  /// Original Obsidian — the default theme (values from code.txt).
  static const obsidian = VmTokens(
    id: 'original-obsidian',
    name: 'Original Obsidian',
    isDark: true,
    bgBase: Color(0xFF07090E),
    bgElevated: Color(0xFF0B0D12),
    surfaceCard: Color(0xB810141D),
    wellBg: Color(0xFF090C12),
    accentPrimary: Color(0xFF00E5FF),
    accentSecondary: Color(0xFF6366F1),
    textPrimary: Color(0xFFF8FAFC),
    textSecondary: Color(0xFF94A3B8),
    textMuted: Color(0xFF64748B),
    borderSpecular: Color(0x7000E5FF),
    loginBg: LinearGradient(
      begin: Alignment(-0.34, -0.94),
      end: Alignment(0.34, 0.94),
      colors: [Color(0xFF07090E), Color(0xFF090C14), Color(0xFF0B0E16)],
      stops: [0, 0.48, 1],
    ),
    pttBg: Color(0xFF0B0D12),
    glassStrong: Color(0xF210141D),
    glassBorder: Color(0x16FFFFFF),
    cardShell: LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: [Color(0x7000E5FF), Color(0x2494A3B8), Color(0x0AFFFFFF), Color(0x1F94A3B8), Color(0x706366F1)],
      stops: [0, 0.24, 0.5, 0.76, 1],
    ),
    cardShadow: [
      BoxShadow(color: Color(0xC7000000), offset: Offset(0, 28), blurRadius: 64),
      BoxShadow(color: Color(0x8C000000), offset: Offset(0, 12), blurRadius: 30),
      BoxShadow(color: Color(0x2E00E5FF), blurRadius: 46, spreadRadius: -10),
      BoxShadow(color: Color(0x296366F1), blurRadius: 56, spreadRadius: -14),
    ],
    specularRim: LinearGradient(
      colors: [Color(0x0000E5FF), Color(0x9400E5FF), Color(0xB8FFFFFF), Color(0x946366F1), Color(0x006366F1)],
      stops: [0, 0.35, 0.5, 0.65, 1],
    ),
    inputFocusBg: Color(0xFF0A0E16),
    inputBorder: Color(0x14FFFFFF),
    aurora1: Color(0x3300E5FF),
    aurora2: Color(0x386366F1),
    auroraCore: Color(0x1F00E5FF),
    dotColor: Color(0x3094A3B8),
    meshColor: Color(0x06FFFFFF),
    orbital1: Color(0x2900E5FF),
    orbital2: Color(0x246366F1),
    vignette: Color(0xC7040509),
    pttHairline: Color(0x12FFFFFF),
    pttBezel: LinearGradient(
      begin: Alignment(-0.8, -1),
      end: Alignment(0.8, 1),
      colors: [Color(0xFF1E2430), Color(0xFF12151E), Color(0xFF0E1117)],
      stops: [0, 0.52, 1],
    ),
    pttBezelShadow: [
      BoxShadow(color: Color(0xE6000000), offset: Offset(0, 20), blurRadius: 44, spreadRadius: -10),
      BoxShadow(color: Color(0xB8000000), offset: Offset(0, 2), blurRadius: 6),
    ],
    pttWellBg: Color(0xFF06070A),
    pttCore: LinearGradient(
      begin: Alignment(-0.8, -1),
      end: Alignment(0.8, 1),
      colors: [Color(0xFF191D28), Color(0xFF10131B), Color(0xFF0C0E14)],
      stops: [0, 0.6, 1],
    ),
    pttCoreHover: LinearGradient(
      begin: Alignment(-0.8, -1),
      end: Alignment(0.8, 1),
      colors: [Color(0xFF1E2432), Color(0xFF121621), Color(0xFF0D1017)],
      stops: [0, 0.6, 1],
    ),
    pttCoreActive: RadialGradient(
      center: Alignment(0, -0.16),
      colors: [Color(0x3D00E5FF), Color(0x266366F1), Color(0xFA0C0F17)],
      stops: [0, 0.48, 1],
    ),
    pttCoreBorder: Color(0x16FFFFFF),
    pttCoreShadow: [BoxShadow(color: Color(0xB8000000), offset: Offset(0, 8), blurRadius: 18)],
    pttCoreActiveShadow: [
      BoxShadow(color: Color(0xE6000000), offset: Offset(0, 2), blurRadius: 6),
      BoxShadow(color: Color(0x5C00E5FF), blurRadius: 30),
    ],
    pttMicIdle: Color(0xFFE2E8F0),
    rowBg: Color(0x07FFFFFF),
    rowHover: Color(0x0EFFFFFF),
    rowBorder: Color(0x0FFFFFFF),
    pillBg: Color(0xD110131C),
    pillBorder: Color(0x1AFFFFFF),
    pillShadow: [BoxShadow(color: Color(0x80000000), offset: Offset(0, 8), blurRadius: 24)],
    scrollThumb: Color(0x24FFFFFF),
    btnShadow: [
      BoxShadow(color: Color(0x6100E5FF), offset: Offset(0, 10), blurRadius: 26, spreadRadius: -6),
      BoxShadow(color: Color(0x5C6366F1), offset: Offset(0, 4), blurRadius: 12, spreadRadius: -2),
    ],
    overlayBg: Color(0xD107090E),
    homeBar: Color(0x2EFFFFFF),
    hostSpeaking: Color(0xFF22C55E),
    error: Color(0xFFFF6B81),
  );
}

extension VmTokensContext on BuildContext {
  /// The active theme's design tokens (falls back to Original Obsidian).
  VmTokens get vm => Theme.of(this).extension<VmTokens>() ?? VmTokens.obsidian;
}
