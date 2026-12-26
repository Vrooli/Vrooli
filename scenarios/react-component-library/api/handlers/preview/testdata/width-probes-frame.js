// The probe frame of the width-readings browser test: what the harness does
// when it is opened with `viewportWidth`. fixture-checks.js is concatenated
// ahead of this file, so it applies and reads the same environment and runs the
// same rules the real harness embeds.
// The address is the harness page's own (`?viewportWidth`); a blob URL carries it in its fragment.
const params = new URLSearchParams(location.hash.slice(1));
applyEnvironment(document, { motion: "reduce", width: Number(params.get("viewportWidth")) });
const root = document.getElementById("root");

const cases = {
  // A fixed 360px component: wider than a 320px screen, however well it holds itself together.
  spills: `<div data-preview-stage="stage"><div style="width:360px;height:40px;background:#eee;color:#111">fixed 360</div></div>`,
  // A component that fills the screen whose content (a fixed 360px item) does not fit inside it.
  squeezes: `<div data-preview-stage="stage"><div style="display:flex;width:100%"><div style="flex:none;width:360px;height:40px;background:#eee;color:#111">fixed 360</div></div></div>`,
  // The same block with the component's own responsive rule.
  adapts: `<style>.card { width: 360px; height: 40px; background: #eee; color: #111 } @media (max-width: 340px) { .card { width: 100% } }</style><div data-preview-stage="stage"><div class="card">fixed 360 under 340</div></div>`,
  // A fixed panel is out of flow, but a panel wider than the screen is cut off all the same.
  fixedPanel: `<div data-preview-stage="stage"><div style="position:fixed;left:0;top:0;width:620px;height:40px;background:#eee;color:#111">fixed 620</div></div>`,
  // Narrow at a desktop viewport, but a media query widens it on a phone: narrower than the
  // width in the natural reading is no proof it fits there.
  narrow: `<style>.tiny { display: inline-block; width: 120px; height: 40px; background: #eee; color: #111 } @media (max-width: 340px) { .tiny { width: 360px } }</style><div data-preview-stage="stage"><div class="tiny">tiny</div></div>`,
  slow: `<div data-preview-stage="stage"><div style="width:100%;height:40px;background:#eee;color:#111">slow story</div></div>`,
};

if (params.get("case") === "silent") {
  // A story that cannot mount never reports.
} else {
  root.innerHTML = cases[params.get("case")] || "";
  // A timer, not a frame callback: headless Chrome does not run those for a frame it considers hidden.
  setTimeout(() => {
    const stage = root.querySelector("[data-preview-stage]");
    const fixtureChecks = buildFixtureChecks(measureStage(stage, document, null), {}, readEnvironment(document));
    parent.postMessage({ type: "rcl-story-result", passed: true, fixtureChecks }, "*");
  }, params.get("case") === "slow" ? 9000 : 30);
}
