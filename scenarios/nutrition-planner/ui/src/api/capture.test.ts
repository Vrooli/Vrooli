import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { cancelMealImport, extractMeal, getCaptureCapabilities, getMealImport, reviewFood, runMealImport, saveFood, searchFoods, stageMealImport } from "./capture";

const handlers = vi.hoisted(() => ({
  getCaptureCapabilities: vi.fn(),
  searchFoods: vi.fn(),
  reviewFood: vi.fn(),
  saveFood: vi.fn(),
  extractMeal: vi.fn(),
  stageMealImport: vi.fn(),
  getMealImport: vi.fn(),
  runMealImport: vi.fn(),
  cancelMealImport: vi.fn(),
}));

function attachmentBytes(source: unknown): Uint8Array {
  if (typeof source !== "object" || source === null || !("case" in source) || source.case !== "attachment" || !("value" in source)) {
    throw new Error("Expected an attachment import source");
  }
  const value = source.value;
  if (typeof value !== "object" || value === null || !("content" in value) || !(value.content instanceof Uint8Array)) {
    throw new Error("Expected attachment content as bytes");
  }
  return value.content;
}

vi.mock("./client", async () => {
  const { createRouterTransport } = await import("@connectrpc/connect");
  const { CaptureService } = await import("@vrooli/proto-types/nutrition-planner/v1/capture/capture_pb");
  return { transport: createRouterTransport((router) => { router.service(CaptureService, handlers); }) };
});

describe("Capture Connect client", () => {
  beforeEach(() => vi.resetAllMocks());

  it("uses the reviewed food receipt for confirmation and preserves the sourced revision", async () => {
    const revision = { id: "fdc-1", revision: 2n, name: "Lentils", sourceRef: "https://food.example/lentils" };
    handlers.getCaptureCapabilities.mockReturnValue({ nutrition: { state: "configured" }, assistance: { state: "not_configured", reason: "No local model" } });
    handlers.searchFoods.mockReturnValue({ matches: [{ sourceId: "123", name: "Lentils" }] });
    handlers.reviewFood.mockReturnValue({ reviewId: "review-1", candidate: revision });
    handlers.saveFood.mockReturnValue({ revision });

    const signal = new AbortController().signal;
    const workspaceId = "w-1";
    const caps = await getCaptureCapabilities(workspaceId, signal);
    expect(caps.assistance).toMatchObject({ state: "not_configured", reason: "No local model" });
    const matches = await searchFoods(workspaceId, "lentils", signal);
    const firstMatch = matches.matches[0];
    if (!firstMatch) throw new Error("Expected the fixture search result to include a match");
    const review = await reviewFood(workspaceId, firstMatch.sourceId, signal);
    const saved = await saveFood(workspaceId, review.reviewId);

    expect(saved.revision).toMatchObject(revision);
    expect(handlers.getCaptureCapabilities.mock.calls[0]?.[0]).toMatchObject({ workspaceId });
    expect(handlers.searchFoods.mock.calls[0]?.[0]).toMatchObject({ workspaceId, query: "lentils" });
    expect(handlers.reviewFood.mock.calls[0]?.[0]).toMatchObject({ workspaceId, sourceId: "123" });
    expect(handlers.saveFood.mock.calls[0]?.[0]).toMatchObject({ workspaceId, reviewId: "review-1" });
  });

  it("round-trips original notes through the typed local extraction method", async () => {
    const sourceText = "Soup\r\n1.5 cups lentils\r\n";
    handlers.extractMeal.mockReturnValue({ name: "Soup", ingredients: [{ sourceLine: "1.5 cups lentils" }], sourceId: "sha256:fixture", schemaVersion: 1 });
    const review = await extractMeal("w-1", sourceText, new AbortController().signal);
    expect(handlers.extractMeal.mock.calls[0]?.[0]).toMatchObject({ workspaceId: "w-1", sourceText });
    expect(review).toMatchObject({ name: "Soup", ingredients: [{ sourceLine: "1.5 cups lentils" }], sourceId: "sha256:fixture", schemaVersion: 1 });
  });

  it("preserves attachment bytes and the expected attempt across stage, fetch, run and cancel", async () => {
    const content = new Uint8Array([35, 32, 240, 159, 165, 163, 10]);
    const job = { id: "job-1", sourceKind: "attachment", sourceName: "soup.md", originalText: "# 🥣\n" };
    handlers.stageMealImport.mockReturnValue({ ...job, state: "queued", attempts: 0 });
    handlers.getMealImport.mockReturnValue({ ...job, state: "failed", attempts: 1, errorCode: "interrupted" });
    handlers.runMealImport.mockReturnValue({ ...job, state: "waiting_for_review", attempts: 2, proposal: { name: "Soup", schemaVersion: 1 } });
    handlers.cancelMealImport.mockReturnValue({ ...job, state: "canceled", attempts: 2 });

    const signal = new AbortController().signal;
    const staged = await stageMealImport("w-1", { case: "attachment", value: { filename: "soup.md", content } }, signal);
    const source: unknown = handlers.stageMealImport.mock.calls[0]?.[0].source;
    expect(source).toMatchObject({ case: "attachment", value: { filename: "soup.md" } });
    expect(Array.from(attachmentBytes(source))).toEqual(Array.from(content));

    const failed = await getMealImport("w-1", staged.id, signal);
    expect(failed).toMatchObject({ state: "failed", errorCode: "interrupted", originalText: job.originalText });
    const review = await runMealImport("w-1", failed.id, failed.attempts, signal);
    expect(review).toMatchObject({ state: "waiting_for_review", attempts: 2, proposal: { name: "Soup" } });
    const canceled = await cancelMealImport("w-1", review.id, review.attempts, signal);
    expect(canceled).toMatchObject({ state: "canceled", originalText: job.originalText });
    expect(handlers.getMealImport.mock.calls[0]?.[0]).toMatchObject({ workspaceId: "w-1", id: job.id });
    expect(handlers.runMealImport.mock.calls[0]?.[0]).toMatchObject({ workspaceId: "w-1", id: job.id, expectedAttempts: 1 });
    expect(handlers.cancelMealImport.mock.calls[0]?.[0]).toMatchObject({ workspaceId: "w-1", id: job.id, expectedAttempts: 2 });
  });

  it("preserves the typed resource-exhausted status", async () => {
    handlers.runMealImport.mockImplementation(() => { throw new ConnectError("Recipe imports are busy", Code.ResourceExhausted); });
    await expect(runMealImport("w-1", "job-1", 1)).rejects.toMatchObject({ code: Code.ResourceExhausted, rawMessage: "Recipe imports are busy" });
  });
});
