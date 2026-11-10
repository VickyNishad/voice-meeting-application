import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../di/providers.dart';

/// Status of one backend dependency as reported by GET /api/v1/health.
class DependencyStatus {
  const DependencyStatus(this.name, this.status);

  final String name;
  final String status;
}

/// Performs a real readiness check against the backend.
final backendStatusProvider = FutureProvider.autoDispose<List<DependencyStatus>>((ref) {
  final client = ref.watch(apiClientProvider);
  return client.get('/api/v1/health', (data) {
    final map = data is Map<String, dynamic> ? data : const <String, dynamic>{};
    final deps = map['dependencies'];
    if (deps is! List) return const <DependencyStatus>[];
    return deps
        .whereType<Map<String, dynamic>>()
        .map((d) => DependencyStatus(d['name'] as String? ?? '?', d['status'] as String? ?? '?'))
        .toList();
  });
});
