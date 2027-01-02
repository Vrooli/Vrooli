"use strict";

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

async function openLibrary() {
  if (!Scene.ok || Scene.soft()) document.documentElement.dataset.soft = 1;
  usePref("manual");
  const [workspace] = await Promise.all([api("/workspace"), refreshCatalog()]);
  if (
    !Array.isArray(workspace.brands) ||
    !workspace.revisions?.$settings ||
    workspace.brands.some(
      (brand) => !brand?.id || !workspace.revisions[brand.id],
    )
  ) {
    throw Error(
      "The library response is incomplete. No documents were opened.",
    );
  }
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
  if (known && SV.knownApps.some((id) => !known.has(id))) {
    scheduleSave();
    if (preview.length) runAction(() => deliverBrands(preview));
  }
  window.addEventListener("focus", () => {
    if (!saves.dirty && SV.find && R.p === "library") runAction(refreshLibrary);
  });
  document.documentElement.dataset.ready = "1";
  for (const event of ["input", "change", "pointerup", "drop", "keyup"])
    document.addEventListener(event, scheduleSave, true);
  window.addEventListener("beforeunload", (event) => {
    if (saves.dirty) {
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
