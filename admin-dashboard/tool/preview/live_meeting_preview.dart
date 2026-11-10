// UI preview of the live meeting screen with SIMULATED participants, for
// visual review only (screenshots). Not part of the app: it lives outside lib/
// and is built with `flutter build web -t tool/preview/live_meeting_preview.dart`.
//
// Query parameters: n (participants), speak (how many speaking), muted (how
// many muted by the Host), all=1 (global mute), mic=1 (Host mic on),
// panel=0|1 (participants panel).
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:voicemeeting_admin/core/models/models.dart';
import 'package:voicemeeting_admin/features/auth/session_controller.dart';
import 'package:voicemeeting_admin/features/meetings/host_controller.dart';
import 'package:voicemeeting_admin/features/meetings/live/live_meeting_view.dart';
import 'package:voicemeeting_admin/features/meetings/meetings_repository.dart';

const _names = [
  'Aarav Sharma',
  'Diya Patel',
  'Kabir Mehta',
  'Ananya Iyer',
  'Rohan Gupta',
  'Meera Nair',
  'Vikram Singh',
  'Isha Reddy',
  'Arjun Das',
  'Priya Menon',
  'Siddharth Rao',
  'Neha Joshi',
  'Karan Malhotra',
  'Pooja Verma',
  'Rahul Bose',
  'Sneha Kulkarni',
  'Aditya Jain',
  'Kavya Pillai',
  'Nikhil Chawla',
  'Riya Kapoor',
];

final _q = Uri.base.queryParameters;
int _int(String k, int d) => int.tryParse(_q[k] ?? '') ?? d;

final _meeting = Meeting(
  id: 'preview',
  status: 'LIVE',
  startedAt: DateTime.now().subtract(const Duration(minutes: 23, seconds: 41)),
  endedAt: null,
  globalMute: _q['all'] == '1',
  capacityMax: 300,
  capacityCurrent: _int('n', 12),
);

HostState _state() {
  final n = _int('n', 12);
  final speak = _int('speak', 0);
  final muted = _int('muted', 0);
  final ps = [
    for (var i = 0; i < n; i++)
      Participant(
        participantId: 'p$i',
        userId: 'u$i',
        publicUserId: 'USR-${100001 + i}',
        displayName: '${_names[i % _names.length]}${i >= _names.length ? ' ${i ~/ _names.length + 1}' : ''}',
        joinedAt: DateTime.now(),
        muted: i >= n - muted,
      ),
  ];
  // Spread speakers across the list (they sort to the top of the gallery).
  final talking = {for (var i = 0; i < speak; i++) 'user:p${(i * 7 + 2) % (n == 0 ? 1 : n)}'};
  return HostState(
    loading: false,
    meeting: _meeting,
    participants: ps,
    globalMute: _q['all'] == '1',
    capacityMax: 300,
    audio: AudioPhase.on,
    micOn: _q['mic'] == '1',
    talking: talking,
  );
}

class _PreviewHost extends HostController {
  @override
  HostState build() => _state();
}

class _PreviewSession extends SessionController {
  @override
  SessionState build() => SessionState.signedIn(
    AdminAccount(
      id: 'a1',
      role: Role.admin,
      username: 'ADM-100001',
      displayName: 'Vicky Nishad',
      status: 'ACTIVE',
      mustChangePassword: false,
      createdAt: DateTime(2026),
    ),
  );
}

class _Preview extends StatefulWidget {
  const _Preview();

  @override
  State<_Preview> createState() => _PreviewState();
}

class _PreviewState extends State<_Preview> {
  @override
  Widget build(BuildContext context) => LiveMeetingView(meeting: _meeting);
}

void main() {
  runApp(
    ProviderScope(
      overrides: [
        hostControllerProvider.overrideWith(_PreviewHost.new),
        sessionProvider.overrideWith(_PreviewSession.new),
      ],
      child: MaterialApp(
        debugShowCheckedModeBanner: false,
        theme: ThemeData(useMaterial3: true, brightness: Brightness.dark),
        home: const Scaffold(body: _Preview()),
      ),
    ),
  );
}
