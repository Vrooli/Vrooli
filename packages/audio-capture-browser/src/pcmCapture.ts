/** A live canonical capture graph. stop is safe to call more than once. */
export interface PcmCapture {
  stop(): void;
}

export type PcmCaptureFactory = (
  stream: MediaStream,
  onFrame: (samples: Float32Array, sampleRate: number) => void,
) => PcmCapture;

export type AsyncPcmCaptureFactory = (
  stream: MediaStream,
  onFrame: (samples: Float32Array, sampleRate: number) => void,
) => PcmCapture | Promise<PcmCapture>;

function disconnectCaptureGraph(...nodes: AudioNode[]): void {
  for (const node of nodes) {
    try {
      node.disconnect();
    } catch {
      // A browser may have released this node already. Release the rest.
    }
  }
}

/** Connect the capture branch or dispose every node created by this attempt. */
function connectCaptureGraph(context: AudioContext, stream: MediaStream, processor: AudioNode, wireRate?: number): () => void {
  const nodes = [processor];
  try {
    const source = context.createMediaStreamSource(stream);
    nodes.push(source);
    const gain = context.createGain();
    nodes.push(gain);
    gain.gain.value = 0;
    let input: AudioNode = source;
    if (wireRate && context.sampleRate > wireRate && context.createBiquadFilter) {
      // Reject out-of-band energy before decimation can fold it into speech.
      // Butterworth at the wire Nyquist frequency, low-Q sections first. Web Audio lowpass
      // resonance uses decibels, unlike the linear Q of a bandpass node.
      const sections = 6;
      for (let i = 0; i < sections; i++) {
        const section = context.createBiquadFilter();
        nodes.push(section);
        section.type = "lowpass";
        section.frequency.value = wireRate / 2;
        const q = 0.5 / Math.cos((2 * i + 1) * Math.PI / (4 * sections));
        section.Q.value = 20 * Math.log10(q);
        input.connect(section);
        input = section;
      }
    }
    input.connect(processor);
    processor.connect(gain);
    gain.connect(context.destination);
  } catch (error) {
    disconnectCaptureGraph(...nodes);
    throw error;
  }
  return () => disconnectCaptureGraph(...nodes);
}

/**
 * Build the browser-independent part of a ScriptProcessor PCM graph. The host
 * supplies its shared AudioContext policy; the shared core owns frame-copy and
 * teardown semantics so consumers cannot drift on capture ordering.
 */
export function createScriptProcessorPcmCapture(
  context: AudioContext,
  stream: MediaStream,
  onFrame: (samples: Float32Array, sampleRate: number) => void,
  wireRate?: number,
): PcmCapture {
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- broad browser fallback while AudioWorklet is introduced behind this seam.
  // Keep the compatibility path responsive on browsers that cannot schedule
  // AudioWorklet. At the canonical 16 kHz wire rate, 4096 samples delays the
  // first voiced batch by about 256 ms before the streaming decoder can begin;
  // 1024 bounds that at about 64 ms without changing wire batching, cursors,
  // or journal semantics.
  const processor = context.createScriptProcessor(1024, 1, 1);
  const disconnect = connectCaptureGraph(context, stream, processor, wireRate);
  let stopped = false;
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- matches ScriptProcessor fallback above.
  processor.onaudioprocess = (event: AudioProcessingEvent) => {
    // eslint-disable-next-line @typescript-eslint/no-deprecated -- ScriptProcessor input API.
    if (!stopped) onFrame(new Float32Array(event.inputBuffer.getChannelData(0)), context.sampleRate);
  };
  return {
    stop() {
      if (stopped) return;
      stopped = true;
      // eslint-disable-next-line @typescript-eslint/no-deprecated -- detaching the handler created above.
      processor.onaudioprocess = null;
      disconnect();
    },
  };
}

const WORKLET_PROCESSOR = (processorName: string) => `
class VrooliPcmCaptureProcessor extends AudioWorkletProcessor {
  process(inputs) {
    const input = inputs[0] && inputs[0][0];
    if (input) {
      const copy = input.slice();
      this.port.postMessage(copy, [copy.buffer]);
    }
    return true;
  }
}
registerProcessor("${processorName}", VrooliPcmCaptureProcessor);
`;

// AudioWorklet modules belong to an AudioContext. Rebuilding the Blob and
// awaiting addModule on every press makes warm microphone reuse pay the full
// module-load cost again, before the first PCM frame can reach the stream.
// Keep one in-flight/completed load per context. A rejected load is removed so
// a transient browser failure can still take the normal ScriptProcessor path
// on a later attempt.
const workletLoads = new WeakMap<AudioContext, Promise<string> | string>();
const WORKLET_LOAD_TIMEOUT_MS = 1_000;
const WORKLET_FIRST_FRAME_BUDGET_MS = 80;
let nextWorkletProcessorID = 0;

async function loadWorklet(context: AudioContext): Promise<string> {
  const existing = workletLoads.get(context);
  if (existing) return existing;

  // addModule cannot be canceled when the timeout wins. Give each attempt a
  // unique registration name so a late successful load cannot make a retry
  // fail with AudioWorklet's duplicate-processor registration error.
  const processorName = [
    "vrooli-pcm-capture",
    Date.now().toString(36),
    (++nextWorkletProcessorID).toString(36),
    Math.random().toString(36).slice(2),
  ].join("-");
  const moduleURL = URL.createObjectURL(new Blob([WORKLET_PROCESSOR(processorName)], { type: "application/javascript" }));
  let timeout: ReturnType<typeof setTimeout> | undefined;
  let moduleLoad: Promise<void>;
  try {
    moduleLoad = context.audioWorklet!.addModule(moduleURL);
  } catch (error) {
    URL.revokeObjectURL(moduleURL);
    throw error;
  }
  // addModule is allowed to remain pending indefinitely in some browser
  // automation and partially supported runtimes. Bound the shared promise so
  // canonical capture can fall back and a later gesture can retry this context.
  const load = Promise.race([
    moduleLoad.then(() => processorName),
    new Promise<string>((_resolve, reject) => {
      timeout = setTimeout(() => reject(new Error("AudioWorklet module load timed out")), WORKLET_LOAD_TIMEOUT_MS);
    }),
  ]).finally(() => {
    if (timeout) clearTimeout(timeout);
    URL.revokeObjectURL(moduleURL);
  });
  workletLoads.set(context, load);
  void load.then(
    (name) => workletLoads.set(context, name),
    () => workletLoads.delete(context),
  );
  return load;
}

/**
 * Start loading the preferred capture module without creating a capture graph.
 * Hosts call this from an explicit voice gesture so module startup can overlap
 * microphone permission/device setup. The promise is shared with
 * createCanonicalPcmCapture(), which uses the module once registered.
 */
export function preloadCanonicalPcmCapture(context: AudioContext): Promise<void> {
  if (!context.audioWorklet || typeof AudioWorkletNode === "undefined") return Promise.resolve();
  return loadWorklet(context).then(() => undefined);
}

/**
 * Preferred capture path. It isolates audio callbacks from the UI thread on
 * modern browsers, then callers can use createScriptProcessorPcmCapture as a
 * tested compatibility fallback when AudioWorklet is unavailable or blocked.
 */
export async function createAudioWorkletPcmCapture(
  context: AudioContext,
  stream: MediaStream,
  onFrame: (samples: Float32Array, sampleRate: number) => void,
  wireRate?: number,
): Promise<PcmCapture> {
  if (!context.audioWorklet || typeof AudioWorkletNode === "undefined") {
    throw new Error("AudioWorklet capture is unavailable");
  }
  return connectAudioWorkletCapture(context, stream, onFrame, await loadWorklet(context), wireRate);
}

function connectAudioWorkletCapture(
  context: AudioContext,
  stream: MediaStream,
  onFrame: (samples: Float32Array, sampleRate: number) => void,
  processorName: string,
  wireRate?: number,
): PcmCapture {
  const node = new AudioWorkletNode(context, processorName);
  const disconnect = connectCaptureGraph(context, stream, node, wireRate);
  let stopped = false;
  node.port.onmessage = (event: MessageEvent<Float32Array>) => {
    const samples = event.data;
    // The worklet transfers an owned copy of each frame, so the main thread
    // can forward its buffer directly. Copying again here adds one allocation
    // and memory pass for every audio callback without protecting a reused
    // AudioBuffer (the ScriptProcessor fallback still snapshots its input).
    if (!stopped && samples instanceof Float32Array) onFrame(samples, context.sampleRate);
  };
  return {
    stop() {
      if (stopped) return;
      stopped = true;
      node.port.onmessage = null;
      disconnect();
    },
  };
}

export async function createCanonicalPcmCapture(
  context: AudioContext,
  stream: MediaStream,
  onFrame: (samples: Float32Array, sampleRate: number) => void,
  wireRate?: number,
): Promise<PcmCapture> {
  // Probe actual delivery even under automation. The concurrent fallback below
  // handles drivers that expose a worklet without scheduling fake media.
  if (!context.audioWorklet || typeof AudioWorkletNode === "undefined") {
    return createScriptProcessorPcmCapture(context, stream, onFrame, wireRate);
  }
  const processorName = workletLoads.get(context);
  if (typeof processorName !== "string") {
    // The stream is live. A later worklet could deliver before the first
    // buffered script callback and discard its opening samples. Keep this
    // turn on one graph and finish registration for subsequent turns.
    let capture: PcmCapture;
    try {
      capture = createScriptProcessorPcmCapture(context, stream, onFrame, wireRate);
    } catch {
      // Worklet-only browsers must wait for registration.
      return createAudioWorkletPcmCapture(context, stream, onFrame, wireRate);
    }
    void preloadCanonicalPcmCapture(context).catch(() => {
      // A future gesture can retry registration.
    });
    return capture;
  }

  let workletCapture: PcmCapture;
  let stopped = false;
  let selectedCapture: "worklet" | "script" | null = null;
  let scriptCapture: PcmCapture | undefined;
  let fallbackTimer: ReturnType<typeof setTimeout> | undefined;
  const clearFallbackTimer = () => {
    if (!fallbackTimer) return;
    clearTimeout(fallbackTimer);
    fallbackTimer = undefined;
  };

  try {
    workletCapture = connectAudioWorkletCapture(context, stream, (samples, sampleRate) => {
      if (stopped || selectedCapture === "script") return;
      if (selectedCapture === null) {
        selectedCapture = "worklet";
        clearFallbackTimer();
        scriptCapture?.stop();
        scriptCapture = undefined;
      }
      onFrame(samples, sampleRate);
    }, processorName, wireRate);
  } catch {
    return createScriptProcessorPcmCapture(context, stream, onFrame, wireRate);
  }

  const startScriptCapture = () => createScriptProcessorPcmCapture(context, stream, (samples, sampleRate) => {
    if (stopped || selectedCapture === "worklet") return;
    if (selectedCapture === null) {
      selectedCapture = "script";
      clearFallbackTimer();
      workletCapture.stop();
    }
    onFrame(samples, sampleRate);
  }, wireRate);

  // ScriptProcessor's first callback contains the samples accumulated since
  // its graph started. Keep that bounded compatibility path running while the
  // Worklet proves it can deliver; otherwise a stalled Worklet would lose the
  // opening audio before fallback starts. The first path to deliver owns the
  // whole turn, and stopping the other path fences queued duplicate frames.
  try {
    scriptCapture = startScriptCapture();
  } catch {
    // Some worklet-capable browsers may not support the compatibility node.
    // Keep the preferred graph alive and let its own first frame select it.
  }

  // If neither graph has delivered yet, select the already-running fallback
  // at the existing bound. It can deliver the samples accumulated from graph
  // startup; no late Worklet callback is allowed to replace it.
  fallbackTimer = setTimeout(() => {
    fallbackTimer = undefined;
    if (stopped || selectedCapture !== null) return;
    if (scriptCapture) {
      selectedCapture = "script";
      workletCapture.stop();
      return;
    }
    // If the initial compatibility graph failed to connect, retry it once at
    // the fallback boundary while retaining the working Worklet when possible.
    try {
      scriptCapture = startScriptCapture();
    } catch {
      // The Worklet remains the only viable capture graph.
    }
  }, WORKLET_FIRST_FRAME_BUDGET_MS);

  return {
    stop() {
      if (stopped) return;
      stopped = true;
      clearFallbackTimer();
      workletCapture.stop();
      scriptCapture?.stop();
      scriptCapture = undefined;
    },
  };
}
