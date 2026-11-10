import 'package:web/web.dart' as web;

/// True once the user has clicked/typed/tapped on the page in this document
/// (navigator.userActivation.hasBeenActive). Browsers then let an AudioContext
/// start without a fresh gesture. False if the API is unavailable.
bool hasUserActivation() {
  try {
    return web.window.navigator.userActivation.hasBeenActive;
  } catch (_) {
    return false;
  }
}
