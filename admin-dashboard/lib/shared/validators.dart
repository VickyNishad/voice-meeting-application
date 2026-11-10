// Client-side form rules. They mirror the backend (internal/auth/password.go,
// internal/phone/phone.go), which stays authoritative: the server re-validates
// everything and its field errors are shown next to the field.

/// Password policy (all roles, since 2026-11-10): exactly 6 letters or digits.
const passwordLength = 6;
const passwordHint = 'Exactly 6 letters or digits, e.g. Ab12cd.';
final _passwordRe = RegExp(r'^[A-Za-z0-9]{6}$');

/// Null if [v] satisfies the password policy, else the message to show.
String? validatePassword(String? v) {
  final s = v ?? '';
  if (s.length != passwordLength) return 'Use exactly $passwordLength letters or digits';
  if (!_passwordRe.hasMatch(s)) return 'Letters and digits only (no spaces or symbols)';
  return null;
}

/// Only Indian mobile numbers are accepted (Users and Admins).
const mobileHint = 'Indian mobile number, e.g. 98765 43210 or +91 98765 43210.';
const mobileError = 'Enter an Indian mobile number: 10 digits starting with 6, 7, 8 or 9';

/// Returns "+91XXXXXXXXXX" for an Indian mobile number typed as 9876543210,
/// 09876543210, 919876543210 or +91 98765 43210 (spaces, hyphens, dots and
/// parentheses allowed between digits), or null if it is not one.
String? normalizeIndianMobile(String raw) {
  var s = raw.trim();
  if (s.isEmpty || s.length > 32) return null;
  final plus = s.startsWith('+');
  if (plus) s = s.substring(1);
  final digits = StringBuffer();
  for (final ch in s.split('')) {
    if (RegExp(r'[0-9]').hasMatch(ch)) {
      digits.write(ch);
    } else if (!' -().'.contains(ch)) {
      return null;
    }
  }
  var d = digits.toString();
  if (plus) {
    if (d.length != 12 || !d.startsWith('91')) return null;
    d = d.substring(2);
  } else if (d.length == 12 && d.startsWith('91')) {
    d = d.substring(2);
  } else if (d.length == 11 && d.startsWith('0')) {
    d = d.substring(1);
  }
  if (d.length != 10 || d.codeUnitAt(0) < '6'.codeUnitAt(0)) return null;
  return '+91$d';
}

/// Form validator for a mobile field; an empty value is accepted when [optional].
String? validateIndianMobile(String? v, {bool optional = false}) {
  final s = (v ?? '').trim();
  if (s.isEmpty) return optional ? null : 'Mobile number is required';
  return normalizeIndianMobile(s) == null ? mobileError : null;
}
