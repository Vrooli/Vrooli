import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import {
  CreateWorkItemResponseSchema,
  GetTodayPlanResponseSchema,
  ListWorkItemsResponseSchema,
  WorkItemListScope,
  WorkItemSchema,
  WorkService,
} from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  listWorkItems: vi.fn<Client<typeof WorkService>["listWorkItems"]>(),
  createWorkItem: vi.fn<Client<typeof WorkService>["createWorkItem"]>(),
  getTodayPlan: vi.fn<Client<typeof WorkService>["getTodayPlan"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { completeWorkItem, createWorkItem, fetchExtendedScheduleCandidates, fetchScheduleCandidates, fetchTodayPlan, fetchWorkItems, fetchWorkItemsForLinking, snoozeWorkItem, updateWorkEstimate } from "./work";

afterEach(() => vi.clearAllMocks());

describe("work API transport", () => {
  it("lists captured work and creates a name-first task", async () => {
    const item = create(WorkItemSchema, { id: "w-1", title: "Write release note" });
    client.listWorkItems.mockResolvedValueOnce(create(ListWorkItemsResponseSchema, { workItems: [item] }));
    client.createWorkItem.mockResolvedValueOnce(create(CreateWorkItemResponseSchema, { workItem: item }));

    expect(await fetchWorkItems()).toEqual([item]);
    expect(client.listWorkItems).toHaveBeenCalledWith({ scope: WorkItemListScope.ACTIVE });
    expect(await createWorkItem({ title: "Write release note", description: "Explain the workflow", remainingMinutes: 45, sourceLabel: "Planner" })).toBe(item);
    expect(client.createWorkItem).toHaveBeenCalledWith({ title: "Write release note", description: "Explain the workflow", remainingMinutes: 45, sourceLabel: "Planner" });
  });

  it("uses the mixed list only when selecting historical evidence links", async () => {
    const completed = create(WorkItemSchema, { id: "done", title: "A completed task" });
    client.listWorkItems.mockResolvedValueOnce(create(ListWorkItemsResponseSchema, { workItems: [completed] }));
    expect(await fetchWorkItemsForLinking()).toEqual([completed]);
    expect(client.listWorkItems).toHaveBeenCalledWith({});
  });

  it("requests up to 200 active candidates only for schedule composition", async () => {
    const item = create(WorkItemSchema, { id: "w-1", title: "Scheduled work" });
    client.listWorkItems.mockResolvedValueOnce(create(ListWorkItemsResponseSchema, { workItems: [item] }));
    expect(await fetchScheduleCandidates()).toEqual([item]);
    expect(client.listWorkItems).toHaveBeenCalledWith({ scope: WorkItemListScope.ACTIVE, limit: 200 });
    client.listWorkItems.mockResolvedValueOnce(create(ListWorkItemsResponseSchema, { workItems: [item] }));
    expect(await fetchExtendedScheduleCandidates()).toEqual([item]);
    expect(client.listWorkItems).toHaveBeenCalledWith({ scope: WorkItemListScope.ACTIVE, limit: 1000 });
  });

  it("rejects a mutation response without its durable item", async () => {
    client.createWorkItem.mockResolvedValueOnce(create(CreateWorkItemResponseSchema));
    await expect(createWorkItem({ title: "Missing response" })).rejects.toThrow("work item was not returned");
  });

  it("forwards the capture receipt key with the normal create command", async () => {
    client.createWorkItem.mockResolvedValueOnce(create(CreateWorkItemResponseSchema, { workItem: { id: "w-1" } }));
    await createWorkItem({ title: "Write release note", idempotencyKey: "capture-key" });
    expect(client.createWorkItem).toHaveBeenCalledWith(expect.objectContaining({ idempotencyKey: "capture-key" }));
  });

  it("reads the server-owned day projection", async () => {
    const plan = create(GetTodayPlanResponseSchema, { plannedMinutes: 45 });
    client.getTodayPlan.mockResolvedValueOnce(plan);
    expect(await fetchTodayPlan()).toBe(plan);
  });

  it("persists a deferred work item through the REST seam", async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(snoozeWorkItem({ id: "work/1", until: "2026-09-22", reason: "blocked" })).resolves.toBeUndefined();
    expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining("work%2F1/snooze"), expect.objectContaining({ method: "POST", body: JSON.stringify({ until: "2026-09-22", reason: "blocked" }) }));
  });

	it("persists completion through the REST seam", async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(completeWorkItem("work/1")).resolves.toBeUndefined();
		expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining("work%2F1/complete"), expect.objectContaining({ method: "POST" }));
	});

	it("persists an estimate change with its reason", async () => {
		const fetchMock = vi.fn().mockResolvedValueOnce(new Response(null, { status: 204 }));
		vi.stubGlobal("fetch", fetchMock);
		await expect(updateWorkEstimate({ id: "work/1", remainingMinutes: 75, reason: "scope_changed" })).resolves.toBeUndefined();
		expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining("work%2F1/estimate"), expect.objectContaining({ method: "PUT", body: JSON.stringify({ remaining_minutes: 75, reason: "scope_changed" }) }));
	});
});
