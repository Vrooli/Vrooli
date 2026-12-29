import path from "node:path";
import { afterAll, describe, expect, it, vi } from "vitest";

// server.js refuses to load without the ports the lifecycle supplies, so the
// module is imported after they are set.
vi.stubEnv("UI_PORT", "23906");
vi.stubEnv("API_PORT", "17193");
const {
  documentForAssetDetail,
  documentForAssetPreview,
  isAssetDetailRoute,
  isAssetPreviewRoute,
  resolveServerArtifact,
  RPC_UPSTREAM_TIMEOUT_MS,
  shouldProxyToApi,
} = await import("./server.js");

afterAll(() => vi.unstubAllEnvs());

describe("authoring preview", () => {
  it("uses the lifecycle snapshot independently of the production build", () => {
    const index = path.resolve("index.html");
    expect(resolveServerArtifact(["--authoring-preview", index])).toEqual({ index, preview: true });
    expect(resolveServerArtifact([])).toEqual({
      index: path.resolve("dist", "index.html"),
      preview: false,
    });
  });

  it("refuses incomplete snapshots without falling back to production", () => {
    for (const index of [
      "index.html",
      path.resolve("missing/index.html"),
      path.resolve("server.js"),
    ]) {
      expect(() => resolveServerArtifact(["--authoring-preview", index])).toThrow(/index.html/);
    }
    expect(() => resolveServerArtifact(["--authoring-preview"])).toThrow(/index.html/);
  });
});

describe("ui server route proxying", () => {
  it("forwards preview harness and runtime routes to the API before SPA fallback", () => {
    expect(shouldProxyToApi("/preview/cmp-7/harness.html")).toBe(true);
    expect(shouldProxyToApi("/preview/runtime/react@18.3.1/index.js")).toBe(true);
    expect(shouldProxyToApi("/preview/runtime/npm/lucide-react@0.424.0/index.js")).toBe(true);
  });

  it("keeps Connect-RPC forwarding without proxying normal SPA routes", () => {
    expect(
      shouldProxyToApi(
        "/vrooli.react_component_library.v1.components.ComponentsService/ListComponents",
      ),
    ).toBe(true);
    expect(shouldProxyToApi("/components")).toBe(false);
    expect(shouldProxyToApi("/previewing")).toBe(false);
    expect(shouldProxyToApi("/assets/index.js")).toBe(false);
  });

  it("lets an RPC outlast the proxy's default 15 second silence limit", () => {
    expect(RPC_UPSTREAM_TIMEOUT_MS).toBeGreaterThan(180_000);
  });

  it("claims catalog details without intercepting emitted static files", () => {
    expect(isAssetDetailRoute("/assets/cmp-7")).toBe(true);
    expect(isAssetDetailRoute("/assets/primitives.text")).toBe(true);
    expect(isAssetDetailRoute("/assets/data-display.verdict-summary")).toBe(true);
    expect(isAssetDetailRoute("/assets/react-component-library%3AuseFocusTrap")).toBe(true);
    expect(isAssetDetailRoute("/assets/index.js")).toBe(false);
    expect(isAssetDetailRoute("/assets/logo.svg")).toBe(false);
    expect(isAssetDetailRoute("/assets/cmp-7/files/source.ts")).toBe(false);
    expect(isAssetDetailRoute("/assets/a/b")).toBe(false);
  });

  it("claims the nested preview popout route", () => {
    expect(isAssetPreviewRoute("/assets/cmp-7/preview")).toBe(true);
    expect(isAssetPreviewRoute("/assets/cmp-7")).toBe(false);
    expect(isAssetPreviewRoute("/assets/cmp-7/preview/index.js")).toBe(false);
  });

  it("makes relative build assets resolve at the application root for a direct detail load", () => {
    expect(documentForAssetDetail("<html><head></head><body></body></html>")).toContain(
      '<head><base href="../">',
    );
    const directRoute = "http://localhost:21242/assets/component-id?tab=tests";
    expect(new URL("./assets/app.js", directRoute).pathname).toBe("/assets/assets/app.js");
    expect(new URL("./assets/app.js", new URL("../", directRoute)).pathname).toBe("/assets/app.js");
    expect(documentForAssetPreview("<html><head></head><body></body></html>")).toContain(
      '<head><base href="../../">',
    );
  });
});
