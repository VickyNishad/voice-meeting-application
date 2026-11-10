import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/errors/api_exception.dart';
import '../../di/providers.dart';
import 'backend_status.dart';

/// Phase 1 landing page: verifies build configuration and backend
/// connectivity. Replaced by the authentication flow in a later phase.
class StartupPage extends ConsumerWidget {
  const StartupPage({super.key, required this.appTitle});

  final String appTitle;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final configProblems = ref.watch(appConfigProvider).validate();
    final theme = Theme.of(context);

    return Scaffold(
      body: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 480),
          child: Padding(
            padding: const EdgeInsets.all(24),
            child: Card(
              child: Padding(
                padding: const EdgeInsets.all(24),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(appTitle, style: theme.textTheme.headlineSmall),
                    const SizedBox(height: 16),
                    if (configProblems.isNotEmpty)
                      _Problems(title: 'Configuration error', lines: configProblems)
                    else
                      const _BackendStatusView(),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _BackendStatusView extends ConsumerWidget {
  const _BackendStatusView();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final status = ref.watch(backendStatusProvider);
    return status.when(
      loading: () => const Row(
        children: [
          SizedBox.square(dimension: 20, child: CircularProgressIndicator(strokeWidth: 2)),
          SizedBox(width: 12),
          Text('Checking backend…'),
        ],
      ),
      error: (error, _) => Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _Problems(title: 'Backend unavailable', lines: [error is ApiException ? error.message : 'Unexpected error']),
          const SizedBox(height: 12),
          OutlinedButton.icon(
            onPressed: () => ref.invalidate(backendStatusProvider),
            icon: const Icon(Icons.refresh),
            label: const Text('Retry'),
          ),
        ],
      ),
      data: (deps) => Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Text('Backend connected'),
          const SizedBox(height: 8),
          for (final d in deps)
            ListTile(
              dense: true,
              contentPadding: EdgeInsets.zero,
              leading: Icon(
                d.status == 'ok' ? Icons.check_circle : Icons.error,
                color: d.status == 'ok' ? Theme.of(context).colorScheme.primary : Theme.of(context).colorScheme.error,
              ),
              title: Text(d.name),
              trailing: Text(d.status),
            ),
        ],
      ),
    );
  }
}

class _Problems extends StatelessWidget {
  const _Problems({required this.title, required this.lines});

  final String title;
  final List<String> lines;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Icon(Icons.error_outline, color: scheme.error),
            const SizedBox(width: 8),
            Text(
              title,
              style: TextStyle(color: scheme.error, fontWeight: FontWeight.w600),
            ),
          ],
        ),
        const SizedBox(height: 8),
        for (final l in lines) Text(l),
      ],
    );
  }
}
