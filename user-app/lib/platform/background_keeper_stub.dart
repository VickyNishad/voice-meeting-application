import 'background_keeper.dart';

/// Web (no dart:io): never touches flutter_foreground_task.
BackgroundKeeper createPlatformBackgroundKeeper() => const NoopBackgroundKeeper();
