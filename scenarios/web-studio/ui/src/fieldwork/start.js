/* global hideGuide, showGuide, go, entry, $, active, resolve, draw, setSeed */
/* exported openStudio */
function openStudio() {
  hideGuide();
  go("edit");
  $("header h1").focus({ preventScroll: true });
}
function loadRoute() {
  $("dialog").close();
  const [, id] = location.hash.split("/");
  if (location.hash.startsWith("#studio/")) {
    openStudio();
    if (/^seed-\d+$/.test(id)) setSeed(Number(id.slice(5)));
    else if (id) entry(id);
  } else {
    showGuide();
  }
}
function preview(query) {
  document.body.classList.add("preview");
  $("main").inert = true;
  const seed = Number(query.get("preview"));
  try {
    const saved = JSON.parse(query.get("decisions"));
    const config = saved?.fields?.find((row) => row.id === "replay")?.value ?? saved;
    if (!Number.isSafeInteger(seed) || seed < 0 || seed > 999999)
      throw new RangeError("Invalid seed");
    if (!config) return setSeed(seed);
    active().seed = seed;
    resolve(active(), { ...config, seed });
    draw();
  } catch {
    $("#page").textContent = "This treatment could not be previewed.";
  }
}
const query = new URLSearchParams(location.search);
if (query.has("preview")) preview(query);
else {
  loadRoute();
  window.addEventListener("hashchange", loadRoute);
}
