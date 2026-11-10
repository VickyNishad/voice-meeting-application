import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../di/providers.dart';
import '../../features/auth/auth_pages.dart';
import '../../features/auth/session_controller.dart';
import '../../features/meeting/meeting_pages.dart';
import '../app.dart';
import '../startup/startup_page.dart';

abstract final class AppRoutes {
  static const splash = '/';
  static const config = '/config';
  static const login = '/login';
  static const link = '/link'; // /link/:code — opened from the Admin's access link
  static const changePassword = '/change-password';

  /// The single Push-to-Talk screen. Waiting, connecting, connected,
  /// reconnecting and offline are states of this one screen, not routes.
  static const ptt = '/ptt';
}

/// Decides where the app must be. Pure, so it is unit-tested directly.
String? redirectFor({required String location, required bool configValid, required SessionState session}) {
  if (!configValid) return location == AppRoutes.config ? null : AppRoutes.config;
  if (session.restoring) return location == AppRoutes.splash ? null : AppRoutes.splash;
  if (!session.signedIn) {
    if (location == AppRoutes.login || location.startsWith('${AppRoutes.link}/')) return null;
    return AppRoutes.login;
  }
  if (session.mustChangePassword) return location == AppRoutes.changePassword ? null : AppRoutes.changePassword;
  return location == AppRoutes.ptt ? null : AppRoutes.ptt;
}

final routerProvider = Provider<GoRouter>((ref) {
  final refresh = ValueNotifier<int>(0);
  ref.listen(sessionProvider, (_, _) => refresh.value++);

  final router = GoRouter(
    initialLocation: AppRoutes.splash,
    refreshListenable: refresh,
    redirect: (context, state) => redirectFor(
      location: state.uri.path,
      configValid: ref.read(appConfigProvider).validate().isEmpty,
      session: ref.read(sessionProvider),
    ),
    routes: [
      GoRoute(
        path: AppRoutes.splash,
        builder: (_, _) => const Scaffold(body: Center(child: CircularProgressIndicator())),
      ),
      GoRoute(
        path: AppRoutes.config,
        builder: (_, _) => const StartupPage(appTitle: App.title),
      ),
      GoRoute(path: AppRoutes.login, builder: (_, _) => const LoginPage()),
      GoRoute(
        path: '${AppRoutes.link}/:code',
        builder: (_, s) => LoginPage(linkCode: s.pathParameters['code']),
      ),
      GoRoute(path: AppRoutes.changePassword, builder: (_, _) => const ChangePasswordPage()),
      GoRoute(path: AppRoutes.ptt, builder: (_, _) => const PttScreen()),
    ],
  );
  ref.onDispose(() {
    router.dispose();
    refresh.dispose();
  });
  return router;
});
