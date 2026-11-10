import 'package:flutter/material.dart';

import '../host_controller.dart';
import 'meeting_theme.dart';

/// Bottom control bar. Only controls the backend supports: Host audio and
/// microphone, participants panel, global mute, end meeting. (There is no
/// recording API yet, so there is no recording control.)
class MeetingControlBar extends StatelessWidget {
  const MeetingControlBar({
    super.key,
    required this.audio,
    required this.micOn,
    required this.panelOpen,
    required this.participantCount,
    required this.globalMute,
    required this.busy,
    required this.onConnectAudio,
    required this.onDisconnectAudio,
    required this.onToggleMic,
    required this.onTogglePanel,
    required this.onGlobalMute,
    required this.onEnd,
  });

  final AudioPhase audio;
  final bool micOn;
  final bool panelOpen;
  final int participantCount;
  final bool globalMute;
  final bool busy;
  final VoidCallback onConnectAudio;
  final VoidCallback onDisconnectAudio;
  final VoidCallback onToggleMic;
  final VoidCallback onTogglePanel;
  final ValueChanged<bool> onGlobalMute;
  final VoidCallback onEnd;

  @override
  Widget build(BuildContext context) {
    final audioOn = audio == AudioPhase.on;
    return Container(
      height: 76,
      padding: const EdgeInsets.symmetric(horizontal: 12),
      decoration: const BoxDecoration(
        color: MeetingColors.bgElevated,
        border: Border(top: BorderSide(color: MeetingColors.border)),
      ),
      child: Row(
        children: [
          Expanded(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                children: [
                  if (audioOn)
                    _ControlButton(
                      key: const Key('mic-toggle'),
                      icon: micOn ? Icons.mic : Icons.mic_off,
                      label: micOn ? 'Mute' : 'Unmute',
                      tooltip: micOn ? 'Turn your microphone off' : 'Turn your microphone on — everyone hears you',
                      active: micOn,
                      onPressed: onToggleMic,
                    )
                  else
                    _ControlButton(
                      key: const Key('connect-audio'),
                      icon: Icons.headset_mic_outlined,
                      label: audio == AudioPhase.connecting ? 'Connecting…' : 'Join audio',
                      tooltip: 'Connect your audio to speak to Users and hear them',
                      highlight: true,
                      onPressed: audio == AudioPhase.connecting ? null : onConnectAudio,
                    ),
                  if (audioOn)
                    _ControlButton(
                      icon: Icons.headset_off_outlined,
                      label: 'Leave audio',
                      tooltip: 'Disconnect your audio (the meeting continues)',
                      onPressed: onDisconnectAudio,
                    ),
                  _ControlButton(
                    key: const Key('panel-toggle'),
                    icon: Icons.people_alt_outlined,
                    label: 'Participants',
                    badge: '$participantCount',
                    tooltip: panelOpen ? 'Hide participants panel' : 'Show participants panel',
                    active: panelOpen,
                    onPressed: onTogglePanel,
                  ),
                  _ControlButton(
                    key: const Key('mute-all'),
                    icon: globalMute ? Icons.volume_off : Icons.volume_up_outlined,
                    label: globalMute ? 'Unmute all' : 'Mute all',
                    tooltip: globalMute
                        ? 'Let Users talk again (individually muted Users stay muted)'
                        : 'Mute every User (your microphone is not affected)',
                    active: globalMute,
                    activeColor: MeetingColors.muted,
                    onPressed: busy ? null : () => onGlobalMute(!globalMute),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(width: 12),
          FilledButton.icon(
            key: const Key('end-meeting'),
            onPressed: busy ? null : onEnd,
            style: FilledButton.styleFrom(
              backgroundColor: MeetingColors.live,
              foregroundColor: Colors.white,
              padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 14),
              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
            ),
            icon: const Icon(Icons.call_end, size: 18),
            label: const Text('End meeting', style: TextStyle(fontWeight: FontWeight.w600)),
          ),
        ],
      ),
    );
  }
}

class _ControlButton extends StatelessWidget {
  const _ControlButton({
    super.key,
    required this.icon,
    required this.label,
    required this.tooltip,
    required this.onPressed,
    this.active = false,
    this.highlight = false,
    this.activeColor = MeetingColors.accent,
    this.badge,
  });

  final IconData icon;
  final String label;
  final String tooltip;
  final VoidCallback? onPressed;
  final bool active;
  final bool highlight;
  final Color activeColor;
  final String? badge;

  @override
  Widget build(BuildContext context) {
    final color = onPressed == null
        ? MeetingColors.textMuted
        : (active || highlight)
        ? activeColor
        : MeetingColors.textSec;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 3),
      child: Tooltip(
        message: tooltip,
        // Exposed to assistive technology as a button named by its label.
        child: Semantics(
          button: true,
          enabled: onPressed != null,
          selected: active,
          label: label,
          excludeSemantics: true,
          onTap: onPressed,
          child: InkWell(
            onTap: onPressed,
            borderRadius: BorderRadius.circular(10),
            focusColor: MeetingColors.accent.withValues(alpha: 0.18),
            child: Container(
              constraints: const BoxConstraints(minWidth: 76),
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(10),
                color: active ? activeColor.withValues(alpha: 0.12) : null,
                border: Border.all(
                  color: active || highlight ? activeColor.withValues(alpha: 0.5) : Colors.transparent,
                ),
              ),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Badge(
                    isLabelVisible: badge != null,
                    label: Text(badge ?? ''),
                    backgroundColor: MeetingColors.accent2,
                    child: Icon(icon, size: 22, color: color),
                  ),
                  const SizedBox(height: 4),
                  Text(
                    label,
                    style: TextStyle(color: color, fontSize: 11.5, fontWeight: FontWeight.w500),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
