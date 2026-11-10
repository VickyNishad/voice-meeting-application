import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/app/responsive/breakpoints.dart';
import 'package:voicemeeting_admin/core/constants/app_config.dart';

void main() {
  group('AppConfig.validate', () {
    test('missing base URL is reported', () {
      expect(const AppConfig(apiBaseUrl: '', environment: 'local').validate(), isNotEmpty);
    });
    test('relative URL is rejected', () {
      expect(const AppConfig(apiBaseUrl: '/api', environment: 'local').validate(), isNotEmpty);
    });
    test('http is allowed locally', () {
      expect(const AppConfig(apiBaseUrl: 'http://localhost:58080', environment: 'local').validate(), isEmpty);
    });
    test('production requires https', () {
      expect(const AppConfig(apiBaseUrl: 'http://api.test', environment: 'production').validate(), isNotEmpty);
      expect(const AppConfig(apiBaseUrl: 'https://api.test', environment: 'production').validate(), isEmpty);
    });
  });

  test('breakpoints classify widths', () {
    expect(Breakpoints.of(375), ScreenSize.mobile);
    expect(Breakpoints.of(600), ScreenSize.tablet);
    expect(Breakpoints.of(1023), ScreenSize.tablet);
    expect(Breakpoints.of(1024), ScreenSize.desktop);
  });
}
