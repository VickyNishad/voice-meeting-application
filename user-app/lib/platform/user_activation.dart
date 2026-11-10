// Whether the user has interacted with the page (web "sticky activation").
// Browsers allow audio playback once this is true; on other platforms there
// is no such gate. Conditional import keeps package:web out of mobile builds.
export 'user_activation_stub.dart' if (dart.library.js_interop) 'user_activation_web.dart';
