import { afterEach, expect, it, vi } from "vitest";
import { searchTitles } from "./search";

afterEach(() => { vi.unstubAllGlobals(); });

it("uses workspace title results with the fields required by their routes", async () => {
  const items = [
    { kind: "work", id: "work", title: "Task", source: "planner" },
    { kind: "goal", id: "goal", title: "Goal", source: "planner" },
    { kind: "commitment", id: "promise", title: "Commitment", source: "planner" },
    { kind: "milestone", id: "milestone", parent_id: "goal", title: "Milestone", source: "planner" },
    { kind: "event", id: "calendar", date: "2030-04-10", title: "Event", source: "nooch" },
    { kind: "source", id: "source", title: "Sourced task", source: "agent-work", stale: true },
  ];
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ items, has_more: true })));
  await expect(searchTitles("Task", new AbortController().signal)).resolves.toEqual({ items, has_more: true });
});

it.each([
  { kind: "milestone" },
  { kind: "event", date: 3 },
  { kind: "source", stale: "yes" },
  { kind: "unknown" },
])("rejects incomplete search results for kind $kind", async (result) => {
  const items = [{ id: "bad", title: "Incomplete result", source: "planner", ...result }];
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ items, has_more: false })));
  await expect(searchTitles("Incomplete", new AbortController().signal)).rejects.toMatchObject({ code: "invalid_response" });
});
