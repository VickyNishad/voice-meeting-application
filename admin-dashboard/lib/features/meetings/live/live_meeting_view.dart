import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../../core/errors/api_exception.dart';
import '../../../shared/widgets.dart';
import '../../auth/session_controller.dart';
import '../host_controller.dart';
import '../meetings_repository.dart';
import 'meeting_control_bar.dart';
import 'meeting_header.dart';
import 'meeting_theme.dart';
import 'participant_gallery.dart';
import 'participant_panel.dart';
import 'participant_tile.dart';

/// The Host's live meeting screen (voice only): header, participant gallery
/// with the Host tile, collapsible management panel and control bar.
///
/// All state comes from [hostControllerProvider] (meeting + participants from
/// the API, speaking from LiveKit); every action calls the existing endpoints.
class LiveMeetingView extends ConsumerStatefulWidget {
  const LiveMeetingView({super.key, required this.meeting});

  final Meeting meeting;

  /// Below this width the panel replaces the gallery instead of sitting beside it.
  static const sidePanelMinWidth = 960.0;

  @override
  ConsumerState<LiveMeetingView> createState() => _LiveMeetingViewState();
}

class _LiveMeetingViewState extends ConsumerState<LiveMeetingView> {
  bool? _panelOpen; // null: default by width

  Future<void> _end(HostController ctl) async {
    final ok = await confirm(
      context,
      title: 'End the meeting?',
      message: 'Everyone is disconnected and the meeting cannot be resumed.',
      confirmLabel: 'End meeting',
      destructive: true,
    );
    if (ok) await ctl.end();
  }

  @override
  Widget build(BuildContext context) {
    final st = ref.watch(hostControllerProvider);
    final ctl = ref.read(hostControllerProvider.notifier);
    final hostName = ref.watch(sessionProvider.select((s) => s.admin?.displayName)) ?? 'Host';
    final audioOn = st.audio == AudioPhase.on;
    final speakingCount = st.participants.where((p) => st.talking.contains(p.identity)).length;

    return Theme(
      data: meetingTheme(Theme.of(context)),
      child: ColoredBox(
        color: MeetingColors.bg,
        child: LayoutBuilder(
          builder: (context, c) {
            final wide = c.maxWidth >= LiveMeetingView.sidePanelMinWidth;
            final panelOpen = _panelOpen ?? wide;
            final hostTile = HostParticipantTile(name: hostName, audioOn: audioOn, micOn: st.micOn);
            final gallery = ParticipantGallery(
              participants: st.participants,
              talking: st.talking,
              globalMute: st.globalMute,
              hostTile: hostTile,
            );
            final panel = ParticipantManagementPanel(
              participants: st.participants,
              talking: st.talking,
              globalMute: st.globalMute,
              hostName: hostName,
              hostMicOn: audioOn && st.micOn,
              busy: st.busy,
              onMute: (p, {required mute}) => ctl.setUserMute(p, mute: mute),
              onGlobalMute: ({required mute}) => ctl.setGlobalMute(mute: mute),
              onClose: () => setState(() => _panelOpen = false),
            );
            return Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                MeetingHeader(
                  startedAt: widget.meeting.startedAt,
                  participantCount: st.participants.length,
                  capacityMax: st.capacityMax == 0 ? widget.meeting.capacityMax : st.capacityMax,
                  speakingCount: speakingCount,
                  audio: st.audio,
                ),
                if (st.error != null) _ErrorStrip(error: st.error!),
                Expanded(
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (!panelOpen || wide) Expanded(child: gallery),
                      if (panelOpen) wide ? SizedBox(width: 340, child: panel) : Expanded(child: panel),
                    ],
                  ),
                ),
                MeetingControlBar(
                  audio: st.audio,
                  micOn: st.micOn,
                  panelOpen: panelOpen,
                  participantCount: st.participants.length,
                  globalMute: st.globalMute,
                  busy: st.busy,
                  onConnectAudio: ctl.connectAudio,
                  onDisconnectAudio: ctl.disconnectAudio,
                  onToggleMic: () => ctl.setMicrophone(!st.micOn),
                  onTogglePanel: () => setState(() => _panelOpen = !panelOpen),
                  onGlobalMute: (mute) => ctl.setGlobalMute(mute: mute),
                  onEnd: () => _end(ctl),
                ),
              ],
            );
          },
        ),
      ),
    );
  }
}

class _ErrorStrip extends StatelessWidget {
  const _ErrorStrip({required this.error});

  final Object error;

  @override
  Widget build(BuildContext context) {
    final msg = error is ApiException ? (error as ApiException).message : 'Something went wrong. Please try again.';
    return Container(
      key: const Key('meeting-error'),
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
      color: MeetingColors.live.withValues(alpha: 0.12),
      child: Row(
        children: [
          const Icon(Icons.error_outline, size: 16, color: MeetingColors.live),
          const SizedBox(width: 8),
          Expanded(
            child: Text(msg, style: const TextStyle(color: MeetingColors.text, fontSize: 12.5)),
          ),
        ],
      ),
    );
  }
}
