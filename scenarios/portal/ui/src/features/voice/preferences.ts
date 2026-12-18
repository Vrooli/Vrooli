export type VoicePreference = "stream" | "batch" | "text";
const key = "portal.voice.input.v1";

export function voicePreference(): VoicePreference {
  try {
    const current = localStorage.getItem(key);
    if (current === "stream" || current === "text") return current;
  } catch { /* Storage may be unavailable in an embedded webview. */ }
  return "batch";
}

export function saveVoicePreference(value: VoicePreference) {
  try {
    localStorage.setItem(key, value);
    return true;
  } catch {
    return false;
  }
}
