import { renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { useFixtureHarnessBridge } from "./useFixtureHarnessBridge";

const frame = () => {
  const postMessage = vi.fn();
  return {
    postMessage,
    element: { contentWindow: { postMessage } } as unknown as HTMLIFrameElement,
  };
};

const types = (postMessage: ReturnType<typeof vi.fn>) =>
  postMessage.mock.calls.map(([message]) => (message as { type: string }).type);

describe("useFixtureHarnessBridge", () => {
  const base = {
    assetId: "asset-1",
    storyId: "default",
    version: "1.0.0",
    harnessStory: "default",
    harnessVersion: "1.0.0",
  } as const;

  it("tells the visible frame and a staged candidate about an environment change", () => {
    const active = frame();
    const candidate = frame();
    const { rerender } = renderHook(
      ({ direction }: { direction: "ltr" | "rtl" }) =>
        useFixtureHarnessBridge({
          ...base,
          status: "ready",
          environment: { direction, reduceMotion: false, textScale: 1 },
          activeFrame: { current: active.element },
          candidateFrame: { current: candidate.element },
        }),
      { initialProps: { direction: "ltr" as "ltr" | "rtl" } },
    );
    active.postMessage.mockClear();
    candidate.postMessage.mockClear();

    rerender({ direction: "rtl" });

    expect(types(active.postMessage)).toContain("rcl-preview-environment");
    expect(types(candidate.postMessage)).toContain("rcl-preview-environment");
  });

  it("posts nothing before the harness is ready", () => {
    const active = frame();
    renderHook(() =>
      useFixtureHarnessBridge({
        ...base,
        status: "loading",
        environment: { direction: "rtl", reduceMotion: true, textScale: 2 },
        activeFrame: { current: active.element },
        candidateFrame: { current: null },
      }),
    );
    expect(active.postMessage).not.toHaveBeenCalled();
  });

  it("re-measures after a theme is applied", () => {
    const active = frame();
    renderHook(() =>
      useFixtureHarnessBridge({
        ...base,
        status: "ready",
        theme: { id: "t", tokens: { "--a": "1" }, resolved: "dark" },
        activeFrame: { current: active.element },
        candidateFrame: { current: null },
      }),
    );
    expect(types(active.postMessage)).toEqual([
      "rcl-resolved-theme",
      "rcl-theme-apply",
      "rcl-preview-measure",
    ]);
  });
});
