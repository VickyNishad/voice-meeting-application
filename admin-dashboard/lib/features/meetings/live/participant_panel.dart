import 'package:flutter/material.dart';

import '../meetings_repository.dart';
import 'meeting_theme.dart';
import 'participant_gallery.dart';
import 'participant_tile.dart';
import 'participant_view.dart';

/// Right-side management panel: search, Host row, every User with status and
/// a one-click mute/unmute (no dialogs), and the global mute switch. The list
/// builds lazily, so 300 rows cost only the visible ones.
class ParticipantManagementPanel extends StatefulWidget {
  const ParticipantManagementPanel({
    super.key,
    required this.participants,
    required this.talking,
    required this.globalMute,
    required this.hostName,
    required this.hostMicOn,
    required this.busy,
    required this.onMute,
    required this.onGlobalMute,
    required this.onClose,
  });

  final List<Participant> participants;
  final Set<String> talking;
  final bool globalMute;
  final String hostName;
  final bool hostMicOn;
  final bool busy;
  final void Function(Participant p, {required bool mute}) onMute;
  final void Function({required bool mute}) onGlobalMute;
  final VoidCallback onClose;

  @override
  State<ParticipantManagementPanel> createState() => _ParticipantManagementPanelState();
}

class _ParticipantManagementPanelState extends State<ParticipantManagementPanel> {
  String _query = '';

  @override
  Widget build(BuildContext context) {
    final rows = [
      for (final p in widget.participants)
        if (matchesQuery(p, _query)) p,
    ];
    return Container(
      key: const Key('participant-panel'),
      decoration: const BoxDecoration(
        color: MeetingColors.bgElevated,
        border: Border(left: BorderSide(color: MeetingColors.border)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 12, 8, 8),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    'Participants (${widget.participants.length + 1})',
                    style: const TextStyle(color: MeetingColors.text, fontWeight: FontWeight.w600, fontSize: 14),
                  ),
                ),
                IconButton(
                  tooltip: 'Close participants panel',
                  onPressed: widget.onClose,
                  icon: const Icon(Icons.close, size: 18),
                ),
              ],
            ),
          ),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16),
            child: ParticipantSearch(onChanged: (q) => setState(() => _query = q)),
          ),
          const SizedBox(height: 10),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16),
            child: _GlobalMuteRow(
              globalMute: widget.globalMute,
              busy: widget.busy,
              onChanged: (mute) => widget.onGlobalMute(mute: mute),
            ),
          ),
          const SizedBox(height: 8),
          const Divider(height: 1),
          Expanded(
            child: ListView.builder(
              key: const Key('panel-list'),
              itemCount: rows.length + 1,
              itemExtent: 58,
              itemBuilder: (context, i) {
                if (i == 0) {
                  return _Row(
                    name: widget.hostName,
                    sub: 'Host',
                    host: true,
                    speaking: widget.hostMicOn,
                    status: Text(
                      widget.hostMicOn ? 'Microphone on' : 'Microphone off',
                      style: TextStyle(
                        color: widget.hostMicOn ? MeetingColors.accent : MeetingColors.textSec,
                        fontSize: 11.5,
                      ),
                    ),
                  );
                }
                final p = rows[i - 1];
                final s = statusOf(p, talking: widget.talking, globalMute: widget.globalMute);
                return _Row(
                  key: ValueKey(p.participantId),
                  name: p.displayName,
                  sub: p.publicUserId,
                  speaking: s == ParticipantStatus.speaking,
                  status: StatusBadge(status: s),
                  action: IconButton(
                    key: Key('${p.muted ? 'unmute' : 'mute'}-${p.userId}'),
                    tooltip: p.muted ? 'Unmute ${p.displayName}' : 'Mute ${p.displayName}',
                    onPressed: widget.busy ? null : () => widget.onMute(p, mute: !p.muted),
                    icon: Icon(
                      p.muted ? Icons.mic_off : Icons.mic_none,
                      color: p.muted ? MeetingColors.muted : MeetingColors.textSec,
                      size: 20,
                    ),
                  ),
                );
              },
            ),
          ),
        ],
      ),
    );
  }
}

class _GlobalMuteRow extends StatelessWidget {
  const _GlobalMuteRow({required this.globalMute, required this.busy, required this.onChanged});

  final bool globalMute;
  final bool busy;
  final ValueChanged<bool> onChanged;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.fromLTRB(12, 4, 4, 4),
      decoration: meetingCard(radius: 10),
      child: Row(
        children: [
          Icon(
            globalMute ? Icons.volume_off : Icons.volume_up,
            size: 18,
            color: globalMute ? MeetingColors.muted : MeetingColors.textSec,
          ),
          const SizedBox(width: 10),
          const Expanded(
            child: Text('Mute all Users', style: TextStyle(color: MeetingColors.text, fontSize: 13)),
          ),
          Switch(
            key: const Key('panel-global-mute'),
            value: globalMute,
            onChanged: busy ? null : onChanged,
            activeThumbColor: MeetingColors.muted,
          ),
        ],
      ),
    );
  }
}

class _Row extends StatelessWidget {
  const _Row({
    super.key,
    required this.name,
    required this.sub,
    required this.status,
    required this.speaking,
    this.action,
    this.host = false,
  });

  final String name;
  final String sub;
  final Widget status;
  final bool speaking;
  final Widget? action;
  final bool host;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12),
      color: speaking ? MeetingColors.accent.withValues(alpha: 0.06) : null,
      child: Row(
        children: [
          ParticipantAvatar(name: name, speaking: speaking, size: 36, host: host),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Flexible(
                      child: Text(
                        name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(color: MeetingColors.text, fontSize: 13, fontWeight: FontWeight.w500),
                      ),
                    ),
                    if (host) ...[const SizedBox(width: 6), const HostBadge()],
                  ],
                ),
                const SizedBox(height: 2),
                Row(
                  children: [
                    if (!host) ...[
                      Text(sub, style: const TextStyle(color: MeetingColors.textMuted, fontSize: 11)),
                      const SizedBox(width: 8),
                    ],
                    Flexible(child: status),
                  ],
                ),
              ],
            ),
          ),
          ?action,
        ],
      ),
    );
  }
}
