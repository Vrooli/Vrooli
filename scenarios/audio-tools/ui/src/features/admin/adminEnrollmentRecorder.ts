import { acquireMicStream, WAKE_WORD_AUDIO_CONSTRAINTS, type MicReleaseReason } from "@vrooli/audio-capture-browser";
import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import { recordingContainerFormat } from "../../services/recordingInput";

export interface EnrollmentClip {
  audio: Uint8Array;
  format: AudioFormat;
}

export interface AdminRecordHandle<T extends EnrollmentClip> {
  done: Promise<T>;
  stop(): void;
}

const aacSource = "audio/mp4;codecs=mp4a.40.2";
const sourceTypes = ["audio/webm;codecs=opus", "audio/ogg;codecs=opus", aacSource, "audio/webm", "audio/ogg"];
const STOP_EVENT_TIMEOUT_MS = 1500;

export async function recordAdminEnrollment(
  owner: "speaker-enrollment" | "wake-word-enrollment",
  maxMs: number,
  signal?: AbortSignal,
): Promise<AdminRecordHandle<EnrollmentClip & { sampleRateHz: number }>> {
  const mimeType = typeof MediaRecorder !== "undefined" && typeof MediaRecorder.isTypeSupported === "function" &&
    sourceTypes.find((type) => MediaRecorder.isTypeSupported(type));
  if (!mimeType) throw new Error("This browser has no supported audio format for enrollment.");
  if (!("mediaDevices" in navigator) || typeof navigator.mediaDevices.getUserMedia !== "function") throw new Error("Microphone access is unavailable in this browser.");

  // During acquisition a release is reported by lease.released. Once recording
  // starts it also needs to settle the pending clip.
  let onLeaseRelease: () => void = () => undefined;
  const audio = owner === "wake-word-enrollment" ? WAKE_WORD_AUDIO_CONSTRAINTS : true;
  const lease = await acquireMicStream(owner, { audio }, {
    signal,
    onRelease: () => onLeaseRelease(),
  });

  let recorder: MediaRecorder;
  let sampleRateHz: number;
  try {
    if (lease.released) throw new Error("Microphone recording ended before it could start.");
    recorder = new MediaRecorder(lease.stream, { mimeType });
    // This is the microphone's reported capture rate. The container carries
    // the decoder metadata, and a browser may leave the capture rate unknown.
    const track = lease.stream.getAudioTracks()[0];
    sampleRateHz = typeof track?.getSettings === "function" ? track.getSettings().sampleRate ?? 0 : 0;
  } catch (error) {
    lease.release("setup-error");
    throw error;
  }

  const chunks: Blob[] = [];
  let finish!: (clip: EnrollmentClip & { sampleRateHz: number }) => void;
  let reject!: (error: unknown) => void;
  const done = new Promise<EnrollmentClip & { sampleRateHz: number }>((resolve, refuse) => {
    finish = resolve;
    reject = refuse;
  });
  let released = false;
  let stopping = false;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function cleanup(reason: MicReleaseReason) {
    if (released) return;
    released = true;
    clearTimeout(timer);
    signal?.removeEventListener("abort", onAbort);
    recorder.ondataavailable = null;
    recorder.onerror = null;
    recorder.onstop = null;
    if (recorder.state !== "inactive") {
      try { recorder.stop(); } catch { /* Releasing the lease stops capture even when the recorder cannot stop. */ }
    }
    lease.release(reason);
    chunks.length = 0;
  }

  function fail(error: unknown, reason: MicReleaseReason) {
    if (released) return;
    cleanup(reason);
    reject(error);
  }

  function onAbort() {
    fail(signal?.reason ?? new DOMException("Recording canceled", "AbortError"), "unmount");
  }

  function stop() {
    if (released || stopping) return;
    stopping = true;
    clearTimeout(timer);
    timer = setTimeout(() => fail(new Error("The microphone recording did not finish."), "provider-error"), STOP_EVENT_TIMEOUT_MS);
    try {
      if (recorder.state !== "inactive") recorder.stop();
    } catch {
      fail(new Error("The microphone recording could not be stopped."), "provider-error");
    }
  }

  recorder.ondataavailable = ({ data }) => {
    if (data.size > 0) chunks.push(data);
  };
  recorder.onerror = () => fail(new Error("The microphone recording failed."), "provider-error");
  recorder.onstop = () => {
    if (released) return;
    const recorded = chunks.splice(0);
    const recordedType = recorder.mimeType || recorded[0]?.type || "";
    cleanup("manual-stop");
    void Promise.resolve().then(() => new Blob(recorded).arrayBuffer()).then((buffer) => {
      signal?.throwIfAborted();
      const audio = new Uint8Array(buffer);
      if (audio.length === 0) throw new Error("The recording contained no audio.");
      const format = recordingContainerFormat(audio);
      if (format === undefined) throw new Error("The browser produced an unsupported recording format.");
      if (format === AudioFormat.AAC) {
        // MP4 identifies a container. Some browsers put Opus in that container
        // by default, which has no enrollment wire format.
        const codecs = /(?:^|;)\s*codecs\s*=\s*"?([^";]+)/i.exec(recordedType)?.[1]?.trim().toLowerCase();
        if (mimeType !== aacSource || (codecs && !/^mp4a\.40\.\d+$/.test(codecs))) {
          throw new Error("The browser produced MP4 without supported AAC audio.");
        }
      }
      finish({ audio, format, sampleRateHz });
    }).catch(reject);
  };
  onLeaseRelease = () => fail(new Error("The microphone recording was interrupted."), "ended");
  try {
    timer = setTimeout(stop, maxMs);
    signal?.addEventListener("abort", onAbort, { once: true });
    if (signal?.aborted) onAbort();
    else recorder.start();
  } catch (error) {
    cleanup("setup-error");
    throw error;
  }
  return { done, stop };
}
