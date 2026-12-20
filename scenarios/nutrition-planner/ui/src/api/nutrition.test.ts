import { beforeEach, describe, expect, it, vi } from "vitest";

const readCoverage = vi.hoisted(() => vi.fn());
const listIntakes = vi.hoisted(() => vi.fn());
const recordIntake = vi.hoisted(() => vi.fn());
const evaluateScope = vi.hoisted(() => vi.fn());
const listTargets = vi.hoisted(() => vi.fn());
const createTarget = vi.hoisted(() => vi.fn());
vi.mock("@connectrpc/connect", () => ({ createClient: () => ({ getCoverage: readCoverage, listTargets, createTarget, listIntakes, recordIntake, evaluateScope }) }));
vi.mock("./client", () => ({ transport: {}, freshTransport: {} }));

import { getCoverage, createTarget as create, evaluateScope as evaluate, listIntakes as list, listTargets as targets, recordIntake as record } from "./nutrition";

describe("nutrition intake API", () => {
  beforeEach(() => vi.clearAllMocks());
  it("lists persisted intake events", async () => {
    listIntakes.mockResolvedValue({ events: [{ id: "e1", date: "2026-09-18", recipeId: "r1", recipeRevision: 2n, nutrientId: "protein", amount: "41.5", unit: "g", reason: "portion", correctionOf: "", recordedAt: "" }] });
    await expect(list("w1")).resolves.toMatchObject([{ id: "e1", amount: "41.5" }]);
  });
  it("maps persisted targets and creates a target", async () => {
    listTargets.mockResolvedValue({ targets: [{ id: "t1", revision: 1n, nutrientId: "protein", lower: "80", upper: "unknown", period: "local_day", scope: "planned_day", enforcement: "preferred", provenance: "user_assertion", effectiveFrom: "2026-09-18T00:00:00Z", effectiveTo: "", active: true }] });
    createTarget.mockResolvedValue({ target: { id: "t2", revision: 1n, nutrientId: "protein", lower: "90", upper: "unknown", period: "local_day", scope: "planned_day", enforcement: "preferred", provenance: "user_assertion", effectiveFrom: "2026-09-18T00:00:00Z", effectiveTo: "", active: true } });
    await expect(targets("w1")).resolves.toMatchObject([{ id: "t1", lower: "80" }]);
    await expect(create({ workspaceId: "w1", nutrientId: "protein", lower: "90", upper: "unknown", period: "local_day", scope: "planned_day", enforcement: "preferred", provenance: "user_assertion", effectiveFrom: "2026-09-18T00:00:00Z" })).resolves.toMatchObject({ id: "t2", lower: "90" });
  });
  it("rejects an empty target response", async () => {
    createTarget.mockResolvedValue({});
    await expect(create({ workspaceId: "w1", nutrientId: "protein", lower: "1", upper: "unknown", period: "local_day", scope: "planned_day", enforcement: "preferred", provenance: "user_assertion", effectiveFrom: "2026-09-18T00:00:00Z" })).rejects.toThrow("no nutrition target");
  });
  it("records an intake event and keeps correction metadata", async () => {
    recordIntake.mockResolvedValue({ event: { id: "c1", date: "2026-09-18", recipeId: "r1", recipeRevision: 2n, nutrientId: "protein", amount: "40", unit: "g", reason: "correction", correctionOf: "e1", recordedAt: "" } });
    await expect(record({ workspaceId: "w1", id: "c1", date: "2026-09-18", recipeId: "r1", recipeRevision: 2n, nutrientId: "protein", amount: "40", unit: "g", reason: "correction", correctionOf: "e1" })).resolves.toMatchObject({ correctionOf: "e1" });
  });
  it("rejects an empty record response", async () => {
    recordIntake.mockResolvedValue({});
    await expect(record({ workspaceId: "w1", id: "e1", date: "2026-09-18", nutrientId: "protein", amount: "1", unit: "g" })).rejects.toThrow("no intake event");
  });
  it("evaluates a scope without losing completeness metadata", async () => {
    evaluateScope.mockResolvedValue({ nutrientId: "protein", known: "41.5", complete: false, unresolved: ["2026-09-17"], status: "unknown", reason: "unresolved contributions remain" });
    await expect(evaluate({ workspaceId: "w1", targetId: "t1", targetRevision: 1n, nutrientId: "protein", scope: "recorded_so_far", intakes: [{ date: "2026-09-17", nutrientId: "protein", actual: "41.5", recorded: true, past: true }] })).resolves.toMatchObject({ known: "41.5", complete: false, status: "unknown" });
  });
});

it("loads a fortnight across a daylight saving change in two seven-day reads", async () => {
  readCoverage.mockImplementation(({ fromDate }: { fromDate: string }) => Promise.resolve({ days: [{ date: fromDate }] }));
  const days = await getCoverage({ workspaceId: "w1", fromDate: "2026-03-04", toDate: "2026-03-17", localDate: "2026-03-11" });
  expect(readCoverage).toHaveBeenCalledTimes(2);
  expect(readCoverage).toHaveBeenCalledWith(expect.objectContaining({ fromDate: "2026-03-04", toDate: "2026-03-10" }));
  expect(readCoverage).toHaveBeenCalledWith(expect.objectContaining({ fromDate: "2026-03-11", toDate: "2026-03-17" }));
  expect(days.map(day => day.date)).toEqual(["2026-03-04", "2026-03-11"]);
});
