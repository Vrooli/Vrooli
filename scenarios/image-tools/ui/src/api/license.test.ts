import { afterEach, expect, it, vi } from "vitest";
import { readLicense, readOffer } from "./license";

afterEach(() => vi.unstubAllGlobals());

it.each([
  {enabled:true,batch:true,status:"free"}, {enabled:true,batch:true,status:"refunded"},
  {enabled:true,batch:false,status:"active"}, {enabled:false,batch:true,shop_origin:"https://example.test"},
  ...["javascript:a","http://shop.test","https://shop.test/pay","https://a:b@shop.test","https://shop.test?redirect=here","https://shop.test#fragment",42].map(shop_origin=>({enabled:true,batch:false,status:"free",shop_origin})),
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

it("keeps private fields and payment destinations out of cached license data",async()=>{
  vi.stubGlobal("fetch",vi.fn(()=>Promise.resolve(Response.json({enabled:true,status:"free",batch:false,shop_origin:"https://shop.test",token:"never-cache",receipt:"private"}))));
  expect(await readLicense()).toEqual({enabled:true,batch:false,status:"free",shop_origin:"https://shop.test"});
});

it("reads the public price only on request and never trusts a checkout URL from pricing",async()=>{
  const valid={price_id:"price_photo",amount_cents:4525,currency:"GBP",test:false};
  const request=vi.fn(()=>Promise.resolve(Response.json({...valid,url:"https://other.test"})));
  vi.stubGlobal("fetch",request);
  expect(await readOffer()).toEqual(valid);
  expect(request).toHaveBeenCalledWith(expect.stringMatching(/license\/offer$/),expect.objectContaining({body:"{}",method:"POST"}));
  for (const bad of [{test:1},{currency:"$"},{amount_cents:0},{amount_cents:"0"},{amount_cents:2.5},{price_id:"price_home&plan=oops"}]) {
    vi.stubGlobal("fetch",vi.fn(()=>Promise.resolve(Response.json({...valid,...bad}))));
    await expect(readOffer()).rejects.toThrow(/price/);
  }
});
