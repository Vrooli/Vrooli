import { afterEach, expect, test, vi } from "vitest";
import { createContext, runInContext } from "node:vm";
import { featureSource } from "../scripts/editor-module.mjs";

afterEach(() => {
  vi.restoreAllMocks();
  document.body.replaceChildren();
});

function files() {
  document.body.innerHTML = "<main></main>";
  const brand = {
    id: "library",
    name: "Museum",
    line: "Collections",
    apps: [],
    ver: 0,
    st: "name",
    lock: {},
    cols: [],
    voice: {},
    type: { h: "Ui", b: "Ui" },
  };
  const download = vi
    .spyOn(HTMLAnchorElement.prototype, "click")
    .mockImplementation(() => {});
  const ui = createContext({
    document,
    HTMLCanvasElement,
    Blob,
    structuredClone,
    A: {},
    V: {},
    cur: brand,
    R: { p: "files", id: brand.id, aud: "dev" },
    Engine: { zip: vi.fn(() => new Blob(["zip"])) },
    Scene: { ok: false },
    URL: {
      createObjectURL: vi.fn(() => "blob:export"),
      revokeObjectURL: vi.fn(),
    },
    $: (selector, root = document) => root.querySelector(selector),
    $$: (selector, root = document) => [...root.querySelectorAll(selector)],
    setTimeout: (fn, ms) => (ms ? undefined : queueMicrotask(fn)),
    FACES: { Ui: "Ui" },
    esc: String,
    pl: (n) => n + " files",
    I: String,
    ck: String,
    pct: String,
    kol: () => "#ffffff",
    look: (b) => b.m || b.house,
    innerWidth: 500,
    icon: () => "",
    say: vi.fn(),
    draw: vi.fn(),
  });
  runInContext(
    featureSource([
      "brand/guide-formats",
      "brand/guide",
      "exports/formats",
      "artwork/presentation",
      "exports/download",
      "exports/files",
    ]),
    ui,
  );
  const render = () => ui.V.files(document.querySelector("main"));
  const disable = () =>
    runInContext("Object.keys(TYPE).forEach(k=>offT.add(k))", ui);
  return { ui, brand, download, render, disable };
}

test("disabled outputs leave a useful screen and cannot download an empty archive", async () => {
  const { ui, render, download, disable } = files();
  disable();
  render();
  expect(document.querySelector("#sv").disabled).toBe(true);
  expect(document.querySelector('[data-a="set:types"]')).toBeTruthy();
  await ui.A.saveZip();
  expect(download).not.toHaveBeenCalled();
  expect(ui.Engine.zip).not.toHaveBeenCalled();
});

test("a name-only export lists its real files without missing logo references or version zero", async () => {
  const { ui, render, download } = files();
  render();
  await ui.A.saveZip();
  const archive = Object.fromEntries(ui.Engine.zip.mock.calls[0][0]);
  expect(Object.keys(archive)).toEqual([
    "README.md",
    "guide.md",
    "tokens.json",
    "cli/brand.txt",
  ]);
  expect(archive["README.md"]).toContain("tokens.json");
  expect(archive["README.md"]).not.toContain("Websites and web apps");
  expect(archive["guide.md"]).not.toMatch(/logo\/|Version 0/);
  expect(JSON.parse(archive["tokens.json"]).$description).toMatch(/draft/i);
  expect(download).toHaveBeenCalledOnce();
});

test("only one click can start a folder while rendering", async () => {
  const { ui, render, download } = files();
  render();
  await Promise.all([ui.A.saveZip(), ui.A.saveZip()]);
  expect(download).toHaveBeenCalledOnce();
  expect(document.querySelector("#sv").disabled).toBe(false);
});

test.each(["leave", "change audience"])(
  "cancel before download on %s",
  async (action) => {
    const { ui, render, download } = files();
    render();
    const pending = ui.A.saveZip();
    if (action === "leave") ui.R = { p: "library" };
    else ui.R.aud = "social";
    await pending;
    expect(download).not.toHaveBeenCalled();
    expect(ui.say).not.toHaveBeenCalled();
  },
);

test("a preview that cannot decode releases the URL and offers a retry", async () => {
  const { ui, render, brand } = files();
  brand.house = { h: 2 };
  ui.R.f = "logo/icon.png";
  const decode = vi
    .fn()
    .mockRejectedValueOnce(Error("Bad image"))
    .mockResolvedValueOnce();
  ui.Image = class {
    constructor() {
      const img = document.createElement("img");
      img.decode = decode;
      return img;
    }
  };
  runInContext(
    'MAKE.fixture=()=>new Uint8Array([1]); TYPE.guide[2][0][3]="fixture"',
    ui,
  );
  render();
  await ui.fprev();
  expect(document.querySelector("#fv img")).toBeNull();
  expect(ui.URL.revokeObjectURL).toHaveBeenCalledWith("blob:export");
  expect(document.querySelector("#fp [role=alert]").textContent).toMatch(
    /preview/i,
  );
  const retry = document.querySelector("#fp button");
  expect(retry.textContent).toMatch(/retry/i);
  await retry.onclick();
  expect(document.querySelector("#fv img").alt).toBe("Full logo");
  expect(ui.URL.revokeObjectURL).toHaveBeenCalledTimes(2);
});

test("a failed file identifies its path and never starts a partial download", async () => {
  const { ui, download, render } = files();
  render();
  runInContext('MAKE.tok=()=>{throw Error("Missing palette")}', ui);
  await ui.A.saveZip();
  expect(document.querySelector("#exportStatus").textContent).toMatch(
    /tokens\.json.*Missing palette/,
  );
  expect(document.querySelector("#sv").disabled).toBe(false);
  expect(download).not.toHaveBeenCalled();
  expect(ui.Engine.zip).not.toHaveBeenCalled();
  runInContext("MAKE.tok=tokOf", ui);
  await ui.A.saveZip();
  expect(download).toHaveBeenCalledOnce();
  expect(document.querySelector("#exportStatus").textContent).toBe("");
});

test("duplicate paths are refused before building an ambiguous ZIP", async () => {
  const { ui, download, render } = files();
  runInContext('TYPE.cli[2].push(["GUIDE.md",0,"Duplicate","md"])', ui);
  render();
  expect(document.querySelector("main").textContent).toContain("same name");
  await ui.A.saveZip();
  expect(ui.Engine.zip).not.toHaveBeenCalled();
  expect(download).not.toHaveBeenCalled();
});

test("a delayed preview cannot replace a newer selection or expose copy while pending", async () => {
  const { ui, render } = files();
  let finish;
  ui.pending = new Promise((resolve) => {
    finish = resolve;
  });
  runInContext("MAKE.readme=()=>pending", ui);
  render();
  const first = ui.fprev();
  expect(document.querySelector("#fp [role=status]").textContent).toMatch(
    /Preparing/,
  );
  expect(document.querySelector("#fp button")).toBeNull();
  ui.R.f = "tokens.json";
  await ui.fprev();
  finish("earlier file");
  await first;
  expect(document.querySelector("#ft").textContent).toContain("Museum");
  expect(document.querySelector("#fp button").textContent).toBe("Copy");
});

test("when layer names are not ASCII, the archive still has distinct usable paths", () => {
  const { ui, brand } = files();
  brand.m = {
    layers: [
      { id: "1", name: "Café" },
      { id: "2", name: "木" },
      { id: "3", name: "星" },
      { id: "4", name: "Hidden", hide: true },
    ],
  };
  const { files: targets } = ui.exportPlan(brand, "designer");
  expect(
    targets
      .filter(([path]) => path.startsWith("design/layers/"))
      .map(([path]) => path),
  ).toEqual([
    "design/layers/1-background.png",
    "design/layers/2-cafe.png",
    "design/layers/3-layer.png",
    "design/layers/4-layer.png",
  ]);
});

test("cancelling during a render discards the in-flight file and releases the button", async () => {
  const { ui, render, download } = files();
  render();
  let finish;
  ui.pending = new Promise((resolve) => {
    finish = resolve;
  });
  runInContext("MAKE.readme=()=>pending", ui);
  const done = ui.A.saveZip();
  const button = document.querySelector("#sv");
  await vi.waitFor(() => expect(button.textContent).toContain("Making"));
  expect(button.getAttribute("aria-busy")).toBe("true");
  button.nextElementSibling.dispatchEvent(new MouseEvent("click"));
  finish("discard me");
  await done;
  expect(download).not.toHaveBeenCalled();
  expect(ui.Engine.zip).not.toHaveBeenCalled();
  expect(button.disabled).toBe(false);
  expect(button.hasAttribute("aria-busy")).toBe(false);
  expect(document.querySelector("#exportStatus").textContent).toMatch(
    /cancelled/,
  );
});
