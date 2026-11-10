import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../core/auth/token_store.dart';
import '../core/constants/app_config.dart';
import '../core/network/api_client.dart';
import '../features/auth/auth_repository.dart';
import '../features/meeting/meeting_repository.dart';
import '../features/meeting/voice_transport.dart';

/// Root dependency providers. Tests override these with fakes.
final appConfigProvider = Provider<AppConfig>((ref) => AppConfig.fromEnvironment());

final tokenStoreProvider = Provider<TokenStore>((ref) => platformTokenStore());

final apiClientProvider = Provider<ApiClient>((ref) {
  final config = ref.watch(appConfigProvider);
  return ApiClient.create(config.apiBaseUrl, tokens: ref.watch(tokenStoreProvider));
});

final authRepositoryProvider = Provider<AuthRepository>((ref) => AuthRepository(ref.watch(apiClientProvider)));

final meetingRepositoryProvider = Provider<MeetingRepository>((ref) => MeetingRepository(ref.watch(apiClientProvider)));

/// Creates the LiveKit connection for one meeting (tests provide a fake).
final voiceTransportFactoryProvider = Provider<VoiceTransport Function()>((ref) => LiveKitTransport.new);
