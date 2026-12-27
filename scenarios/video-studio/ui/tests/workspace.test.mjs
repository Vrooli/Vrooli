import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

test("only changed records are saved and subsequent edits use the returned revision", async () => {
  const writes = [];
  const indicator = {};
  let flush;
  const browser = vm.createContext({
    window: { addEventListener() {} },
    document: { addEventListener() {}, getElementById: () => indicator },
    setTimeout: callback => { flush = callback },
    clearTimeout() {},
    fetch: async (_, options) => {
      const body = JSON.parse(options.body);
      writes.push(body);
      return { ok: true, json: async () => ({revision: body.revision+1}) };
    }
  });
  vm.runInContext(readFileSync(new URL("../public/workspace.js", import.meta.url),"utf8"), browser);
  vm.runInContext("store.opened={layers:[]}; store.studies={one:1}; save('studies')",browser);
  await flush();
  vm.runInContext("store.studies.one=2; save('studies')",browser);
  await flush();
  assert.deepEqual(writes, [
    {key:"studies",value:{one:1},revision:0},
    {key:"studies",value:{one:2},revision:1}
  ]);
  assert.equal(indicator.hidden,true);
});
