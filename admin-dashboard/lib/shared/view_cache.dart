import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../features/auth/session_controller.dart';

/// Last loaded value per screen (e.g. `users:1::`, `user:<id>`), so returning
/// to a page shows its data instantly while it refreshes in the background.
///
/// Scoped to the signed-in account: a new map is created whenever the account
/// changes (sign-in, sign-out), so no data leaks between accounts.
final viewCacheProvider = Provider<Map<String, Object?>>((ref) {
  ref.watch(sessionProvider.select((s) => s.admin?.id));
  return <String, Object?>{};
});

/// Change counter for one kind of data. Detail pages bump it after a change;
/// list pages listen and refresh in the background (they stay mounted under
/// the detail page, so they would otherwise show stale rows).
class DataVersion extends Notifier<int> {
  @override
  int build() => 0;

  void bump() => state++;
}

final usersVersionProvider = NotifierProvider<DataVersion, int>(DataVersion.new);
final adminsVersionProvider = NotifierProvider<DataVersion, int>(DataVersion.new);
