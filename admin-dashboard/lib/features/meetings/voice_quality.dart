import 'package:livekit_client/livekit_client.dart';

/// Microphone settings tuned for a natural, clear human voice (used by every
/// track this app publishes; recordings are made from the same audio).
///
///  * Echo cancellation, noise suppression and automatic gain stay ON: needed
///    for phones and laptops without headsets, and they keep levels even.
///  * Voice isolation OFF: the platform "voice isolation" processing is very
///    aggressive and makes voices sound robotic / underwater.
///  * High-pass filter ON: removes low rumble (traffic, fans, handling noise).
const naturalVoiceCapture = AudioCaptureOptions(
  echoCancellation: true,
  noiseSuppression: true,
  autoGainControl: true,
  highPassFilter: true,
  voiceIsolation: false,
  typingNoiseDetection: true,
);

///  * 64 kbps Opus (LiveKit default is 48 kbps): full-band, natural speech.
///  * DTX OFF: discontinuous transmission stops sending during quiet moments,
///    which clips soft syllables, breaths and quiet voices (sounds choppy).
///  * RED ON: redundant audio hides packet loss on mobile networks.
const naturalVoicePublish = AudioPublishOptions(
  encoding: AudioEncoding(maxBitrate: 64000),
  dtx: false,
  red: true,
);

/// Room options for rooms this app publishes audio to.
const voiceRoomOptions = RoomOptions(
  adaptiveStream: false,
  dynacast: false,
  defaultAudioCaptureOptions: naturalVoiceCapture,
  defaultAudioPublishOptions: naturalVoicePublish,
);
