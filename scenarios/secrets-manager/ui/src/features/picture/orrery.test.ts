import { afterEach, expect, it, vi } from "vitest";
import type { Scene, InstancedMesh } from "three";
import { layout, wilderness } from "./worlds";
import { renderWorlds } from "./orrery";
import type { PictureModel, PicturePlanet } from "./picture";

const gpu = vi.hoisted(() => ({ draw: vi.fn<(scene: Scene) => void>(), dispose: vi.fn(), size: vi.fn() }));
vi.mock("three", async (importOriginal) => ({
  ...(await importOriginal<typeof import("three")>()),
  WebGLRenderer: class {
    render = gpu.draw;
    dispose = gpu.dispose;
    setSize = gpu.size;
  },
}));
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const planet: PicturePlanet = {
  id: "agent",
  name: "Worker",
  status: "named",
  kind: "planet",
  asking: 1,
  doors: [{ name: "A", shape: "arched", rings: true }],
  where: "",
};
it("groups large crews, keeps positions through reordering, and frees departed slots", () => {
  const slots = new Map<string, number>();
  const planets = Array.from({ length: 40 }, (_, i) => ({ ...planet, id: String(i) }));
  const first = layout(planets.slice(0, 10), slots);
  expect(layout(planets.slice(0, 10).reverse(), slots).reverse()).toEqual(first);
  const groups = layout(planets, slots);
  expect(slots.size).toBeLessThanOrEqual(12);
  expect(groups.flatMap((w) => w.planet.doors)).toHaveLength(40);
  expect(new Set(groups.map((w) => w.x + "," + w.y)).size).toBe(groups.length);
});

it("batches doors at 240, suspends rendering in hidden tabs, and releases GPU resources", () => {
  const canvas = document.createElement("canvas");
  Object.defineProperty(canvas, "clientWidth", { value: 500 });
  const disconnect = vi.fn();
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe = vi.fn();
      disconnect = disconnect;
    },
  );
  const model: PictureModel = {
    star: {
      doors: Array.from({ length: 300 }, (_, index) => ({
        name: String(index),
        rings: false,
        shape: index % 2 ? "wide" : "folded",
      })),
    },
    planets: [planet, { ...planet, id: "new", kind: "rocket" }, { ...planet, id: "idle", asking: 0 }],
    asking: [],
    train: planet.doors,
  };
  const teardown = renderWorlds(canvas, model, layout(model.planets, new Map<string, number>()));
  const batches = gpu.draw.mock.calls[0]?.[0].children.filter((c) => c.type === "Mesh") as InstancedMesh[];
  expect(batches.length).toBeLessThanOrEqual(6);
  expect(batches.reduce((sum, m) => sum + m.count, 0)).toBeGreaterThan(1000);
  expect(gpu.size).toHaveBeenCalledWith(500, 500, false);
  const visibility = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
  document.dispatchEvent(new Event("visibilitychange"));
  expect(gpu.draw).toHaveBeenCalledTimes(1);
  visibility.mockReturnValue(false);
  document.dispatchEvent(new Event("visibilitychange"));
  expect(gpu.draw).toHaveBeenCalledTimes(2);
  teardown();
  expect(disconnect).toHaveBeenCalled();
  expect(gpu.dispose).toHaveBeenCalled();
});

// [REQ:SEC-LIVE-001]
it("only lights occupied doors and draws landmarks after jobs finish", () => {
  const canvas = document.createElement("canvas");
  Object.defineProperty(canvas, "clientWidth", { value: 390 });
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe = vi.fn();
      disconnect = vi.fn();
    },
  );
  function draw(finishedJobs: number, inside: boolean) {
    const planets = [{ ...planet, finishedJobs, doors: planet.doors.map((door) => ({ ...door, inside })) }];
    const model = { star: { doors: [] }, planets, asking: [], train: [] };
    const teardown = renderWorlds(canvas, model, layout(planets, new Map()));
    const scene = gpu.draw.mock.lastCall?.[0];
    const parts = scene?.children.filter((c) => c.type === "Mesh") as InstancedMesh[];
    const count = parts.reduce((total, m) => total + m.count, 0);
    teardown();
    return count;
  }
  expect(draw(0, true)).toBeGreaterThan(draw(0, false));
  expect(draw(4, false)).toBeGreaterThan(draw(0, false));
  expect(draw(100, true)).toBe(draw(4, true));
});

it("animates a visible world and pauses for motion preferences", () => {
  const canvas = document.createElement("canvas");
  Object.defineProperty(canvas, "clientWidth", { value: 390 });
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe = vi.fn();
      disconnect = vi.fn();
    },
  );
  const preference = { matches: false };
  vi.stubGlobal("matchMedia", () => preference);
  const frame = vi.fn<(cb: FrameRequestCallback) => number>().mockReturnValue(20);
  vi.stubGlobal("requestAnimationFrame", frame);
  const model = { star: { doors: [] }, planets: [planet], asking: [], train: [] };
  const teardown = renderWorlds(canvas, model, layout(model.planets, new Map()));
  const initial = gpu.draw.mock.calls.length;
  frame.mock.lastCall?.[0](20);
  expect(gpu.draw).toHaveBeenCalledTimes(initial);
  frame.mock.lastCall?.[0](100);
  expect(gpu.draw).toHaveBeenCalledTimes(initial + 1);
  preference.matches = true;
  frame.mock.lastCall?.[0](180);
  expect(gpu.draw).toHaveBeenCalledTimes(initial + 1);
  teardown();
});

it("fills seven sites without inventing agents or counting a passing rocket as settled", () => {
  const slots = new Map<string, number>();
  for (let n = 0; n <= 12; n++) {
    const people = Array.from({ length: n }, (_, i) => ({ ...planet, id: String(i) }));
    const worlds = layout(people, slots);
    const bare = wilderness(worlds);
    expect(worlds).toHaveLength(n);
    expect(slots.size).toBe(n);
    expect(bare).toHaveLength(Math.max(0, 7 - n));
    expect(new Set([...worlds, ...bare].map(w => w.slot)).size).toBe(Math.max(7, n));
  }
  expect(wilderness(layout([{ ...planet, kind: "rocket" }], slots))).toHaveLength(7);
});
