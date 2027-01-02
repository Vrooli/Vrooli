"use strict";

// Overlapping requests may complete in either order. All earlier callers
// wait for the newest result before making decisions from the catalog.
let latestCatalog;
function refreshCatalog() {
  const request = api("/catalog");
  latestCatalog = installCatalog(request);
  return latestCatalog;
}
async function installCatalog(request) {
  // Identify the generation before yielding so a superseded caller awaits
  // the validated result, including failures during installation.
  const current = Symbol();
  installCatalog.current = current;
  let apps;
  try {
    apps = await request;
    if (current !== installCatalog.current) return latestCatalog;
    if (
      !Array.isArray(apps) ||
      new Set(apps.map((app) => app?.s)).size !== apps.length ||
      apps.some(
        (app) =>
          !app ||
          typeof app.s !== "string" ||
          !app.s.trim() ||
          typeof app.n !== "string" ||
          !app.n.trim() ||
          !["own", "na", "part", "broken", "tpl", "missing"].includes(app.k),
      )
    ) {
      throw Error(
        "App checks returned an incomplete catalog. Refresh to try again.",
      );
    }
    for (const app of apps) {
      if (app.icon?.startsWith("/")) app.icon = app.icon.slice(1);
      if (app.tabIcon?.startsWith("/")) app.tabIcon = app.tabIcon.slice(1);
    }
  } catch (error) {
    if (current !== installCatalog.current) return latestCatalog;
    D.catalogError = error.message;
    throw error;
  }
  for (const key of Object.keys(APP)) delete APP[key];
  D.apps = apps;
  WEB.splice(0);
  for (const app of apps) {
    APP[app.s] = app;
    if (app.k !== "na") WEB.push(app);
  }
  D.catalogCheckedAt = new Date();
  D.catalogError = "";
}

// An app without a managed document is a projection of the current catalog.
// Refresh those rows only, preserving edited records and linked standalone brands.
function reconcileApps(known) {
  const linked = new Set(
    B.filter((b) => managed.has(b.id)).flatMap((b) => b.apps),
  );
  B = B.filter((b) => managed.has(b.id));
  const preview = [];
  for (const app of D.apps) {
    if (linked.has(app.s)) continue;
    if (SV.ignore && /(^|-)(test|demo|example|fixture)(-|$)/.test(app.s))
      continue;
    const b = discovered(app);
    B.push(b);
    saved.set(b.id, serialize(b));
    if (known && !known.has(app.s) && b.st === "none" && SV.fresh !== "none") {
      b.house = mkHouse(b);
      b.cols = houseCols(b);
      b.st = "draft";
      if (SV.fresh === "live") preview.push({ b, scenario: app.s });
    }
  }
  SV.knownApps = D.apps.map((a) => a.s);
  return preview;
}

let refreshingLibrary = false;
function libraryStatus() {
  const notice = $("#libraryChanges");
  if (!notice) return;
  if (refreshingLibrary) {
    notice.innerHTML =
      '<p role="status" class="s">Looking for app changes…</p>';
  } else if (D.catalogError) {
    notice.innerHTML = `<div class="note w" role="alert"><span class="g">App list may be out of date. ${esc(D.catalogError)}</span><button class="btn" data-a="refreshLibrary">Retry</button></div>`;
  } else {
    notice.replaceChildren();
  }
}

// An automatic refresh may finish after a user has started typing or opened
// a brand. Keep the previous list on failure and never interrupt an edit.
async function refreshLibrary(manual = false) {
  if (
    refreshingLibrary ||
    (!manual && !SV.find) ||
    R.p !== "library" ||
    Dg().open ||
    saves.dirty
  )
    return;
  const known = new Set(SV.knownApps);
  const view = R;
  refreshingLibrary = true;
  libraryStatus();
  try {
    try {
      await refreshCatalog();
    } catch {
      return;
    } // libraryStatus owns the inline error
    if (R !== view || Dg().open || saves.dirty) return;
    const search = $("#q");
    const cursor =
      search && document.activeElement === search
        ? [search.selectionStart, search.selectionEnd]
        : null;
    const preview = reconcileApps(known);
    draw(1);
    if (cursor) {
      const current = $("#q");
      current?.focus({ preventScroll: true });
      current?.setSelectionRange(...cursor);
    }
    if (preview.length) await deliverBrands(preview);
  } finally {
    refreshingLibrary = false;
    libraryStatus();
  }
}
A.refreshLibrary = async () => {
  await flushWorkspace();
  await refreshLibrary(true);
};
