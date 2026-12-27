import { afterEach, describe, expect, it, vi } from "vitest";

import { stepsApi } from "./steps";

vi.mock("./client", () => ({
  restApiUrl: (path: string) => path,
  uploadFile: () => fetch("/upload"),
  decodeApiError: () => Promise.resolve(new Error("denied")),
}));

const picture = {
  id: "p", title: "First idea", revision: "v", kind: "draft", created_at: "2026", status: "draft",
  versions: [{ revision: "v", created_at: "2026" }], steps: [{ id: "one", tool: "adjust" }],
};

function reply(body: unknown) {
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response(JSON.stringify(body)))));
}

afterEach(() => vi.unstubAllGlobals());

it("reads the exact active job and rejects a malformed action target", async () => {
  const job = {id:"j/1",state:"running",progress:42};
  reply({items:[{...picture,status:"running",active_job:job}]});
  const [loaded] = await stepsApi.list({job_id:job.id});
  expect(fetch).toHaveBeenCalledWith("/steps?job_id=j%2F1",expect.anything());
  expect(loaded?.active_job).toEqual(job);
  for (const bad of [{id:false}, {id:""}, {state:"error"}, {progress:-2}, {start_after:[]}]){
    reply({...picture,status:"running",active_job:{...job,...bad}});
    await expect(stepsApi.load("p")).rejects.toThrow("saved picture");
  }
});

describe("saved step responses", () => {
  it("reads pictures and matching keep receipts", async () => {
    reply(picture);
    await expect(stepsApi.load("p")).resolves.toEqual(picture);
    reply({items: [picture]});
    await expect(stepsApi.list()).resolves.toEqual([picture]);
    reply({ref: "out/x"});
    await expect(stepsApi.keep("out/x")).resolves.toEqual({ref: "out/x"});
  });

  it("rejects malformed versions and cover flags before displaying pixels", async () => {
    reply({...picture, versions: [null]});
    await expect(stepsApi.load("p")).rejects.toThrow("saved picture");
    reply({items: [{...picture, steps: [{...picture.steps[0], cover: "false"}]}]});
    await expect(stepsApi.list()).rejects.toThrow("saved pictures");
  });

  it("rejects an incomplete upload or mismatched keep receipt", async () => {
    reply({ref: "out/y"});
    await expect(stepsApi.upload(new Blob(["source"]))).rejects.toThrow("uploaded file");
    await expect(stepsApi.keep("out/x")).rejects.toThrow("saved result");
  });
});

it("accepts batch work only with both a prior revision and a readable picture", async () => {
  reply({before:"v0", picture});
  await expect(stepsApi.batch("p", picture.steps)).resolves.toEqual({before:"v0",picture});
  reply({before:0, picture});
  await expect(stepsApi.batch("p", picture.steps)).rejects.toThrow("changed photo");
  reply({before:"v0", picture:{...picture,input_cover:"false"}});
  await expect(stepsApi.batch("p", picture.steps)).rejects.toThrow("changed photo");
});

it("encodes graph commands and sends only editable choices", async () => {
  const calls: { url: string; options: RequestInit }[] = [];
  vi.stubGlobal("fetch", vi.fn((url:string, options:RequestInit) => {
    calls.push({url, options});
    return Promise.resolve(Response.json(url.includes("?kind=") ? {items:[picture]} : picture));
  }));
  const step = { id:"one", tool:"adjust", params:{brightness:8}, result_ref:"out/old", cover:true, slow:false };
  await stepsApi.list({kind:"picture",photo_id:"path/a"});
  const {signal}=new AbortController();
  await stepsApi.load("p/1","v+2",signal);
  expect(calls[1]?.options.signal).toBe(signal);
  await stepsApi.create({title:"Edited",steps:[step]});
  await stepsApi.update("p/1",{base_revision:"v2",steps:[]});
  await stepsApi.restore("p/1","v1");
  await stepsApi.render("p/1","v1");
  await stepsApi.render("p/1","v2",true);
  await stepsApi.preview("library:a",step);
  await stepsApi.preview("library:a",step,128);
  expect(calls.map(c => [c.options.method,c.url])).toEqual([
    ["GET","/steps?kind=picture&photo_id=path%2Fa"],["GET","/steps/p%2F1?revision=v%2B2"],
    ["POST","/steps"],["PUT","/steps/p%2F1"],["POST","/steps/p%2F1/restore"],
    ["POST","/steps/p%2F1/render"],["POST","/steps/p%2F1/render"],["POST","/steps/preview"],["POST","/steps/preview"],
  ]);
  expect(calls.every(c => c.options.cache === "no-store")).toBe(true);
  expect(calls[2]?.options.body).toBe(JSON.stringify({title:"Edited",steps:[{id:"one",tool:"adjust",params:{brightness:8}}]}));
  expect(calls[5]?.options.body).toBe(JSON.stringify({revision:"v1",remake:false}));
  expect(calls[6]?.options.body).toBe(JSON.stringify({revision:"v2",remake:true}));
  expect(calls[7]?.options.body).toContain('"max_edge":256');
  expect(calls[8]?.options.body).toContain('"max_edge":128');
});

it("reads image dimensions and validates the result and version histories", async () => {
  const asset = {ref:"in/a",width:3,height:2,mime:"image/png"};
  reply(asset);
  await expect(stepsApi.upload(new Blob(["png"]))).resolves.toEqual(asset);
  const result = {ref:"out/a",recipe:"made",cover:true};
  const good = {...picture,steps:[{...picture.steps[0],results:[result]}]};
  reply(good);
  await expect(stepsApi.load("one")).resolves.toEqual(good);
  for (const invalid of [{...result,ref:0}, {...result,recipe:[]}, {...result,cover:1}, null]) {
    reply({...picture,steps:[{...picture.steps[0],results:[invalid]}]});
    await expect(stepsApi.load("one")).rejects.toThrow("saved picture");
  }
  reply({...picture,versions:[{...picture.versions[0],cover:"no"}]});
  await expect(stepsApi.load("one")).rejects.toThrow("saved picture");
});

it("keeps server errors from uploads, previews and edits intact", async () => {
  vi.stubGlobal("fetch",vi.fn(() => Promise.resolve(new Response("",{status:403}))));
  await expect(stepsApi.create({steps:[]})).rejects.toThrow("denied");
  await expect(stepsApi.upload(new Blob(["image"]))).rejects.toThrow("denied");
  await expect(stepsApi.preview("in/a",{id:"one",tool:"adjust"})).rejects.toThrow("denied");
});
