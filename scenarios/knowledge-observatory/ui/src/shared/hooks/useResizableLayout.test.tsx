import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { useResizableLayout } from "./useResizableLayout";

describe("useResizableLayout", () => {
  afterEach(() => localStorage.clear());

  it("loads saved layout, clamps direct sizing and persists changes", () => {
    localStorage.setItem("ko.scenarioColumnWidth", "340");
    localStorage.setItem("ko.viewerSplitRatio", "0.6");
    const { result } = renderHook(() => useResizableLayout());
    expect(result.current.state).toEqual({ scenarioColumnWidth: 340, viewerSplitRatio: 0.6 });

    act(() => {
      result.current.setScenarioColumnWidth(900);
      result.current.setViewerSplitRatio(0.1);
    });
    expect(result.current.state).toEqual({ scenarioColumnWidth: 400, viewerSplitRatio: 0.25 });
    expect(localStorage.getItem("ko.scenarioColumnWidth")).toBe("400");
    expect(localStorage.getItem("ko.viewerSplitRatio")).toBe("0.25");
  });

  it("applies resize deltas within bounds and ignores an unusable viewer width", () => {
    const { result } = renderHook(() => useResizableLayout());
    act(() => result.current.handleScenarioResize(-500));
    expect(result.current.state.scenarioColumnWidth).toBe(200);

    act(() => result.current.handleViewerResize(100, 400));
    expect(result.current.state.viewerSplitRatio).toBe(0.75);
    act(() => result.current.handleViewerResize(50, 0));
    expect(result.current.state.viewerSplitRatio).toBe(0.75);
  });

  it("uses defaults for malformed saved values and restores defaults on reset", () => {
    localStorage.setItem("ko.scenarioColumnWidth", "not-json");
    localStorage.setItem("ko.viewerSplitRatio", "0.9");
    const { result } = renderHook(() => useResizableLayout());
    expect(result.current.state).toEqual({ scenarioColumnWidth: 300, viewerSplitRatio: 0.9 });

    act(() => result.current.resetToDefaults());
    expect(result.current.state).toEqual({ scenarioColumnWidth: 300, viewerSplitRatio: 0.5 });
    expect(localStorage.getItem("ko.scenarioColumnWidth")).toBe("300");
    expect(localStorage.getItem("ko.viewerSplitRatio")).toBe("0.5");
  });
});
