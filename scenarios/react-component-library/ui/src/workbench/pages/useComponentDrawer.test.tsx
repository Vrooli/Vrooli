import { act, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { useComponentDrawer } from "./useComponentDrawer";

const open = (query: string) => {
  const updateURL = vi.fn();
  const hook = renderHook(() => useComponentDrawer(new URLSearchParams(query), updateURL));
  return { updateURL, hook };
};

describe("useComponentDrawer", () => {
  it("starts closed on the overview with nothing in the URL", () => {
    const { hook } = open("");
    expect(hook.result.current).toMatchObject({ open: false, tab: "overview", reportId: null });
  });

  it("restores the tab from the URL, and a report always means the Tests tab", () => {
    expect(open("tab=versions").hook.result.current).toMatchObject({ open: true, tab: "versions" });
    expect(open("tab=bogus").hook.result.current.tab).toBe("overview");
    expect(open("testReport=r1&tab=source").hook.result.current).toMatchObject({
      open: true,
      tab: "tests",
      reportId: "r1",
    });
  });

  it("keeps the selected report only while the Tests tab is showing", () => {
    const { hook, updateURL } = open("testReport=r1");
    act(() => hook.result.current.show("experience"));
    expect(updateURL).toHaveBeenLastCalledWith({ tab: "experience", testReport: undefined });
    act(() => hook.result.current.show("tests"));
    expect(updateURL).toHaveBeenLastCalledWith({ tab: "tests", testReport: "r1" });
    act(() => hook.result.current.show("tests", "r2"));
    expect(updateURL).toHaveBeenLastCalledWith({ tab: "tests", testReport: "r2" });
  });

  it("selects a report by opening the Tests tab on it, and toggles open state", () => {
    const { hook, updateURL } = open("");
    act(() => hook.result.current.selectReport("r9"));
    expect(updateURL).toHaveBeenLastCalledWith({ tab: "tests", testReport: "r9" });
    expect(hook.result.current).toMatchObject({ open: true, tab: "tests" });
    act(() => hook.result.current.toggle());
    expect(hook.result.current.open).toBe(false);
  });
});
