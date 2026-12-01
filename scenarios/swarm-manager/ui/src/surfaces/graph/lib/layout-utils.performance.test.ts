import { createHash } from "node:crypto";
import { describe, expect, it } from "vitest";
import type { Edge, Node } from "@xyflow/react";
import { applyDagreLayout, resetLayoutCache } from "./layout-utils";

/** Reproducible source-level screen: cold Dagre vs the existing topology cache. */
describe("graph layout cache mechanism screen", () => {
  it("compares 30 paired cold and cache-hit layouts with identical geometry", () => {
    const nodes: Node[] = Array.from({ length: 500 }, (_, i) => ({
      id: `n${String(i).padStart(4, "0")}`,
      position: { x: 0, y: 0 },
      data: {},
    }));
    const nodeIds = nodes.map(({ id }) => id);
    const edges: Edge[] = [];
    for (let i = 0; i < nodes.length && edges.length < 800; i++) {
      for (const offset of [1, 4]) {
        if (i + offset < nodes.length && edges.length < 800) {
          edges.push({ id: `${nodeIds[i]}->${nodeIds[i + offset]}`, source: nodeIds[i], target: nodeIds[i + offset] });
        }
      }
    }
    expect(edges).toHaveLength(800);
    expect(edges.every(({ source, target }) => nodeIds.includes(source) && nodeIds.includes(target))).toBe(true);
    const inputFingerprint = createHash("sha256")
      .update(JSON.stringify({ nodes: nodes.map(({ id }) => id), edges: edges.map(({ source, target }) => [source, target]) }))
      .digest("hex");

    const runPair = () => {
      resetLayoutCache();
      const coldStart = performance.now();
      const baseline = applyDagreLayout(nodes.map((node) => ({ ...node })), edges, "hierarchical", "TB");
      const baselineMs = performance.now() - coldStart;
      const cacheStart = performance.now();
      const candidate = applyDagreLayout(nodes.map((node) => ({ ...node })), edges, "hierarchical", "TB");
      const candidateMs = performance.now() - cacheStart;
      const geometry = (items: Node[]) => items.map(({ id, position }) => [id, position.x, position.y]);
      expect(geometry(candidate)).toEqual(geometry(baseline));
      expect(new Set(candidate.map(({ id }) => id)).size).toBe(500);
      expect(candidate.every(({ position }) => Number.isFinite(position.x) && Number.isFinite(position.y))).toBe(true);
      return { baselineMs, candidateMs };
    };

    for (let i = 0; i < 3; i++) runPair(); // warm runtime/JIT; discard
    const pairs = Array.from({ length: 30 }, runPair);
    const summarize = (values: number[]) => {
      const sorted = [...values].sort((a, b) => a - b);
      return {
        median_ms: sorted[Math.floor(sorted.length / 2)],
        p95_ms: sorted[Math.ceil(sorted.length * 0.95) - 1],
      };
    };
    const baseline = summarize(pairs.map(({ baselineMs }) => baselineMs));
    const candidate = summarize(pairs.map(({ candidateMs }) => candidateMs));
    const result = {
      schema: "mb15.layout-cache-mechanism-screen.v1",
      classification: "source_algorithm_screen_only",
      task_family_qualification: "unqualified",
      pairs: pairs.length,
      warmup_pairs_discarded: 3,
      fixture: { nodes: nodes.length, edges: edges.length, input_sha256: inputFingerprint },
      owner_function: "swarm-manager/ui applyDagreLayout",
      baseline: "reset cache; call production Dagre path on fresh node objects",
      candidate: "prime from paired baseline; call production content-cache path on fresh node objects",
      correctness: "all 30 candidate geometries exactly matched paired baseline; IDs unique; coordinates finite",
      baseline_latency: baseline,
      candidate_latency: candidate,
      median_reduction_percent: Number(((1 - candidate.median_ms / baseline.median_ms) * 100).toFixed(2)),
      excluded_metrics: ["browser input-to-paint", "end-to-end task latency", "process-tree CPU/RSS", "bytes", "model/tool cost"],
      live_performance_samples: 0,
      promotion: "not permitted; complete admitted task-family showcase required",
    };
    console.log(`MB15_LAYOUT_SCREEN ${JSON.stringify(result)}`);
    expect(pairs).toHaveLength(30);
  });
});
