import { afterEach, expect, it, vi } from "vitest";
import { searchTitles } from "./search";

afterEach(() => { vi.unstubAllGlobals(); });

it("keeps private search text out of request URLs", async () => {
  const fetch = vi.fn().mockResolvedValue(Response.json({ items: [], has_more: false }));
  vi.stubGlobal("fetch", fetch);
  const q = "private / 李 & Élodie?";
  const { signal } = new AbortController();
  await searchTitles(q, signal);
  expect(fetch).toHaveBeenCalledExactlyOnceWith(expect.stringMatching(/\/api\/v1\/search$/), {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ q }), signal, cache: "no-store",
  });
});

it("accepts every result kind with the fields it needs", async () => {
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
