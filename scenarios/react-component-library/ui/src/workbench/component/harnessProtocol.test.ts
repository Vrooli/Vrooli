import { describe, expect, it, vi } from "vitest";

import { parseHarnessMessage, sendEnvironment, sendOverride, sendTheme } from "./harnessProtocol";

const checks = {
  schema: "rcl-fixture-checks/v2",
  reading: "natural",
  subject: { width: 10, height: 10 },
  typography: null,
  checks: [{ id: "size", verdict: "pass" }],
};

describe("parseHarnessMessage", () => {
  it("reads a measurement's paint box and its fixture checks", () => {
    const event = parseHarnessMessage(
      {
        type: "rcl-story-result",
        id: "asset-1",
        renderedX: -5,
        renderedY: 4,
        renderedWidth: 120,
        renderedHeight: 40,
        fixtureChecks: checks,
      },
      "asset-1",
    );
    expect(event).toMatchObject({
      kind: "measure",
      paint: { x: 0, y: 4, width: 120, height: 40 },
      checks: { checks: [{ id: "size", verdict: "pass" }] },
    });
  });

  it("reports a measurement with no box yet, and unreadable checks as null", () => {
    const event = parseHarnessMessage(
      {
        type: "rcl-story-measure",
        id: "asset-1",
        renderedWidth: 0,
        fixtureChecks: { schema: "x" },
      },
      "asset-1",
    );
    expect(event).toEqual({ kind: "measure", paint: undefined, checks: null });
  });

  it("maps readiness, applied overrides and both failure messages", () => {
    expect(
      parseHarnessMessage({ type: "preview-ready", id: "a", story: "s", version: "1.0.0" }, "a"),
    ).toEqual({ kind: "ready", story: "s", version: "1.0.0" });
    expect(parseHarnessMessage({ type: "rcl-preview-props-applied", id: "a" }, "a")).toEqual({
      kind: "applied",
    });
    for (const type of ["rcl-preview-props-error", "preview-error"]) {
      expect(parseHarnessMessage({ type, id: "a", message: "boom" }, "a")).toEqual({
        kind: "failed",
        message: "boom",
      });
    }
  });

  it("ignores messages for another component, unknown types and non-objects", () => {
    expect(parseHarnessMessage({ type: "preview-ready", id: "other" }, "a")).toBeNull();
    expect(parseHarnessMessage({ type: "mystery", id: "a" }, "a")).toBeNull();
    expect(parseHarnessMessage("preview-ready", "a")).toBeNull();
    expect(parseHarnessMessage(null, "a")).toBeNull();
  });
});

describe("harness senders", () => {
  const frame = () => {
    const postMessage = vi.fn();
    return {
      postMessage,
      element: { contentWindow: { postMessage } } as unknown as HTMLIFrameElement,
    };
  };

  it("applies a prop override, or resets when there is none", () => {
    const target = { componentId: "a", story: "s", version: "1" };
    const { postMessage, element } = frame();
    sendOverride(element, target, { label: "x" });
    sendOverride(element, target, null);
    expect(postMessage.mock.calls.map(([message]) => message.type)).toEqual([
      "rcl-preview-props-override",
      "rcl-preview-props-reset",
    ]);
    expect(postMessage.mock.calls[0]?.[0].props).toEqual({ label: "x" });
  });

  it("sends the colour scheme with the tokens, and clears both with no theme", () => {
    const { postMessage, element } = frame();
    sendTheme(element, { id: "t", tokens: { "--a": "1" }, resolved: "dark" });
    sendTheme(element, undefined);
    expect(postMessage.mock.calls.map(([message]) => message.type)).toEqual([
      "rcl-resolved-theme",
      "rcl-theme-apply",
      "rcl-theme-apply",
    ]);
    expect(postMessage.mock.calls[2]?.[0]).toMatchObject({ themeId: "", tokens: {} });
  });

  it("posts the environment in place, once per change", () => {
    const { postMessage, element } = frame();
    const rtl = { direction: "rtl", reduceMotion: true, textScale: 1.5 };
    sendEnvironment(element, rtl);
    sendEnvironment(element, rtl);
    sendEnvironment(element, { ...rtl, textScale: 2 });
    expect(postMessage.mock.calls.map(([message]) => message)).toEqual([
      { type: "rcl-preview-environment", dir: "rtl", motion: "reduce", textScale: 1.5 },
      { type: "rcl-preview-environment", dir: "rtl", motion: "reduce", textScale: 2 },
    ]);
  });

  it("does not repeat what a frame was loaded under", () => {
    const postMessage = vi.fn();
    const element = {
      contentWindow: { postMessage },
      src: "http://x/harness.html?dir=rtl&motion=reduce&textScale=1.5",
    } as unknown as HTMLIFrameElement;
    sendEnvironment(element, { direction: "rtl", reduceMotion: true, textScale: 1.5 });
    expect(postMessage).not.toHaveBeenCalled();
    sendEnvironment(element, { direction: "ltr", reduceMotion: true, textScale: 1.5 });
    expect(postMessage).toHaveBeenCalledTimes(1);
  });

  it("does nothing for a frame that is not mounted", () => {
    expect(() => sendTheme(null, undefined)).not.toThrow();
    expect(() =>
      sendEnvironment(null, { direction: "ltr", reduceMotion: false, textScale: 1 }),
    ).not.toThrow();
  });
});
