/// Compile-time application configuration, one JSON file per environment:
///
///   flutter build web --dart-define-from-file=config/dev.json
///   flutter build web --dart-define-from-file=config/uat.json
///   flutter build web --dart-define-from-file=config/prod.json
///
/// Only public values belong here (API base URL, environment name): never
/// secrets, AWS/LiveKit credentials or database settings. Nothing in business
/// logic hardcodes a URL; everything reads [AppConfig].
class AppConfig {
  const AppConfig({required this.apiBaseUrl, required this.environment});

  /// Reads configuration from `--dart-define` / `--dart-define-from-file`.
  /// There is no default environment: a build without APP_ENV is invalid.
  factory AppConfig.fromEnvironment() => const AppConfig(
    apiBaseUrl: String.fromEnvironment('API_BASE_URL'),
    environment: String.fromEnvironment('APP_ENV'),
  );

  /// The three environments (`test` is accepted for unit/widget tests only).
  static const environments = {'dev', 'uat', 'prod'};

  final String apiBaseUrl;
  final String environment;

  bool get isProduction => environment == 'prod';

  /// Short label shown on non-production builds ("DEV", "UAT"); null in prod.
  String? get badge => switch (environment) {
    'dev' => 'DEV',
    'uat' => 'UAT',
    _ => null,
  };

  /// Returns human-readable configuration problems; empty when valid.
  List<String> validate() {
    final problems = <String>[];
    final deployed = environment == 'uat' || environment == 'prod';
    if (!environments.contains(environment) && environment != 'test') {
      problems.add(
        environment.isEmpty
            ? 'APP_ENV is not set (build with --dart-define-from-file=config/<dev|uat|prod>.json)'
            : 'APP_ENV "$environment" is invalid (dev|uat|prod)',
      );
    }
    if (apiBaseUrl.isEmpty) {
      problems.add('API_BASE_URL is not set (build with --dart-define-from-file=config/<env>.json)');
      return problems;
    }
    final uri = Uri.tryParse(apiBaseUrl);
    if (uri == null || !uri.hasScheme || uri.host.isEmpty) {
      problems.add('API_BASE_URL "$apiBaseUrl" is not a valid absolute URL');
      return problems;
    }
    if (apiBaseUrl.contains('CHANGE_ME') || uri.host.endsWith('.invalid')) {
      problems.add('API_BASE_URL is still a placeholder ($apiBaseUrl); set the real $environment API URL');
    }
    if (deployed) {
      if (uri.scheme != 'https') problems.add('API_BASE_URL must use https in $environment');
      if (_isLocal(uri.host)) {
        problems.add('API_BASE_URL must not point to a local/DEV host in $environment (${uri.host})');
      }
    }
    return problems;
  }

  static bool _isLocal(String host) =>
      host == 'localhost' ||
      host == '10.0.2.2' ||
      host.startsWith('127.') ||
      host.startsWith('192.168.') ||
      host.startsWith('10.') ||
      RegExp(r'^172\.(1[6-9]|2\d|3[01])\.').hasMatch(host);
}
