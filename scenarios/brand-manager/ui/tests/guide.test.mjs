import { featureSource } from "../scripts/editor-module.mjs";
import { createContext, runInContext } from "node:vm";
import { expect, it, vi } from "vitest";

function guideEditor() {
  document.body.innerHTML =
    '<button>Read colours</button><div class="guide"><section class="how"><div id="gd1"></div><div id="gd2"></div></section></div>';
  const page = document.querySelector(".guide");
  const model = Promise.withResolvers();
  const ui = createContext({
    A: {},
    R: {},
    cur: { m: { whole: true }, cols: [{ n: "Old" }] },
    console: { error: vi.fn() },
    $: (selector, root = document) => root.querySelector(selector),
    $$: () => [],
    Dg: () => ({ open: false }),
    closeD: vi.fn(),
    document: {
      createElement: document.createElement.bind(document),
      head: document.head,
      fonts: { ready: Promise.resolve() },
    },
    window: { print: vi.fn(), addEventListener: vi.fn() },
    Engine: { getSplit: () => model.promise },
    say: vi.fn(),
    keep: vi.fn(),
    Scene: { ok: false },
    showM: () => model.promise,
    bic: () => "<canvas></canvas>",
    linesSvg: () => "",
    paint: vi.fn(),
  });
  runInContext(featureSource(["brand/guide-formats", "brand/guide"]), ui);
  ui.draw = () => ui.prepareGuide(ui.cur, page);
  return { ui, page, model, button: document.querySelector("button") };
}

it("does not print an incomplete guide and offers an in-place retry", async () => {
  const { ui, page, model } = guideEditor();
  const task = ui.A.printGuide();
  expect(page.querySelector(".how")).toHaveAttribute("aria-busy", "true");
  model.reject(Error("image missing"));
  await task;
  expect(page.querySelector(".how")).not.toHaveAttribute("aria-busy");
  expect(page.querySelector("[role=alert] button")).toHaveTextContent(
    "Try again",
  );
  expect(ui.window.print).not.toHaveBeenCalled();
});

it("does not open a print dialog over the next brand", async () => {
  const { ui, page, model } = guideEditor();
  const task = ui.A.printGuide();
  page.remove();
  model.resolve({ h: 1 });
  await task;
  expect(ui.window.print).not.toHaveBeenCalled();
});

it("prints only after both diagrams render", async () => {
  const { ui, model } = guideEditor();
  const task = ui.A.printGuide();
  expect(ui.window.print).not.toHaveBeenCalled();
  model.resolve({ h: 1 });
  await task;
  expect(ui.paint).toHaveBeenCalledTimes(2);
  expect(ui.window.print).toHaveBeenCalledOnce();
  ui.window.addEventListener.mock.calls[0][1]();
});

it("retains a palette edited while extraction is pending", async () => {
  const { ui, model, button } = guideEditor();
  const task = ui.A.cfrom(null, button);
  expect(button).toBeDisabled();
  ui.cur.cols[0].n = "Edited";
  model.resolve({ pal: ["#dddddd"] });
  await task;
  expect(ui.cur.cols[0].n).toBe("Edited");
  expect(button).toBeEnabled();
  expect(ui.keep).not.toHaveBeenCalled();
  expect(ui.say).toHaveBeenCalledWith(
    expect.stringContaining("edits were kept"),
  );
});
