"use strict";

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
  if (p === "result" && Object.hasOwn(APP, id)) return { p, s: id };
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
