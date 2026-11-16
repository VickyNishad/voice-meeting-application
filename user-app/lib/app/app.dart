import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../features/meeting/meeting_presence.dart';
import '../platform/background_keeper.dart';
import '../di/providers.dart';
import 'router/app_router.dart';
import 'theme/app_theme.dart';
import 'theme/theme_controller.dart';

class App extends ConsumerWidget {
  const App({super.key});

  static const title = 'VoiceMeeting';

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    // App-wide services, kept alive for the whole app lifetime regardless of the
    // visible screen (listen, not watch: their changes must not rebuild the app).
    //  * meeting presence + automatic join (SSE with polling fallback)
    //  * Android foreground service while signed in (no-op on web/iOS)
    ref
      ..listen(meetingPresenceProvider, (_, _) {})
      ..listen(backgroundKeeperProvider, (_, _) {});
    return MaterialApp.router(
      title: title,
      debugShowCheckedModeBanner: false,
      theme: AppTheme.fromTokens(ref.watch(vmTokensProvider)),
      routerConfig: ref.watch(routerProvider),
      // Environment identification: a small DEV/UAT corner badge (none in prod).
      builder: (context, child) {
        final badge = ref.watch(appConfigProvider).badge;
        final content = child ?? const SizedBox.shrink();
        if (badge == null) return content;
        return Banner(
          message: badge,
          location: BannerLocation.bottomStart, // top-right holds the theme picker
          color: badge == 'UAT' ? const Color(0xCCB45309) : const Color(0xCC0E7490),
          child: content,
        );
      },
    );
  }
}
