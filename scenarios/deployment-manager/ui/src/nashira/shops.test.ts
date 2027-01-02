import { it, vi, expect, afterEach } from "vitest";
import { request, readShops, status } from "./shops";
afterEach(() => vi.unstubAllGlobals());
it("orders registered shops first and scopes reads to an encoded destination", async () => {
  const fetcher = vi
    .fn<typeof fetch>()
    .mockResolvedValue(
      Response.json({ shops: [{ id: "future" }, { id: "ios" }] }),
    );
  vi.stubGlobal("fetch", fetcher);
  expect((await readShops("a&b", "d?")).shops).toEqual([
    { id: "ios", parts: [], actions: [] },
    { id: "future", parts: [], actions: [] },
  ]);
  expect(fetcher).toHaveBeenCalledWith(
    expect.stringContaining("shops?app=a%26b&platform=linux&profile=d%3F"),
    expect.objectContaining({ cache: "no-store" }),
  );
  expect(fetcher.mock.calls[0]?.[1]?.signal).toBeInstanceOf(AbortSignal);
  expect(status("In review").label).toBe("In review");
  expect(status("unknown").label).toBe("Not sure");
});
it.each([401, 403])("preserves workspace recovery for %i", async (code) => {
  vi.stubGlobal(
    "fetch",
    vi
      .fn()
      .mockResolvedValue(
        Response.json({ recovery_url: "/access" }, { status: code }),
      ),
  );
  await expect(readShops("")).rejects.toMatchObject({
    signedOut: code === 401,
    recovery: "/access",
  });
});
it("keeps denied writes, unreadable errors and malformed catalogues distinct", async () => {
  const fetcher = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json({ message: "Denied" }, { status: 403 }),
    )
    .mockResolvedValueOnce(
      Response.json({ error: "Conflict" }, { status: 409 }),
    )
    .mockResolvedValueOnce(new Response("offline", { status: 502 }))
    .mockResolvedValueOnce(Response.json({}));
  vi.stubGlobal("fetch", fetcher);
  await expect(request("office", { revision: 1 }, "PUT")).rejects.toThrow(
    "Denied",
  );
  expect(fetcher).toHaveBeenCalledWith(
    expect.stringContaining("/office"),
    expect.objectContaining({ method: "PUT", body: '{"revision":1}' }),
  );
  await expect(request("office", {})).rejects.toThrow("Conflict");
  await expect(readShops("")).rejects.toThrow("502");
  await expect(readShops("")).rejects.toThrow("could not be read");
});

it.each([
  [412, "repair_approval_pending", /needs your approval/],
  [403, "repair_refused", /declined the task/],
] as const)("redacts owner detail for repair response %i", async (status, code, message) => {
  const fetcher = vi.fn().mockResolvedValue(
    Response.json({ code, error: "private detail" }, { status }),
  );
  vi.stubGlobal("fetch", fetcher);
  const result = request("shopper/repair", { walk_id: "walk" });
  await expect(result).rejects.toThrow(message);
  await expect(result).rejects.not.toThrow("private detail");
  expect(fetcher).toHaveBeenCalledTimes(1);
});
