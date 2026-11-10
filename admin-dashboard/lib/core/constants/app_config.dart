/// Compile-time application configuration supplied via `--dart-define`.
///
/// No URLs or environments are hardcoded: the build must provide them, e.g.
///   flutter run -d chrome --dart-define=API_BASE_URL=http://localhost:58080
///                         --dart-define=APP_ENV=local
class AppConfig {
  const AppConfig({required this.apiBaseUrl, required this.environment});

  /// Reads configuration from `--dart-define` values.
  factory AppConfig.fromEnvironment() => const AppConfig(
    apiBaseUrl: String.fromEnvironment('API_BASE_URL'),
    environment: String.fromEnvironment('APP_ENV', defaultValue: 'local'),
  );

  final String apiBaseUrl;
  final String environment;

  /// Returns human-readable configuration problems; empty when valid.
  List<String> validate() {
    final problems = <String>[];
    if (apiBaseUrl.isEmpty) {
      problems.add('API_BASE_URL is not set (pass --dart-define=API_BASE_URL=...)');
    } else {
      final uri = Uri.tryParse(apiBaseUrl);
      if (uri == null || !uri.hasScheme || uri.host.isEmpty) {
        problems.add('API_BASE_URL "$apiBaseUrl" is not a valid absolute URL');
      } else if (environment == 'production' && uri.scheme != 'https') {
        problems.add('API_BASE_URL must use https in production');
      }
    }
    return problems;
  }
}
