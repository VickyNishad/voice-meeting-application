import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show Override;
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/app/startup/backend_status.dart';
import 'package:voicemeeting_admin/app/startup/startup_page.dart';
import 'package:voicemeeting_admin/core/constants/app_config.dart';
import 'package:voicemeeting_admin/core/errors/api_exception.dart';
import 'package:voicemeeting_admin/di/providers.dart';

const _validConfig = AppConfig(apiBaseUrl: 'http://localhost:58080', environment: 'local');

Widget _wrap(List<Override> overrides) => ProviderScope(
  overrides: overrides,
  child: const MaterialApp(home: StartupPage(appTitle: 'Test App')),
);

void main() {
  testWidgets('shows configuration error when API_BASE_URL is missing', (tester) async {
    await tester.pumpWidget(
      _wrap([appConfigProvider.overrideWithValue(const AppConfig(apiBaseUrl: '', environment: 'local'))]),
    );
    expect(find.text('Configuration error'), findsOneWidget);
    expect(find.textContaining('API_BASE_URL is not set'), findsOneWidget);
  });

  testWidgets('shows dependency status when backend is ready', (tester) async {
    await tester.pumpWidget(
      _wrap([
        appConfigProvider.overrideWithValue(_validConfig),
        backendStatusProvider.overrideWith(
          (ref) async => const [DependencyStatus('postgres', 'ok'), DependencyStatus('redis', 'ok')],
        ),
      ]),
    );
    await tester.pumpAndSettle();
    expect(find.text('Backend connected'), findsOneWidget);
    expect(find.text('postgres'), findsOneWidget);
    expect(find.text('redis'), findsOneWidget);
  });

  testWidgets('shows a safe message and retry when backend is unreachable', (tester) async {
    await tester.pumpWidget(
      _wrap([
        appConfigProvider.overrideWithValue(_validConfig),
        backendStatusProvider.overrideWith(
          (ref) async =>
              throw const ApiException(code: ApiException.networkError, message: 'Unable to reach the server.'),
        ),
      ]),
    );
    await tester.pumpAndSettle();
    expect(find.text('Backend unavailable'), findsOneWidget);
    expect(find.text('Unable to reach the server.'), findsOneWidget);
    expect(find.text('Retry'), findsOneWidget);
  });
}
