import dagre from "dagre";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Edge, Node } from "@xyflow/react";
import { resolveLayoutCacheOptions } from "./layout-cache-arm";
import { applyDagreLayout, resetLayoutCache } from "./layout-utils";

describe("explicit graph layout cache arms", () => {
  afterEach(() => {
    resetLayoutCache();
    vi.restoreAllMocks();
  });

  it("runs enabled and disabled arms through the same Dagre path with identical geometry", () => {
    const nodes: Node[] = [
      { id: "a", position: { x: 0, y: 0 }, data: {} },
      { id: "b", position: { x: 0, y: 0 }, data: {} },
      { id: "c", position: { x: 0, y: 0 }, data: {} },
    ];
    const edges: Edge[] = [
      { id: "a-b", source: "a", target: "b" },
      { id: "b-c", source: "b", target: "c" },
    ];
    const dagreLayout = vi.spyOn(dagre, "layout");
    const geometry = (items: Node[]) => items.map(({ id, position }) => [id, position.x, position.y]);

    resetLayoutCache();
    const enabledCold = applyDagreLayout(nodes.map((node) => ({ ...node })), edges, "hierarchical", "TB");
    expect(dagreLayout).toHaveBeenCalledTimes(1);

    const enabledHit = applyDagreLayout(nodes.map((node) => ({ ...node })), edges, "hierarchical", "TB");
    expect(dagreLayout).toHaveBeenCalledTimes(1);

    const disabled = applyDagreLayout(nodes.map((node) => ({ ...node })), edges, "hierarchical", "TB", {
      cache: "disabled",
    });
    expect(dagreLayout).toHaveBeenCalledTimes(2);
    expect(geometry(enabledHit)).toEqual(geometry(enabledCold));
    expect(geometry(disabled)).toEqual(geometry(enabledCold));
  });

  it("selects disabled only for an explicit profile arm and rejects malformed profile values", () => {
    expect(resolveLayoutCacheOptions("production", "disabled")).toEqual({ cache: "enabled" });
    expect(resolveLayoutCacheOptions("profile")).toEqual({ cache: "enabled" });
    expect(resolveLayoutCacheOptions("profile", "enabled")).toEqual({ cache: "enabled" });
    expect(resolveLayoutCacheOptions("profile", "disabled")).toEqual({ cache: "disabled" });
    expect(() => resolveLayoutCacheOptions("profile", "sometimes")).toThrow(/Unsupported/);
  });
});
