import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:voicemeeting_admin/shared/widgets.dart';

import '../support/fake_backend.dart';

/// Hosts an AsyncView whose future can be swapped from the test.
class _Host extends StatefulWidget {
  const _Host({super.key, required this.initial, this.cacheKey});
  final Future<String> initial;
  final String? cacheKey;

  @override
  State<_Host> createState() => _HostState();
}

class _HostState extends State<_Host> {
  late Future<String> future = widget.initial;

  void swap(Future<String> f) => setState(() {
    future = f;
  });

  @override
  Widget build(BuildContext context) =>
      AsyncView<String>(future: future, onRetry: () {}, cacheKey: widget.cacheKey, builder: (_, v) => Text(v));
}

void main() {
  Widget app(Widget child, ProviderContainer c) => UncontrolledProviderScope(
    container: c,
    child: MaterialApp(home: Scaffold(body: child)),
  );

  testWidgets('a refresh keeps the current data on screen (no blank spinner page)', (tester) async {
    final c = ProviderContainer();
    addTearDown(c.dispose);
    final key = GlobalKey<_HostState>();
    await tester.pumpWidget(app(_Host(key: key, initial: Future.value('first')), c));
    await tester.pumpAndSettle();
    expect(find.text('first'), findsOneWidget);

    final next = Completer<String>();
    key.currentState!.swap(next.future);
    await tester.pump();
    // Old data stays, with a thin refresh bar instead of a full-page spinner.
    expect(find.text('first'), findsOneWidget);
    expect(find.byKey(const Key('async-refreshing')), findsOneWidget);
    expect(find.byType(CircularProgressIndicator), findsNothing);

    next.complete('second');
    await tester.pumpAndSettle();
    expect(find.text('second'), findsOneWidget);
    expect(find.byKey(const Key('async-refreshing')), findsNothing);
  });

  testWidgets('a cached page shows its last data instantly when reopened', (tester) async {
    final c = ProviderContainer();
    addTearDown(c.dispose);
    await tester.pumpWidget(app(_Host(initial: Future.value('cached'), cacheKey: 'k'), c));
    await tester.pumpAndSettle();

    // Leave and come back: the new load is still pending, the cached value shows.
    await tester.pumpWidget(app(const SizedBox(), c));
    final pending = Completer<String>();
    await tester.pumpWidget(app(_Host(initial: pending.future, cacheKey: 'k'), c));
    expect(find.text('cached'), findsOneWidget);
    expect(find.byType(CircularProgressIndicator), findsNothing);

    pending.complete('fresh');
    await tester.pumpAndSettle();
    expect(find.text('fresh'), findsOneWidget);
  });

  testWidgets('Users list keeps its state under a detail page and is not reloaded from scratch', (tester) async {
    final b = FakeBackend()..on('POST', '/api/v1/auth/admin/login', (_) => ok({...tokensJson(), 'admin': adminJson()}));
    stubOverview(b);
    b.on('GET', '/api/v1/users/u1', (_) => ok(userJson()));
    await pumpApp(tester, b);
    await signIn(tester);
    await tester.tap(find.text('Users').first);
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('users-search')), 'uma');

    await tester.tap(find.text('Uma User'));
    await tester.pumpAndSettle();
    expect(find.text('User details'), findsOneWidget);

    final listCalls = b.calls('GET', '/api/v1/users').length;
    await tester.tap(find.text('All users'));
    await tester.pump();
    // The list was never torn down: no spinner while the detail page fades out.
    expect(find.byType(CircularProgressIndicator), findsNothing);
    await tester.pumpAndSettle();
    expect(find.text('uma'), findsOneWidget, reason: 'search text kept');
    expect(find.text('Uma User'), findsOneWidget);
    expect(b.calls('GET', '/api/v1/users').length, listCalls, reason: 'returning does not refetch the list');
  });
}
