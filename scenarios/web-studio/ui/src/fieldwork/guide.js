/* global setSeed, $, active, adjust, changeMode, prefersStill, go, openStudio */
/* exported showGuide, hideGuide */
document.body.insertAdjacentHTML(
  "afterbegin",
  `
<div id="folio"><strong>Web Studio</strong><span>How it works</span><button id="desk">Open studio →</button></div>
<div id="essay"><article id="leaf"></article><div id="index" role="navigation" aria-label="Guide chapters"></div></div>`,
);
const chapters = [
  [
    "Brief",
    "One brief, three trails.",
    "“Help me compare three hikes and save one for later.”",
    "The agent chose an illustrated guide. Try a trail, then save it. Two actions led to a design problem.",
  ],
  [
    "Revision",
    "What should move?",
    "Saving used to replay the whole scene. That made a bookmark feel like a change of place.",
    "Compare the two treatments on this guide. Both save the same trail.",
  ],
  [
    "Check",
    "Did it work?",
    "We can test whether the scene stayed in place. We still need a reader to tell us if the confirmation was clear.",
    "Try Save trail or remove your pick. The check below watches the actual illustration.",
  ],
  [
    "Explore",
    "Same brief, new direction.",
    "Shuffle the seed to try a new combination. Open Studio to fine-tune this version, from the lettering to the way the scene moves.",
    "",
  ],
];
let leafNo = 0,
  prior = false,
  baseline;
function turn(n) {
  leafNo = n;
  prior = false;
  const [name, title, copy, note] = chapters[n];
  const next = ["See what changed", "Check the result", "Try a new seed"];
  const test =
    n === 1
      ? '<fieldset id="treatment"><legend>Save feedback</legend><label><input name="effect" type="radio" value="old"> Replay scene</label><label><input name="effect" type="radio" value="new" checked> Bookmark only</label></fieldset><small class="disclaimer">Earlier behavior reconstructed</small>'
      : n === 2
        ? '<output id="observation">Waiting for a save or removal…</output>'
        : "";
  $("#leaf").innerHTML =
    `<small>0${n + 1} &nbsp; / &nbsp; ${name}</small><h1 tabindex="-1">${title}</h1><p>${copy}</p>${note ? `<p>${note}</p>` : ""}${test}` +
    (n === 3
      ? `<div id="explore">
<div><label>Seed<input type="number" inputmode="numeric" id="number" value="${active().seed}" min="0" max="999999"></label><button id="roll">Shuffle ↻</button></div>
<label><input type="checkbox" id="keep"> Keep illustration style</label></div>
<button data-action="useTreatment">Use in new brief &nbsp; →</button>
<div class="guide-links"><button id="continue">Open studio</button><button id="restore">Reset</button><button data-action="receipt">View brief ↗</button></div>`
      : `<button id="nextLeaf">${next[n]} &nbsp; →</button>`) +
    (n === 2 ? '<button data-action="sources">Research</button>' : "");
  if (n < 3)
    $("#nextLeaf").onclick = () => {
      turn(n + 1);
      $("#leaf h1").focus({ preventScroll: true });
    };
  if (n === 1)
    $("#treatment").onchange = (e) => {
      prior = e.target.value === "old";
    };
  if (n === 3) {
    $("#continue").onclick = () => openStudio();
    baseline ??= structuredClone(active());
    const keep = $("#keep");
    keep.checked = active().choices.art.mode === "Pinned";
    keep.onchange = () => changeMode("art", keep.checked ? "Pinned" : "Seeded");
    const apply = (seed) => {
      setSeed(seed);
      $("#number").value = active().seed;
    };
    $("#number").onchange = (e) => apply(e.target.valueAsNumber);
    $("#roll").onclick = () => apply((active().seed + 1) % 1000000);
    $("#restore").onclick = () => {
      adjust((d) => {
        d.choices = structuredClone(baseline.choices);
        d.seed = baseline.seed;
      });
      turn(3);
      $("#restore").focus({ preventScroll: true });
    };
  }
  $("#index").innerHTML = chapters
    .map(
      ([label], i) =>
        `<button aria-label="${label}" aria-current="${n === i}" data-leaf="${i}">0${i + 1}</button>`,
    )
    .join("");
}
document.addEventListener(
  "click",
  (e) => {
    const btn = e.target.closest(".mast button");
    if (!btn || !document.body.classList.contains("reading")) return;
    const node = $(".landscape");
    const existing = new Set(node.getAnimations({ subtree: true }));
    if (leafNo === 1 && prior && !prefersStill.matches) {
      node.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 440 });
    }
    if (leafNo === 2)
      requestAnimationFrame(() => {
        if (!$("#observation")) return;
        const stable =
          node === $(".landscape") &&
          !node.getAnimations({ subtree: true }).some((a) => !existing.has(a));
        $("#observation").textContent =
          (btn.ariaPressed === "true" ? "Saved. " : "Removed. ") +
          (stable
            ? "The landscape stayed in place."
            : "The scene was replaced or moving. Try again when it settles.");
      });
  },
  true,
);
$("#index").onclick = (e) => {
  if (e.target.dataset.leaf) {
    turn(+e.target.dataset.leaf);
    $("#index [aria-current=true]").focus({ preventScroll: true });
  }
};

$("#desk").onclick = () => openStudio();
function hideGuide() {
  document.body.classList.remove("reading");
  $("#leaf").replaceChildren();
  baseline = null;
}
function showGuide() {
  document.body.classList.remove("atlas");
  document.body.classList.add("reading");
  go("edit");
  turn(leafNo);
  window.scrollTo(0, 0);
}
