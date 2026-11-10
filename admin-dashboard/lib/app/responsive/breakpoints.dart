import 'package:flutter/widgets.dart';

/// Layout classes used to choose navigation style:
/// mobile → drawer, tablet → collapsible rail, desktop → full sidebar.
enum ScreenSize { mobile, tablet, desktop }

abstract final class Breakpoints {
  static const double tablet = 600;
  static const double desktop = 1024;

  static ScreenSize of(double width) {
    if (width >= desktop) return ScreenSize.desktop;
    if (width >= tablet) return ScreenSize.tablet;
    return ScreenSize.mobile;
  }

  static ScreenSize ofContext(BuildContext context) => of(MediaQuery.sizeOf(context).width);
}
