import 'package:flutter/foundation.dart';

/// Diagnostic log for debug builds only. Never pass tokens, passwords or
/// personal data.
void vmLog(String message) {
  if (!kReleaseMode) debugPrint('[vm] $message');
}
