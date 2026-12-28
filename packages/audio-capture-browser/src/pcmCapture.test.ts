import { afterEach, describe, expect, it, vi } from "vitest";
import { createAudioWorkletPcmCapture, createCanonicalPcmCapture, preloadCanonicalPcmCapture } from "./pcmCapture";

describe("canonical PCM capture", () => {
  afterEach(() => {
    Object.defineProperty(navigator, "webdriver", { configurable: true, value: undefined });
    vi.unstubAllGlobals();
  });

  it.each([48_000, 44_100, 16_000])("limits bandwidth before dictation downsampling at %i Hz", async sampleRate => {
    const node = () => ({ connect: vi.fn(), disconnect: vi.fn() });
    const source = node();
    const processor = node();
    const createBiquadFilter = vi.fn(() => ({ ...node(), frequency: { value: 0 }, Q: { value: 0 }, type: "" }));
    const context = {
      sampleRate, createBiquadFilter,
      createMediaStreamSource: () => source,
      createScriptProcessor: () => processor,
      createGain: () => ({ ...node(), gain: { value: 1 } }),
    } as unknown as AudioContext;
    const capture = await createCanonicalPcmCapture(context, {} as MediaStream, vi.fn(), 16_000);
    const filters = createBiquadFilter.mock.results.map(result => result.value);
    expect(filters).toHaveLength(sampleRate > 16_000 ? 6 : 0);
    let previous = source;
    for (const filter of filters) {
      expect(previous.connect).toHaveBeenCalledWith(filter);
      expect(filter.type).toBe("lowpass");
      expect(filter.frequency.value).toBe(8000);
      previous = filter;
    }
    expect(previous.connect).toHaveBeenCalledWith(processor);
    if (filters.length) {
      // Cascade gain at the Butterworth cutoff is -3.01 dB.
      expect(filters.reduce((db, f) => db + f.Q.value, 0)).toBeCloseTo(-3.0103, 3);
    }
    capture.stop();
    for (const filter of filters) expect(filter.disconnect).toHaveBeenCalledOnce();
  });

  it.each([
    { browser: "WebDriver missing AudioWorkletNode", webdriver: true, hasWorklet: true },
    { browser: "a browser without a worklet", webdriver: false, hasWorklet: false },
  ])("runs and releases the compatibility graph for $browser", async ({ webdriver, hasWorklet }) => {
    Object.defineProperty(navigator, "webdriver", { configurable: true, value: webdriver });
    vi.stubGlobal("AudioWorkletNode", hasWorklet ? undefined : class {});
    const source = { connect: vi.fn(), disconnect: vi.fn() };
    const processor = { connect: vi.fn(), disconnect: vi.fn(), onaudioprocess: null as ((event: AudioProcessingEvent) => void) | null };
    const gain = { gain: { value: 1 }, connect: vi.fn(), disconnect: vi.fn() };
    const addModule = vi.fn(async () => {});
    const context = {
      sampleRate: 48_000,
      audioWorklet: hasWorklet ? { addModule } : undefined,
      createMediaStreamSource: vi.fn(() => source),
      createScriptProcessor: vi.fn(() => processor),
      createGain: vi.fn(() => gain),
      destination: {},
    } as unknown as AudioContext;

    const stream = {} as MediaStream;
    const onFrame = vi.fn();
    const capture = await createCanonicalPcmCapture(context, stream, onFrame);

    expect(context.createMediaStreamSource).toHaveBeenCalledWith(stream);
    expect(context.createScriptProcessor).toHaveBeenCalledWith(1024, 1, 1);
    expect(addModule).not.toHaveBeenCalled();
    expect(source.connect).toHaveBeenCalledWith(processor);
    expect(processor.connect).toHaveBeenCalledWith(gain);
    expect(gain.connect).toHaveBeenCalledWith(context.destination);
    expect(gain.gain.value).toBe(0);
    const process = processor.onaudioprocess;
    expect(process).toBeTypeOf("function");
    const input = Float32Array.of(0.25, -0.5, 0.125);
    const event = { inputBuffer: { getChannelData: () => input } } as unknown as AudioProcessingEvent;
    process?.(event);
    input[0] = 0.5;
    process?.(event);
    expect(onFrame.mock.calls).toEqual([
      [Float32Array.of(0.25, -0.5, 0.125), 48_000],
      [Float32Array.of(0.5, -0.5, 0.125), 48_000],
    ]);

    source.disconnect.mockImplementation(() => { throw new Error("already disconnected"); });
    capture.stop();
    capture.stop();
    expect(processor.onaudioprocess).toBeNull();
    expect(source.disconnect).toHaveBeenCalledOnce();
    expect(processor.disconnect).toHaveBeenCalledOnce();
    expect(gain.disconnect).toHaveBeenCalledOnce();
    process?.(event);
    expect(onFrame).toHaveBeenCalledTimes(2);
  });

  it("preloads the worklet module for a real voice gesture", async () => {
    const addModule = vi.fn(async () => {});
    const context = { audioWorklet: { addModule } } as unknown as AudioContext;
    vi.stubGlobal("AudioWorkletNode", class {});
    vi.stubGlobal("URL", {
      createObjectURL: vi.fn(() => "blob:test-vrooli-pcm-capture"),
      revokeObjectURL: vi.fn(),
    });

    await preloadCanonicalPcmCapture(context);

    expect(addModule).toHaveBeenCalledOnce();
    vi.unstubAllGlobals();
  });

  it("falls back when worklet loading stalls under WebDriver and retries the context later", async () => {
    Object.defineProperty(navigator, "webdriver", { configurable: true, value: true });
    vi.useFakeTimers();
    const addModule = vi.fn<() => Promise<void>>();
    let resolveLateLoad!: () => void;
    addModule.mockReturnValueOnce(new Promise<void>((resolve) => { resolveLateLoad = resolve; })).mockResolvedValueOnce();
    const context = {
      sampleRate: 48_000,
      audioWorklet: { addModule },
      createMediaStreamSource: vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn() })),
      createScriptProcessor: vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn(), onaudioprocess: null })),
      createGain: vi.fn(() => ({ gain: { value: 0 }, connect: vi.fn(), disconnect: vi.fn() })),
      destination: {},
    } as unknown as AudioContext;
    const revokeObjectURL = vi.fn();
    const processorNames: string[] = [];
    const moduleSources: Promise<string>[] = [];
    vi.stubGlobal("AudioWorkletNode", class {
      port = { onmessage: null as ((event: MessageEvent<Float32Array>) => void) | null };
      connect = vi.fn();
      disconnect = vi.fn();
      constructor(_context: AudioContext, name: string) {
        processorNames.push(name);
      }
    });
    vi.stubGlobal("URL", {
      createObjectURL: vi.fn((blob: Blob) => {
        moduleSources.push(Promise.resolve((blob as unknown as { source: string }).source));
        return `blob:test-vrooli-pcm-capture-${moduleSources.length}`;
      }),
      revokeObjectURL,
    });
    vi.stubGlobal("Blob", class {
      readonly source: string;
      constructor(parts: BlobPart[]) {
        this.source = String(parts[0]);
      }
    });

    try {
      const onFrame = vi.fn();
      const first = createCanonicalPcmCapture(context, {} as MediaStream, onFrame);
      expect(navigator.webdriver).toBe(true);
      expect(addModule).toHaveBeenCalledOnce();
      // A live 48 kHz source delivers its first 1024 samples in ~21 ms.
      const opening = new Float32Array(1024);
      opening[0] = 0.75;
      const processor = vi.mocked(context.createScriptProcessor).mock.results[0]?.value;
      await vi.advanceTimersByTimeAsync(22);
      processor?.onaudioprocess?.({ inputBuffer: { getChannelData: () => opening } });
      expect(onFrame.mock.calls).toEqual([[opening, 48_000]]);
      const fallback = await first;
      expect(context.createScriptProcessor).toHaveBeenCalledOnce();
      expect(processorNames).toEqual([]);
      expect(revokeObjectURL).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(978);
      expect(revokeObjectURL).toHaveBeenCalledOnce();
      fallback.stop();

      // A timed-out addModule cannot be canceled. Resolve it after fallback to
      // model a slow browser registering its processor while a later gesture
      // retries the same AudioContext.
      resolveLateLoad();
      await Promise.resolve();
      await preloadCanonicalPcmCapture(context);
      const retry = await createCanonicalPcmCapture(context, {} as MediaStream, vi.fn());
      expect(addModule).toHaveBeenCalledTimes(2);
      const sources = await Promise.all(moduleSources);
      const registeredNames = sources.map((source) => source.match(/registerProcessor\("([^"]+)"/)?.[1]);
      expect(registeredNames[0]).toBeTruthy();
      expect(registeredNames[1]).toBeTruthy();
      expect(registeredNames[1]).not.toBe(registeredNames[0]);
      expect(processorNames).toEqual([registeredNames[1]]);
      retry.stop();
    } finally {
      vi.useRealTimers();
      vi.unstubAllGlobals();
    }
  });

  it("keeps a working worklet and discards queued worklet frames before fallback capture", async () => {
    vi.useFakeTimers();
    const portMessage = (): MessageEvent<Float32Array> => ({ data: Float32Array.of(0.25) }) as MessageEvent<Float32Array>;
    class FakeAudioWorkletNode {
      port = { onmessage: null as ((event: MessageEvent<Float32Array>) => void) | null };
      connect = vi.fn();
      disconnect = vi.fn();
      constructor() { worklets.push(this); }
    }
    const worklets: FakeAudioWorkletNode[] = [];
    const fallback = { connect: vi.fn(), disconnect: vi.fn(), onaudioprocess: null as ((event: AudioProcessingEvent) => void) | null };
    const context = {
      sampleRate: 48_000,
      audioWorklet: { addModule: vi.fn(async () => {}) },
      createMediaStreamSource: vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn() })),
      createScriptProcessor: vi.fn(() => fallback),
      createGain: vi.fn(() => ({ gain: { value: 0 }, connect: vi.fn(), disconnect: vi.fn() })),
      destination: {},
    } as unknown as AudioContext;
    vi.stubGlobal("AudioWorkletNode", FakeAudioWorkletNode);
    vi.stubGlobal("URL", {
      createObjectURL: vi.fn(() => "blob:test-vrooli-pcm-capture"),
      revokeObjectURL: vi.fn(),
    });
    try {
      const onFrame = vi.fn();
      const cold = await createCanonicalPcmCapture(context, {} as MediaStream, onFrame);
      await preloadCanonicalPcmCapture(context);
      expect(worklets).toHaveLength(0);
      expect(fallback.onaudioprocess).toBeTypeOf("function");
      cold.stop();

      const working = await createCanonicalPcmCapture(context, {} as MediaStream, onFrame);
      expect(context.audioWorklet.addModule).toHaveBeenCalledOnce();
      worklets[0]?.port.onmessage?.(portMessage());
      await vi.advanceTimersByTimeAsync(80);
      expect(onFrame).toHaveBeenCalledOnce();
      expect(fallback.onaudioprocess).toBeNull();
      working.stop();

      onFrame.mockClear();
      const stalled = await createCanonicalPcmCapture(context, {} as MediaStream, onFrame);
      const queuedWorkletFrame = worklets[1]?.port.onmessage;
      expect(queuedWorkletFrame).toBeTypeOf("function");
      expect(fallback.onaudioprocess).toBeTypeOf("function");
      await vi.advanceTimersByTimeAsync(80);
      expect(worklets[1]?.port.onmessage).toBeNull();
      expect(worklets[1]?.disconnect).toHaveBeenCalledOnce();
      expect(context.createScriptProcessor).toHaveBeenCalledTimes(3);
      queuedWorkletFrame?.(portMessage());
      expect(onFrame).not.toHaveBeenCalled();
      const fallbackFrame = fallback.onaudioprocess;
      const frame = Float32Array.of(0.5, -0.25);
      const event = { inputBuffer: { getChannelData: () => frame } } as unknown as AudioProcessingEvent;
      fallbackFrame?.(event);
      expect(onFrame).toHaveBeenCalledWith(frame, 48_000);
      stalled.stop();
      fallbackFrame?.(event);
      expect(onFrame).toHaveBeenCalledOnce();
    } finally {
      vi.useRealTimers();
      vi.unstubAllGlobals();
    }
  });

  it("preserves opening PCM when ScriptProcessor produces the first frame", async () => {
    vi.useFakeTimers();
    class FakeAudioWorkletNode {
      port = { onmessage: null as ((event: MessageEvent<Float32Array>) => void) | null };
      connect = vi.fn();
      disconnect = vi.fn();
      constructor() { worklets.push(this); }
    }
    const worklets: FakeAudioWorkletNode[] = [];
    const fallback = { connect: vi.fn(), disconnect: vi.fn(), onaudioprocess: null as ((event: AudioProcessingEvent) => void) | null };
    const context = {
      sampleRate: 48_000,
      audioWorklet: { addModule: vi.fn(async () => {}) },
      createMediaStreamSource: vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn() })),
      createScriptProcessor: vi.fn(() => fallback),
      createGain: vi.fn(() => ({ gain: { value: 0 }, connect: vi.fn(), disconnect: vi.fn() })),
      destination: {},
    } as unknown as AudioContext;
    vi.stubGlobal("AudioWorkletNode", FakeAudioWorkletNode);
    vi.stubGlobal("URL", {
      createObjectURL: vi.fn(() => "blob:test-vrooli-pcm-capture"),
      revokeObjectURL: vi.fn(),
    });

    try {
      const onFrame = vi.fn();
      await preloadCanonicalPcmCapture(context);
      const capture = await createCanonicalPcmCapture(context, {} as MediaStream, onFrame);
      const queuedWorkletFrame = worklets[0]?.port.onmessage;
      expect(fallback.onaudioprocess).toBeTypeOf("function");

      const opening = Float32Array.of(0.125, 0.25, -0.125);
      const firstEvent = { inputBuffer: { getChannelData: () => opening } } as unknown as AudioProcessingEvent;
      fallback.onaudioprocess?.(firstEvent);
      expect(onFrame.mock.calls).toEqual([[opening, 48_000]]);
      expect(worklets[0]?.port.onmessage).toBeNull();
      expect(worklets[0]?.disconnect).toHaveBeenCalledOnce();

      queuedWorkletFrame?.({ data: Float32Array.of(0.9) } as MessageEvent<Float32Array>);
      const next = Float32Array.of(0.5, -0.5);
      fallback.onaudioprocess?.({ inputBuffer: { getChannelData: () => next } } as unknown as AudioProcessingEvent);
      expect(onFrame.mock.calls).toEqual([[opening, 48_000], [next, 48_000]]);

      capture.stop();
      expect(fallback.onaudioprocess).toBeNull();
    } finally {
      vi.useRealTimers();
      vi.unstubAllGlobals();
    }
  });

  it("keeps Worklet available until a retried fallback actually delivers PCM", async () => {
    vi.useFakeTimers();
    class FakeAudioWorkletNode {
      port = { onmessage: null as ((event: MessageEvent<Float32Array>) => void) | null };
      connect = vi.fn();
      disconnect = vi.fn();
      constructor() { worklets.push(this); }
    }
    const worklets: FakeAudioWorkletNode[] = [];
    const fallback = { connect: vi.fn(), disconnect: vi.fn(), onaudioprocess: null as ((event: AudioProcessingEvent) => void) | null };
    const context = {
      sampleRate: 48_000,
      audioWorklet: { addModule: vi.fn(async () => {}) },
      createMediaStreamSource: vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn() })),
      createScriptProcessor: vi.fn().mockImplementationOnce(() => { throw new Error("compatibility graph temporarily unavailable"); }).mockReturnValue(fallback),
      createGain: vi.fn(() => ({ gain: { value: 0 }, connect: vi.fn(), disconnect: vi.fn() })),
      destination: {},
    } as unknown as AudioContext;
    vi.stubGlobal("AudioWorkletNode", FakeAudioWorkletNode);
    vi.stubGlobal("URL", {
      createObjectURL: vi.fn(() => "blob:test-vrooli-pcm-capture"),
      revokeObjectURL: vi.fn(),
    });

    try {
      const onFrame = vi.fn();
      await preloadCanonicalPcmCapture(context);
      const capture = await createCanonicalPcmCapture(context, {} as MediaStream, onFrame);
      const queuedWorkletFrame = worklets[0]?.port.onmessage;
      expect(context.createScriptProcessor).toHaveBeenCalledOnce();

      await vi.advanceTimersByTimeAsync(80);
      expect(context.createScriptProcessor).toHaveBeenCalledTimes(2);
      expect(fallback.onaudioprocess).toBeTypeOf("function");

      const workletOpening = Float32Array.of(0.125, -0.25);
      queuedWorkletFrame?.({ data: workletOpening } as MessageEvent<Float32Array>);
      expect(onFrame.mock.calls).toEqual([[workletOpening, 48_000]]);
      expect(fallback.onaudioprocess).toBeNull();

      capture.stop();
    } finally {
      vi.useRealTimers();
      vi.unstubAllGlobals();
    }
  });

  it("releases the worklet URL when addModule throws synchronously", async () => {
    const addModule = vi.fn(() => { throw new Error("worklet rejected"); });
    const context = {
      sampleRate: 48_000,
      audioWorklet: { addModule },
      createMediaStreamSource: vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn() })),
      createScriptProcessor: vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn(), onaudioprocess: null })),
      createGain: vi.fn(() => ({ gain: { value: 0 }, connect: vi.fn(), disconnect: vi.fn() })),
      destination: {},
    } as unknown as AudioContext;
    const revokeObjectURL = vi.fn();
    vi.stubGlobal("AudioWorkletNode", class {});
    vi.stubGlobal("URL", {
      createObjectURL: vi.fn(() => "blob:test-vrooli-pcm-capture"),
      revokeObjectURL,
    });

    try {
      const capture = await createCanonicalPcmCapture(context, {} as MediaStream, vi.fn());
      expect(addModule).toHaveBeenCalledOnce();
      expect(revokeObjectURL).toHaveBeenCalledOnce();
      expect(context.createScriptProcessor).toHaveBeenCalledOnce();
      capture.stop();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("releases a partly connected worklet before starting the compatibility graph", async () => {
    const stuckSource = { connect: vi.fn(), disconnect: vi.fn() };
    const failedWorklet = { connect: vi.fn(), disconnect: vi.fn(), port: { onmessage: null } };
    const stuckGain = {
      gain: { value: 1 },
      connect: vi.fn(() => { throw new Error("device disappeared during graph setup"); }),
      disconnect: vi.fn(),
    };
    const source = { connect: vi.fn(), disconnect: vi.fn() };
    const fallback = { connect: vi.fn(), disconnect: vi.fn(), onaudioprocess: null };
    const gain = { gain: { value: 1 }, connect: vi.fn(), disconnect: vi.fn() };
    const createMediaStreamSource = vi.fn().mockReturnValueOnce(stuckSource).mockReturnValue(source);
    const createScriptProcessor = vi.fn(() => fallback);
    const context = {
      audioWorklet: { addModule: vi.fn(async () => {}) },
      createMediaStreamSource,
      createScriptProcessor,
      createGain: vi.fn().mockReturnValueOnce(stuckGain).mockReturnValue(gain),
      destination: {},
    } as unknown as AudioContext;
    vi.stubGlobal("AudioWorkletNode", class {
      constructor() { return failedWorklet; }
    });
    vi.stubGlobal("URL", {
      createObjectURL: vi.fn(() => "blob:test-vrooli-pcm-capture"),
      revokeObjectURL: vi.fn(),
    });

    await preloadCanonicalPcmCapture(context);
    const capture = await createCanonicalPcmCapture(context, {} as MediaStream, vi.fn());
    expect(stuckSource.disconnect).toHaveBeenCalledBefore(createScriptProcessor);
    expect(failedWorklet.disconnect).toHaveBeenCalledBefore(createScriptProcessor);
    expect(stuckGain.disconnect).toHaveBeenCalledBefore(createScriptProcessor);
    expect(failedWorklet.port.onmessage).toBeNull();
    expect(source.connect).toHaveBeenCalledWith(fallback);
    capture.stop();
  });

  it("starts the compatibility graph if a worklet module URL cannot be created", async () => {
    const addModule = vi.fn();
    const context = {
      audioWorklet: { addModule },
      createMediaStreamSource: vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn() })),
      createScriptProcessor: vi.fn(() => ({ connect: vi.fn(), disconnect: vi.fn(), onaudioprocess: null })),
      createGain: vi.fn(() => ({ gain: { value: 0 }, connect: vi.fn(), disconnect: vi.fn() })),
      destination: {},
    } as unknown as AudioContext;
    vi.stubGlobal("AudioWorkletNode", class {});
    vi.stubGlobal("URL", {
      createObjectURL: vi.fn(() => { throw new Error("blob unavailable"); }),
    });

    try {
      const capture = await createCanonicalPcmCapture(context, {} as MediaStream, vi.fn());
      expect(addModule).not.toHaveBeenCalled();
      expect(context.createScriptProcessor).toHaveBeenCalledOnce();
      capture.stop();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("forwards the transferred worklet frame without copying it again", async () => {
    let workletNode: { port: { onmessage: ((event: MessageEvent<Float32Array>) => void) | null }; connect: ReturnType<typeof vi.fn>; disconnect: ReturnType<typeof vi.fn> } | undefined;
    class FakeAudioWorkletNode {
      port = { onmessage: null as ((event: MessageEvent<Float32Array>) => void) | null };
      connect = vi.fn();
      disconnect = vi.fn();

      constructor() {
        workletNode = this;
      }
    }
    const source = { connect: vi.fn(), disconnect: vi.fn() };
    const gain = { gain: { value: 1 }, connect: vi.fn(), disconnect: vi.fn() };
    const context = {
      sampleRate: 48_000,
      audioWorklet: { addModule: vi.fn(async () => {}) },
      createMediaStreamSource: vi.fn(() => source),
      createGain: vi.fn(() => gain),
      destination: {},
    } as unknown as AudioContext;
    const onFrame = vi.fn();
    vi.stubGlobal("AudioWorkletNode", FakeAudioWorkletNode);
    vi.stubGlobal("URL", {
      createObjectURL: vi.fn(() => "blob:test-vrooli-pcm-capture"),
      revokeObjectURL: vi.fn(),
    });

    try {
      const capture = await createAudioWorkletPcmCapture(context, {} as MediaStream, onFrame);
      const transferred = Float32Array.of(0.25, -0.5);
      workletNode?.port.onmessage?.({ data: transferred } as MessageEvent<Float32Array>);

      expect(onFrame).toHaveBeenCalledOnce();
      expect(onFrame).toHaveBeenCalledWith(transferred, 48_000);
      expect(onFrame.mock.calls[0]?.[0]).toBe(transferred);
      source.disconnect.mockImplementation(() => { throw new Error("already disconnected"); });
      capture.stop();
      capture.stop();
      expect(workletNode?.port.onmessage).toBeNull();
      expect(source.disconnect).toHaveBeenCalledOnce();
      expect(workletNode?.disconnect).toHaveBeenCalledOnce();
      expect(gain.disconnect).toHaveBeenCalledOnce();
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
