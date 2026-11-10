import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/shared/validators.dart';

void main() {
  test('password: exactly 6 letters or digits', () {
    for (final ok in ['Ab12cd', 'abcdef', '123456', 'ZZ99zz']) {
      expect(validatePassword(ok), isNull, reason: ok);
    }
    for (final bad in ['', 'Ab12c', 'Ab12cd7', 'Ab 12c', 'Ab12c!', 'Ab12cé', 'correct horse battery']) {
      expect(validatePassword(bad), isNotNull, reason: bad);
    }
  });

  test('mobile: Indian mobile numbers only, normalised to +91', () {
    const valid = {
      '9876543210': '+919876543210',
      ' 98765 43210 ': '+919876543210',
      '09876543210': '+919876543210',
      '919876543210': '+919876543210',
      '+91 98765 43210': '+919876543210',
      '+91-98765-43210': '+919876543210',
      '6000000000': '+916000000000',
    };
    valid.forEach((input, want) {
      expect(normalizeIndianMobile(input), want, reason: input);
      expect(validateIndianMobile(input), isNull, reason: input);
    });
    for (final bad in [
      '+44 7911 123456',
      '+1 415 555 2671',
      '5876543210',
      '98765 4321',
      '+9198765432101',
      '0091 9876543210',
      '98765x43210',
    ]) {
      expect(normalizeIndianMobile(bad), isNull, reason: bad);
      expect(validateIndianMobile(bad), isNotNull, reason: bad);
    }
    expect(validateIndianMobile(''), isNotNull, reason: 'required by default');
    expect(validateIndianMobile('', optional: true), isNull);
  });
}
