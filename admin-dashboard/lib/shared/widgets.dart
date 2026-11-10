import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../app/theme/app_theme.dart';
import '../core/errors/api_exception.dart';
import 'view_cache.dart';
export 'validators.dart';

/// User-facing message for any error. Backend messages are written for users;
/// unexpected errors never expose internals.
String errorMessage(Object error) {
  if (error is ApiException) return error.message;
  return 'Something went wrong. Please try again.';
}

/// Field-level message from a VALIDATION_FAILED response, if any.
String? fieldError(Object? error, String field) {
  if (error is! ApiException) return null;
  for (final d in error.details) {
    if (d.field == field) return d.message;
  }
  return null;
}

/// Inline error panel with the request ID for support.
class ErrorBanner extends StatelessWidget {
  const ErrorBanner(this.error, {super.key, this.onRetry});

  final Object error;
  final VoidCallback? onRetry;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final requestId = error is ApiException ? (error as ApiException).requestId : null;
    return Semantics(
      liveRegion: true,
      child: Container(
        padding: const EdgeInsets.all(Space.sm),
        decoration: BoxDecoration(
          color: scheme.errorContainer,
          borderRadius: Radii.control,
          border: Border.all(color: scheme.onErrorContainer.withValues(alpha: 0.18)),
        ),
        child: Row(
          children: [
            Icon(Icons.error_outline, size: 20, color: scheme.onErrorContainer),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(errorMessage(error), style: TextStyle(color: scheme.onErrorContainer)),
                  if (requestId != null)
                    SelectableText(
                      'Reference: $requestId',
                      style: Theme.of(context).textTheme.bodySmall?.copyWith(color: scheme.onErrorContainer),
                    ),
                ],
              ),
            ),
            if (onRetry != null) TextButton(onPressed: onRetry, child: const Text('Retry')),
          ],
        ),
      ),
    );
  }
}

/// Informational / warning panel.
class NoticeBanner extends StatelessWidget {
  const NoticeBanner({super.key, required this.title, required this.message, this.warning = false, this.action});

  final String title;
  final String message;
  final bool warning;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final bg = warning ? scheme.tertiaryContainer : scheme.secondaryContainer;
    final fg = warning ? scheme.onTertiaryContainer : scheme.onSecondaryContainer;
    return Container(
      padding: const EdgeInsets.all(Space.sm + 2),
      decoration: BoxDecoration(
        color: bg,
        borderRadius: Radii.control,
        border: Border.all(color: fg.withValues(alpha: 0.18)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(warning ? Icons.warning_amber_rounded : Icons.info_outline, size: 20, color: fg),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: Theme.of(context).textTheme.titleSmall?.copyWith(color: fg)),
                const SizedBox(height: 4),
                Text(message, style: TextStyle(color: fg)),
                if (action != null) ...[const SizedBox(height: 8), action!],
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class StatusChip extends StatelessWidget {
  const StatusChip(this.status, {super.key});
  final String status;

  @override
  Widget build(BuildContext context) {
    final c = StatusColors.of(context);
    final (label, color, bg) = switch (status) {
      'ACTIVE' => ('Active', c.success, c.successContainer),
      'DEACTIVATED' => ('Deactivated', c.danger, c.dangerContainer),
      'PENDING_INVITATION' => ('Invitation pending', c.warning, c.warningContainer),
      'DELETED' => ('Deleted', c.neutral, c.neutralContainer),
      'LIVE' => ('Live', c.danger, c.dangerContainer),
      'ENDED' => ('Ended', c.neutral, c.neutralContainer),
      _ => (status, c.neutral, c.neutralContainer),
    };
    // Soft pill: tinted background, coloured dot and text.
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: Space.xs, vertical: 3),
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: color.withValues(alpha: 0.22)),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 6,
            height: 6,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: 6),
          Text(
            label,
            style: TextStyle(color: color, fontSize: 12, fontWeight: FontWeight.w600),
          ),
        ],
      ),
    );
  }
}

/// Asks for confirmation; returns true if confirmed.
Future<bool> confirm(
  BuildContext context, {
  required String title,
  required String message,
  required String confirmLabel,
  bool destructive = false,
}) async {
  final result = await showDialog<bool>(
    context: context,
    builder: (context) => AlertDialog(
      title: Text(title),
      content: Text(message),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('Cancel')),
        FilledButton(
          style: destructive ? FilledButton.styleFrom(backgroundColor: Theme.of(context).colorScheme.error) : null,
          onPressed: () => Navigator.pop(context, true),
          child: Text(confirmLabel),
        ),
      ],
    ),
  );
  return result ?? false;
}

/// Shows a secret (temporary password, access link) that will not be shown again.
Future<void> showSecretOnce(BuildContext context, {required String title, required String secret, String? note}) {
  return showDialog<void>(
    context: context,
    barrierDismissible: false,
    builder: (context) => AlertDialog(
      title: Text(title),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(note ?? 'This is shown only once. Share it with the account holder through a secure channel.'),
          const SizedBox(height: 12),
          SelectableText(
            secret,
            key: const Key('secret-value'),
            // Deliberately monospace (not Poppins): l/I/1 and O/0 must be told apart
            // when a one-time password is read out or retyped.
            style: const TextStyle(fontFamily: 'monospace', fontSize: 16),
          ),
        ],
      ),
      actions: [
        TextButton.icon(
          icon: const Icon(Icons.copy),
          label: const Text('Copy'),
          onPressed: () => Clipboard.setData(ClipboardData(text: secret)),
        ),
        FilledButton(onPressed: () => Navigator.pop(context), child: const Text('Done')),
      ],
    ),
  );
}

/// Pagination footer.
class PagerBar extends StatelessWidget {
  const PagerBar({super.key, required this.page, required this.pageCount, required this.total, required this.onPage});

  final int page;
  final int pageCount;
  final int total;
  final ValueChanged<int> onPage;

  @override
  Widget build(BuildContext context) {
    return Row(
      mainAxisAlignment: MainAxisAlignment.end,
      children: [
        Text(
          '$total total · page $page of $pageCount',
          style: Theme.of(context).textTheme.bodySmall?.copyWith(color: Theme.of(context).colorScheme.onSurfaceVariant),
        ),
        const SizedBox(width: Space.xs),
        IconButton(
          tooltip: 'Previous page',
          onPressed: page > 1 ? () => onPage(page - 1) : null,
          icon: const Icon(Icons.chevron_left),
        ),
        IconButton(
          tooltip: 'Next page',
          onPressed: page < pageCount ? () => onPage(page + 1) : null,
          icon: const Icon(Icons.chevron_right),
        ),
      ],
    );
  }
}

/// Page scaffold body with a title, actions and constrained width.
class PageFrame extends StatelessWidget {
  const PageFrame({super.key, required this.title, required this.child, this.actions = const []});

  final String title;
  final Widget child;
  final List<Widget> actions;

  @override
  Widget build(BuildContext context) {
    final wide = MediaQuery.sizeOf(context).width >= 600;
    final h = wide ? Space.xxl : Space.md;
    final theme = Theme.of(context);
    // Actions sit on the dark band: white primary buttons, light outlines.
    final bandTheme = theme.copyWith(
      filledButtonTheme: FilledButtonThemeData(
        style: theme.filledButtonTheme.style?.merge(
          FilledButton.styleFrom(backgroundColor: Colors.white, foregroundColor: Brand.indigoDeep),
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: theme.outlinedButtonTheme.style?.merge(
          OutlinedButton.styleFrom(
            foregroundColor: Colors.white,
            side: const BorderSide(color: Color(0x66FFFFFF)),
          ),
        ),
      ),
      textButtonTheme: TextButtonThemeData(style: TextButton.styleFrom(foregroundColor: Colors.white)),
      iconButtonTheme: IconButtonThemeData(style: IconButton.styleFrom(foregroundColor: Colors.white)),
    );
    return SingleChildScrollView(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          _HeaderBand(
            padding: EdgeInsets.symmetric(horizontal: h),
            child: Theme(
              data: bandTheme,
              // Same height on every page, with or without actions.
              child: SizedBox(
                height: wide ? 76 : 64,
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        title,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.titleLarge?.copyWith(
                          color: Colors.white,
                          fontSize: wide ? 22 : 19,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                    ),
                    for (final a in actions)
                      Padding(
                        padding: const EdgeInsets.only(left: Space.xs),
                        child: a,
                      ),
                  ],
                ),
              ),
            ),
          ),
          Padding(
            padding: EdgeInsets.fromLTRB(h, wide ? Space.xl : Space.md, h, Space.xxl),
            child: Align(
              alignment: Alignment.topLeft,
              child: ConstrainedBox(constraints: const BoxConstraints(maxWidth: 1200), child: child),
            ),
          ),
        ],
      ),
    );
  }
}

/// Indigo gradient band at the top of each page, continuing the navy sidebar
/// with a soft cyan glow on the right.
class _HeaderBand extends StatelessWidget {
  const _HeaderBand({required this.padding, required this.child});

  final EdgeInsets padding;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return ClipRect(
      child: Container(
        decoration: const BoxDecoration(
          gradient: LinearGradient(
            begin: Alignment.centerLeft,
            end: Alignment.centerRight,
            colors: Brand.chrome,
            stops: [0, 0.55, 1],
          ),
        ),
        child: Stack(
          children: [
            Positioned(
              right: -60,
              top: -80,
              child: Container(
                width: 260,
                height: 260,
                decoration: const BoxDecoration(
                  shape: BoxShape.circle,
                  gradient: RadialGradient(colors: [Color(0x3306B6D4), Color(0x0006B6D4)]),
                ),
              ),
            ),
            Padding(padding: padding, child: child),
          ],
        ),
      ),
    );
  }
}

String formatDateTime(DateTime? t) {
  if (t == null) return '—';
  String two(int v) => v.toString().padLeft(2, '0');
  return '${t.year}-${two(t.month)}-${two(t.day)} ${two(t.hour)}:${two(t.minute)}';
}

/// Renders a future with loading and error states.
///
/// Stale-while-revalidate: once data has been shown it stays on screen while a
/// new future loads (a thin progress bar shows the refresh), so actions,
/// filters and paging never blank the page. With a [cacheKey], the last value
/// is also kept across navigation and shown instantly when the page reopens.
class AsyncView<T> extends ConsumerStatefulWidget {
  const AsyncView({super.key, required this.future, required this.builder, required this.onRetry, this.cacheKey});

  final Future<T>? future;
  final Widget Function(BuildContext context, T data) builder;
  final VoidCallback onRetry;

  /// Identifies the data (include filters/ids), e.g. `user:<id>`.
  final String? cacheKey;

  @override
  ConsumerState<AsyncView<T>> createState() => _AsyncViewState<T>();
}

class _AsyncViewState<T> extends ConsumerState<AsyncView<T>> {
  T? _data;
  bool _hasData = false;
  bool _loading = false;
  Object? _error;
  Future<T>? _tracked;

  @override
  void initState() {
    super.initState();
    final key = widget.cacheKey;
    if (key != null) {
      final cache = ref.read(viewCacheProvider);
      if (cache.containsKey(key)) {
        _data = cache[key] as T;
        _hasData = true;
      }
    }
    _track(widget.future, notify: false);
  }

  @override
  void didUpdateWidget(covariant AsyncView<T> old) {
    super.didUpdateWidget(old);
    if (!identical(old.future, widget.future)) {
      // A different data set (e.g. another filter) may use a cached value.
      final key = widget.cacheKey;
      if (key != null && key != old.cacheKey) {
        final cache = ref.read(viewCacheProvider);
        if (cache.containsKey(key)) {
          _data = cache[key] as T;
          _hasData = true;
        }
      }
      _track(widget.future, notify: true);
    }
  }

  void _track(Future<T>? f, {required bool notify}) {
    _tracked = f;
    void apply() {
      _loading = f != null;
      _error = null;
    }

    notify ? setState(apply) : apply();
    if (f == null) return;
    f.then(
      (v) {
        if (!mounted || !identical(_tracked, f)) return;
        final key = widget.cacheKey;
        if (key != null) ref.read(viewCacheProvider)[key] = v;
        setState(() {
          _data = v;
          _hasData = true;
          _loading = false;
        });
      },
      onError: (Object e) {
        if (!mounted || !identical(_tracked, f)) return;
        setState(() {
          _error = e;
          _loading = false;
        });
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    if (!_hasData) {
      if (_error != null) return ErrorBanner(_error!, onRetry: widget.onRetry);
      return const Padding(
        padding: EdgeInsets.all(32),
        child: Center(child: CircularProgressIndicator()),
      );
    }
    final content = widget.builder(context, _data as T);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (_error != null) ...[ErrorBanner(_error!, onRetry: widget.onRetry), const SizedBox(height: 12)],
        Stack(
          children: [
            content,
            if (_loading)
              Positioned(
                left: 0,
                right: 0,
                top: 0,
                // Only while refreshing: an indeterminate indicator animates forever.
                child: IgnorePointer(
                  child: ClipRRect(
                    borderRadius: BorderRadius.circular(2),
                    child: const LinearProgressIndicator(minHeight: 2, key: Key('async-refreshing')),
                  ),
                ),
              ),
          ],
        ),
      ],
    );
  }
}

/// Data table that fills the available width and scrolls horizontally when
/// its columns need more room.
class WideTable extends StatelessWidget {
  const WideTable({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(
      builder: (context, c) => SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        child: ConstrainedBox(
          constraints: BoxConstraints(minWidth: c.maxWidth),
          child: child,
        ),
      ),
    );
  }
}
