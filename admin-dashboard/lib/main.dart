import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_web_plugins/url_strategy.dart';

import 'app/app.dart';
import 'app/router/app_router.dart';

void main() {
  // Path URLs (/reset-password#token=...) so email links work and the token
  // fragment is not confused with hash routing. The web server must serve
  // index.html for every path.
  usePathUrlStrategy();
  // Captured before the router can rewrite the address bar (see linkToken).
  launchUri = Uri.base;
  runApp(const ProviderScope(child: App()));
}
