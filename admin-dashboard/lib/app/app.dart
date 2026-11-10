import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'router/app_router.dart';
import 'theme/app_theme.dart';

class App extends ConsumerWidget {
  const App({super.key});

  static const title = 'VoiceMeeting Admin';

  // Built once: ThemeData is large, and a new instance on every rebuild makes
  // the whole app re-theme (and animate) for nothing.
  static final _light = AppTheme.light();
  static final _dark = AppTheme.dark();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    return MaterialApp.router(
      title: title,
      debugShowCheckedModeBanner: false,
      theme: _light,
      darkTheme: _dark,
      routerConfig: ref.watch(routerProvider),
    );
  }
}
