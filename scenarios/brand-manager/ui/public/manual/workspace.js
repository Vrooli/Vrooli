"use strict";

const revisions = new Map();
let lastConflict;

// Record revisions independently of the document so approvals and layer
// comparisons never include transport metadata.
async function writeDocument(id, body) {
  const prior = revisions.get(id);
  const headers = prior
    ? { "If-Match": '"' + prior + '"' }
    : { "If-None-Match": "*" };
  const path =
    id === "$settings"
      ? "/workspace/settings"
      : "/workspace/brands/" + encodeURIComponent(id);
  try {
    await api(
      path,
      { method: body === undefined ? "DELETE" : "PUT", body, headers },
      (response) => {
        const next = response.headers.get("ETag");
        if (next) revisions.set(id, next.replace(/^"|"$/g, ""));
      },
    );
  } catch (error) {
    if (
      error.status === 412 &&
      typeof document !== "undefined" &&
      lastConflict !== id
    ) {
      lastConflict = id;
      const local =
        body &&
        URL.createObjectURL(new Blob([body], { type: "application/json" }));
      dlg("Another editor saved changes", {
        body:
          "<p>Your changes are still in this tab. Save your copy before reloading to see the latest version.</p>" +
          (local
            ? '<a class="btn go" href="' +
              local +
              '" download="' +
              esc(id) +
              '.json">Download my copy</a>'
            : "") +
          '<button class="btn" data-a="closeD">Keep editing</button>',
        after(dialog) {
          if (local)
            dialog.addEventListener("close", () => URL.revokeObjectURL(local), {
              once: true,
            });
        },
      });
    }
    throw error;
  }
}

// Resolve against the mounted scenario, including when embedded behind a proxy.
async function api(path, options = {}, acknowledge) {
  const connect = path.startsWith("/vrooli.");
  const response = await fetch(
    (globalThis.brandApiBase ?? ".") + (connect ? "" : "/api/v1") + path,
    {
      cache: "no-store",
      ...options,
      headers: {
        ...(options.body ? { "Content-Type": "application/json" } : {}),
        ...(connect ? { "Connect-Protocol-Version": "1" } : {}),
        ...options.headers,
      },
      body:
        typeof options.body === "object" && !(options.body instanceof FormData)
          ? JSON.stringify(options.body)
          : options.body,
    },
  );
  const raw = await response.text();
  const data = safe(() => JSON.parse(raw), null);
  if (!response.ok)
    throw Object.assign(
      new Error(
        data?.error ||
          data?.message ||
          raw.slice(0, 180) ||
          response.statusText,
      ),
      { status: response.status },
    );
  if (raw && !data) throw new Error("Unexpected response from Brand Manager");
  acknowledge?.(response);
  return data;
}

async function refreshCatalog() {
  const apps = await api("/catalog");
  for (const key of Object.keys(APP)) delete APP[key];

  D.apps = apps;
  WEB.splice(0);
  for (const app of apps) {
    if (app.icon?.startsWith("/")) app.icon = app.icon.slice(1);
    if (app.tabIcon?.startsWith("/")) app.tabIcon = app.tabIcon.slice(1);
    APP[app.s] = app;
    if (app.k !== "na") WEB.push(app);
  }
}

function settingsDocument() {
  return {
    ...SV,
    families: FAM,
    activity: ACT,
    outside: [...OUT],
    house: HS,
    muted: MUTE,
    disabledTypes: [...offT],
    customTypes: Object.fromEntries(
      Object.entries(TYPE).filter(([, v]) => v[3]),
    ),
    view: S.view,
    show: S.show,
  };
}

function restoreSettings(settings) {
  const {
    families,
    activity,
    outside,
    house,
    muted,
    disabledTypes,
    customTypes,
    view,
    show,
    ...prefs
  } = settings;
  Object.assign(SV, prefs);
  Object.assign(HS, house);
  Object.assign(MUTE, muted);
  Object.assign(TYPE, customTypes);
  Object.assign(ACT, activity);
  ACT.run = [];
  for (const key of Object.keys(customTypes || {})) {
    AUD.dev[2].push(key);
    AUD.all[2].push(key);
  }
  Object.assign(FAM, families);
  for (const id of outside ?? WEB.filter((a) => a.external).map((a) => a.s))
    OUT.add(id);
  for (const key of disabledTypes || []) offT.add(key);
  S.view = view || S.view;
  S.show = show || S.show;
  theme();
}

// A catalog row becomes a managed record only when edited. Keep separate
// baselines for unsaved discoveries so undo never deletes a real app.
const saved = new Map(),
  managed = new Set();
let savedSettings,
  writing = Promise.resolve(),
  timer,
  dirty = false;
const serialize = (b) =>
  JSON.stringify(b, (key, value) =>
    ["_sm", "u", "rd"].includes(key)
      ? undefined
      : key === "m" || key === "pub"
        ? serializableModel(value)
        : value,
  );
async function saveChanges() {
  const ids = new Set(B.map((b) => b.id));
  for (const b of B) {
    let body = serialize(b);
    if (saved.get(b.id) === body) continue;
    b.modified = new Date().toISOString();
    body = serialize(b);
    await writeDocument(b.id, body);
    saved.set(b.id, body);
    managed.add(b.id);
  }
  for (const id of managed) {
    if (ids.has(id)) continue;
    await writeDocument(id);
    managed.delete(id);
    saved.delete(id);
  }
  const settings = JSON.stringify(settingsDocument());
  if (settings !== savedSettings) {
    await writeDocument("$settings", settings);
    savedSettings = settings;
  }
}
function flushWorkspace() {
  clearTimeout(timer);
  timer = null;
  dirty = true;
  const next = writing.catch(() => {}).then(saveChanges);
  writing = next;
  return next.then(() => {
    if (writing === next && !timer) dirty = false;
  });
}
function scheduleSave() {
  dirty = true;
  clearTimeout(timer);
  timer = setTimeout(() => {
    timer = null;
    flushWorkspace().catch((error) => say("Changes unsaved. " + error.message));
  }, 180);
}
async function runAction(action) {
  try {
    await action();
  } catch (error) {
    console.error(error);
    say(error.message);
  } finally {
    scheduleSave();
  }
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

async function refreshLibrary() {
  if (!SV.find || R.p !== "library" || Dg().open || dirty) return;
  const known = new Set(SV.knownApps);
  await refreshCatalog();
  if (R.p !== "library" || Dg().open || dirty) return;
  const preview = reconcileApps(known);
  draw(1);
  if (preview.length) await deliverBrands(preview);
}

async function openLibrary() {
  if (!Scene.ok || Scene.soft()) document.documentElement.dataset.soft = 1;
  usePref("manual");
  const [workspace] = await Promise.all([api("/workspace"), refreshCatalog()]);
  for (const [key, revision] of Object.entries(workspace.revisions || {}))
    revisions.set(key, revision);
  restoreSettings(workspace.settings || {});
  B = workspace.brands || [];

  for (const b of B) {
    managed.add(b.id);
    // A stored name and an installed icon can predate each other. Show the
    // installed mark as discoverable until the operator adopts it.
    if (b.st === "name" && !b.m && !b.house) {
      const app = appsOf(b).find((a) => a.k === "own" && a.icon);
      if (app) {
        b.st = "found";
        b.m = { src: app.icon, whole: 1 };
        b.k0 = app.k0;
      } else if (appsOf(b).some((a) => a.k !== "na")) b.st = "none";
    }
    if (b.fam) {
      const family = (FAM[b.fam] ??= {
        n: b.fam === "star" ? "Star line" : b.fam,
        bg: b.m?.bg || { ...NIGHT },
        glow: b.m?.glow || 0,
        round: b.m?.round ?? 0.2237,
        ids: [],
      });
      if (!family.ids.includes(b.id)) family.ids.push(b.id);
    }
  }
  for (const b of B) saved.set(b.id, serialize(b));
  const known = SV.knownApps && new Set(SV.knownApps);
  const prior = JSON.stringify(settingsDocument());
  const preview = reconcileApps(known);
  savedSettings = known ? prior : JSON.stringify(settingsDocument());
  await document.fonts.ready;
  R = readRoute();
  window.addEventListener("popstate", navigateFromURL);
  draw();
  document.body.inert = false;
  if (known && SV.knownApps.some((id) => !known.has(id))) {
    scheduleSave();
    if (preview.length) runAction(() => deliverBrands(preview));
  }
  window.addEventListener("focus", () => {
    if (!dirty && SV.find && R.p === "library") runAction(refreshLibrary);
  });
  document.documentElement.dataset.ready = "1";
  for (const event of ["input", "change", "pointerup", "drop", "keyup"])
    document.addEventListener(event, scheduleSave, true);
  window.addEventListener("beforeunload", (event) => {
    if (dirty) {
      event.preventDefault();
      event.returnValue = true;
    }
  });
  let width = innerWidth,
    resize;
  window.addEventListener("resize", () => {
    clearTimeout(resize);
    resize = setTimeout(() => {
      if (
        width !== innerWidth &&
        !Dg().open &&
        !/INPUT|TEXTAREA/.test(document.activeElement?.tagName)
      ) {
        width = innerWidth;
        draw(1);
      }
    }, 180);
  });
}

// Only persist navigation identifiers. Draft buffers and editor controls
// never go in a shared URL.
function routeHash() {
  if (R.p === "library") return "";
  const parts = [R.p];
  if (R.p === "brand") parts.push(R.id, R.tab || "overview");
  if (R.p === "result") parts.push(R.s);
  if (R.p === "settings" && R.sec) parts.push(R.sec);
  if (R.p === "files") parts.push(R.id);
  if (R.p === "family") parts.push(R.k);
  return "#" + parts.map(encodeURIComponent).join("/");
}
function readRoute() {
  const [p, id, tab] = location.hash
    .slice(1)
    .split("/")
    .map((x) => safe(() => decodeURIComponent(x), ""));
  if (["checks", "new", "activity"].includes(p)) return { p };
  if (p === "settings")
    return SETS.some((section) => section[0] === id) ? { p, sec: id } : { p };
  if (p === "family" && Object.hasOwn(FAM, id))
    return {
      p,
      k: id,
      f: { ...structuredClone(FAM[id]), ids: FAM[id].ids.filter(by) },
      models: {},
    };
  if (p === "result" && APP[id]) return { p, s: id };
  if (p === "brand" && by(id))
    return {
      p,
      id,
      tab: ["logo", "guide", "places"].includes(tab) ? tab : "overview",
    };
  if (p === "files" && by(id)) return { p, id };
  return { p: "library" };
}
function navigateFromURL() {
  const route = readRoute();
  Lit.leave(route.id);
  closeD();
  R = route;
  draw();
}
function recordRoute() {
  const hash = routeHash();
  if (hash !== location.hash)
    history.pushState(null, "", location.pathname + location.search + hash);
}
