// The eight VoiceMeeting themes (4 dark + 4 light), converted 1:1 from the
// JS "Complete 8-Theme Registry" in D:\VoiceMeeting\code.txt. Original
// Obsidian is the Lead-owned [VmTokens.obsidian]; the other seven were
// generated from the registry with the same rules:
//
//  * rgba(r, g, b, a) → Color(0xAARRGGBB) with AA = round(a * 255).
//  * linear-gradient(Ndeg) → begin/end Alignment on the CSS direction vector
//    (sin N, -cos N) scaled to the box edge; `transparent` stops take the
//    neighbour's RGB with alpha 0 (CSS interpolates premultiplied).
//  * radial-gradient(circle at X% Y%) → RadialGradient(center: ...).
//  * box-shadow → outer BoxShadows only; `inset` parts are approximated in
//    the widgets (see vm_tokens.dart).
//  * --t-ptt-bg is a gradient in the light themes, the token is a Color: the
//    middle stop (the darkest of the three) is used.
//  * hostSpeaking / error are product additions (not in the prototype):
//    green / red with ≥ 4.5:1 contrast on the theme's surfaces (dark themes
//    #22C55E / #FF6B81, light themes #166534 / #BE123C).

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'vm_tokens.dart';

/// Legacy "Original Obsidian" constants, kept so older widgets keep compiling.
/// New code must read the active theme via `context.vm` instead.
abstract final class Obsidian {
  static const bgTop = Color(0xFF07090E);
  static const bgMid = Color(0xFF090C14);
  static const bgBottom = Color(0xFF0B0E16);
  static const card = Color(0xB810141D);
  static const well = Color(0xFF090C12);
  static const wellFocus = Color(0xFF0A0E16);
  static const accent = Color(0xFF00E5FF);
  static const accent2 = Color(0xFF6366F1);
  static const text = Color(0xFFF8FAFC);
  static const textSec = Color(0xFF94A3B8);
  static const textMuted = Color(0xFF64748B);
  static const inputBorder = Color(0x14FFFFFF);
  static const error = Color(0xFFFF6B81);
  static const hostSpeaking = Color(0xFF22C55E);
}

/// Default theme id.
const defaultThemeId = 'original-obsidian';

/// Original Obsidian (Dark) — the Lead-owned contract values.
const originalObsidian = VmTokens.obsidian;

/// Obsidian Cyan (Dark) — values from code.txt "Complete 8-Theme Registry".
const obsidianCyan = VmTokens(
  id: 'obsidian-cyan',
  name: 'Obsidian Cyan',
  isDark: true,
  bgBase: Color(0xFF05080F),
  bgElevated: Color(0xFF0C1320),
  surfaceCard: Color(0xCC0C1320),
  wellBg: Color(0xFF070B14),
  accentPrimary: Color(0xFF06B6D4),
  accentSecondary: Color(0xFF22D3EE),
  textPrimary: Color(0xFFF8FAFC),
  textSecondary: Color(0xFF94A3B8),
  textMuted: Color(0xFF64748B),
  borderSpecular: Color(0x8022D3EE),
  loginBg: LinearGradient(
    begin: Alignment(-0.36, -1),
    end: Alignment(0.36, 1),
    colors: [Color(0xFF05080F), Color(0xFF080E1A), Color(0xFF0C1320)],
    stops: [0, 0.52, 1],
  ),
  pttBg: Color(0xFF05080F), // CSS: #05080F
  glassStrong: Color(0xF50C1320),
  glassBorder: Color(0x1F22D3EE),
  cardShell: LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [Color(0x8006B6D4), Color(0x2494A3B8), Color(0x0AFFFFFF), Color(0x1F94A3B8), Color(0x7A22D3EE)],
    stops: [0, 0.24, 0.5, 0.76, 1],
  ),
  cardShadow: [
    BoxShadow(color: Color(0xCC000000), offset: Offset(0, 28), blurRadius: 64),
    BoxShadow(color: Color(0x3D06B6D4), blurRadius: 48, spreadRadius: -10),
  ],
  specularRim: LinearGradient(
    begin: Alignment.centerLeft,
    end: Alignment.centerRight,
    colors: [Color(0x0006B6D4), Color(0x9E06B6D4), Color(0xBFFFFFFF), Color(0x9E22D3EE), Color(0x0022D3EE)],
    stops: [0, 0.35, 0.5, 0.65, 1],
  ),
  inputFocusBg: Color(0xFF09101D),
  inputBorder: Color(0x1C22D3EE),
  aurora1: Color(0x3D06B6D4),
  aurora2: Color(0x2E22D3EE),
  auroraCore: Color(0x2406B6D4),
  dotColor: Color(0x3322D3EE),
  meshColor: Color(0x0822D3EE),
  orbital1: Color(0x2E06B6D4),
  orbital2: Color(0x2922D3EE),
  vignette: Color(0xC703050A),
  pttHairline: Color(0x1A22D3EE),
  pttBezel: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFF1E293B), Color(0xFF0F172A), Color(0xFF070B14)],
    stops: [0, 0.52, 1],
  ),
  pttBezelShadow: [
    BoxShadow(color: Color(0xEB000000), offset: Offset(0, 20), blurRadius: 44, spreadRadius: -10),
    BoxShadow(color: Color(0xB8000000), offset: Offset(0, 2), blurRadius: 6),
  ],
  pttWellBg: Color(0xFF04070D),
  pttCore: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFF162033), Color(0xFF0C1320), Color(0xFF080D17)],
    stops: [0, 0.6, 1],
  ),
  pttCoreHover: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFF1A273D), Color(0xFF0F1829), Color(0xFF0A101C)],
    stops: [0, 0.6, 1],
  ),
  pttCoreActive: RadialGradient(
    center: Alignment(0, -0.16),
    colors: [Color(0x4706B6D4), Color(0x2922D3EE), Color(0xFF080E1A)],
    stops: [0, 0.5, 1],
  ),
  pttCoreBorder: Color(0x1F22D3EE),
  pttCoreShadow: [BoxShadow(color: Color(0xBF000000), offset: Offset(0, 8), blurRadius: 18)],
  pttCoreActiveShadow: [
    BoxShadow(color: Color(0xE6000000), offset: Offset(0, 2), blurRadius: 6),
    BoxShadow(color: Color(0x6622D3EE), blurRadius: 32),
  ],
  pttMicIdle: Color(0xFFECFEFF),
  rowBg: Color(0x08FFFFFF),
  rowHover: Color(0x1222D3EE),
  rowBorder: Color(0x1722D3EE),
  pillBg: Color(0xD60C1320),
  pillBorder: Color(0x2422D3EE),
  pillShadow: [BoxShadow(color: Color(0x80000000), offset: Offset(0, 8), blurRadius: 24)],
  scrollThumb: Color(0x3322D3EE),
  btnShadow: [
    BoxShadow(color: Color(0x7006B6D4), offset: Offset(0, 10), blurRadius: 26, spreadRadius: -6),
    BoxShadow(color: Color(0x5722D3EE), offset: Offset(0, 4), blurRadius: 12, spreadRadius: -2),
  ],
  overlayBg: Color(0xD605080F),
  homeBar: Color(0x33ECFEFF),
  hostSpeaking: Color(0xFF22C55E),
  error: Color(0xFFFF6B81),
);

/// Midnight Gold (Dark) — values from code.txt "Complete 8-Theme Registry".
const midnightGold = VmTokens(
  id: 'midnight-gold',
  name: 'Midnight Gold',
  isDark: true,
  bgBase: Color(0xFF09090B),
  bgElevated: Color(0xFF121215),
  surfaceCard: Color(0xD118181B),
  wellBg: Color(0xFF0D0D10),
  accentPrimary: Color(0xFFF59E0B),
  accentSecondary: Color(0xFFFBBF24),
  textPrimary: Color(0xFFFAFAFA),
  textSecondary: Color(0xFFA1A1AA),
  textMuted: Color(0xFF71717A),
  borderSpecular: Color(0x75F59E0B),
  loginBg: LinearGradient(
    begin: Alignment(-0.36, -1),
    end: Alignment(0.36, 1),
    colors: [Color(0xFF09090B), Color(0xFF111012), Color(0xFF141316)],
    stops: [0, 0.5, 1],
  ),
  pttBg: Color(0xFF09090B), // CSS: #09090B
  glassStrong: Color(0xF518181B),
  glassBorder: Color(0x17FFFFFF),
  cardShell: LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [Color(0x75F59E0B), Color(0x24A1A1AA), Color(0x0AFFFFFF), Color(0x1FA1A1AA), Color(0x70FBBF24)],
    stops: [0, 0.24, 0.5, 0.76, 1],
  ),
  cardShadow: [
    BoxShadow(color: Color(0xD1000000), offset: Offset(0, 28), blurRadius: 64),
    BoxShadow(color: Color(0x2BF59E0B), blurRadius: 46, spreadRadius: -10),
  ],
  specularRim: LinearGradient(
    begin: Alignment.centerLeft,
    end: Alignment.centerRight,
    colors: [Color(0x00F59E0B), Color(0x94F59E0B), Color(0xADFFFBEB), Color(0x94FBBF24), Color(0x00FBBF24)],
    stops: [0, 0.35, 0.5, 0.65, 1],
  ),
  inputFocusBg: Color(0xFF131317),
  inputBorder: Color(0x16FFFFFF),
  aurora1: Color(0x2EF59E0B),
  aurora2: Color(0x26FBBF24),
  auroraCore: Color(0x1AF59E0B),
  dotColor: Color(0x2EA1A1AA),
  meshColor: Color(0x06FFFFFF),
  orbital1: Color(0x2BF59E0B),
  orbital2: Color(0x24FBBF24),
  vignette: Color(0xC7050507),
  pttHairline: Color(0x12FFFFFF),
  pttBezel: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFF27272A), Color(0xFF18181B), Color(0xFF0D0D10)],
    stops: [0, 0.52, 1],
  ),
  pttBezelShadow: [
    BoxShadow(color: Color(0xE6000000), offset: Offset(0, 20), blurRadius: 44, spreadRadius: -10),
    BoxShadow(color: Color(0xBD000000), offset: Offset(0, 2), blurRadius: 6),
  ],
  pttWellBg: Color(0xFF070709),
  pttCore: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFF222226), Color(0xFF161619), Color(0xFF0F0F12)],
    stops: [0, 0.6, 1],
  ),
  pttCoreHover: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFF28282D), Color(0xFF1A1A1E), Color(0xFF121216)],
    stops: [0, 0.6, 1],
  ),
  pttCoreActive: RadialGradient(
    center: Alignment(0, -0.16),
    colors: [Color(0x3DF59E0B), Color(0x24FBBF24), Color(0xFF121215)],
    stops: [0, 0.5, 1],
  ),
  pttCoreBorder: Color(0x16FFFFFF),
  pttCoreShadow: [BoxShadow(color: Color(0xBD000000), offset: Offset(0, 8), blurRadius: 18)],
  pttCoreActiveShadow: [
    BoxShadow(color: Color(0xE6000000), offset: Offset(0, 2), blurRadius: 6),
    BoxShadow(color: Color(0x59F59E0B), blurRadius: 30),
  ],
  pttMicIdle: Color(0xFFF4F4F5),
  rowBg: Color(0x07FFFFFF),
  rowHover: Color(0x0FFFFFFF),
  rowBorder: Color(0x0FFFFFFF),
  pillBg: Color(0xD618181B),
  pillBorder: Color(0x1AFFFFFF),
  pillShadow: [BoxShadow(color: Color(0x80000000), offset: Offset(0, 8), blurRadius: 24)],
  scrollThumb: Color(0x26FFFFFF),
  btnShadow: [
    BoxShadow(color: Color(0x66F59E0B), offset: Offset(0, 10), blurRadius: 26, spreadRadius: -6),
    BoxShadow(color: Color(0x4DFBBF24), offset: Offset(0, 4), blurRadius: 12, spreadRadius: -2),
  ],
  overlayBg: Color(0xD109090B),
  homeBar: Color(0x2EFFFFFF),
  hostSpeaking: Color(0xFF22C55E),
  error: Color(0xFFFF6B81),
);

/// Abyssal Violet (Dark) — values from code.txt "Complete 8-Theme Registry".
const abyssalViolet = VmTokens(
  id: 'abyssal-violet',
  name: 'Abyssal Violet',
  isDark: true,
  bgBase: Color(0xFF080710),
  bgElevated: Color(0xFF110D20),
  surfaceCard: Color(0xC7141024),
  wellBg: Color(0xFF0B0914),
  accentPrimary: Color(0xFFA855F7),
  accentSecondary: Color(0xFFEC4899),
  textPrimary: Color(0xFFFAF5FF),
  textSecondary: Color(0xFFA79EC0),
  textMuted: Color(0xFF72698E),
  borderSpecular: Color(0x7AA855F7),
  loginBg: LinearGradient(
    begin: Alignment(-0.36, -1),
    end: Alignment(0.36, 1),
    colors: [Color(0xFF080710), Color(0xFF0E0B1A), Color(0xFF120D1F)],
    stops: [0, 0.5, 1],
  ),
  pttBg: Color(0xFF080710), // CSS: #080710
  glassStrong: Color(0xF5141024),
  glassBorder: Color(0x16FFFFFF),
  cardShell: LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [Color(0x7AA855F7), Color(0x2494A3B8), Color(0x0AFFFFFF), Color(0x1F94A3B8), Color(0x7AEC4899)],
    stops: [0, 0.24, 0.5, 0.76, 1],
  ),
  cardShadow: [
    BoxShadow(color: Color(0xD1000000), offset: Offset(0, 28), blurRadius: 64),
    BoxShadow(color: Color(0x38A855F7), blurRadius: 48, spreadRadius: -10),
    BoxShadow(color: Color(0x2EEC4899), blurRadius: 58, spreadRadius: -14),
  ],
  specularRim: LinearGradient(
    begin: Alignment.centerLeft,
    end: Alignment.centerRight,
    colors: [Color(0x00A855F7), Color(0x99A855F7), Color(0xB3FFFFFF), Color(0x99EC4899), Color(0x00EC4899)],
    stops: [0, 0.35, 0.5, 0.65, 1],
  ),
  inputFocusBg: Color(0xFF120E20),
  inputBorder: Color(0x16FFFFFF),
  aurora1: Color(0x38A855F7),
  aurora2: Color(0x33EC4899),
  auroraCore: Color(0x1FA855F7),
  dotColor: Color(0x2EC4B5FD),
  meshColor: Color(0x06FFFFFF),
  orbital1: Color(0x2BA855F7),
  orbital2: Color(0x26EC4899),
  vignette: Color(0xC705040A),
  pttHairline: Color(0x13FFFFFF),
  pttBezel: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFF272038), Color(0xFF141020), Color(0xFF090710)],
    stops: [0, 0.52, 1],
  ),
  pttBezelShadow: [
    BoxShadow(color: Color(0xE6000000), offset: Offset(0, 20), blurRadius: 44, spreadRadius: -10),
    BoxShadow(color: Color(0xBD000000), offset: Offset(0, 2), blurRadius: 6),
  ],
  pttWellBg: Color(0xFF06050B),
  pttCore: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFF1D172B), Color(0xFF120E1D), Color(0xFF0C0914)],
    stops: [0, 0.6, 1],
  ),
  pttCoreHover: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFF241D35), Color(0xFF161124), Color(0xFF0F0B19)],
    stops: [0, 0.6, 1],
  ),
  pttCoreActive: RadialGradient(
    center: Alignment(0, -0.16),
    colors: [Color(0x42A855F7), Color(0x29EC4899), Color(0xFF0D0A16)],
    stops: [0, 0.5, 1],
  ),
  pttCoreBorder: Color(0x16FFFFFF),
  pttCoreShadow: [BoxShadow(color: Color(0xBD000000), offset: Offset(0, 8), blurRadius: 18)],
  pttCoreActiveShadow: [
    BoxShadow(color: Color(0xE6000000), offset: Offset(0, 2), blurRadius: 6),
    BoxShadow(color: Color(0x5CA855F7), blurRadius: 32),
  ],
  pttMicIdle: Color(0xFFF3E8FF),
  rowBg: Color(0x07FFFFFF),
  rowHover: Color(0x0EFFFFFF),
  rowBorder: Color(0x0FFFFFFF),
  pillBg: Color(0xD6141024),
  pillBorder: Color(0x1AFFFFFF),
  pillShadow: [BoxShadow(color: Color(0x80000000), offset: Offset(0, 8), blurRadius: 24)],
  scrollThumb: Color(0x26FFFFFF),
  btnShadow: [
    BoxShadow(color: Color(0x66A855F7), offset: Offset(0, 10), blurRadius: 26, spreadRadius: -6),
    BoxShadow(color: Color(0x57EC4899), offset: Offset(0, 4), blurRadius: 12, spreadRadius: -2),
  ],
  overlayBg: Color(0xD6080710),
  homeBar: Color(0x33F3E8FF),
  hostSpeaking: Color(0xFF22C55E),
  error: Color(0xFFFF6B81),
);

/// Daylight Porcelain (Light) — values from code.txt "Complete 8-Theme Registry".
const daylightPorcelain = VmTokens(
  id: 'daylight-porcelain',
  name: 'Daylight Porcelain',
  isDark: false,
  bgBase: Color(0xFFF4F7FB),
  bgElevated: Color(0xFFFFFFFF),
  surfaceCard: Color(0xD1FFFFFF),
  wellBg: Color(0xFFEEF2F7),
  accentPrimary: Color(0xFF2563EB),
  accentSecondary: Color(0xFF3B82F6),
  textPrimary: Color(0xFF0F172A),
  textSecondary: Color(0xFF475569),
  textMuted: Color(0xFF64748B),
  borderSpecular: Color(0x572563EB),
  loginBg: LinearGradient(
    begin: Alignment(-0.36, -1),
    end: Alignment(0.36, 1),
    colors: [Color(0xFFF4F7FB), Color(0xFFECF1F8), Color(0xFFF8FAFC)],
    stops: [0, 0.52, 1],
  ),
  pttBg: Color(0xFFEDF2F9), // CSS: linear-gradient(160deg, #F4F7FB 0%, #EDF2F9 52%, #F8FAFC 100%) (middle stop)
  glassStrong: Color(0xF2FFFFFF),
  glassBorder: Color(0x160F172A),
  cardShell: LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [Color(0x5C2563EB), Color(0x3D94A3B8), Color(0xF0FFFFFF), Color(0x573B82F6)],
    stops: [0, 0.35, 0.55, 1],
  ),
  cardShadow: [
    BoxShadow(color: Color(0x240F172A), offset: Offset(0, 26), blurRadius: 56, spreadRadius: -12),
    BoxShadow(color: Color(0x120F172A), offset: Offset(0, 10), blurRadius: 24, spreadRadius: -6),
    BoxShadow(color: Color(0x1F2563EB), blurRadius: 36, spreadRadius: -10),
  ],
  specularRim: LinearGradient(
    begin: Alignment.centerLeft,
    end: Alignment.centerRight,
    colors: [Color(0x00FFFFFF), Color(0xF5FFFFFF), Color(0x00FFFFFF)],
    stops: [0, 0.5, 1],
  ),
  inputFocusBg: Color(0xFFFFFFFF),
  inputBorder: Color(0x1A0F172A),
  aurora1: Color(0x212563EB),
  aurora2: Color(0x1F3B82F6),
  auroraCore: Color(0x122563EB),
  dotColor: Color(0x210F172A),
  meshColor: Color(0x080F172A),
  orbital1: Color(0x292563EB),
  orbital2: Color(0x243B82F6),
  vignette: Color(0x57CBD5E1),
  pttHairline: Color(0x160F172A),
  pttBezel: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFE2E8F0), Color(0xFFCBD5E1)],
    stops: [0, 0.52, 1],
  ),
  pttBezelShadow: [
    BoxShadow(color: Color(0x2E0F172A), offset: Offset(0, 20), blurRadius: 42, spreadRadius: -10),
    BoxShadow(color: Color(0x140F172A), offset: Offset(0, 4), blurRadius: 10),
  ],
  pttWellBg: Color(0xFFDCE4EE),
  pttCore: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFF1F5F9), Color(0xFFE6EDF6)],
    stops: [0, 0.64, 1],
  ),
  pttCoreHover: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFF8FAFC), Color(0xFFECF2F9)],
    stops: [0, 0.6, 1],
  ),
  pttCoreActive: RadialGradient(
    center: Alignment(0, -0.16),
    colors: [Color(0x242563EB), Color(0x143B82F6), Color(0xFFFFFFFF)],
    stops: [0, 0.52, 1],
  ),
  pttCoreBorder: Color(0x140F172A),
  pttCoreShadow: [BoxShadow(color: Color(0x1C0F172A), offset: Offset(0, 8), blurRadius: 18)],
  pttCoreActiveShadow: [
    BoxShadow(color: Color(0x1F0F172A), offset: Offset(0, 2), blurRadius: 6),
    BoxShadow(color: Color(0x402563EB), blurRadius: 28),
  ],
  pttMicIdle: Color(0xFF1E293B),
  rowBg: Color(0x080F172A),
  rowHover: Color(0x0F0F172A),
  rowBorder: Color(0x110F172A),
  pillBg: Color(0xDBFFFFFF),
  pillBorder: Color(0x170F172A),
  pillShadow: [BoxShadow(color: Color(0x140F172A), offset: Offset(0, 8), blurRadius: 24)],
  scrollThumb: Color(0x290F172A),
  btnShadow: [
    BoxShadow(color: Color(0x5C2563EB), offset: Offset(0, 10), blurRadius: 24, spreadRadius: -6),
    BoxShadow(color: Color(0x3D3B82F6), offset: Offset(0, 4), blurRadius: 10, spreadRadius: -2),
  ],
  overlayBg: Color(0xCCF4F7FB),
  homeBar: Color(0x380F172A),
  hostSpeaking: Color(0xFF166534),
  error: Color(0xFFBE123C),
);

/// Alabaster Sage (Light) — values from code.txt "Complete 8-Theme Registry".
const alabasterSage = VmTokens(
  id: 'alabaster-sage',
  name: 'Alabaster Sage',
  isDark: false,
  bgBase: Color(0xFFF7F6F2),
  bgElevated: Color(0xFFFFFDF9),
  surfaceCard: Color(0xDBFFFDF9),
  wellBg: Color(0xFFECEAE2),
  accentPrimary: Color(0xFF059669),
  accentSecondary: Color(0xFF10B981),
  textPrimary: Color(0xFF1C1917),
  textSecondary: Color(0xFF57534E),
  textMuted: Color(0xFF78716C),
  borderSpecular: Color(0x59059669),
  loginBg: LinearGradient(
    begin: Alignment(-0.36, -1),
    end: Alignment(0.36, 1),
    colors: [Color(0xFFF7F6F2), Color(0xFFEFECE4), Color(0xFFFAF9F5)],
    stops: [0, 0.52, 1],
  ),
  pttBg: Color(0xFFEFECE4), // CSS: linear-gradient(160deg, #F7F6F2 0%, #EFECE4 52%, #FAF9F5 100%) (middle stop)
  glassStrong: Color(0xF5FFFDF9),
  glassBorder: Color(0x161C1917),
  cardShell: LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [Color(0x5C059669), Color(0x3DA8A29E), Color(0xF0FFFDF9), Color(0x5710B981)],
    stops: [0, 0.36, 0.55, 1],
  ),
  cardShadow: [
    BoxShadow(color: Color(0x211C1917), offset: Offset(0, 26), blurRadius: 56, spreadRadius: -12),
    BoxShadow(color: Color(0x121C1917), offset: Offset(0, 10), blurRadius: 24, spreadRadius: -6),
    BoxShadow(color: Color(0x1C059669), blurRadius: 36, spreadRadius: -10),
  ],
  specularRim: LinearGradient(
    begin: Alignment.centerLeft,
    end: Alignment.centerRight,
    colors: [Color(0x00FFFFFF), Color(0xF2FFFFFF), Color(0x00FFFFFF)],
    stops: [0, 0.5, 1],
  ),
  inputFocusBg: Color(0xFFFFFDF9),
  inputBorder: Color(0x1A1C1917),
  aurora1: Color(0x1F059669),
  aurora2: Color(0x1F10B981),
  auroraCore: Color(0x12059669),
  dotColor: Color(0x211C1917),
  meshColor: Color(0x081C1917),
  orbital1: Color(0x29059669),
  orbital2: Color(0x2410B981),
  vignette: Color(0x57D6D3D1),
  pttHairline: Color(0x171C1917),
  pttBezel: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFDF9), Color(0xFFE7E4DC), Color(0xFFD5D0C5)],
    stops: [0, 0.52, 1],
  ),
  pttBezelShadow: [
    BoxShadow(color: Color(0x291C1917), offset: Offset(0, 20), blurRadius: 42, spreadRadius: -10),
    BoxShadow(color: Color(0x141C1917), offset: Offset(0, 4), blurRadius: 10),
  ],
  pttWellBg: Color(0xFFDDD8CE),
  pttCore: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFDF9), Color(0xFFF2EFE8), Color(0xFFEAE6DD)],
    stops: [0, 0.64, 1],
  ),
  pttCoreHover: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFF7F4EE), Color(0xFFEEEAE2)],
    stops: [0, 0.6, 1],
  ),
  pttCoreActive: RadialGradient(
    center: Alignment(0, -0.16),
    colors: [Color(0x24059669), Color(0x1410B981), Color(0xFFFFFDF9)],
    stops: [0, 0.52, 1],
  ),
  pttCoreBorder: Color(0x171C1917),
  pttCoreShadow: [BoxShadow(color: Color(0x1A1C1917), offset: Offset(0, 8), blurRadius: 18)],
  pttCoreActiveShadow: [
    BoxShadow(color: Color(0x1F1C1917), offset: Offset(0, 2), blurRadius: 6),
    BoxShadow(color: Color(0x3D059669), blurRadius: 28),
  ],
  pttMicIdle: Color(0xFF292524),
  rowBg: Color(0x081C1917),
  rowHover: Color(0x0F1C1917),
  rowBorder: Color(0x121C1917),
  pillBg: Color(0xE0FFFDF9),
  pillBorder: Color(0x171C1917),
  pillShadow: [BoxShadow(color: Color(0x141C1917), offset: Offset(0, 8), blurRadius: 24)],
  scrollThumb: Color(0x291C1917),
  btnShadow: [
    BoxShadow(color: Color(0x57059669), offset: Offset(0, 10), blurRadius: 24, spreadRadius: -6),
    BoxShadow(color: Color(0x3810B981), offset: Offset(0, 4), blurRadius: 10, spreadRadius: -2),
  ],
  overlayBg: Color(0xCCF7F6F2),
  homeBar: Color(0x381C1917),
  hostSpeaking: Color(0xFF166534),
  error: Color(0xFFBE123C),
);

/// Lavender Crystal (Light) — values from code.txt "Complete 8-Theme Registry".
const lavenderCrystal = VmTokens(
  id: 'lavender-crystal',
  name: 'Lavender Crystal',
  isDark: false,
  bgBase: Color(0xFFF5F3FF),
  bgElevated: Color(0xFFFFFFFF),
  surfaceCard: Color(0xD6FFFFFF),
  wellBg: Color(0xFFEDE9FE),
  accentPrimary: Color(0xFF6D28D9),
  accentSecondary: Color(0xFF8B5CF6),
  textPrimary: Color(0xFF1E1B4B),
  textSecondary: Color(0xFF4C4479),
  textMuted: Color(0xFF70689E),
  borderSpecular: Color(0x5C6D28D9),
  loginBg: LinearGradient(
    begin: Alignment(-0.36, -1),
    end: Alignment(0.36, 1),
    colors: [Color(0xFFF5F3FF), Color(0xFFEDE9FE), Color(0xFFFAF8FF)],
    stops: [0, 0.52, 1],
  ),
  pttBg: Color(0xFFEDE9FE), // CSS: linear-gradient(160deg, #F5F3FF 0%, #EDE9FE 52%, #FAF8FF 100%) (middle stop)
  glassStrong: Color(0xF5FFFFFF),
  glassBorder: Color(0x161E1B4B),
  cardShell: LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [Color(0x5C6D28D9), Color(0x40A78BFA), Color(0xF0FFFFFF), Color(0x578B5CF6)],
    stops: [0, 0.36, 0.55, 1],
  ),
  cardShadow: [
    BoxShadow(color: Color(0x241E1B4B), offset: Offset(0, 26), blurRadius: 56, spreadRadius: -12),
    BoxShadow(color: Color(0x121E1B4B), offset: Offset(0, 10), blurRadius: 24, spreadRadius: -6),
    BoxShadow(color: Color(0x216D28D9), blurRadius: 36, spreadRadius: -10),
  ],
  specularRim: LinearGradient(
    begin: Alignment.centerLeft,
    end: Alignment.centerRight,
    colors: [Color(0x00FFFFFF), Color(0xF5FFFFFF), Color(0x00FFFFFF)],
    stops: [0, 0.5, 1],
  ),
  inputFocusBg: Color(0xFFFFFFFF),
  inputBorder: Color(0x1A1E1B4B),
  aurora1: Color(0x1F6D28D9),
  aurora2: Color(0x218B5CF6),
  auroraCore: Color(0x126D28D9),
  dotColor: Color(0x211E1B4B),
  meshColor: Color(0x081E1B4B),
  orbital1: Color(0x296D28D9),
  orbital2: Color(0x248B5CF6),
  vignette: Color(0x61DDD6FE),
  pttHairline: Color(0x171E1B4B),
  pttBezel: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFE5DDFB), Color(0xFFCFC3F6)],
    stops: [0, 0.52, 1],
  ),
  pttBezelShadow: [
    BoxShadow(color: Color(0x2B1E1B4B), offset: Offset(0, 20), blurRadius: 42, spreadRadius: -10),
    BoxShadow(color: Color(0x141E1B4B), offset: Offset(0, 4), blurRadius: 10),
  ],
  pttWellBg: Color(0xFFDDD3FA),
  pttCore: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFF4F0FF), Color(0xFFEBE4FE)],
    stops: [0, 0.64, 1],
  ),
  pttCoreHover: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFF9F7FF), Color(0xFFEFE9FE)],
    stops: [0, 0.6, 1],
  ),
  pttCoreActive: RadialGradient(
    center: Alignment(0, -0.16),
    colors: [Color(0x246D28D9), Color(0x148B5CF6), Color(0xFFFFFFFF)],
    stops: [0, 0.52, 1],
  ),
  pttCoreBorder: Color(0x171E1B4B),
  pttCoreShadow: [BoxShadow(color: Color(0x1A1E1B4B), offset: Offset(0, 8), blurRadius: 18)],
  pttCoreActiveShadow: [
    BoxShadow(color: Color(0x1F1E1B4B), offset: Offset(0, 2), blurRadius: 6),
    BoxShadow(color: Color(0x406D28D9), blurRadius: 28),
  ],
  pttMicIdle: Color(0xFF1E1B4B),
  rowBg: Color(0x081E1B4B),
  rowHover: Color(0x0F1E1B4B),
  rowBorder: Color(0x121E1B4B),
  pillBg: Color(0xDBFFFFFF),
  pillBorder: Color(0x171E1B4B),
  pillShadow: [BoxShadow(color: Color(0x141E1B4B), offset: Offset(0, 8), blurRadius: 24)],
  scrollThumb: Color(0x291E1B4B),
  btnShadow: [
    BoxShadow(color: Color(0x5C6D28D9), offset: Offset(0, 10), blurRadius: 24, spreadRadius: -6),
    BoxShadow(color: Color(0x3D8B5CF6), offset: Offset(0, 4), blurRadius: 10, spreadRadius: -2),
  ],
  overlayBg: Color(0xD1F5F3FF),
  homeBar: Color(0x381E1B4B),
  hostSpeaking: Color(0xFF166534),
  error: Color(0xFFBE123C),
);

/// Warm Coral Paper (Light) — values from code.txt "Complete 8-Theme Registry".
const warmCoralPaper = VmTokens(
  id: 'warm-coral-paper',
  name: 'Warm Coral Paper',
  isDark: false,
  bgBase: Color(0xFFFAF5F4),
  bgElevated: Color(0xFFFFFFFF),
  surfaceCard: Color(0xDBFFFFFF),
  wellBg: Color(0xFFF3EAE8),
  accentPrimary: Color(0xFFEA580C),
  accentSecondary: Color(0xFFF97316),
  textPrimary: Color(0xFF1C1412),
  textSecondary: Color(0xFF574C49),
  textMuted: Color(0xFF7C6E6A),
  borderSpecular: Color(0x59EA580C),
  loginBg: LinearGradient(
    begin: Alignment(-0.36, -1),
    end: Alignment(0.36, 1),
    colors: [Color(0xFFFAF5F4), Color(0xFFF5ECEA), Color(0xFFFCF9F8)],
    stops: [0, 0.52, 1],
  ),
  pttBg: Color(0xFFF5ECEA), // CSS: linear-gradient(160deg, #FAF5F4 0%, #F5ECEA 52%, #FCF9F8 100%) (middle stop)
  glassStrong: Color(0xF5FFFFFF),
  glassBorder: Color(0x161C1412),
  cardShell: LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [Color(0x5CEA580C), Color(0x3DA1A1AA), Color(0xF0FFFFFF), Color(0x57F97316)],
    stops: [0, 0.36, 0.55, 1],
  ),
  cardShadow: [
    BoxShadow(color: Color(0x211C1412), offset: Offset(0, 26), blurRadius: 56, spreadRadius: -12),
    BoxShadow(color: Color(0x121C1412), offset: Offset(0, 10), blurRadius: 24, spreadRadius: -6),
    BoxShadow(color: Color(0x1FEA580C), blurRadius: 36, spreadRadius: -10),
  ],
  specularRim: LinearGradient(
    begin: Alignment.centerLeft,
    end: Alignment.centerRight,
    colors: [Color(0x00FFFFFF), Color(0xF5FFFFFF), Color(0x00FFFFFF)],
    stops: [0, 0.5, 1],
  ),
  inputFocusBg: Color(0xFFFFFFFF),
  inputBorder: Color(0x1A1C1412),
  aurora1: Color(0x1FEA580C),
  aurora2: Color(0x1FF97316),
  auroraCore: Color(0x12EA580C),
  dotColor: Color(0x1F1C1412),
  meshColor: Color(0x081C1412),
  orbital1: Color(0x29EA580C),
  orbital2: Color(0x24F97316),
  vignette: Color(0x57E4D6D3),
  pttHairline: Color(0x171C1412),
  pttBezel: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFEDE2DF), Color(0xFFDCCDC9)],
    stops: [0, 0.52, 1],
  ),
  pttBezelShadow: [
    BoxShadow(color: Color(0x2B1C1412), offset: Offset(0, 20), blurRadius: 42, spreadRadius: -10),
    BoxShadow(color: Color(0x141C1412), offset: Offset(0, 4), blurRadius: 10),
  ],
  pttWellBg: Color(0xFFE5D6D2),
  pttCore: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFF7F1F0), Color(0xFFEFE5E3)],
    stops: [0, 0.64, 1],
  ),
  pttCoreHover: LinearGradient(
    begin: Alignment(-0.7, -1),
    end: Alignment(0.7, 1),
    colors: [Color(0xFFFFFFFF), Color(0xFFFAF6F5), Color(0xFFF3EBE9)],
    stops: [0, 0.6, 1],
  ),
  pttCoreActive: RadialGradient(
    center: Alignment(0, -0.16),
    colors: [Color(0x24EA580C), Color(0x14F97316), Color(0xFFFFFFFF)],
    stops: [0, 0.52, 1],
  ),
  pttCoreBorder: Color(0x171C1412),
  pttCoreShadow: [BoxShadow(color: Color(0x1A1C1412), offset: Offset(0, 8), blurRadius: 18)],
  pttCoreActiveShadow: [
    BoxShadow(color: Color(0x1F1C1412), offset: Offset(0, 2), blurRadius: 6),
    BoxShadow(color: Color(0x40EA580C), blurRadius: 28),
  ],
  pttMicIdle: Color(0xFF1C1412),
  rowBg: Color(0x081C1412),
  rowHover: Color(0x0F1C1412),
  rowBorder: Color(0x121C1412),
  pillBg: Color(0xE0FFFFFF),
  pillBorder: Color(0x171C1412),
  pillShadow: [BoxShadow(color: Color(0x141C1412), offset: Offset(0, 8), blurRadius: 24)],
  scrollThumb: Color(0x291C1412),
  btnShadow: [
    BoxShadow(color: Color(0x5CEA580C), offset: Offset(0, 10), blurRadius: 24, spreadRadius: -6),
    BoxShadow(color: Color(0x3DF97316), offset: Offset(0, 4), blurRadius: 10, spreadRadius: -2),
  ],
  overlayBg: Color(0xD1FAF5F4),
  homeBar: Color(0x381C1412),
  hostSpeaking: Color(0xFF166534),
  error: Color(0xFFBE123C),
);

/// All themes in registry order: 4 dark, then 4 light.
const List<VmTokens> vmThemes = [
  originalObsidian,
  obsidianCyan,
  midnightGold,
  abyssalViolet,
  daylightPorcelain,
  alabasterSage,
  lavenderCrystal,
  warmCoralPaper,
];

/// Theme by registry id; unknown or null ids fall back to Original Obsidian.
VmTokens vmThemeById(String? id) => vmThemes.firstWhere((t) => t.id == id, orElse: () => originalObsidian);

/// WCAG 2.x contrast ratio of two opaque colours (1 … 21).
double contrastRatio(Color a, Color b) {
  final la = a.computeLuminance(), lb = b.computeLuminance();
  final hi = la > lb ? la : lb, lo = la > lb ? lb : la;
  return (hi + 0.05) / (lo + 0.05);
}

/// Derived values that are not CSS variables.
extension VmTokensDerived on VmTokens {
  /// Positions along the accent gradient where the centred button label sits.
  static const _labelSamples = [0.3, 0.5, 0.7];

  static double _worst(Color ink, Color a, Color b) =>
      _labelSamples.map((t) => contrastRatio(ink, Color.lerp(a, b, t)!)).reduce((x, y) => x < y ? x : y);

  /// Label colour on the accent gradient (Login button). The prototype always
  /// uses white; where white is not readable on the gradient (cyan, gold …) a
  /// dark ink is used instead — whichever has the better worst-case contrast
  /// under the label.
  Color get onAccent {
    const white = Color(0xFFFFFFFF);
    final dark = isDark ? bgBase : textPrimary;
    return _worst(white, accentPrimary, accentSecondary) >= _worst(dark, accentPrimary, accentSecondary) ? white : dark;
  }

  /// Accent gradient of filled buttons. Identical to [accentGradient] unless
  /// the label would fall below 4.5:1 (Daylight Porcelain): then both stops
  /// are shaded toward the label's opposite by the smallest step that reaches it.
  LinearGradient get accentButtonGradient {
    final ink = onAccent;
    final shade = ink.computeLuminance() > 0.5 ? const Color(0xFF000000) : const Color(0xFFFFFFFF);
    var a = accentPrimary, b = accentSecondary;
    for (var k = 0.0; k <= 0.5 && _worst(ink, a, b) < 4.5; k += 0.01) {
      a = Color.lerp(accentPrimary, shade, k)!;
      b = Color.lerp(accentSecondary, shade, k)!;
    }
    return LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: [a, b]);
  }

  /// Worst-case label contrast on [accentButtonGradient] (for tests).
  double get accentLabelContrast {
    final g = accentButtonGradient.colors;
    return _worst(onAccent, g.first, g.last);
  }

  /// Status/navigation bar icons: light icons on dark themes and vice versa.
  SystemUiOverlayStyle get overlayStyle => isDark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark;

  /// Approximation of the CSS `inset` well shadow (--t-input-shadow, inset
  /// 0 2px 6px): a top-edge shade painted inside wells by the widgets.
  Color get insetShade => isDark ? const Color(0x59000000) : textPrimary.withValues(alpha: 0.07);

  /// CSS `inset 0 1px 0 rgba(255, 255, 255, 0.35)` of --t-btn-shadow (all themes).
  Color get buttonHighlight => const Color(0x59FFFFFF);

  /// `.btn-login` border: rgba(255, 255, 255, 0.18) (all themes).
  Color get buttonBorder => const Color(0x2EFFFFFF);

  /// Top highlight of --t-card-inset (inset 0 1px 0 …): white 0.08–0.09 on
  /// dark themes, 0.96 on light themes.
  Color get cardInsetHighlight => isDark ? const Color(0x14FFFFFF) : const Color(0xF5FFFFFF);

  /// Solid base of the login backdrop (Scaffold colour under the gradient).
  Color get loginBase => loginBg.colors.first;
}
