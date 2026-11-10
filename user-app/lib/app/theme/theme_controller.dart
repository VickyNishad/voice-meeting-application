import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'vm_themes.dart';
import 'vm_tokens.dart';

/// Selected theme id, persisted on the device (shared_preferences).
///
/// Starts with Original Obsidian and switches to the saved theme as soon as it
/// has been read. Unknown or missing ids fall back to the default.
class ThemeController extends Notifier<String> {
  static const prefsKey = 'vm.themeId';

  /// Set once the user picked a theme, so a slow initial read cannot undo it.
  bool _userChose = false;

  Future<void> _ready = Future.value();

  /// Completes once the saved theme has been read (or the read failed).
  Future<void> get ready => _ready;

  @override
  String build() {
    final preloaded = ref.watch(initialThemeIdProvider);
    if (preloaded != null) return vmThemeById(preloaded).id; // read in main(): no flash
    _ready = _restore();
    unawaited(_ready);
    return defaultThemeId;
  }

  Future<void> _restore() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      final saved = prefs.getString(prefsKey);
      if (!ref.mounted || _userChose || saved == null) return;
      state = vmThemeById(saved).id;
    } on Object {
      // No storage available (e.g. tests without a mock): keep the default.
    }
  }

  /// Applies [id] immediately and saves it. Unknown ids select the default.
  Future<void> select(String id) async {
    _userChose = true;
    final resolved = vmThemeById(id).id;
    state = resolved;
    try {
      final prefs = await SharedPreferences.getInstance();
      await prefs.setString(prefsKey, resolved);
    } on Object {
      // Not persisted; the choice still applies for this session.
    }
  }
}

/// The saved theme id read before the first frame (main.dart overrides it), so
/// the app starts in the right theme instead of flashing the default first.
final initialThemeIdProvider = Provider<String?>((ref) => null);

final themeControllerProvider = NotifierProvider<ThemeController, String>(ThemeController.new);

/// Tokens of the selected theme.
final vmTokensProvider = Provider<VmTokens>((ref) => vmThemeById(ref.watch(themeControllerProvider)));
