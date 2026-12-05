import { describe, expect, it, vi } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";
import { HostedSpeechFeature, HostedSpeechService } from "@vrooli/proto-types/audio-tools/v1/hosted/hosted_pb";
import { transport } from "../api/client";
import { cancelHostedSpeech, getHostedSpeechOptions, HostedBatchPendingError, normalizeHostedSpeechError } from "./hostedSpeech";

const { createClient, getOptions, cancelBatch } = vi.hoisted(() => ({
  createClient: vi.fn(), getOptions: vi.fn(), cancelBatch: vi.fn(),
}));
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: createClient.mockReturnValue({ getOptions, cancelBatch }),
}));

describe("hosted speech service", () => {
  it("uses the owner-declared options on the same-origin Connect transport", async () => {
    const { signal } = new AbortController();
    const data = { transcriptionAvailable: true, presetVoiceIds: ["voice.neutral.default"] };
    getOptions.mockResolvedValue(data);
    await expect(getHostedSpeechOptions(signal)).resolves.toEqual({ ok: true, data });
    const hostedClients = createClient.mock.calls.filter(([schema]) => schema === HostedSpeechService);
    expect(hostedClients).toEqual([[HostedSpeechService, transport]]);
    expect(getOptions).toHaveBeenCalledExactlyOnceWith({}, { signal });
  });

  it("cancels only the specified typed feature and operation", async () => {
    const { signal } = new AbortController();
    const operationId = "00000000-0000-4000-8000-000000047505";
    cancelBatch.mockResolvedValue({});
    await expect(cancelHostedSpeech(HostedSpeechFeature.TRANSCRIPTION, operationId, signal)).resolves.toEqual({
      ok: true, data: undefined,
    });
    expect(cancelBatch).toHaveBeenCalledExactlyOnceWith({ operationId, feature: HostedSpeechFeature.TRANSCRIPTION }, { signal });
  });

  it("recognizes pending only for unavailable with exact owner metadata on a hosted operation", () => {
    const pending = { "X-Vrooli-Batch-State": "pending" };
    const error = new ConnectError("accepted", Code.Unavailable, pending);
    expect(normalizeHostedSpeechError(error, "operation")).toBeInstanceOf(HostedBatchPendingError);
    expect(normalizeHostedSpeechError(error)).not.toBeInstanceOf(HostedBatchPendingError);
    expect(normalizeHostedSpeechError(new ConnectError("unavailable", Code.Unavailable), "operation"))
      .not.toBeInstanceOf(HostedBatchPendingError);
    expect(normalizeHostedSpeechError(new ConnectError("unknown state", Code.Unavailable, { "X-Vrooli-Batch-State": "complete" }), "operation"))
      .not.toBeInstanceOf(HostedBatchPendingError);
    expect(normalizeHostedSpeechError(new ConnectError("invalid", Code.InvalidArgument, pending), "operation"))
      .not.toBeInstanceOf(HostedBatchPendingError);
  });
});
