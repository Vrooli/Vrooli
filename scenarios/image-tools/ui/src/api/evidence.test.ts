import { create } from "@bufbuild/protobuf";
import { ListAdaptersResponseSchema } from "@vrooli/proto-types/image-tools/v1/adapters/adapters_pb";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { adaptersClient, getEvidence, listAdapters, pick, preferResult, schedule } from "./evidence";

beforeEach(() => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(new Response(null, { status: 204 }))),
  );
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("distinguishes automatic choice from looking up a pinned model", async () => {
  const report = { model_id: "cup+v2", wins: 4, picks: 5, estimated_seconds: 8, setup_bytes: 0, reason: "Ready" };
  vi.mocked(fetch).mockResolvedValueOnce(Response.json(report)).mockResolvedValueOnce(Response.json(report));
  expect(await getEvidence("object_removal")).toEqual(report);
  expect(await getEvidence("object_removal", report.model_id)).toEqual(report);
  expect(fetch).toHaveBeenNthCalledWith(
    1,
    expect.stringMatching(/\/evidence\/object_removal$/),
    expect.objectContaining({ method: "GET" }),
  );
  expect(fetch).toHaveBeenNthCalledWith(
    2,
    expect.stringMatching(/\/evidence\/object_removal\?model=cup%2Bv2$/),
    expect.objectContaining({ method: "GET" }),
  );
});

it("a blind tie differs from selecting a single Studio take", async () => {
  await pick("abc", "def", "");
  await preferResult("abc");
  const url = expect.stringMatching(/\/evidence\/pick$/);
  expect(fetch).toHaveBeenNthCalledWith(
    1,
    url,
    expect.objectContaining({ method: "POST", body: '{"left":"abc","right":"def","winner":""}' }),
  );
  expect(fetch).toHaveBeenNthCalledWith(
    2,
    url,
    expect.objectContaining({ method: "POST", body: '{"winner":"abc"}' }),
  );
});

it("encodes a job ID and reports a scheduling conflict", async () => {
  vi.mocked(fetch).mockResolvedValueOnce(Response.json({ message: "Already finished" }, { status: 409 }));
  await expect(schedule("a/b", "pause")).rejects.toThrow("Already finished");
  expect(fetch).toHaveBeenCalledWith(
    expect.stringMatching(/\/jobs\/a%2Fb\/schedule$/),
    expect.objectContaining({ method: "POST", body: '{"action":"pause"}' }),
  );
});

it("shares the adapter list between Toolkit and Studio", async () => {
  const list = vi.spyOn(adaptersClient, "listAdapters").mockResolvedValue(create(ListAdaptersResponseSchema));
  expect(await listAdapters()).toEqual([]);
  expect(list).toHaveBeenCalledWith({});
});
