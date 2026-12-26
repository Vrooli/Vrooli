import { afterEach, expect, it, vi } from "vitest";
import { readLicense } from "./license";

afterEach(() => vi.unstubAllGlobals());

it.each([
  null, true, {}, {enabled: false}, {enabled: false,batch:false}, {enabled:true,batch:1},
  {enabled:true,batch:true}, {enabled:true,batch:true,status:"changed"},
  {enabled:true,batch:true,status:"active",updates_through:"never"},
  {enabled:true,batch:true,status:"active",updates_through:1},
])("rejects an unreadable desktop status (%j)", async (payload) => {
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(Response.json(payload))));
  await expect(readLicense()).rejects.toThrow("Could not check");
});

it("limits the file before reading or sending it", async () => {
  const request = vi.fn();
  vi.stubGlobal("fetch", request);
  await expect(readLicense(new File([new Uint8Array(65537)], "huge"))).rejects.toThrow("Choose");
  expect(request).not.toHaveBeenCalled();
});
