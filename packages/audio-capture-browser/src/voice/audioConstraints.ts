/**
 * Browser audio processing used for speech capture.
 *
 * These WebRTC constraints are best effort: browsers can ignore unsupported
 * processors, and actual behavior varies by device and implementation.
 */
export const VOICE_CAPTURE_AUDIO_CONSTRAINTS: MediaTrackConstraints = {
  echoCancellation: true,
  noiseSuppression: true,
  autoGainControl: true,
};
