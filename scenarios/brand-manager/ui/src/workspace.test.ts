import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { describe, expect, it, vi } from "vitest";

const source = readFileSync("public/manual/workspace.js", "utf8");
function library() {
  const fetch = vi.fn((_url: string, _opts: RequestInit) =>
    Promise.resolve(new Response('{"saved":true}')),
  );
  const brand = {
    id: "a",
    name: "Original",
    apps: ["a"],
    ver: 1,
    m: { src: "original", layers: [{ name: "Mark" }] },
  };
  const B = [brand];
  const state = runInNewContext(
    source +
      `
 saved.set('a',serialize(B[0]))
 savedSettings=JSON.stringify(settingsDocument())
 ;({flushWorkspace,managed,readRoute})`,
    {
      fetch,
      B,
      safe: (fn: () => unknown) => {
        try {
          return fn();
        } catch {
          return null;
        }
      },
      clearTimeout,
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
  return { brand, B, state, fetch };
}

describe("Workspace writes", () => {
  it("uses the acknowledged revision and preserves it across a rejected edit", async () => {
    const { brand, state, fetch } = library();
    fetch.mockResolvedValueOnce(
      new Response('{"saved":true}', { headers: { ETag: '"v1"' } }),
    );
    brand.name = "First";
    await state.flushWorkspace();
    expect(fetch.mock.calls[0]?.[1].headers).toMatchObject({
      "If-None-Match": "*",
    });
    brand.name = "Second";
    fetch.mockResolvedValueOnce(new Response("Conflict", { status: 412 }));
    await expect(state.flushWorkspace()).rejects.toMatchObject({ status: 412 });
    await state.flushWorkspace();
    for (const [, request] of fetch.mock.calls.slice(1))
      expect(request.headers).toMatchObject({ "If-Match": '"v1"' });
  });
  it("leaves untouched app discoveries out of the managed library", async () => {
    const { state, fetch } = library();
    await state.flushWorkspace();
    expect(fetch).not.toHaveBeenCalled();
  });
  it("saves nested edits once and archives only managed records on undo", async () => {
    const { brand, B, state, fetch } = library();
    brand.m.layers[0]!.name = "Emblem";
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
    await state.flushWorkspace();
    expect(fetch).toHaveBeenLastCalledWith(
      "./api/v1/workspace/brands/a",
      expect.objectContaining({ body: expect.stringContaining("Latest") }),
    );
  });
});
