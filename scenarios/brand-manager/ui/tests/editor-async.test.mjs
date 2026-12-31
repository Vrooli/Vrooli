import { afterEach, expect, test, vi } from "vitest";
import { createContext, runInContext } from "node:vm";
import { featureSource } from "../scripts/editor-module.mjs";

// Keep the DOM and production scripts together. Pause just the image or GPU
// operation being tested, so out-of-order completion needs no timers or sleeps.
function editor(markup = "") {
  document.body.innerHTML = '<main id="m">' + markup + "</main>";
  class Observer {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  const pixels = new Uint8ClampedArray(432 * 432 * 4);
  pixels[(216 * 432 + 216) * 4 + 3] = 255;
  const ui = createContext({
    pixels,
    shotC: vi.fn().mockResolvedValue({
      getContext: () => ({ getImageData: () => ({ data: pixels }) }),
    }),
    document,
    devicePixelRatio: 1,
    performance,
    IntersectionObserver: Observer,
    ResizeObserver: Observer,
    addEventListener() {},
    requestAnimationFrame() {
      return 1;
    },
    A: {},
    SV: { fin: "enamel" },
    R: { mode: "adjust", ly: "a" },
    cur: {
      id: "studio",
      m: {
        src: "source",
        size: 0.5,
        bg: { kind: "solid" },
        layers: [{ id: "a" }, { id: "b" }],
      },
    },
    symIo: { layer: "symbol", shape: false },
    push: vi.fn(),
    say: vi.fn(),
    draw: vi.fn(),
    scheduleSave: vi.fn(),
    Engine: {
      mix: () => "#eeeeee",
      lum: () => 0.8,
      seen: vi.fn().mockResolvedValue(0.8),
      inner: vi.fn().mockResolvedValue({ share: 0.8, peak: 0.8 }),
      draw: vi.fn().mockResolvedValue(undefined),
    },
    Scene: {
      ok: true,
      sets: new Map(),
      soft: () => false,
      skin: vi.fn().mockResolvedValue({ L: [] }),
    },
  });
  runInContext(
    featureSource([
      "shell/elements",
      "artwork/drawing",
      "artwork/lighting",
      "artwork/stage",
      "artwork/bench",
      "artwork/handles",
      "artwork/analysis",
      "artwork/layers",
      "exports/formats",
    ]),
    ui,
  );
  return ui;
}
afterEach(() => document.body.replaceChildren());

test("an old measurement failure cannot replace a newer dark tab result", async () => {
  const ui = editor('<ul id="ms"></ul>');
  const panel = document.querySelector("#ms");
  const first = Promise.withResolvers();
  ui.Engine.seen
    .mockReturnValueOnce(first.promise)
    .mockResolvedValueOnce(0.5)
    .mockResolvedValueOnce(0.9)
    .mockResolvedValueOnce(0.02);
  const pending = ui.measure();
  expect(panel.getAttribute("aria-busy")).toBe("true");
  await ui.measure();
  first.reject(Error("Old image"));
  await pending;
  expect(panel.hasAttribute("aria-busy")).toBe(false);
  expect(panel.textContent).toContain("Almost vanishes in a dark browser tab");
  expect(panel.textContent).not.toContain("Old image");
  expect(ui.Engine.seen).toHaveBeenLastCalledWith(ui.cur.m, "#202124", 16, {});
});

test("incomplete analysis offers retry and checks the same artwork used at approval", async () => {
  const ui = editor('<ul id="ms"></ul>');
  ui.Engine.lum = () => 0.01;
  ui.Engine.inner.mockResolvedValueOnce({});
  await ui.measure();
  expect(document.querySelector("#ms [role=alert]").textContent).toMatch(
    /incomplete/,
  );
  expect(document.querySelector("#ms button").dataset.a).toBe(
    "retryMeasurements",
  );
  await ui.A.retryMeasurements();
  expect(ui.Engine.seen).toHaveBeenLastCalledWith(ui.cur.m, "#202124", 16, {
    ...ui.symIo,
    size: 1,
  });
  expect(document.querySelector("#ms").textContent).toContain(
    "Still reads at 16 pixels",
  );
  expect(document.querySelector("#ms [role=alert]")).toBeNull();
});

test("automatic layer detection cannot overwrite edits or apply masks for an older tolerance", async () => {
  const ui = editor();
  const m = ui.cur.m;
  delete m.layers;
  ui.Engine.layersFor = vi.fn().mockResolvedValue([{ id: "detected" }]);
  const pending = ui.findLayers(ui.cur);
  m.tol = 0.7;
  expect(await pending).toBe(false);
  expect(m.layers).toBeUndefined();
  const retry = ui.findLayers(ui.cur);
  m.layers = [{ id: "manual" }];
  expect(await retry).toBe(false);
  expect(m.layers).toEqual([{ id: "manual" }]);
  expect(m._autoLayers).toBeUndefined();
});

test("a second tap wins even if the first mask comes back last", async () => {
  const ui = editor('<div class="stage"></div>');
  const first = Promise.withResolvers();
  ui.Engine.mk = () => ({
    getContext: () => ({ getImageData: () => ({ data: [0, 0, 0, 255] }) }),
  });
  ui.Engine.draw.mockReturnValueOnce(first.promise);
  ui.A.ly = vi.fn();
  const stage = document.querySelector(".stage");
  const pending = ui.pickArtwork(stage, ui.cur, ui.hit, 0.2, 0.2);
  await ui.pickArtwork(stage, ui.cur, ui.hit, 0.8, 0.8);
  first.resolve();
  await pending;
  expect(ui.A.ly).toHaveBeenCalledOnce();
  expect(ui.A.ly).toHaveBeenCalledWith("b");
});

test("a pending remove-piece action never writes through a replaced editor", async () => {
  const ui = editor('<div class="stage"></div>');
  const stage = document.querySelector(".stage");
  const labels = new Int32Array(100);
  ui.Engine.N = 10;
  ui.Engine.getSplit = async () => ({ labels, parts: [{}, {}] });
  ui.Engine.getSym = async () => ({ box: [0, 0, 10, 10] });
  const pending = ui.pickArtwork(stage, ui.cur, ui.piece, 0.5, 0.5);
  stage.remove();
  await pending;
  expect(ui.push).not.toHaveBeenCalled();
  expect(ui.cur.m.drop).toBeUndefined();
  expect(ui.scheduleSave).not.toHaveBeenCalled();
  document.querySelector("#m").append(stage);
  await ui.pickArtwork(stage, ui.cur, ui.piece, 0.5, 0.5);
  expect(ui.cur.m.drop).toEqual([55]);
  expect(ui.scheduleSave).toHaveBeenCalledOnce();
});

function icons(ui, count = 1) {
  document.querySelector("#m").innerHTML = Array.from({ length: count }, () =>
    runInContext("icon(cur.m,32)", ui),
  ).join("");
  return [...document.querySelectorAll("canvas")];
}

test("one retry notice covers broken sizes without swallowing export failures", async () => {
  const ui = editor();
  const canvases = icons(ui, 3);
  ui.Engine.draw
    .mockRejectedValueOnce(Error("Image unavailable"))
    .mockRejectedValueOnce(Error("Image unavailable"));
  await Promise.all(canvases.map(ui.paint1));
  expect(document.querySelectorAll("[role=alert]")).toHaveLength(1);
  expect(document.querySelectorAll("[data-preview-error]")).toHaveLength(2);
  await document.querySelector("[role=alert] button").onclick();
  expect(ui.Engine.draw).toHaveBeenCalledTimes(5);
  expect(document.querySelector("[role=alert]")).toBeNull();
  ui.Engine.draw.mockRejectedValueOnce(Error("Decode failed"));
  await expect(ui.drawAny(canvases[0], ui.cur.m)).rejects.toThrow(
    "Decode failed",
  );
});

test("a slow original never paints over a newer preview", async () => {
  const ui = editor();
  Object.assign(ui.cur.m, { whole: 1, bare: true });
  const [canvas] = icons(ui);
  const g = { clearRect: vi.fn(), save() {}, restore() {}, drawImage: vi.fn() };
  canvas.getContext = () => g;
  const first = Promise.withResolvers();
  const latest = { width: 32 };
  ui.Engine.load = vi
    .fn()
    .mockReturnValueOnce(first.promise)
    .mockResolvedValueOnce(latest);
  const pending = ui.paint1(canvas);
  expect(canvas.getAttribute("aria-busy")).toBe("true");
  await ui.paint1(canvas);
  first.resolve({ width: 32 });
  await pending;
  expect(g.drawImage).toHaveBeenCalledOnce();
  expect(g.drawImage.mock.calls[0][0]).toBe(latest);
  expect(canvas.hasAttribute("aria-busy")).toBe(false);
});

function stage(ui, gauge) {
  document.querySelector("#m").innerHTML =
    '<div class="stage">' +
    runInContext('stageIn(cur,"<span></span>")', ui) +
    "</div>";
  return ui.mount(document.querySelector(".stage"), ui.cur, {
    m: () => ui.cur.m,
    g: gauge,
  });
}

test("a failed stage measurement hides the old handles and retry uses the latest geometry", async () => {
  const ui = editor();
  const first = Promise.withResolvers();
  const read = vi
    .fn()
    .mockReturnValueOnce(first.promise)
    .mockRejectedValueOnce(Error("Offline"))
    .mockResolvedValueOnce({ w: 80 });
  const mounted = stage(ui, read);
  await Promise.resolve();
  await mounted.load();
  expect(mounted.gauge()).toBeNull();
  expect(document.querySelector("[role=alert]").textContent).toContain(
    "resize handles",
  );
  await document.querySelector("[role=alert] button").onclick();
  first.resolve({ w: 40 });
  await first.promise;
  expect(mounted.gauge()).toEqual({ w: 80 });
  expect(document.querySelector("[role=alert]")).toBeNull();
});

test("a remount serializes writes to shared textures and reports a failed finish on the current stage only", async () => {
  const ui = editor();
  const first = Promise.withResolvers();
  const started = Promise.withResolvers();
  const second = Promise.withResolvers();
  ui.Scene.skin
    .mockImplementationOnce(() => {
      started.resolve();
      return first.promise;
    })
    .mockImplementationOnce(() => {
      second.resolve();
      throw Error("GPU unavailable");
    });
  stage(ui, () => ({ w: 80 }));
  await started.promise;
  stage(ui, () => ({ w: 60 }));
  await Promise.resolve();
  expect(ui.Scene.skin).toHaveBeenCalledOnce();
  first.resolve({ L: [] });
  await second.promise;
  await vi.waitFor(() =>
    expect(document.querySelector("[role=alert]")?.textContent).toContain(
      "flat previews",
    ),
  );
  await document.querySelector("[role=alert] button").onclick();
  expect(ui.Scene.skin).toHaveBeenCalledTimes(3);
  expect(document.querySelector("[role=alert]")).toBeNull();
});

test("the Android check measures the exported foreground, including shifted layers and empty masks", async () => {
  const ui = editor('<ul id="ms"></ul>');
  const panel = document.querySelector("#ms");
  await ui.measure();
  expect(ui.shotC).toHaveBeenCalledWith(ui.cur, 432, {
    layer: "symbol",
    shape: false,
    fit: 0.56,
  });
  expect(panel.textContent).toContain("fits the circular guide");
  ui.pixels[3] = 255;
  await ui.measure();
  expect(panel.textContent).toContain("falls outside the guide");
  ui.pixels.fill(0);
  await ui.measure();
  expect(panel.textContent).toContain("foreground is empty");
  ui.shotC.mockRejectedValueOnce(Error("Texture missing"));
  await ui.measure();
  expect(panel.textContent).toContain("Texture missing");
  expect(panel.textContent).toContain("Still reads at 16 pixels");
});

test("a pending layer split leaves the operator's new position intact", async () => {
  const ui = editor('<button data-a="lsplit">Split into pieces</button>');
  const button = document.querySelector("button");
  ui.Engine.splitLayer = vi
    .fn()
    .mockResolvedValue([{ id: "upper" }, { id: "lower" }]);
  const pending = ui.A.lsplit();
  expect(button.disabled).toBe(true);
  expect(button.textContent).toBe("Splitting…");
  ui.cur.m.layers[0].x = 0.25;
  await pending;
  expect(button.disabled).toBe(false);
  expect(button.textContent).toBe("Split into pieces");
  expect(ui.push).not.toHaveBeenCalled();
  expect(ui.cur.m.layers[0]).toEqual({ id: "a", x: 0.25 });
});

test("failed source reads release the command and preserve the original and undo stack", async () => {
  const ui = editor(
    '<button data-a="splitIt">Split symbol and background</button>',
  );
  const model = (ui.cur.m = { src: "original", whole: true });
  const button = document.querySelector("button");
  ui.Engine.getSplit = vi
    .fn()
    .mockRejectedValue(Error("Unable to decode the logo image"));
  const pending = ui.A.splitIt();
  await ui.A.splitIt();
  await pending;
  expect(ui.Engine.getSplit).toHaveBeenCalledOnce();
  expect(button.disabled).toBe(false);
  expect(button.hasAttribute("aria-busy")).toBe(false);
  expect(ui.say).toHaveBeenCalledWith(
    expect.stringContaining("Unable to decode"),
  );
  expect(ui.cur.m).toBe(model);
  expect(ui.push).not.toHaveBeenCalled();
});

test("a lit badge keeps its current flat image if building the finish fails", async () => {
  const ui = editor();
  ui.Engine.mk = () => ({ width: 32 });
  ui.Scene.skin.mockRejectedValueOnce(Error("Texture unavailable"));
  document.querySelector("#m").innerHTML = runInContext("badge(cur,32)", ui);
  const canvas = document.querySelector("canvas");
  const drawImage = vi.fn();
  canvas.getContext = () => ({ drawImage, clearRect() {} });
  await ui.paint1(canvas);
  expect(drawImage).toHaveBeenCalledOnce();
  expect(document.querySelector("[role=alert]").textContent).toMatch(
    /flat previews/,
  );
  await document.querySelector("[role=alert] button").onclick();
  expect(ui.Scene.skin).toHaveBeenCalledTimes(2);
  expect(document.querySelector("[role=alert]")).toBeNull();
});

test("cancelling a layer drag clears its visual offset without reordering or writing undo history", () => {
  const ui = editor(
    '<div class="lyr" data-id="b"><button class="gr"></button></div><div class="lyr" data-id="a"><button class="gr"></button></div>',
  );
  ui.clampv = (v, min, max) => Math.min(max, Math.max(min, v));
  ui.grips(document.querySelector("#m"));
  const grip = document.querySelector(".gr");
  grip.onpointerdown({ preventDefault() {}, clientY: 0 });
  grip.onpointermove({ clientY: 20 });
  expect(grip.parentElement.style.transform).toContain("20px");
  grip.onpointercancel({ type: "pointercancel" });
  expect(ui.cur.m.layers.map((l) => l.id)).toEqual(["a", "b"]);
  expect(ui.push).not.toHaveBeenCalled();
  expect(grip.parentElement.classList.contains("drag")).toBe(false);
  expect(grip.parentElement.style.transform).toBe("");
  grip.onpointerdown({ preventDefault() {}, clientY: 0 });
  grip.onpointermove({ clientY: 20 });
  grip.onpointerup({ type: "pointerup" });
  expect(ui.cur.m.layers.map((l) => l.id)).toEqual(["b", "a"]);
  expect(ui.push).toHaveBeenCalledOnce();
});

test("filtering failed cards out of the library clears their retry notice", async () => {
  const ui = editor();
  const [canvas] = icons(ui);
  ui.Engine.draw.mockRejectedValueOnce(Error("Image unavailable"));
  await ui.paint1(canvas);
  expect(document.querySelector("[role=alert]")).not.toBeNull();
  canvas.remove();
  ui.paint();
  expect(document.querySelector("[role=alert]")).toBeNull();
});
