import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../di/providers.dart';
import 'router/app_router.dart';
import 'theme/app_theme.dart';

class App extends ConsumerWidget {
  const App({super.key});

  static const title = 'VoiceMeeting Admin';

  // Built once: ThemeData is large, and a new instance on every rebuild makes
  // the whole app re-theme (and animate) for nothing.
  // One solid dark background for Admin and Super Admin alike, whatever the
  // operating system's light/dark setting.
  static final _dark = AppTheme.dark();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    return MaterialApp.router(
      title: title,
      debugShowCheckedModeBanner: false,
      theme: _dark,
      darkTheme: _dark,
      themeMode: ThemeMode.dark,
      routerConfig: ref.watch(routerProvider),
      // Environment identification: a small DEV/UAT corner badge (none in prod).
      builder: (context, child) {
        final badge = ref.watch(appConfigProvider).badge;
        final content = child ?? const SizedBox.shrink();
        if (badge == null) return content;
        return Banner(
          message: badge,
          location: BannerLocation.topEnd,
          color: badge == 'UAT' ? const Color(0xCCB45309) : const Color(0xCC0E7490),
          child: content,
        );
      },
    );
  }
}
