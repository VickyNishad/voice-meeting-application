import 'package:flutter/material.dart';

import '../../app/theme/tokens.dart';
import '../meetings/live/meeting_theme.dart';

/// Dark Obsidian theme for the Recording Library: the live meeting palette,
/// plus button styles suited to dark surfaces (the dashboard's light theme
/// would otherwise give outlined/text buttons dark text on a dark background).
ThemeData recordingTheme(ThemeData base) {
  final t = meetingTheme(base);
  const shape = RoundedRectangleBorder(borderRadius: Radii.control);
  // Same control sizes as the rest of the dashboard (only the colours differ).
  const minSize = Size(64, ControlSize.standard);
  const pad = EdgeInsets.symmetric(horizontal: ControlSize.buttonPadding);
  return t.copyWith(
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        foregroundColor: MeetingColors.text,
        disabledForegroundColor: MeetingColors.textMuted,
        side: const BorderSide(color: MeetingColors.borderStrong),
        shape: shape,
        padding: pad,
        minimumSize: minSize,
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
        iconSize: ControlSize.iconSize,
        textStyle: const TextStyle(fontFamily: 'Poppins', fontWeight: FontWeight.w600, fontSize: 14),
      ),
    ),
    textButtonTheme: TextButtonThemeData(style: TextButton.styleFrom(foregroundColor: MeetingColors.accent)),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: MeetingColors.accent,
        foregroundColor: MeetingColors.bg,
        disabledBackgroundColor: MeetingColors.surfaceHigh,
        disabledForegroundColor: MeetingColors.textMuted,
        shape: shape,
        padding: pad,
        minimumSize: minSize,
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
        iconSize: ControlSize.iconSize,
        textStyle: const TextStyle(fontFamily: 'Poppins', fontWeight: FontWeight.w600, fontSize: 14),
      ),
    ),
    iconButtonTheme: IconButtonThemeData(
      style: IconButton.styleFrom(
        foregroundColor: MeetingColors.textSec,
        disabledForegroundColor: const Color(0x4D94A3B8),
      ),
    ),
    snackBarTheme: const SnackBarThemeData(
      behavior: SnackBarBehavior.floating,
      backgroundColor: MeetingColors.surfaceHigh,
      contentTextStyle: TextStyle(fontFamily: 'Poppins', color: MeetingColors.text),
    ),
  );
}
