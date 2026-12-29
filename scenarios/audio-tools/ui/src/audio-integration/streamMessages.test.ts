import { describe, expect, it, vi } from "vitest";
import { create, fromBinary, toBinary } from "@bufbuild/protobuf";
import { TranscribeStreamEventSchema } from "@vrooli/proto-types/audio-tools/v1/stt/stt_pb";
import { dispatchStreamEvent, dispatchStreamMessage, voiceProtobufEvent, type StreamMessageHandlers } from "@vrooli/audio-capture-browser";

function handlers() {
  return {
    onStatus: vi.fn(),
    onPartial: vi.fn(),
    onSegmentFinal: vi.fn(),
    onSegmentAccepted: vi.fn(),
    onSegmentRejected: vi.fn(),
    onSpeakerStatus: vi.fn(),
    onVadState: vi.fn(),
    onFinal: vi.fn(),
    onError: vi.fn(),
  } satisfies StreamMessageHandlers;
}

describe("dispatchStreamMessage", () => {
  it.each([false, true])("dispatches protobuf partials with segment-local scope %s", (segmentLocal) => {
    const target = handlers();
    const event = create(TranscribeStreamEventSchema, {
      event: { case: "partial", value: { text: "hello again", segmentLocal } },
    });
    const decoded = fromBinary(TranscribeStreamEventSchema, toBinary(TranscribeStreamEventSchema, event));
    const message = voiceProtobufEvent(decoded);
    expect(message).not.toBeNull();
    dispatchStreamEvent(message!, target, new Set());
    if (segmentLocal) expect(target.onPartial).toHaveBeenCalledExactlyOnceWith("hello again", true);
    else expect(target.onPartial).toHaveBeenCalledExactlyOnceWith("hello again");
  });

  it("[REQ:ATD-P0-004] forwards processed acknowledgements as durable bigint cursors", () => {
    const target = handlers();
    dispatchStreamMessage(JSON.stringify({ type: "status", code: "processed_acknowledgement", processedSequence: 4 }), target, new Set());
    expect(target.onStatus).toHaveBeenCalledWith("processed_acknowledgement", "", 4n);
  });

  it("forwards provider-cell identity only when the server supplies it", () => {
    const target = handlers();
    dispatchStreamMessage(
      JSON.stringify({ type: "status", code: "ready", providerId: "kyutai", modelId: "kyutai/stt-1b-en_fr" }),
      target,
      new Set(),
    );
    expect(target.onStatus).toHaveBeenCalledWith(
      "ready",
      "",
      undefined,
      { providerId: "kyutai", modelId: "kyutai/stt-1b-en_fr" },
    );
  });

  it("forwards explicit native speaker policy on durable segments", () => {
    const target = handlers();
    dispatchStreamMessage(
      JSON.stringify({ type: "segment-final", text: "degraded text", segmentIndex: 1, speakerPolicy: "degraded" }),
      target,
      new Set(),
    );
    expect(target.onSegmentFinal).toHaveBeenCalledWith("degraded text", 1, "degraded", undefined);
  });

  it("[REQ:ATD-P0-001] de-duplicates a durable segment identity across replay", () => {
    const target = handlers();
    const delivered = new Set<string>();
    const frame = JSON.stringify({ type: "segment-final", text: "only once", segmentId: "segment-1", segmentIndex: 2 });
    dispatchStreamMessage(frame, target, delivered);
    dispatchStreamMessage(frame, target, delivered);
    expect(target.onSegmentFinal).toHaveBeenCalledTimes(1);
    expect(target.onSegmentFinal).toHaveBeenCalledWith("only once", 2, undefined, undefined);
  });

  it("ignores malformed frames without changing delivery state", () => {
    const target = handlers();
    const delivered = new Set<string>();
    dispatchStreamMessage("not-json", target, delivered);
    expect(delivered).toEqual(new Set());
    expect(target.onError).not.toHaveBeenCalled();
  });

  it("does not turn an invalid acknowledgement cursor into a handler exception", () => {
    const target = handlers();
    expect(() => dispatchStreamMessage(JSON.stringify({ type: "status", code: "processed_acknowledgement", processedSequence: 0.5 }), target, new Set())).not.toThrow();
    expect(target.onStatus).toHaveBeenCalledWith("processed_acknowledgement", "", undefined);
  });
});

it("preserves a covered review suggestion separately from final text on the binary wire", () => {
  const event = create(TranscribeStreamEventSchema, {
    event: { case: "done", value: {
      reviewText: "Thank you.", finalText: "", processedSequence: 0n,
      processedEndSample: 1600n, terminalReason: "completed",
    } },
  });
  const decoded = fromBinary(TranscribeStreamEventSchema, toBinary(TranscribeStreamEventSchema, event));
  const target = handlers();
  dispatchStreamEvent(voiceProtobufEvent(decoded)!, target, new Set());
  expect(target.onFinal).toHaveBeenCalledExactlyOnceWith("", {
    reviewText: "Thank you.", sequence: 0, endSample: 1600,
  });
  expect(target.onSegmentFinal).not.toHaveBeenCalled();
});

it("preserves an explicit covered no-speech decision on the binary wire", () => {
  const event = create(TranscribeStreamEventSchema, {
    event: { case: "done", value: {
      noSpeechDetected: true, processedSequence: 0n,
      processedEndSample: 1600n, terminalReason: "completed",
    } },
  });
  const decoded = fromBinary(TranscribeStreamEventSchema, toBinary(TranscribeStreamEventSchema, event));
  const target = handlers();
  dispatchStreamEvent(voiceProtobufEvent(decoded)!, target, new Set());
  expect(target.onFinal).toHaveBeenCalledExactlyOnceWith("", {
    noSpeechDetected: true, sequence: 0, endSample: 1600,
  });
});
