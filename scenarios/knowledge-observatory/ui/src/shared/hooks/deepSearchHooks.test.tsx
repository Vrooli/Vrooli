import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useDeepSearchController } from "./deepSearchHooks";
import * as documentationApi from "../services/documentationApi";
import { recordActivity } from "../lib/activityStore";

vi.mock("../services/documentationApi", () => ({
  startDeepSearch: vi.fn(),
  fetchDeepSearchJob: vi.fn(),
}));
vi.mock("../lib/activityStore", () => ({ recordActivity: vi.fn() }));

const result = {
  path: "docs/deploy.md",
  relevance: 0.91,
  summary: "Deployment recovery steps",
  match_reason: "Matches recovery guidance",
  references: ["docs/rollback.md"],
  snippet: "Restore the previous release",
};

describe("useDeepSearchController", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.useRealTimers();
  });

  it("trims the query, applies defaults, and sends the selected scope filters", async () => {
    vi.mocked(documentationApi.startDeepSearch).mockResolvedValue({ job_id: "job-1", status: "pending" });
    const { result: hook } = renderHook(() => useDeepSearchController());

    act(() => {
      hook.current.setQuery("  how do I recover?  ");
      hook.current.setScope("scenario");
      hook.current.setScenario("  knowledge-observatory  ");
      hook.current.setMaxResults(0);
      hook.current.setFollowRefs(false);
    });
    await act(async () => hook.current.submit());

    expect(documentationApi.startDeepSearch).toHaveBeenCalledWith({
      query: "how do I recover?",
      scope: "scenario",
      scenario: "knowledge-observatory",
      base_path: undefined,
      max_results: 10,
      follow_refs: false,
      timeout_seconds: undefined,
    });
    expect(hook.current.isRunning).toBe(true);
    expect(hook.current.viewModel.statusLabel).toBe("pending");
    expect(recordActivity).toHaveBeenCalledWith(expect.objectContaining({
      type: "deep-search",
      description: "how do I recover?",
      status: "running",
      meta: { scope: "scenario" },
    }));
  });

  it("requires the filter associated with the selected scope before starting", async () => {
    const { result: hook } = renderHook(() => useDeepSearchController());
    act(() => {
      hook.current.setQuery("find rollback docs");
      hook.current.setScope("path");
    });

    await act(async () => hook.current.submit());
    expect(documentationApi.startDeepSearch).not.toHaveBeenCalled();
    expect(hook.current.viewModel.errorMessage).toBe("Base path is required for path scope.");

    act(() => hook.current.setBasePath("  scenarios/knowledge-observatory/docs  "));
    vi.mocked(documentationApi.startDeepSearch).mockResolvedValue({ job_id: "job-path", status: "pending" });
    await act(async () => hook.current.submit());

    expect(documentationApi.startDeepSearch).toHaveBeenCalledWith(expect.objectContaining({
      query: "find rollback docs",
      scope: "path",
      base_path: "scenarios/knowledge-observatory/docs",
    }));
    expect(hook.current.viewModel.errorMessage).toBe("");
  });

  it("shows a start error and permits a later retry", async () => {
    vi.mocked(documentationApi.startDeepSearch)
      .mockRejectedValueOnce(new Error("Search service unavailable"))
      .mockResolvedValueOnce({ job_id: "job-retry", status: "running", progress: "Scanning docs" });
    const { result: hook } = renderHook(() => useDeepSearchController());
    act(() => hook.current.setQuery("deployment guide"));

    await act(async () => hook.current.submit());
    expect(hook.current.viewModel.errorMessage).toBe("Search service unavailable");
    expect(hook.current.isSubmitting).toBe(false);

    await act(async () => hook.current.submit());
    expect(hook.current.viewModel.errorMessage).toBe("");
    expect(hook.current.viewModel.progressLabel).toBe("Scanning docs");
    expect(hook.current.isRunning).toBe(true);
    expect(documentationApi.startDeepSearch).toHaveBeenCalledTimes(2);
  });

  it("polls an active job and exposes completed results", async () => {
    vi.useFakeTimers();
    vi.mocked(documentationApi.startDeepSearch).mockResolvedValue({ job_id: "job-poll", status: "running" });
    vi.mocked(documentationApi.fetchDeepSearchJob).mockResolvedValue({
      job_id: "job-poll",
      status: "completed",
      results: [result],
    });
    const { result: hook } = renderHook(() => useDeepSearchController());
    act(() => hook.current.setQuery("deployment recovery"));
    await act(async () => hook.current.submit());

    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000);
    });

    expect(documentationApi.fetchDeepSearchJob).toHaveBeenCalledWith("job-poll");
    expect(hook.current.hasResults).toBe(true);
    expect(hook.current.isRunning).toBe(false);
    expect(hook.current.viewModel.results).toEqual([result]);
    expect(recordActivity).toHaveBeenCalledWith(expect.objectContaining({
      status: "completed",
      description: "deployment recovery",
      meta: { results: "1" },
    }));
  });

  it("clears the query, prior results, and error state", async () => {
    vi.mocked(documentationApi.startDeepSearch).mockResolvedValue({ job_id: "job-clear", status: "completed", results: [result] });
    const { result: hook } = renderHook(() => useDeepSearchController());
    act(() => hook.current.setQuery("clear me"));
    await act(async () => hook.current.submit());
    expect(hook.current.hasResults).toBe(true);

    act(() => hook.current.clear());
    expect(hook.current.query).toBe("");
    expect(hook.current.hasResults).toBe(false);
    expect(hook.current.viewModel.results).toEqual([]);
    expect(hook.current.viewModel.errorMessage).toBe("");
  });
});
