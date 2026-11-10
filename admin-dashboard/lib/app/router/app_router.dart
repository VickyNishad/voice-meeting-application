import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/models/models.dart';
import '../../features/admins/admins_pages.dart';
import '../../features/auth/auth_pages.dart';
import '../../features/auth/session_controller.dart';
import '../../features/meetings/meetings_page.dart';
import '../../features/profile/profile_page.dart';
import '../../features/recordings/recording_library_screen.dart';
import '../../features/shell/app_shell.dart';
import '../../features/users/users_pages.dart';
import '../app.dart';
import '../startup/startup_page.dart';

/// Route paths. Email links from the backend use `/accept-invitation`,
/// `/reset-password` and `/verify-email` with the token in the URL fragment
/// (`#token=...`), which browsers never send to servers.
abstract final class AppRoutes {
  static const login = '/login';
  static const forgotPassword = '/forgot-password';
  static const resetPassword = '/reset-password';
  static const acceptInvitation = '/accept-invitation';
  static const verifyEmail = '/verify-email';
  static const changePassword = '/change-password';
  static const status = '/status';

  static const public = {login, forgotPassword, resetPassword, acceptInvitation, verifyEmail, status};
}

/// Extracts `token` from the fragment (`#token=...`) or, as a fallback, the query.
String? tokenFrom(Uri uri) {
  final frag = uri.fragment;
  if (frag.isNotEmpty) {
    final t = Uri.splitQueryString(frag)['token'];
    if (t != null && t.isNotEmpty) return t;
  }
  return uri.queryParameters['token'];
}

/// Landing page per role: Super Admins manage Admins, Admins run meetings.
String homeFor(AdminAccount admin) => admin.isSuperAdmin ? '/admins' : '/meetings';

/// Pure redirect rules (unit-tested).
String? redirectFor(SessionState session, Uri uri, {bool isSuperAdmin = false}) {
  // Restoring the session from the refresh cookie: stay until it resolves.
  if (session.restoring) return null;
  final path = uri.path;
  final isPublic = AppRoutes.public.contains(path);
  if (!session.signedIn) {
    if (isPublic) return null;
    final from = path == '/' ? '' : '?from=${Uri.encodeComponent(uri.toString())}';
    return '${AppRoutes.login}$from';
  }
  // Temporary password: the backend refuses everything else (PASSWORD_CHANGE_REQUIRED).
  if (session.mustChangePassword) return path == AppRoutes.changePassword ? null : AppRoutes.changePassword;
  // The Overview was removed (2026-11-09): each role lands on its main page.
  final admin = session.admin!;
  final home = homeFor(admin);
  if (path == AppRoutes.login) {
    final from = uri.queryParameters['from'];
    final safe = from != null && from.startsWith('/') && !from.startsWith('//') && from != '/';
    return safe ? from : home;
  }
  if (path == '/') return home;
  // Role-gated areas (the backend enforces the same rules).
  if (path.startsWith('/admins') && !admin.isSuperAdmin) return home;
  if (path == '/meetings' && admin.isSuperAdmin) return home;
  // Removed from the dashboard (2026-11-09): old links land on the home page.
  if (path == '/audit' || path == '/notifications' || path == '/retention') return home;
  return null;
}

final routerProvider = Provider<GoRouter>((ref) {
  final refresh = ValueNotifier<int>(0);
  // Re-run the redirect only when something it depends on changes (not on
  // every profile edit), so pages are not rebuilt needlessly.
  ref.listen(
    sessionProvider.select((s) => (s.restoring, s.signedIn, s.mustChangePassword, s.admin?.isSuperAdmin)),
    (_, _) => refresh.value++,
  );
  final router = GoRouter(
    initialLocation: '/',
    refreshListenable: refresh,
    redirect: (context, state) => redirectFor(ref.read(sessionProvider), state.uri),
    routes: [
      _page(AppRoutes.login, (_) => const LoginPage()),
      _page(AppRoutes.forgotPassword, (_) => const ForgotPasswordPage()),
      _page(
        AppRoutes.resetPassword,
        (s) => TokenActionPage(action: TokenAction.resetPassword, token: linkToken(s.uri)),
      ),
      _page(
        AppRoutes.acceptInvitation,
        (s) => TokenActionPage(action: TokenAction.acceptInvitation, token: linkToken(s.uri)),
      ),
      _page(AppRoutes.verifyEmail, (s) => TokenActionPage(action: TokenAction.confirmEmail, token: linkToken(s.uri))),
      _page(AppRoutes.changePassword, (_) => const ChangePasswordPage()),
      _page(AppRoutes.status, (_) => const StartupPage(appTitle: App.title)),
      // The shell (sidebar) stays mounted; only the content area transitions.
      ShellRoute(
        builder: (context, state, child) => AppShell(location: state.uri.path, child: child),
        routes: [
          // Never shown: redirectFor sends '/' to the role's home page.
          _page('/', (_) => const SizedBox.shrink()),
          // Detail pages are nested so the list stays mounted underneath and
          // keeps its search, filter and page when you go back.
          _page(
            '/admins',
            (_) => const AdminsPage(),
            routes: [_page(':id', (s) => AdminDetailPage(adminId: s.pathParameters['id']!))],
          ),
          _page(
            '/users',
            (_) => const UsersPage(),
            routes: [_page(':id', (s) => UserDetailPage(userId: s.pathParameters['id']!))],
          ),
          _page('/meetings', (_) => const MeetingsPage()),
          _page('/recordings', (_) => const RecordingLibraryScreen()),
          _page('/profile', (_) => const ProfilePage()),
        ],
      ),
    ],
  );
  ref.onDispose(() {
    router.dispose();
    refresh.dispose();
  });
  return router;
});

/// Route with a short fade-and-rise transition (instead of the platform zoom,
/// which flashed the old page away before the new one appeared).
GoRoute _page(String path, Widget Function(GoRouterState s) build, {List<RouteBase> routes = const []}) => GoRoute(
  path: path,
  routes: routes,
  pageBuilder: (context, s) => CustomTransitionPage<void>(
    key: s.pageKey,
    child: build(s),
    transitionDuration: const Duration(milliseconds: 220),
    reverseTransitionDuration: const Duration(milliseconds: 160),
    transitionsBuilder: (context, animation, _, child) {
      final curved = CurvedAnimation(parent: animation, curve: Curves.easeOutCubic);
      return FadeTransition(
        opacity: curved,
        child: SlideTransition(
          position: Tween(begin: const Offset(0, 0.015), end: Offset.zero).animate(curved),
          child: child,
        ),
      );
    },
  ),
);

/// The browser URL at startup. Email links carry their token in the fragment
/// (`/accept-invitation#token=...`); the router may later rewrite the address
/// bar without it (e.g. after the session-restore redirect), so the token is
/// read from the URL the page was opened with.
Uri? launchUri;

/// Token of an email link: from the routed URL, else from the launch URL if it
/// was opened on the same path.
String? linkToken(Uri routed) {
  final direct = tokenFrom(routed);
  if (direct != null) return direct;
  if (kIsWeb) {
    final now = tokenFrom(Uri.base);
    if (now != null) return now;
  }
  final launch = launchUri;
  if (launch != null && launch.path == routed.path) return tokenFrom(launch);
  return null;
}
