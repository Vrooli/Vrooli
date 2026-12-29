import { describe, expect, it, vi } from "vitest";
import { createBrowserHubInputHandler, encodeBrowserHubInput, sendBrowserHubInput, toBrowserHubRecordingInput } from "./browserHubInput";

describe("Device Control Hub input adapter", () => {
  it("normalizes text to the driver's atomic keyboard-text event", () => {
    expect(toBrowserHubRecordingInput("bas-session", { type: "text", text: "hello" })).toEqual({
      type: "recording_input",
      session_id: "bas-session",
      input: { type: "keyboard", text: "hello" },
    });
    expect(() => toBrowserHubRecordingInput("bas-session", { type: "text", text: "é".repeat(2049) })).toThrow(/4 KiB/);
  });

  it("sends keyboard presses once with modifiers and drops key-up events", () => {
    expect(toBrowserHubRecordingInput("bas-session", { type: "key", phase: "down", key: "c", modifiers: ["Control"] })).toEqual({
      type: "recording_input",
      session_id: "bas-session",
      input: { type: "keyboard", key: "c", modifiers: ["Control"] },
    });
    expect(toBrowserHubRecordingInput("bas-session", { type: "key", phase: "up", key: "c", modifiers: [] })).toBeUndefined();
  });

  it("preserves pointer modifiers and maps wheel deltas to Hub field names", () => {
    expect(toBrowserHubRecordingInput("bas-session", { type: "pointer", phase: "down", button: "left", x: 12, y: 34, modifiers: ["Shift"] })).toEqual({
      type: "recording_input",
      session_id: "bas-session",
      input: { type: "pointer", action: "down", button: "left", x: 12, y: 34, modifiers: ["Shift"] },
    });
    expect(toBrowserHubRecordingInput("bas-session", { type: "wheel", x: 12, y: 34, deltaX: 1, deltaY: -2 })).toEqual({
      type: "recording_input",
      session_id: "bas-session",
      input: { type: "wheel", x: 12, y: 34, delta_x: 1, delta_y: -2 },
    });
  });

  it("fails closed for an absent owner session identifier", () => {
    expect(toBrowserHubRecordingInput(" ", { type: "text", text: "hello" })).toBeUndefined();
  });

  it("sends only mapped input through an already-open owner-admitted socket", () => {
    const send = vi.fn();
    expect(sendBrowserHubInput({ readyState: 1, send }, "bas-session", { type: "text", text: "hello" })).toBe(true);
    expect(send).toHaveBeenCalledWith(JSON.stringify({
      type: "recording_input",
      session_id: "bas-session",
      input: { type: "keyboard", text: "hello" },
    }));
    expect(sendBrowserHubInput({ readyState: 0, send }, "bas-session", { type: "text", text: "hello" })).toBe(false);
    expect(sendBrowserHubInput({ readyState: 1, send }, "bas-session", { type: "key", phase: "up", key: "c", modifiers: [] })).toBe(false);
    expect(send).toHaveBeenCalledOnce();
  });

  it("adds an ephemeral input correlation ID without exposing lease or owner identifiers", () => {
    const encoded = encodeBrowserHubInput("opaque-pane-handle", { type: "text", text: "fixture" }, "wc-input-1");
    expect(encoded).toBe(JSON.stringify({
      type: "recording_input",
      session_id: "opaque-pane-handle",
      input: { type: "keyboard", text: "fixture", input_id: "wc-input-1" },
    }));
    expect(encoded).not.toContain("receipt");
    expect(encoded).not.toContain("run_id");
    expect(encodeBrowserHubInput("opaque-pane-handle", { type: "key", phase: "up", key: "x", modifiers: [] }, "wc-input-2")).toBeUndefined();
  });

  it("encodes managed-session navigation without requiring a shared-tab source stamp", () => {
    const encoded = encodeBrowserHubInput("managed-session", { type: "navigate", url: "https://example.test/" }, "wc-input-9");
    expect(encoded).toBe(JSON.stringify({
      type: "recording_input",
      session_id: "managed-session",
      input: { type: "navigate", url: "https://example.test/", input_id: "wc-input-9" },
    }));
  });

  it("adapts BrowserPane's ordered callback without putting receipts in Hub messages", async () => {
    const send = vi.fn();
    let readyState = 1;
    const handler = createBrowserHubInputHandler({ get readyState() { return readyState; }, send }, "bas-session");
    await handler({ type: "key", phase: "down", key: "c", modifiers: ["Control"] }, 3, { receipt: "opaque-ui-gate", epoch: 2n });
    expect(send).toHaveBeenCalledWith(JSON.stringify({
      type: "recording_input",
      session_id: "bas-session",
      input: { type: "keyboard", key: "c", modifiers: ["Control"] },
    }));
    expect(send.mock.calls[0]?.[0]).not.toContain("opaque-ui-gate");
    readyState = 3;
    await expect(handler({ type: "text", text: "x" }, 4, { receipt: "opaque-ui-gate", epoch: 2n })).rejects.toThrow(/owner-admitted Device Control browser stream is not open/);
  });
});

it("requires a receipt for popup input and only sends the command", () => {
  const command = { type: "extension-action", extension_id: "fixture", action: "popup_click", args: { x: 5, y: 8 } } as const;
  const input = { ...command, receive: vi.fn() };
  expect(encodeBrowserHubInput("session", input)).toBeUndefined();
  expect(JSON.parse(encodeBrowserHubInput("session", input, "receipt") || "{}").input)
    .toEqual({ ...command, input_id: "receipt" });
});
