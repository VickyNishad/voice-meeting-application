import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../core/auth/token_store.dart';
import '../core/constants/app_config.dart';
import '../core/network/api_client.dart';
import '../features/accounts/accounts_repository.dart';

/// Root dependency providers. Tests override these with fakes.
final appConfigProvider = Provider<AppConfig>((ref) => AppConfig.fromEnvironment());

final tokenStoreProvider = Provider<TokenStore>((ref) => MemoryTokenStore());

final apiClientProvider = Provider<ApiClient>((ref) {
  final config = ref.watch(appConfigProvider);
  return ApiClient.create(config.apiBaseUrl, tokens: ref.watch(tokenStoreProvider));
});

final authRepositoryProvider = Provider<AuthRepository>((ref) => AuthRepository(ref.watch(apiClientProvider)));
final profileRepositoryProvider = Provider<ProfileRepository>((ref) => ProfileRepository(ref.watch(apiClientProvider)));
final adminsRepositoryProvider = Provider<AdminsRepository>((ref) => AdminsRepository(ref.watch(apiClientProvider)));
final usersRepositoryProvider = Provider<UsersRepository>((ref) => UsersRepository(ref.watch(apiClientProvider)));
final retentionRepositoryProvider = Provider<RetentionRepository>(
  (ref) => RetentionRepository(ref.watch(apiClientProvider)),
);
