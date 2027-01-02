import { describe, it, expect, vi, beforeEach } from "vitest";

import { AudioFormat, ProviderTier } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";
import {
  Capability,
  SuiteOverall_Status,
} from "@vrooli/proto-types/audio-tools/v1/diagnostics/diagnostics_pb";
import { SummarizeLevel } from "@vrooli/proto-types/audio-tools/v1/summarize/summarize_pb";

const summarizeRpc = vi.fn();
const runSuiteRpc = vi.fn();
const getLastRunRpc = vi.fn();
const transcribeRpc = vi.fn();

vi.mock("@connectrpc/connect", () => ({
  createClient: (_schema: unknown, transport: unknown) => ({
    summarize: (req: unknown, opts: unknown) => summarizeRpc(req, opts),
    runSuite: (req: unknown) => runSuiteRpc(req),
    getLastRun: (req: unknown) => getLastRunRpc(req),
    transcribe: (req: unknown, opts: unknown) => transcribeRpc(req, opts, transport),
  }),
}));

import { summarize, runSuite, getLastSuiteRun, transcribe } from "./diagnostics";
import { mediaTransport } from "../api/client";

beforeEach(() => {
  vi.clearAllMocks();
});

describe("summarize", () => {
  it("maps the requested level and decodes the response with a provider trace", async () => {
    summarizeRpc.mockResolvedValue({
      text: "short",
      promptTokens: 100,
      outputTokens: 20,
      providerTier: ProviderTier.VROOLI,
      providerId: "vrooli",
      modelId: "m1",
      latencyMs: 55,
    });
    const r = await summarize("long text", "heavy");
    const req = summarizeRpc.mock.calls[0]![0];
    expect(req.level).toBe(SummarizeLevel.HEAVY);
    expect(req.timeoutSeconds).toBe(30);
    expect(r.ok).toBe(true);
    if (r.ok) {
      expect(r.data.text).toBe("short");
      expect(r.data.trace.providerTier).toBe("vrooli");
      expect(r.data.promptTokens).toBe(100);
    }
  });

  it("defaults to the moderate level", async () => {
    summarizeRpc.mockResolvedValue({
      text: "",
      promptTokens: 0,
      outputTokens: 0,
      providerTier: ProviderTier.LOCAL,
      providerId: "",
      modelId: "",
      latencyMs: 0,
    });
    await summarize("x");
    expect(summarizeRpc.mock.calls[0]![0].level).toBe(SummarizeLevel.MODERATE);
  });

  it("maps the light level and an unknown provider tier to an empty label", async () => {
    summarizeRpc.mockResolvedValue({
      text: "",
      promptTokens: 0,
      outputTokens: 0,
      providerTier: ProviderTier.UNSPECIFIED,
      providerId: "",
      modelId: "",
      latencyMs: 0,
    });
    const r = await summarize("x", "light");
    expect(summarizeRpc.mock.calls[0]![0].level).toBe(SummarizeLevel.LIGHT);
    if (r.ok) expect(r.data.trace.providerTier).toBe("");
  });

  it("returns a failure envelope on a connect error", async () => {
    summarizeRpc.mockRejectedValue({ code: "unimplemented", message: "no summarize" });
    const r = await summarize("x");
    expect(r.ok).toBe(false);
    if (!r.ok) {
      expect(r.error.code).toBe("unimplemented");
      expect(r.error.status).toBe(501);
    }
  });
});

const protoStep = {
  capability: Capability.STT,
  ok: true,
  errorCode: "",
  errorMessage: "",
  startedAtUnixMs: 1_000n,
  finishedAtUnixMs: 1_200n,
  providerTier: ProviderTier.LOCAL,
  providerId: "whisper",
  modelId: "v3",
  latencyMs: 200,
  details: { foo: "bar" },
};

describe("runSuite", () => {
  it("encodes the requested capabilities and shapes the run", async () => {
    runSuiteRpc.mockResolvedValue({
      run: {
        runId: "r1",
        startedAtUnixMs: 1_000n,
        finishedAtUnixMs: 2_000n,
        steps: [
          protoStep,
          { ...protoStep, capability: Capability.TTS },
          { ...protoStep, capability: Capability.SUMMARIZE },
          { ...protoStep, capability: Capability.TRANSCODE },
          { ...protoStep, capability: Capability.UNSPECIFIED },
        ],
        overall: {
          status: SuiteOverall_Status.PARTIAL,
          passCount: 3,
          failCount: 1,
          totalCount: 4,
        },
      },
    });
    const r = await runSuite(["stt", "tts", "summarize", "transcode"]);
    const req = runSuiteRpc.mock.calls[0]![0];
    expect(req.capabilities).toEqual([
      Capability.STT,
      Capability.TTS,
      Capability.SUMMARIZE,
      Capability.TRANSCODE,
    ]);
    expect(r.ok).toBe(true);
    if (r.ok) {
      expect(r.data.runId).toBe("r1");
      expect(r.data.overall).toBe("partial");
      expect(r.data.passCount).toBe(3);
      expect(r.data.steps.map((s) => s.capability)).toEqual([
        "stt",
        "tts",
        "summarize",
        "transcode",
        "unknown",
      ]);
      expect(r.data.steps[0]!.providerTier).toBe("local");
      expect(r.data.steps[0]!.details).toEqual({ foo: "bar" });
      expect(r.data.startedAtUnixMs).toBe(1_000);
    }
  });

  it("maps every overall status value", async () => {
    const statuses: Array<[SuiteOverall_Status, string]> = [
      [SuiteOverall_Status.NEVER, "never"],
      [SuiteOverall_Status.PASS, "pass"],
      [SuiteOverall_Status.PARTIAL, "partial"],
      [SuiteOverall_Status.FAIL, "fail"],
      [SuiteOverall_Status.UNSPECIFIED, "unknown"],
    ];
    for (const [status, label] of statuses) {
      runSuiteRpc.mockResolvedValue({
        run: {
          runId: "r",
          startedAtUnixMs: 0n,
          finishedAtUnixMs: 0n,
          steps: [],
          overall: { status, passCount: 0, failCount: 0, totalCount: 0 },
        },
      });
      const r = await runSuite();
      if (r.ok) expect(r.data.overall).toBe(label);
    }
  });

  it("returns a 'never' empty run when the response omits the run", async () => {
    runSuiteRpc.mockResolvedValue({});
    const r = await runSuite();
    expect(r.ok).toBe(true);
    if (r.ok) {
      expect(r.data.overall).toBe("never");
      expect(r.data.steps).toEqual([]);
      expect(r.data.runId).toBe("");
    }
  });

  it("defaults overall counts when the overall block is missing", async () => {
    runSuiteRpc.mockResolvedValue({
      run: { runId: "r", startedAtUnixMs: 0n, finishedAtUnixMs: 0n, steps: [] },
    });
    const r = await runSuite();
    if (r.ok) {
      expect(r.data.overall).toBe("unknown");
      expect(r.data.passCount).toBe(0);
    }
  });

  it("maps connect errors", async () => {
    runSuiteRpc.mockRejectedValue(new Error("suite blew up"));
    const r = await runSuite(["stt"]);
    expect(r.ok).toBe(false);
  });

  it("parses the STT quality-smoke details into typed state", async () => {
    const fixtures = JSON.stringify([
      { fixture_id: "no_speech_silence", expected_kind: "no_speech", status: "pass", transcript_filtered: true, filter_reason: "hallucination", hallucination_detected: false, preview: "" },
      { fixture_id: "clean_speech", expected_kind: "speech", status: "pass", wer: 0, wer_threshold: 0.34, transcript_filtered: false, preview: "the quick brown fox jumps" },
    ]);
    runSuiteRpc.mockResolvedValue({
      run: {
        runId: "rq", startedAtUnixMs: 0n, finishedAtUnixMs: 0n,
        steps: [{ ...protoStep, details: { quality_assessed: "true", quality_status: "pass", quality_hallucination_detected: "false", quality_fixtures: fixtures } }],
        overall: { status: SuiteOverall_Status.PASS, passCount: 1, failCount: 0, totalCount: 1 },
      },
    });
    const r = await runSuite(["stt"]);
    expect(r.ok).toBe(true);
    if (r.ok) {
      const q = r.data.steps[0]!.quality;
      expect(q).toBeDefined();
      expect(q!.status).toBe("pass");
      expect(q!.fixtures).toHaveLength(2);
      expect(q!.fixtures[0]!.fixtureId).toBe("no_speech_silence");
      expect(q!.fixtures[0]!.filtered).toBe(true);
      expect(q!.fixtures[1]!.wer).toBe(0);
      expect(q!.fixtures[1]!.werThreshold).toBe(0.34);
    }
  });

  it("leaves quality undefined when the STT step did not assess quality", async () => {
    runSuiteRpc.mockResolvedValue({
      run: {
        runId: "rn", startedAtUnixMs: 0n, finishedAtUnixMs: 0n,
        steps: [{ ...protoStep, details: { quality_assessed: "false" } }],
        overall: { status: SuiteOverall_Status.PASS, passCount: 1, failCount: 0, totalCount: 1 },
      },
    });
    const r = await runSuite(["stt"]);
    if (r.ok) expect(r.data.steps[0]!.quality).toBeUndefined();
  });
});

describe("getLastSuiteRun", () => {
  it("shapes the last run", async () => {
    getLastRunRpc.mockResolvedValue({
      run: {
        runId: "last",
        startedAtUnixMs: 10n,
        finishedAtUnixMs: 20n,
        steps: [],
        overall: { status: SuiteOverall_Status.PASS, passCount: 1, failCount: 0, totalCount: 1 },
      },
    });
    const r = await getLastSuiteRun();
    if (r.ok) {
      expect(r.data.runId).toBe("last");
      expect(r.data.overall).toBe("pass");
    }
  });

  it("returns the empty run when there has never been one", async () => {
    getLastRunRpc.mockResolvedValue({});
    const r = await getLastSuiteRun();
    if (r.ok) expect(r.data.overall).toBe("never");
  });

  it("maps connect errors", async () => {
    getLastRunRpc.mockRejectedValue(new Error("x"));
    const r = await getLastSuiteRun();
    expect(r.ok).toBe(false);
  });
});

describe("transcribe", () => {
  function file(): File {
    const input = new File([new Uint8Array([1, 2, 3])], "clip.wav", { type: "audio/wav" });
    Object.defineProperty(input, "arrayBuffer", { value: () => Promise.resolve(new Uint8Array([1, 2, 3]).buffer) });
    return input;
  }

  it("sends the file bytes through Connect and maps the provider trace", async () => {
    transcribeRpc.mockResolvedValue({
      text: "hello",
      providerTier: ProviderTier.BYOK,
      providerId: "openai",
      modelId: "whisper-1",
      latencyMs: 99,
      policyDetails: { speaker_diarization: "available", recording_speaker_attribution: "partial" },
    });
    const r = await transcribe(file());
    expect(transcribeRpc).toHaveBeenCalledWith({ audio: new Uint8Array([1, 2, 3]), format: AudioFormat.WAV, denoiseEnabled: false }, { signal: expect.any(AbortSignal) }, mediaTransport);
    expect(r.ok).toBe(true);
    if (r.ok) {
      expect(r.data.text).toBe("hello");
      expect(r.data.trace).toEqual({
        providerTier: "byok",
        providerId: "openai",
        modelId: "whisper-1",
        latencyMs: 99,
      });
      expect(r.data.speakerAttributionAvailable).toBe(true);
      expect(r.data.speakerAttributionPartial).toBe(true);
      expect(r.data.speakerAttributionUnavailable).toBe(false);
    }
  });

  it("uses the same binary transport and exact source bytes for the explicit hosted operation", async () => {
    transcribeRpc.mockResolvedValue({ text: "hosted transcript", providerTier: ProviderTier.VROOLI });
    const source = file();
    const operation = "00000000-0000-4000-8000-000000047505";
    await transcribe(source, new AbortController().signal, operation);
    expect(transcribeRpc).toHaveBeenCalledExactlyOnceWith(
      { audio: new Uint8Array([1, 2, 3]), format: AudioFormat.WAV, denoiseEnabled: false },
      { signal: expect.any(AbortSignal), headers: { "X-Audio-Processing-Destination": "vrooli", "X-Audio-Operation-ID": operation } },
      mediaTransport,
    );
  });

  it("does not submit a file if cancellation arrives while its bytes are being read", async () => {
    const controller = new AbortController();
    const input = new File(["audio"], "clip.wav", { type: "audio/wav" });
    let resolveFile!: (bytes: ArrayBuffer) => void;
    Object.defineProperty(input, "arrayBuffer", {
      value: () => new Promise((resolve) => { resolveFile = resolve; }),
    });
    const pending = transcribe(input, controller.signal);
    controller.abort();
    resolveFile(new Uint8Array([1, 2, 3]).buffer);
    expect((await pending).ok).toBe(false);
    expect(transcribeRpc).not.toHaveBeenCalled();
  });

  it("defaults missing JSON fields", async () => {
    transcribeRpc.mockResolvedValue({ text: "", providerTier: ProviderTier.UNSPECIFIED, providerId: "", modelId: "", latencyMs: 0 });
    const r = await transcribe(file());
    if (r.ok) {
      expect(r.data.text).toBe("");
      expect(r.data.trace.latencyMs).toBe(0);
    }
  });

  it("normalizes Connect errors", async () => {
    transcribeRpc.mockRejectedValue(new Error("stt down"));
    const r = await transcribe(file());
    expect(r.ok).toBe(false);
    if (!r.ok) {
      expect(r.error.message).toContain("stt down");
    }
  });
});
