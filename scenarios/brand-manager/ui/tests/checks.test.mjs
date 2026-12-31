import { test, expect, vi } from "vitest";
import { createContext, runInContext } from "node:vm";
import { featureSource } from "../scripts/editor-module.mjs";

function catalogApp(s = "reader") {
  const answers = Object.fromEntries(
    ["icon", "name", "tab", "link", "ver"].map((q) => [
      q,
      { k: "", t: "Passed" },
    ]),
  );
  return { s, n: s, k: "own", answers };
}

function setup(apps = [catalogApp()]) {
  const dialog = document.createElement("div");
  const main = document.createElement("main");
  document.body.replaceChildren(dialog, main);
  const context = createContext({
    A: {},
    V: {},
    R: { p: "checks" },
    S: {},
    OUT: new Set(),
    APP: Object.fromEntries(apps.map((a) => [a.s, a])),
    WEB: apps.filter((a) => a.k !== "na"),
    D: { apps },
    B: [],
    $: (selector) => document.querySelector(selector),
    dlg: (title, options) => {
      dialog.open = true;
      dialog.innerHTML = "<h2>" + title + "</h2>" + options.body;
      options.after?.(dialog);
    },
    Dg: () => dialog,
    closeD: () => {
      dialog.open = false;
    },
    pl: (n, unit) => n + " " + unit + (n === 1 ? "" : "s"),
    discovered: (a) => ({ name: a.n }),
    esc: (text) => String(text).replaceAll("<", "&lt;"),
    innerWidth: 1024,
    cap: String,
    I: () => "",
    ck: () => "",
    seg: () => "",
    appIcon: () => "",
    icon: () => "",
    refreshCatalog: vi.fn(),
    flushWorkspace: vi.fn(),
    api: vi.fn(),
    say: vi.fn(),
    draw: vi.fn(),
  });
  runInContext(
    featureSource([
      "checks/outcomes",
      "checks/overview",
      "checks/repairs",
      "checks/result",
    ]),
    context,
  );
  return { ui: context, dialog, main };
}

test("the overview distinguishes skipped questions, unavailable inspections and verified results", () => {
  const app = catalogApp();
  app.answers.tab = { k: "q", t: "Check manually" };
  delete app.answers.ver;
  const { ui, main, dialog } = setup([
    app,
    { s: "broken", n: "Bad", k: "na", unavailable: "<img> invalid manifest" },
  ]);
  ui.V.checks(main);
  expect(main.textContent).toContain("Release checks incomplete.");
  expect(main.textContent).toContain("2 skipped");
  expect(main.querySelector("img")).toBeNull();
  ui.A.askQ("tab");
  expect(dialog.textContent).toContain("Check manually");
  expect(dialog.querySelector("[data-a^=fixQ]")).toBeNull();
  ui.R.s = "reader";
  ui.V.result(main);
  expect(main.textContent).toContain("Some checks were skipped.");
  expect(main.textContent).toContain("Not checked.");
  ui.R.s = "broken";
  ui.V.result(main);
  expect(main.textContent).toContain("Could not inspect this app.");
  expect(main.querySelector("[data-a=runAll]")).toBeTruthy();
});

test("recheck ignores duplicate requests and restores the original action on failure", async () => {
  const { ui, main } = setup();
  let reject;
  ui.refreshCatalog.mockReturnValue(
    new Promise((_, r) => {
      reject = r;
    }),
  );
  const button = { textContent: "Check now" };
  const action = ui.A.runAll(null, button);
  expect(button.disabled).toBe(true);
  await ui.A.runAll(null, button);
  expect(ui.refreshCatalog).toHaveBeenCalledOnce();
  ui.D.catalogError = "Offline";
  reject(Error("Offline"));
  await expect(action).rejects.toThrow("Offline");
  expect(button.textContent).toBe("Check now");
  expect(button.disabled).toBe(false);
  ui.V.checks(main);
  expect(main.querySelector("[role=alert]").textContent).toContain(
    "Showing previous results. Offline",
  );
  expect(main.textContent).not.toContain("No release blockers");
});

function preview(app) {
  return {
    app,
    revision: "revision-" + app.s,
    candidates: [
      { rule: "name", path: "ui/index.html", before: "old", after: "new" },
    ],
  };
}

function nameIssue(slug) {
  const app = catalogApp(slug);
  app.answers.name = { k: "w", t: "Wrong name", fixable: true };
  return app;
}

test("confirmation submits the reviewed revision once and preserves both conflict and refresh errors", async () => {
  const app = nameIssue("site");
  const { ui, dialog } = setup([app]);
  ui.api
    .mockResolvedValueOnce(preview(app))
    .mockRejectedValueOnce(Error("Files changed. Preview again."));
  ui.refreshCatalog.mockRejectedValueOnce(Error("Offline"));
  await ui.previewFix([app], ["name"]);
  const apply = dialog.querySelector("[data-a=acceptFix]");
  await Promise.all([ui.A.acceptFix(null, apply), ui.A.acceptFix(null, apply)]);
  expect(ui.api).toHaveBeenCalledTimes(2);
  expect(ui.api).toHaveBeenLastCalledWith("/catalog/site/fix", {
    method: "POST",
    body: { apply: true, rules: ["name"], revision: "revision-site" },
  });
  expect(dialog.textContent).toContain("Files changed. Preview again.");
  expect(dialog.textContent).toContain("Offline");
});

test("a replaced dialog is never closed by a stale batch and remaining writes stop", async () => {
  const apps = [nameIssue("site"), nameIssue("second")];
  const { ui, dialog } = setup(apps);
  let finish;
  ui.api
    .mockResolvedValueOnce(preview(apps[0]))
    .mockResolvedValueOnce(preview(apps[1]))
    .mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve;
      }),
    );
  await ui.previewFix(apps, ["name"]);
  const action = ui.A.acceptFix(
    null,
    dialog.querySelector("[data-a=acceptFix]"),
  );
  ui.dlg("Other work", { body: "Keep open" });
  finish({
    app: catalogApp("site"),
    candidates: [{ path: "ui/index.html", after: "new", applied: true }],
  });
  await action;
  expect(ui.api).toHaveBeenCalledTimes(3);
  expect(ui.refreshCatalog).toHaveBeenCalledOnce();
  expect(dialog.open).toBe(true);
  expect(dialog.textContent).toContain("Keep open");
  expect(ui.say.mock.lastCall[0]).toContain("1 app skipped");
});

test("a missing receipt or an unresolved check never reports success", async () => {
  for (const receipt of [
    {},
    {
      app: nameIssue("reader"),
      candidates: [{ path: "ui/index.html", after: "new", applied: true }],
    },
  ]) {
    const app = nameIssue("reader");
    const { ui, dialog } = setup([app]);
    ui.api.mockResolvedValueOnce(preview(app)).mockResolvedValueOnce(receipt);
    await ui.previewFix([app], ["name"]);
    await ui.A.acceptFix(null, dialog.querySelector("[data-a=acceptFix]"));
    expect(dialog.textContent).toContain("Some fixes need attention");
    expect(ui.say).not.toHaveBeenCalled();
  }
});

test("metadata repair previews preserve the deployed link title and distinguish proposed from installed artwork", () => {
  const app = catalogApp();
  app.d = "Proposed description";
  app.linkPreview = {
    title: "Existing title",
    image: "/api/v1/catalog/reader/share",
    linked: false,
  };
  const { ui, main } = setup([app]);
  ui.services = { assetURL: (path) => path.slice(1) };
  main.innerHTML = ui.installedLink(app);
  expect(main.textContent).toContain("Existing title");
  expect(main.querySelector("img")).toBeNull();
  main.innerHTML = ui.installedLink(app, true);
  expect(main.textContent).toContain("Existing title");
  expect(main.textContent).toContain("Proposed description");
  expect(main.querySelector("img").getAttribute("src")).toBe(
    "api/v1/catalog/reader/share",
  );
});

test("a broken desktop release counts as a blocker without offering web delivery", () => {
  const app = catalogApp("desktop");
  app.k = "na";
  app.external = true;
  for (const answer of Object.values(app.answers))
    Object.assign(answer, { k: "q", t: "No web page" });
  app.answers.ver = { k: "b", t: "File differs", path: "desktop/logo.png" };
  const { ui, dialog, main } = setup([app]);
  ui.V.checks(main);
  expect(main.textContent).toContain("1 app would stop a release");
  expect(main.querySelector("[data-a='res:desktop']")).toBeTruthy();
  ui.A.askQ("ver");
  expect(dialog.querySelector("[data-a='fixQ:ver']")).toBeNull();
  ui.R.s = "desktop";
  ui.V.result(main);
  expect(main.textContent).toContain("desktop/logo.png");
  expect(main.querySelector("[data-a='fix1:ver']")).toBeNull();
});

test("advisories and missing coverage never get the all-clear treatment", () => {
  const app = catalogApp();
  const { ui, main } = setup([app]);
  app.answers.icon = { k: "w", t: "Starter" };
  ui.V.checks(main);
  expect(main.querySelector(".note.w")).toHaveTextContent("1 warning");
  expect(main.querySelector(".note.o")).toBeNull();
  app.answers.ver = { k: "q", t: "No approval linked" };
  ui.V.checks(main);
  expect(main.querySelector(".note.w")).toHaveTextContent(
    "Release checks incomplete. 1 warning · 1 skipped.",
  );
  Object.assign(app.answers, catalogApp().answers);
  ui.V.checks(main);
  expect(main.querySelector(".note.o")).toHaveTextContent(
    "No release blockers",
  );
  ui.D.catalogError = "Read failed";
  ui.R.s = app.s;
  ui.V.result(main);
  expect(main.textContent).not.toContain("All five checks passed.");
  expect(main.textContent).toContain("Latest checks unavailable.");
});
