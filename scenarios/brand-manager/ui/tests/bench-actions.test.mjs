import { expect, test, vi } from "vitest";
import { createContext, runInContext } from "node:vm";
import { featureSource } from "../scripts/editor-module.mjs";

function bench() {
  const model = { src: "original", layers: [{ id: "a" }, { id: "b" }] };
  const ui = createContext({
    A: {},
    cur: { m: model },
    R: { p: "brand", tab: "logo", mode: "adjust", ly: "a" },
    pl: String,
    draw: vi.fn(),
    say: vi.fn(),
    push: vi.fn(),
    closeD: vi.fn(),
    $: (selector, root = document) => root.querySelector(selector),
    $$: (selector, root = document) => [...root.querySelectorAll(selector)],
    Engine: {
      getSplit: async () => ({ bg: { a: "#ff0000" } }),
      splitLayer: async () => [{ id: "one" }, { id: "two" }],
      layersFor: async () => [{ id: "new" }],
    },
  });
  runInContext(featureSource(["artwork/bench", "artwork/analysis", "artwork/layers"]), ui);
  return ui;
}

function splitDialog(ui) {
  const dialog = document.createElement("dialog");
  document.body.replaceChildren(dialog);
  ui.Dg = () => dialog;
  ui.dlg = (_, opts) => {
    dialog.open = true;
    dialog.innerHTML = opts.body;
  };
  ui.I = String;
  ui.A.lsplitD();
  return dialog;
}

test("switching brands while reading the original background leaves the new brand alone", async () => {
  const ui = bench();
  const pending = ui.A.bgorig();
  ui.cur = { m: { src: "new" } };
  await pending;
  expect(ui.cur.m.bg).toBeUndefined();
  expect(ui.push).not.toHaveBeenCalled();
});

test("splitting one layer never replaces the next selection", async () => {
  const ui = bench();
  const pending = ui.A.lsplit();
  ui.R.ly = "b";
  await pending;
  expect(ui.cur.m.layers.map((l) => l.id)).toEqual(["a", "b"]);
  expect(ui.R.ly).toBe("b");
  expect(ui.push).not.toHaveBeenCalled();
});

test("closing a split dialog discards its pending operation", async () => {
  const ui = bench();
  const dialog = splitDialog(ui);
  const pending = ui.A.lsp("c");
  dialog.open = false;
  await pending;
  expect(ui.cur.m.layers.map((l) => l.id)).toEqual(["a", "b"]);
  expect(ui.push).not.toHaveBeenCalled();
  dialog.remove();
});

test("an unavailable layer engine leaves the dialog usable with an inline reason", async () => {
  const ui = bench();
  const dialog = splitDialog(ui);
  ui.Engine.layersFor = async () => {
    throw Error("Worker offline");
  };
  const pending = ui.A.lsp("p");
  expect(dialog.querySelectorAll("button:disabled")).toHaveLength(3);
  await pending;
  expect(dialog.querySelectorAll("button:disabled")).toHaveLength(0);
  expect(dialog.querySelector('[role="status"]').textContent).toContain(
    "Worker offline",
  );
  expect(ui.push).not.toHaveBeenCalled();
  expect(ui.closeD).not.toHaveBeenCalled();
  dialog.remove();
});

test("automatic bench analysis reports failed colour extraction and offers retry", async () => {
  const ui = bench();
  const notice = document.createElement("div");
  document.body.replaceChildren(notice);
  ui.esc = String;
  ui.Engine.getSplit = async () => {
    throw Error("Image unavailable");
  };
  await ui.analyzeBench(ui.cur, null, notice);
  expect(notice.querySelector('[role="alert"]').textContent).toContain(
    "Image unavailable",
  );
  expect(notice.querySelector("button").textContent).toBe("Retry");
  expect(ui.push).not.toHaveBeenCalled();
  notice.remove();
});

test("retrying a split replaces only the selected model and registers one undo", async () => {
  const ui = bench();
  const dialog = splitDialog(ui);
  ui.Engine.layersFor = vi
    .fn()
    .mockRejectedValueOnce(Error("Working"))
    .mockResolvedValueOnce([{ id: "new" }]);
  await ui.A.lsp("c");
  await ui.A.lsp("c");
  expect(ui.cur.m.layers.map((l) => l.id)).toEqual(["new"]);
  expect(ui.push).toHaveBeenCalledOnce();
  expect(ui.closeD).toHaveBeenCalledOnce();
  dialog.remove();
});
