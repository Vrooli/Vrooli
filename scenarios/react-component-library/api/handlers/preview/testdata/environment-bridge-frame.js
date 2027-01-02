// The frame side of the environment-bridge browser test. fixture-checks.js is
// concatenated ahead of this file, so it runs the same bridge and rules the
// harness embeds; `measure` is the harness's job of posting a fresh reading.
const root = document.getElementById("root");
const identity = { id: "card", story: "empty", version: "1.0.0" };
const measure = () => {
  setTimeout(() => {
    const fixtureChecks = buildFixtureChecks(measureStage(root.firstElementChild, document, null), {}, readEnvironment(document));
    const bodySize = getComputedStyle(document.documentElement).getPropertyValue("--text-body-size").trim();
    parent.postMessage({ type: "rcl-story-measure", ...identity, fixtureChecks, bodySize }, "*");
  }, 20);
};
installEnvironmentBridge(window, identity, measure);
installThemeBridge(window, (themeId) => {
  parent.postMessage({ type: "rcl-theme-applied", themeId, bodySize: getComputedStyle(document.documentElement).getPropertyValue("--text-body-size").trim() }, "*");
});
parent.postMessage({ type: "frame-ready" }, "*");
