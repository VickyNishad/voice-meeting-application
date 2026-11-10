import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_web_plugins/url_strategy.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'app/app.dart';
import 'app/theme/theme_controller.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  // Web: real paths (/link/<code>) instead of #/ fragments, so access links work.
  usePathUrlStrategy();
  // Read the saved theme before the first frame (no default-theme flash).
  String? themeId;
  try {
    themeId = (await SharedPreferences.getInstance()).getString(ThemeController.prefsKey);
  } on Object {
    themeId = null; // storage unavailable: the default theme is used
  }
  runApp(
    ProviderScope(
      overrides: [initialThemeIdProvider.overrideWithValue(themeId)],
      child: const App(),
    ),
  );
}
