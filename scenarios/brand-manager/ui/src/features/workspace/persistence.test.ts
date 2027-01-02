import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { describe, expect, it, vi } from "vitest";

import { createBrandRequest } from "../../api/brandRequest";
import { createSaveQueue } from "./saveQueue";
const source = readFileSync("src/features/workspace/persistence.js", "utf8");
function library() {
  const fetch = vi.fn((_url: RequestInfo | URL, opts?: RequestInit) =>
    Promise.resolve(
      Response.json(
        opts?.method === "DELETE" ? { archived: true } : { saved: true },
        { headers: { ETag: '"ack"' } },
      ),
    ),
  );
  const brand = {
    id: "a",
    name: "Original",
    apps: ["a"],
    ver: 1,
    m: { src: "original", layers: [{ name: "Mark" }] },
  };
  const B = [brand];
  const publishSaveStatus = vi.fn();
  const state = runInNewContext(
    source +
      `
 saved.set('a',serialize(B[0]))
 savedSettings=JSON.stringify(settingsDocument())
 ;({flushWorkspace,managed,saves,scheduleSave})`,
    {
      A: {},
      Error,
      services:{brandRequest: createBrandRequest(".", fetch),
      createSaveQueue,
      publishSaveStatus},
      B,
      serializableModel: (m: unknown) => m,
      FAM: {},
      SV: {},
      HS: {},
      MUTE: {},
      ACT: {},
      S: {},
      offT: [],
      TYPE: {},
      OUT: [],
    },
  );
  return { brand, B, state, fetch, publishSaveStatus };
}

describe("Workspace writes", () => {
  it("uses the acknowledged revision and preserves it across a rejected edit", async () => {
    const { brand, state, fetch } = library();
    fetch.mockResolvedValueOnce(
      new Response('{"saved":true}', { headers: { ETag: '"v1"' } }),
    );
    brand.name = "First";
    await state.flushWorkspace();
    expect(
      new Headers(fetch.mock.calls[0]?.[1]?.headers).get("If-None-Match"),
    ).toBe("*");
    brand.name = "Second";
    fetch.mockResolvedValueOnce(new Response("Conflict", { status: 412 }));
    await expect(state.flushWorkspace()).rejects.toMatchObject({ status: 412 });
    await expect(state.flushWorkspace()).rejects.toMatchObject({ status: 412 });
    await expect(state.saves.retry()).rejects.toMatchObject({ status: 412 });
    expect(fetch).toHaveBeenCalledTimes(2);
    for (const [, request] of fetch.mock.calls.slice(1))
      expect(new Headers(request?.headers).get("If-Match")).toBe('"v1"');
  });
  it("leaves untouched app discoveries out of the managed library", async () => {
    const { state, fetch } = library();
    await state.flushWorkspace();
    expect(fetch).not.toHaveBeenCalled();
  });
  it("saves nested edits once and archives only managed records on undo", async () => {
    const { brand, B, state, fetch } = library();
    brand.m.layers.splice(0, 1, { name: "Emblem" });
    await Promise.all([state.flushWorkspace(), state.flushWorkspace()]);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(fetch).toHaveBeenCalledWith(
      "./api/v1/workspace/brands/a",
      expect.objectContaining({
        method: "PUT",
        body: expect.stringContaining("Emblem"),
      }),
    );
    B.pop();
    await state.flushWorkspace();
    expect(fetch).toHaveBeenLastCalledWith(
      "./api/v1/workspace/brands/a",
      expect.objectContaining({ method: "DELETE" }),
    );
  });
  it("does not acknowledge a failed write and retries the latest document", async () => {
    const { brand, state, fetch } = library();
    fetch.mockResolvedValueOnce(new Response("Storage full", { status: 507 }));
    brand.name = "New";
    await expect(state.flushWorkspace()).rejects.toThrow("Storage full");
    brand.name = "Latest";
    await expect(state.flushWorkspace()).rejects.toThrow("Storage full");
    expect(fetch).toHaveBeenCalledOnce();
    await state.saves.retry();
    expect(fetch).toHaveBeenLastCalledWith(
      "./api/v1/workspace/brands/a",
      expect.objectContaining({ body: expect.stringContaining("Latest") }),
    );
  });
});

it("does not archive a brand added while an earlier PUT is in flight", async () => {
  const { brand, B, state, fetch } = library();
  brand.name = "First";
  fetch.mockImplementationOnce(() => {
    B.push({ ...brand, id: "b", name: "Second" });
    return Promise.resolve(
      Response.json({ saved: true }, { headers: { ETag: '"a1"' } }),
    );
  });
  await state.flushWorkspace();
  await state.flushWorkspace();
  expect(
    fetch.mock.calls.map(([url, options]) => [url, options?.method]),
  ).toEqual([
    ["./api/v1/workspace/brands/a", "PUT"],
    ["./api/v1/workspace/brands/b", "PUT"],
  ]);
});

it.each([
  [{ saved: false }, '"v1"'],
  [{ saved: true }, ""],
  [{ archived: true }, '"v1"'],
] as const)(
  "refuses incomplete confirmation %j with tag %s",
  async (data, tag) => {
    const { brand, state, fetch, publishSaveStatus } = library();
    brand.name = "In doubt";
    fetch.mockResolvedValueOnce(
      Response.json(data, { headers: { ETag: tag } }),
    );
    await expect(state.flushWorkspace()).rejects.toThrow(/did not confirm/);
    expect(state.saves.dirty).toBe(true);
    expect(publishSaveStatus).toHaveBeenLastCalledWith(
      expect.objectContaining({ state: "blocked" }),
    );
    await expect(state.flushWorkspace()).rejects.toThrow(/did not confirm/);
    await expect(state.saves.retry()).rejects.toThrow(/did not confirm/);
    expect(fetch).toHaveBeenCalledOnce();
  },
);

it("stops queued writes and automatic retries after a conflict", async () => {
  vi.useFakeTimers();
  try {
    const { brand, state, fetch, publishSaveStatus } = library();
    brand.name = "Changes";
    fetch.mockResolvedValueOnce(
      Response.json(
        { code: "revision_conflict", message: "Changed elsewhere" },
        { status: 412 },
      ),
    );
    const results = await Promise.allSettled([
      state.flushWorkspace(),
      state.flushWorkspace(),
    ]);
    expect(results.map((r) => r.status)).toEqual(["rejected", "rejected"]);
    state.scheduleSave();
    await vi.advanceTimersByTimeAsync(1000);
    expect(fetch).toHaveBeenCalledOnce();
    expect(state.saves.dirty).toBe(true);
    expect(publishSaveStatus.mock.calls.map(([s]) => s.state)).toEqual([
      "saving",
      "blocked",
    ]);
  } finally {
    vi.useRealTimers();
  }
});
