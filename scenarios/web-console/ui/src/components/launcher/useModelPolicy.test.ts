import { renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ getRoleModelChoices: vi.fn() }));
vi.mock("../../api/modelSelection", () => ({ modelSelectionClient: api }));

import { useModelPolicy } from "./useModelPolicy";

afterEach(() => {
  vi.useRealTimers();
  api.getRoleModelChoices.mockReset();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("useModelPolicy failure reporting", () => {
  it("cancels the old agent request and never retries it after switching", async () => {
    vi.useFakeTimers();
    api.getRoleModelChoices.mockRejectedValueOnce(new Error("Failed to fetch"))
      .mockImplementation(() => new Promise(() => {}));
    const { rerender, unmount } = renderHook((agent: string) => useModelPolicy(true, agent, "local", agent), {
      initialProps: "codex",
    });
    await vi.advanceTimersByTimeAsync(1);
    const first = api.getRoleModelChoices.mock.calls[0]?.[1]?.signal as AbortSignal;
    expect(first.aborted).toBe(false);
    rerender("grok");
    expect(first.aborted).toBe(true);
    await vi.advanceTimersByTimeAsync(1000);
    expect(api.getRoleModelChoices).toHaveBeenCalledTimes(2);
    const current = api.getRoleModelChoices.mock.calls[1]?.[1]?.signal as AbortSignal;
    expect(current.aborted).toBe(false);
    unmount();
    expect(current.aborted).toBe(true);
  });

  it("logs the final failed read and reports a bounded agent reference", async () => {
    api.getRoleModelChoices.mockRejectedValue(new Error("network unavailable"));
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetch);
    const browserLog = vi.spyOn(console, "error").mockImplementation(() => { /* expected */ });

    const { result } = renderHook(() => useModelPolicy(true, "codex", "target-7", "codex"));
    await waitFor(() => { expect(result.current.failed).toBe(true); });
    await waitFor(() => { expect(fetch).toHaveBeenCalledOnce(); });

    const logged = browserLog.mock.calls[0]?.[0];
    expect(typeof logged).toBe("string");
    const record = JSON.parse(logged as string) as Record<string, unknown>;
    expect(record).toMatchObject({ operation: "launcher.model_choices.list", code: "unknown_error", category: "internal" });
    const init = fetch.mock.calls[0]?.[1] as RequestInit | undefined;
    expect(typeof init?.body).toBe("string");
    expect(JSON.parse(init?.body as string)).toMatchObject({ operation: "launcher.model_choices.list", resource_id: "codex" });
  });
});
