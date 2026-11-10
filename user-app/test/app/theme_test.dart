import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:voicemeeting_user/app/theme/app_theme.dart';
import 'package:voicemeeting_user/app/theme/theme_controller.dart';
import 'package:voicemeeting_user/app/theme/theme_picker.dart';
import 'package:voicemeeting_user/app/theme/vm_themes.dart';
import 'package:voicemeeting_user/app/theme/vm_tokens.dart';

/// Composites a translucent [fg] over an opaque [bg].
Color _over(Color fg, Color bg) => Color.alphaBlend(fg, bg);

void main() {
  group('registry', () {
    test('8 themes from code.txt, unique ids, 4 dark then 4 light', () {
      expect(vmThemes.map((t) => t.id).toList(), [
        'original-obsidian',
        'obsidian-cyan',
        'midnight-gold',
        'abyssal-violet',
        'daylight-porcelain',
        'alabaster-sage',
        'lavender-crystal',
        'warm-coral-paper',
      ]);
      expect(vmThemes.map((t) => t.id).toSet(), hasLength(8));
      expect(vmThemes.map((t) => t.name).toSet(), hasLength(8));
      for (final t in vmThemes.take(4)) {
        expect(t.isDark, isTrue, reason: t.id);
      }
      for (final t in vmThemes.skip(4)) {
        expect(t.isDark, isFalse, reason: t.id);
      }
    });

    test('Original Obsidian is the Lead-owned contract instance', () {
      expect(identical(vmThemes.first, VmTokens.obsidian), isTrue);
      expect(defaultThemeId, VmTokens.obsidian.id);
    });

    test('every token is set (gradients have stops, shadow lists are filled)', () {
      for (final t in vmThemes) {
        final gradients = [
          t.loginBg,
          t.cardShell,
          t.specularRim,
          t.pttBezel,
          t.pttCore,
          t.pttCoreHover,
          t.pttCoreActive,
        ];
        for (final g in gradients) {
          expect(g.colors.length, greaterThanOrEqualTo(2), reason: t.id);
          expect(g.stops, isNotNull, reason: t.id);
          expect(g.stops!.length, g.colors.length, reason: t.id);
        }
        final shadows = [
          t.cardShadow,
          t.pttBezelShadow,
          t.pttCoreShadow,
          t.pttCoreActiveShadow,
          t.pillShadow,
          t.btnShadow,
        ];
        for (final s in shadows) {
          expect(s, isNotEmpty, reason: t.id);
        }
        // Opaque base colours (text contrast is measured against them).
        final opaque = [
          t.bgBase,
          t.bgElevated,
          t.wellBg,
          t.pttBg,
          t.textPrimary,
          t.textSecondary,
          t.hostSpeaking,
          t.error,
        ];
        for (final c in opaque) {
          expect(c.a, 1.0, reason: t.id);
        }
        expect(t.name, isNotEmpty);
      }
    });

    test('sample values match code.txt', () {
      final gold = vmThemeById('midnight-gold');
      expect(gold.accentPrimary, const Color(0xFFF59E0B));
      expect(gold.surfaceCard, const Color(0xD118181B)); // rgba(24, 24, 27, 0.82)
      final porcelain = vmThemeById('daylight-porcelain');
      expect(porcelain.textPrimary, const Color(0xFF0F172A));
      expect(porcelain.textSecondary, const Color(0xFF475569));
      expect(porcelain.glassBorder, const Color(0x160F172A)); // rgba(15, 23, 42, 0.085)
      expect(porcelain.pttBg, const Color(0xFFEDF2F9)); // middle stop of the --t-ptt-bg gradient
    });

    test('unknown ids fall back to Original Obsidian', () {
      expect(vmThemeById('nope').id, 'original-obsidian');
      expect(vmThemeById(null).id, 'original-obsidian');
      expect(vmThemeById('lavender-crystal').id, 'lavender-crystal');
    });
  });

  group('contrast', () {
    for (final t in vmThemes) {
      test(t.id, () {
        expect(contrastRatio(t.textPrimary, t.bgBase), greaterThanOrEqualTo(7), reason: 'textPrimary on bgBase');
        expect(contrastRatio(t.textSecondary, t.bgBase), greaterThanOrEqualTo(4.5), reason: 'textSecondary on bgBase');
        // Login card: text on the frosted card over the backdrop, and in wells.
        final card = _over(t.surfaceCard, t.bgBase);
        expect(contrastRatio(t.textPrimary, card), greaterThanOrEqualTo(7), reason: 'textPrimary on card');
        expect(contrastRatio(t.textSecondary, card), greaterThanOrEqualTo(4.5), reason: 'labels on card');
        expect(contrastRatio(t.textPrimary, t.wellBg), greaterThanOrEqualTo(7), reason: 'input text');
        expect(contrastRatio(t.error, card), greaterThanOrEqualTo(4.5), reason: 'error text on card');
        expect(contrastRatio(t.hostSpeaking, t.pttBg), greaterThanOrEqualTo(4.5), reason: 'hostSpeaking on pttBg');
        // Hint text and icons (non-body): >= 3:1.
        expect(contrastRatio(t.textMuted, t.wellBg), greaterThanOrEqualTo(3), reason: 'textMuted in well');
        expect(t.accentLabelContrast, greaterThanOrEqualTo(4.5), reason: 'Login button label');
        final sheet = _over(t.glassStrong, t.bgBase);
        expect(contrastRatio(t.textPrimary, sheet), greaterThanOrEqualTo(7), reason: 'sheet/dialog text');
      });
    }
  });

  group('ThemeData', () {
    test('brightness, extension and overlay style follow the theme', () {
      for (final t in vmThemes) {
        final data = AppTheme.fromTokens(t);
        expect(data.brightness, t.isDark ? Brightness.dark : Brightness.light, reason: t.id);
        expect(data.colorScheme.brightness, data.brightness);
        expect(data.extension<VmTokens>(), same(t));
        expect(data.scaffoldBackgroundColor, t.bgBase);
        expect(data.colorScheme.primary, t.accentPrimary);
        expect(t.overlayStyle.statusBarIconBrightness, t.isDark ? Brightness.light : Brightness.dark);
      }
      expect(AppTheme.obsidian().extension<VmTokens>()!.id, 'original-obsidian');
    });
  });

  group('ThemeController', () {
    test('defaults to Original Obsidian without a saved value', () async {
      SharedPreferences.setMockInitialValues({});
      final c = ProviderContainer();
      addTearDown(c.dispose);
      expect(c.read(themeControllerProvider), 'original-obsidian');
      await c.read(themeControllerProvider.notifier).ready;
      expect(c.read(themeControllerProvider), 'original-obsidian');
    });

    test('restores the saved theme', () async {
      SharedPreferences.setMockInitialValues({ThemeController.prefsKey: 'abyssal-violet'});
      final c = ProviderContainer();
      addTearDown(c.dispose);
      c.read(themeControllerProvider);
      await c.read(themeControllerProvider.notifier).ready;
      expect(c.read(themeControllerProvider), 'abyssal-violet');
      expect(c.read(vmTokensProvider).id, 'abyssal-violet');
    });

    test('unknown saved id falls back to the default', () async {
      SharedPreferences.setMockInitialValues({ThemeController.prefsKey: 'neon-unicorn'});
      final c = ProviderContainer();
      addTearDown(c.dispose);
      c.read(themeControllerProvider);
      await c.read(themeControllerProvider.notifier).ready;
      expect(c.read(themeControllerProvider), 'original-obsidian');
    });

    test('select persists; a new container (app restart) restores it', () async {
      SharedPreferences.setMockInitialValues({});
      final c1 = ProviderContainer();
      c1.read(themeControllerProvider);
      await c1.read(themeControllerProvider.notifier).select('warm-coral-paper');
      expect(c1.read(themeControllerProvider), 'warm-coral-paper');
      expect((await SharedPreferences.getInstance()).getString(ThemeController.prefsKey), 'warm-coral-paper');
      c1.dispose();

      final c2 = ProviderContainer();
      addTearDown(c2.dispose);
      c2.read(themeControllerProvider);
      await c2.read(themeControllerProvider.notifier).ready;
      expect(c2.read(themeControllerProvider), 'warm-coral-paper');
    });

    test('selecting an unknown id selects the default', () async {
      SharedPreferences.setMockInitialValues({ThemeController.prefsKey: 'midnight-gold'});
      final c = ProviderContainer();
      addTearDown(c.dispose);
      c.read(themeControllerProvider);
      await c.read(themeControllerProvider.notifier).ready;
      expect(c.read(themeControllerProvider), 'midnight-gold');
      await c.read(themeControllerProvider.notifier).select('bogus');
      expect(c.read(themeControllerProvider), 'original-obsidian');
    });
  });

  testWidgets('ThemePicker lists the 8 themes and applies + saves the choice', (tester) async {
    SharedPreferences.setMockInitialValues({});
    await tester.pumpWidget(
      ProviderScope(
        child: Consumer(
          builder: (context, ref, _) => MaterialApp(
            theme: AppTheme.fromTokens(ref.watch(vmTokensProvider)),
            home: const Scaffold(body: Center(child: ThemePicker())),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.bySemanticsLabel('Change theme'), findsOneWidget);

    await tester.tap(find.byKey(ThemePicker.pickerKey));
    await tester.pumpAndSettle();
    for (final t in vmThemes) {
      expect(find.byKey(Key('theme-${t.id}')), findsOneWidget);
      expect(find.text(t.name), findsOneWidget);
    }
    expect(find.text('DARK'), findsOneWidget);
    expect(find.text('LIGHT'), findsOneWidget);
    expect(find.text('Dark'), findsNWidgets(4));
    expect(find.text('Light'), findsNWidgets(4));

    await tester.tap(find.byKey(const Key('theme-daylight-porcelain')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('theme-daylight-porcelain')), findsNothing, reason: 'sheet closes');
    final context = tester.element(find.byType(ThemePicker));
    expect(context.vm.id, 'daylight-porcelain');
    expect(Theme.of(context).brightness, Brightness.light);
    expect((await SharedPreferences.getInstance()).getString(ThemeController.prefsKey), 'daylight-porcelain');
    expect(tester.takeException(), isNull);
  });
}
