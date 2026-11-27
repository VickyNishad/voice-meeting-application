import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/app/responsive/breakpoints.dart';
import 'package:voicemeeting_admin/core/constants/app_config.dart';

void main() {
  group('AppConfig.validate', () {
    test('missing base URL is reported', () {
      expect(const AppConfig(apiBaseUrl: '', environment: 'dev').validate(), isNotEmpty);
    });
    test('relative URL is rejected', () {
      expect(const AppConfig(apiBaseUrl: '/api', environment: 'dev').validate(), isNotEmpty);
    });
    test('http is allowed locally', () {
      expect(const AppConfig(apiBaseUrl: 'http://localhost:58080', environment: 'dev').validate(), isEmpty);
    });
    test('prod requires https and a non-local host', () {
      expect(const AppConfig(apiBaseUrl: 'http://api.test', environment: 'prod').validate(), isNotEmpty);
      expect(const AppConfig(apiBaseUrl: 'https://api.test', environment: 'prod').validate(), isEmpty);
      expect(const AppConfig(apiBaseUrl: 'https://localhost', environment: 'prod').validate(), isNotEmpty);
      expect(const AppConfig(apiBaseUrl: 'https://10.0.2.2:58080', environment: 'uat').validate(), isNotEmpty);
    });
    test('only dev, uat and prod are valid environments', () {
      for (final e in ['', 'local', 'development', 'production', 'staging']) {
        expect(
          AppConfig(apiBaseUrl: 'https://api.test', environment: e).validate(),
          isNotEmpty,
          reason: e,
        );
      }
      for (final e in ['dev', 'uat', 'prod']) {
        expect(
          AppConfig(apiBaseUrl: 'https://api.test', environment: e).validate(),
          isEmpty,
          reason: e,
        );
      }
    });
    test('placeholder URLs are rejected', () {
      expect(const AppConfig(apiBaseUrl: 'https://api.uat.invalid', environment: 'uat').validate(), isNotEmpty);
      expect(const AppConfig(apiBaseUrl: 'https://CHANGE_ME_UAT_API', environment: 'uat').validate(), isNotEmpty);
    });
    test('badge identifies non-production builds', () {
      expect(const AppConfig(apiBaseUrl: 'x', environment: 'dev').badge, 'DEV');
      expect(const AppConfig(apiBaseUrl: 'x', environment: 'uat').badge, 'UAT');
      expect(const AppConfig(apiBaseUrl: 'x', environment: 'prod').badge, isNull);
    });
  });

  test('breakpoints classify widths', () {
    expect(Breakpoints.of(375), ScreenSize.mobile);
    expect(Breakpoints.of(600), ScreenSize.tablet);
    expect(Breakpoints.of(1023), ScreenSize.tablet);
    expect(Breakpoints.of(1024), ScreenSize.desktop);
  });
}
