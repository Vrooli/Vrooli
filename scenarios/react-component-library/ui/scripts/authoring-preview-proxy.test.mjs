import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { authoringApiProxy } from "./authoring-preview-proxy.mjs";

describe("authoring preview API proxy", () => {
  it("routes workbench APIs, health, preview and Connect RPC to the selected lifecycle API", () => {
    const proxy = authoringApiProxy("17144");
    assert.deepEqual(Object.keys(proxy), ["/api", "/health", "/preview", "^/vrooli\\."]);
    for (const route of Object.keys(proxy)) {
      assert.equal(proxy[route].target, "http://127.0.0.1:17144");
      assert.equal(proxy[route].changeOrigin, true);
    }
  });

  it("leaves ordinary Vite usage without an API proxy when lifecycle has no API port", () => {
    assert.equal(authoringApiProxy(undefined), undefined);
    assert.equal(authoringApiProxy("  "), undefined);
  });
});
