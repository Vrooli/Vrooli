/* global hideGuide, showGuide, go, entry, $ */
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
    if (id) entry(id);
  } else {
    showGuide();
  }
}
loadRoute();
window.addEventListener("hashchange", loadRoute);
