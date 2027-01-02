/* global openStudio, showGuide, designStandard, focusGuide, setMotion, toggleMap, togglePlayback, explainMotion, changeIdentity, confirmSave, design, designRegistry, enter, identityControl, initialRequest, inputForm, inputs, library, mapArt, motionBar, mountMotion, plan, policies, profileHTML, replay, setupProfile, stopPlayback, studies, updateBrief */
const engine = designRegistry(design),
  briefEngine = designRegistry(inputs);
let request = structuredClone(initialRequest);
const trails = design.trails,
  sets = design.presets;
// Keep the trail renderer separate from the registry and the request form.
const families = design.groups.map((g) => ({
  ...g,
  fields: g.fields.map((f) => [
    f.id,
    f.label,
    f.guidance,
    f.options.map((o) => [o.id, o.label, o.value, o.source, o.requires]),
    f,
  ]),
}));
const $ = (s) => document.querySelector(s),
  fields = families.flatMap((f) => f.fields),
  catalog = library.groups.flatMap((g) => g.records),
  esc = (s) =>
    String(s ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
const tag = (s) => '<div class="tag">' + esc(s) + "</div>",
  btn = (s, act, cls = "") =>
    '<button class="' +
    cls +
    '" data-action="' +
    esc(act) +
    '">' +
    esc(s) +
    "</button>",
  pairs = (rows) =>
    "<dl>" +
    rows
      .map(([k, v]) => "<dt>" + esc(k) + "</dt><dd>" + esc(v) + "</dd>")
      .join("") +
    "</dl>";
const opt = (v, s, a) =>
  '<option value="' +
  esc(v) +
  '" ' +
  (v === a ? "selected" : "") +
  ">" +
  esc(s) +
  "</option>";

function preset(i) {
  const d = {
    base: i,
    title: sets[i].name,
    seed: 731,
    route: null,
    saved: [],
    choices: {},
  };
  resolve(d);
  return d;
}
let drafts = sets.map((_, i) => preset(i)),
  cur = 0,
  tab = -1,
  which = "edit";
const active = () => drafts[cur],
  get = (d, key) =>
    fields.find((f) => f[0] === key)[3].find((a) => a[0] === d.choices[key].id);

function parameters(d) {
  const pins = {},
    sample = [];
  for (const [id, c] of Object.entries(d.choices)) {
    if (c.mode === "Pinned" || c.keptPin) pins[id] = c.id;
    if (c.mode === "Seeded" || c.wasSampled) sample.push(id);
  }
  const identity = briefEngine.resolve(request).values.identity;
  const inherited = d.base === 0 ? design.bindings[identity] : {};
  return { preset: d.base, seed: d.seed, pins, sample, inherited };
}
function optionsFor(d, f) {
  const config = parameters(d);
  return f[3].filter((o) => {
    try {
      engine.resolve({ ...config, pins: { ...config.pins, [f[0]]: o[0] } });
      return true;
    } catch {
      return false;
    }
  });
}
function resolve(d, config = parameters(d)) {
  const result = engine.resolve(config);
  d.inputs = result.document;
  d.choices = Object.fromEntries(
    fields.map(([id, , , , field]) => {
      const row = d.inputs.fields.find((r) => r.id === id);
      return [
        id,
        row
          ? {
              id: row.value.id,
              mode: row.origin,
              wasSampled: config.sample.includes(id),
              keptPin: Object.hasOwn(config.pins, id),
            }
          : {
              id: field.default,
              mode: "Inactive",
              wasSampled: config.sample.includes(id),
            },
      ];
    }),
  );
}
function adjust(fn) {
  const old = structuredClone(active());
  try {
    fn(active());
    resolve(active());
    draw();
    replay(cur);
  } catch (e) {
    drafts[cur] = old;
    draw();
    popup("<h2>Keep your choices compatible</h2><p>" + esc(e.message) + "</p>");
  }
}
function setChoice(k, v) {
  adjust((d) => (d.choices[k] = { mode: "Pinned", id: v }));
}
// A manually entered seed must replay the same choices in Explore and Studio.
function setSeed(seed, all = true) {
  if (!Number.isSafeInteger(seed) || seed < 0 || seed > 999999) return;

  adjust((d) => {
    if (all)
      Object.values(d.choices).forEach((c) => {
        if (c.mode !== "Pinned" && c.mode !== "Inherited") c.mode = "Seeded";
      });
    d.seed = seed;
  });
}
function vary(all = false) {
  setSeed((active().seed + 1) % 1000000, all);
}
function popup(s) {
  stopPlayback();
  $("#modal").innerHTML = s;
  $("dialog").showModal();
  $("dialog").scrollTop = 0;
}
$("#close").onclick = () => $("dialog").close();
function go(to) {
  if (to !== "edit") document.body.classList.remove("atlas");
  $("dialog").close();
  which = to;
  draw();
  window.scrollTo(0, 0);
}
function art(d, i, uid) {
  if (d.choices.art.id === "litho")
    return (
      '<div class="plate"><img width="1280" height="640" src="scene' +
      i +
      '.webp" alt="' +
      [
        "Sunlit alpine ridge above a meadow of poppies",
        "A red canoe on a mountain lake",
        "A moonlit summit with a glowing weather station",
      ][i] +
      '"></div>'
    );

  const v = (k) => get(d, k)[2],
    k = d.choices.art.id,
    depth = v("depth"),
    [, paper, sky, ridge, sun] = v("palette");
  const rand = (n, z) => Math.sin(n * 0.71 + z * 83 + i * 731) * 0.5 + 0.5;
  let rock = "",
    marks = "",
    pines = "";
  for (let z = 0; z < depth; z++) {
    let pts = Array.from({ length: 44 }, (_, j) => [
      j * 16 - 10,
      72 +
        (z * 142) / depth +
        Math.sin(j * 0.24 + i + z * 3) * 30 +
        rand(j, z) * 21 +
        Math.sin(j * 1.8) * 4,
    ]);
    let path = "M" + pts.map(([x, y]) => x + "," + Math.round(y)).join(" L");
    rock +=
      '<path d="' +
      path +
      'V300H-10Z" fill="' +
      (z === depth - 1 ? "#102e2b" : ridge) +
      '" opacity="' +
      (0.45 + (0.55 * z) / depth) +
      '"/>';
    if (k === "lines")
      for (let j = 0; j < 6; j++)
        marks +=
          '<path d="' +
          path +
          '" fill="none" stroke="' +
          paper +
          '" stroke-width=".9" opacity=".7" transform="translate(0 ' +
          j * 6 +
          ')"/>';
  }
  for (let j = 0; j < 94; j++) {
    const x = rand(j, 7) * 680,
      y = 235 - 60 * Math.cos(x * 0.009 + i),
      h = 8 + rand(j, 11) * 50;
    pines +=
      '<path fill="#112e2c" d="M' +
      x +
      " " +
      y +
      "l-" +
      h * 0.23 +
      " 0 " +
      h * 0.23 +
      " -" +
      h +
      " " +
      h * 0.23 +
      " " +
      h +
      "H" +
      x +
      'v100h-3Z"/>';
  }
  if (k === "lake")
    marks =
      '<rect y="166" width="680" height="130" fill="' +
      sky +
      '"/><use href="#h' +
      uid +
      '" transform="translate(0 319) scale(1 -.85)" opacity=".6"/>' +
      Array.from(
        { length: 60 },
        (_, j) =>
          '<path stroke="' +
          paper +
          '" d="M' +
          rand(j, 5) * 680 +
          " " +
          (174 + rand(j, 8) * 92) +
          "h" +
          (10 + rand(j, 2) * 60) +
          '"/>',
      ).join("");
  let textures = {
    dot:
      '<pattern id="p' +
      uid +
      '" width="4" height="4" patternUnits="userSpaceOnUse"><circle cx="2" cy="2" r="1" fill="#201025" opacity=".38"/></pattern>',
    grid:
      '<pattern id="p' +
      uid +
      '" width="22" height="22" patternUnits="userSpaceOnUse"><path d="M0 22V0H22" stroke="white" fill="none" opacity=".5"/></pattern>',
    grain:
      '<filter id="p' +
      uid +
      '"><feTurbulence baseFrequency=".65" numOctaves="3" stitchTiles="stitch"/></filter>',
  };
  const finish = d.choices.finish.id;
  return (
    '<svg class="art" viewBox="0 0 680 268" preserveAspectRatio="xMidYMid slice" role="img" aria-label="' +
    get(d, "art")[1] +
    ' illustration"><defs>' +
    (textures[finish] || "") +
    '</defs><rect width="680" height="268" fill="' +
    sky +
    '"/><circle cx="' +
    v("sun") +
    '" cy="80" r="58" fill="' +
    sun +
    '"/><g id="h' +
    uid +
    '">' +
    rock +
    "</g>" +
    marks +
    (k === "ridge" ? pines : "") +
    (finish === "flat"
      ? ""
      : '<rect width="680" height="268" ' +
        (finish === "grain"
          ? 'filter="url(#p' + uid + ')" opacity=".18"'
          : 'fill="url(#p' + uid + ')"') +
        "/>") +
    "</svg>"
  );
}
function specimen(d, idx) {
  const v = (k) => get(d, k)[2],
    c = (k) => d.choices[k].id,
    [ink, paper, , , sun] = v("palette");
  const order = { original: [0, 1, 2], length: [1, 0, 2], height: [2, 0, 1] }[
      c("sort")
    ],
    i = d.route ?? order[0],
    [title, km, h, t, guide, story] = trails[i];
  const saved = d.saved.includes(i),
    controls = order
      .map(
        (n, j) =>
          '<button aria-label="' +
          trails[n][0] +
          '" aria-pressed="' +
          (n === i) +
          '" data-action="trail ' +
          idx +
          " " +
          n +
          '">' +
          (c("nav") === "numbers" ? "0" + (j + 1) : trails[n][0]) +
          (c("flow") === "index"
            ? "<span>" + trails[n][1] + " km</span>"
            : "") +
          "</button>",
      )
      .join("");
  const route =
    '<div class="route">' +
    (c("nav") === "step" && c("flow") !== "index"
      ? btn(
          "← Previous",
          "trail " + idx + " " + order[(order.indexOf(i) + 2) % 3],
        ) +
        btn("Next →", "trail " + idx + " " + order[(order.indexOf(i) + 1) % 3])
      : controls) +
    "</div>";
  const metrics = {
    km: km + " km",
    climb: "↑ " + h + " m",
    duration: t + " min",
  };
  const elevations = design.profiles[i].elevations;
  const bars = elevations.map(
    (h) => 4 + Math.round((34 * h) / Math.max(...elevations)),
  );
  const chart =
    c("chart") === "text"
      ? ""
      : '<svg viewBox="0 0 144 44" aria-label="Illustrative terrain" fill="currentColor">' +
        (c("chart") === "profile"
          ? '<path d="M0 44L' +
            bars.map((n, j) => j * 8 + "," + (44 - n)).join(" ") +
            'V44Z"/>'
          : bars
              .map(
                (n, j) =>
                  '<rect x="' +
                  j * 8 +
                  '" y="' +
                  (44 - n) +
                  '" width="5" height="' +
                  n +
                  '"/>',
              )
              .join("")) +
        "</svg>";
  return (
    '<div class="spec" id="s' +
    idx +
    '"><div class="sheet" data-surface="' +
    c("finish") +
    '" data-flow="' +
    c("flow") +
    '" data-style="' +
    c("style") +
    '" style="--paper:' +
    paper +
    ";--ink:" +
    ink +
    ";--sun:" +
    sun +
    ";--face:" +
    v("font") +
    ";--weight:" +
    v("weight") +
    ";--scale:" +
    v("scale") +
    ";--pad:" +
    v("space") +
    ";--motion:" +
    c("motion") +
    ";--speed:" +
    v("speed") +
    '"><div class="mast"><div><svg viewBox="0 0 36 28" fill="currentColor"><path d="M0 26L12 3l5 10-7 13zm13 0L25 3l11 23z"/></svg>Rangefinder</div><button aria-label="' +
    (saved ? "Remove saved trail" : "Save trail") +
    '" aria-pressed="' +
    saved +
    '" data-action="save ' +
    idx +
    " " +
    i +
    '">' +
    (c("action") === "text"
      ? ""
      : '<svg viewBox="0 0 18 22" fill="' +
        (saved ? "currentColor" : "none") +
        '" stroke="currentColor" stroke-width="2"><path d="M2 2H16V20L9 15 2 20Z"/></svg>') +
    (c("action") === "icon" ? "" : saved ? "Saved" : "Save trail") +
    "</button></div>" +
    (c("flow") === "index" ? route : "") +
    '<div class="scene">' +
    '<div class="landscape" data-trail="' +
    i +
    '">' +
    art(d, i, idx) +
    mapArt(i) +
    '<button aria-pressed="false" class="map-toggle" data-action="toggleMap ' +
    idx +
    '">Route map</button></div>' +
    '<div class="writing"><div class="byline">Cascades · Trail <span>0' +
    (order.indexOf(i) + 1) +
    ' / 03</span></div><div class="title">' +
    title +
    '</div><div class="desc">' +
    {
      guide,
      story,
      terse: km + " km round trip with " + h + " m of climbing.",
    }[c("tone")] +
    '</div><div class="facts"><strong>' +
    metrics[c("metric")] +
    "</strong>" +
    Object.entries(metrics)
      .filter(([k]) => k !== c("metric"))
      .map(([, val]) => "<span>" + val + "</span>")
      .join("") +
    chart +
    "</div></div></div>" +
    (c("flow") === "index" ? "" : route) +
    profileHTML(d, i, idx) +
    "</div></div>"
  );
}
function refresh(idx) {
  const old = $("#s" + idx),
    buttons = [...old.querySelectorAll("button")],
    focus = buttons.indexOf(document.activeElement);
  old.outerHTML = specimen(drafts[idx], idx);
  if (focus >= 0)
    $("#s" + idx)
      .querySelectorAll("button")
      .item(focus)
      ?.focus({ preventScroll: true });
}

function trail(idx, i) {
  const old = $("#s" + idx);
  if (Number(old.querySelector(".landscape").dataset.trail) === i) return;
  stopPlayback();
  const outgoing = old.querySelector(".landscape");
  const d = drafts[idx];
  d.route = i;
  refresh(idx);
  const node = $("#s" + idx);
  setupProfile(node, idx);
  enter(node, idx, outgoing);
}
function save(idx, i) {
  const d = drafts[idx],
    s = d.saved,
    adding = !s.includes(i);
  d.saved = adding ? [...s, i] : s.filter((n) => n !== i);
  const button = $("#s" + idx + " .mast button");
  button.setAttribute("aria-pressed", String(adding));
  button.setAttribute(
    "aria-label",
    adding ? "Remove saved trail" : "Save trail",
  );
  const icon = button.querySelector("svg");
  if (icon) icon.setAttribute("fill", adding ? "currentColor" : "none");
  if (d.choices.action.id !== "icon")
    button.lastChild.textContent = adding ? "Saved" : "Save trail";
  confirmSave(button, d, adding);
}
function controls(d) {
  return (
    '<div class="controlhead"><h2>Decisions</h2>' +
    btn("How choices work", "help") +
    "</div>" +
    families
      .map(
        (g, j) =>
          '<div class="group" ' +
          (j === tab ? "open" : "") +
          '><button aria-expanded="' +
          (j === tab) +
          '" data-action="section ' +
          j +
          '"><span>0' +
          (j + 1) +
          "</span><span><strong>" +
          g.name +
          "</strong></span><span>" +
          (tab === j ? "−" : "+") +
          "</span></button>" +
          (tab === j
            ? '<div class="fields">' +
              (g.fields.some(([id]) => id === "motion") ? motionBar(d) : "") +
              g.fields
                .filter((f) => d.choices[f[0]].mode !== "Inactive")
                .map((f) => {
                  const [id, name] = f,
                    c = d.choices[id],
                    value = get(d, id),
                    pool = optionsFor(d, f);
                  if (c.mode === "Inherited")
                    return (
                      '<div class="field"><b>' +
                      name +
                      "</b> · " +
                      value[1] +
                      "<p>Kept from Fieldwork</p></div>"
                    );
                  return (
                    '<div class="field"><label for="f' +
                    id +
                    '">' +
                    name +
                    '</label><div class="pair"><select id="f' +
                    id +
                    '" data-change="setChoice" data-key="' +
                    id +
                    '">' +
                    pool.map((o) => opt(o[0], o[1], c.id)).join("") +
                    '</select><select aria-label="' +
                    name +
                    ' selection method" data-change="changeMode" data-key="' +
                    id +
                    '">' +
                    (c.mode === "Adapted"
                      ? ["Adapted", "Authored", "Pinned", "Seeded"]
                      : ["Authored", "Pinned", "Seeded"]
                    )
                      .map((m) => opt(m, m, c.mode))
                      .join("") +
                    "</select></div>" +
                    (f[4].widget === "swatches"
                      ? '<div style="margin-top:8px">' +
                        value[2]
                          .map(
                            (hex) =>
                              '<span class="chip" title="' +
                              hex +
                              '" style="background:' +
                              hex +
                              '"></span>',
                          )
                          .join("") +
                        "</div>"
                      : "") +
                    "</div>"
                  );
                })
                .join("") +
              btn("Sources & values", "inspect " + j) +
              "</div>"
            : "") +
          "</div>",
      )
      .join("")
  );
}
function changeMode(id, m) {
  adjust((d) => {
    d.choices[id] = { id: d.choices[id].id, mode: m };
  });
}
function help() {
  popup(
    tag("Fieldwork decisions") +
      "<h2>Who decides what?</h2>" +
      pairs([
        [
          "Request",
          "A trail browser for comparing and saving three fictional walks. Every direction must preserve that task. The sample uses local illustrations and session-only saves.",
        ],
        [
          "Authored",
          "A designer chose the starting value for this direction. Restoring Authored returns to that choice. Agents should record their reasons and the skills or references consulted.",
        ],
        [
          "Adapted",
          "The authored value conflicts with the style. Use the first compatible option in catalog order and restore the original when compatible again. Pinned choices narrow the available styles.",
        ],
        [
          "Pinned",
          "You explicitly chose or locked this value. Varying the others preserves it. Conflicting pins require a decision.",
        ],
        [
          "Flow constraints",
          "A route index compares named or numbered rows with distance. A previous/next control alone would hide that information.",
        ],
        [
          "Seeded",
          "Draw from compatible choices using the seed and field ID. Changing one field leaves independent draws alone. Only compatible surfaces and title faces are offered.",
        ],
        [
          "For an existing application",
          "Inherit its captured palette, type, shell and components when required. Permit explicit departures by field. Never randomize product facts, accessibility requirements or user instructions.",
        ],
        [
          "Outside the catalog",
          "An agent can propose a new treatment. Preserve its source and rationale, compare it with a baseline and add the reusable method to its own category after independent tests.",
        ],
      ]),
  );
}
function inspect(j) {
  const g = families[j],
    d = active();
  popup(
    tag("Capability · " + (j + 1)) +
      "<h2>" +
      g.name +
      "</h2>" +
      pairs([
        ["Guidance", g.owner],
        ["Source material", g.source],
        ["Test before reuse", g.test],
      ]) +
      g.fields
        .map(
          (f) =>
            "<h3>" +
            f[1] +
            "</h3><p>" +
            f[2] +
            "</p>" +
            pairs(
              f[3].map((o) => [
                o[1] +
                  (d.choices[f[0]].id === o[0]
                    ? " · " + d.choices[f[0]].mode
                    : ""),
                o[2] + (o[4] ? " · Allowed with " + JSON.stringify(o[4]) : ""),
              ]),
            ),
        )
        .join("") +
      g.fields
        .flatMap((f) => f[3])
        .filter((o) => catalog.some((x) => x.id === o[3]))
        .map((o) => btn(o[1] + " ↗", "entry " + o[3]))
        .join(" "),
  );
}
function entry(id) {
  const r = catalog.find((x) => x.id === id),
    match = families
      .flatMap((f) => f.fields)
      .find((f) => f[3].some((x) => x[3] === id));
  if (!r) return;
  popup(
    tag(r.id) +
      "<h2>" +
      esc(r.name) +
      "</h2>" +
      pairs(
        Object.entries(r.fields)
          .filter(([, v]) => v)
          .map(([k, v]) => [k.replaceAll("_", " "), v]),
      ) +
      (match
        ? btn(
            "Apply to " + active().title,
            "applyRef " + match[0] + " " + id,
            "primary",
          )
        : "<p>Reference only. The local renderer has no treatment for this record yet.</p>") +
      btn("Draft an agent instruction", "useRef " + id),
  );
}
function applyRef(id, ref) {
  $("#close").click();
  tab = families.findIndex((g) => g.fields.some((f) => f[0] === id));
  go("edit");
  setChoice(
    id,
    fields.find((f) => f[0] === id)[3].find((o) => o[3] === ref)[0],
  );
}
function useRef(id) {
  active().ref = id;
  $("#close").click();
  receipt();
}
function resolved(d) {
  const brief = briefEngine.resolve(request).document;
  return {
    ...brief,
    fields: [
      ...brief.fields,
      {
        id: "motionPlan",
        label: "Motion by moment",
        group: "Preview",
        origin: "Authored",
        value: plan(d, false),
      },
      ...d.inputs.fields,
      {
        id: "replay",
        group: "Reproduction",
        label: "Selection inputs",
        origin: "recorded",
        value: {
          ...parameters(d),
          rules: "Fieldwork design catalog v" + design.version,
          sampler: "FNV-1a / field id and seed",
        },
      },
    ],
  };
}
function decisions(index) {
  const d = drafts[index],
    doc = resolved(d),
    ref = catalog.find((x) => x.id === d.ref);
  if (ref)
    doc.fields.push({
      id: "inspiration",
      group: "Reference",
      label: ref.name,
      value: ref.fields,
      origin: "Pinned",
      source: ref.id,
    });
  const notes = flags.filter((x) => x.targets.includes(index));
  if (notes.length)
    doc.fields.push({
      id: "review",
      group: "Feedback",
      label: "Open investigations",
      origin: "session",
      value: notes,
    });
  return doc;
}
function useTreatment(index = cur) {
  window.parent.postMessage(
    { type: "brief-seed", seed: drafts[index].seed, decisions: decisions(index) },
    location.origin,
  );
}
function receipt(index = cur) {
  const d = drafts[index], doc = decisions(index);
  const text =
    policies[doc.research] +
    "\n\n" +
    designStandard +
    "\n\n" +
    doc.fields
      .map(
        (f) =>
          f.group +
          " / " +
          f.label +
          " (" +
          f.origin +
          ") · " +
          JSON.stringify(f.value) +
          (f.guidance ? "\n" + f.guidance : ""),
      )
      .join("\n") +
    "\n\n" +
    families.map((g) => g.name + " / " + g.owner + " · " + g.test).join("\n");
  popup(
    tag("Preview · no job submitted") +
      "<h2>Resolved brief</h2><p>Download the choices for " +
      esc(d.title) +
      ". In a managed work folder, pair the file with your task brief and run</p><p><code>web-studio inputs compose . fieldwork --brief brief.md --decisions decisions.json</code></p>" +
      btn("Use in new brief", "useTreatment " + index, "primary") +
      btn("Download decisions.json", "downloadDecisions", "primary") +
      '<h3>Agent instructions</h3><textarea aria-label="Agent instructions" readonly data-action="select">' +
      esc(text) +
      '</textarea><h3>Decision file</h3><textarea aria-label="Decision file" readonly data-action="select">' +
      esc(JSON.stringify(doc, null, 2)) +
      "</textarea>" +
      btn("Edit direction", "edit " + index),
  );
}
function downloadDecisions() {
  const file = new Blob(
    [$('#modal textarea[aria-label="Decision file"]').value],
    {
      type: "application/json",
    },
  );
  const link = document.createElement("a");
  link.href = URL.createObjectURL(file);
  link.download = "decisions.json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}
const flags = [];
function feedback() {
  const d = active();
  popup(
    tag("Review · session only") +
      '<h2>What should change?</h2><p>Attach a note to the current choices. Notes travel with exported briefs. Nobody is notified.</p><label>Decision <select id="issue" data-change="impact">' +
      fields
        .filter((f) => d.choices[f[0]].mode !== "Inactive")
        .map((f) =>
          opt(
            f[0],
            f[1] + " · " + get(d, f[0])[1],
            families[tab < 0 ? 0 : tab].fields[0][0],
          ),
        )
        .join("") +
      '</select></label><p><label>Scope <select id="scope" data-change="impact"><option value="one">This direction</option><option value="same">Every direction using this choice</option><option value="owner">The production method</option></select></label></p><textarea id="note" aria-label="Feedback" placeholder="What happened, and what should a better version do?"></textarea><div id="impact"></div>' +
      btn("Add to session review", "queueIssue", "primary") +
      '<p id="message" role="status"></p><div id="previous"></div>',
  );
  impact();
}
function issue() {
  const d = active(),
    key = $("#issue").value,
    scope = $("#scope").value,
    choice = d.choices[key].id;
  const g = families.find((g) => g.fields.some((f) => f[0] === key));
  const targets = drafts.flatMap((x, j) =>
    (
      scope === "one"
        ? cur === j
        : x.choices[key].mode !== "Inactive" &&
          (scope === "owner" || x.choices[key].id === choice)
    )
      ? [j]
      : [],
  );
  return {
    key,
    choice,
    scope,
    targets,
    snapshots: targets.map((j) => ({
      title: drafts[j].title,
      seed: drafts[j].seed,
      inputs: structuredClone(drafts[j].choices),
    })),
    owner: scope === "one" ? "Direction author" : g.owner,
    test: g.test,
    comment: $("#note").value.trim(),
  };
}
function impact() {
  const x = issue();
  $("#impact").innerHTML = pairs([
    ["Investigate", x.targets.map((j) => drafts[j].title).join(", ")],
    ["Suggested reviewer", x.owner],
    ["Retest", x.test],
  ]);
  $("#previous").innerHTML = pairs(
    flags.map((x) => [
      x.key + " · " + x.choice,
      x.comment + " — " + x.snapshots.map((y) => y.title).join(", "),
    ]),
  );
}
function queueIssue() {
  let x = issue();
  if (!x.comment) {
    $("#message").textContent = "Write an observation first.";
    return;
  }
  flags.push(x);
  if (which === "history") draw();
  $("#message").textContent =
    "Added to this session. Open a brief to export it.";
  $("#note").value = "";
  impact();
}
function branch() {
  let copy = structuredClone(active());
  copy.title = "Variation " + (drafts.length - sets.length + 1);
  drafts.push(copy);
  $("#close").click();
  go("compare");
}
function edit(i) {
  cur = i;
  if (document.body.classList.contains("reading")) {
    openStudio();
    return;
  }
  go("edit");
  replay(cur);
}
function more() {
  popup(
    '<h2>Studio tools</h2><div class="tool-list">' +
      btn("Compare designs", "compare") +
      btn("Keep a copy", "branch") +
      btn("Change the request & research", "configure") +
      btn("Add feedback", "feedback") +
      btn("Review notes & exports", "history") +
      btn("Research sources", "sources") +
      btn("Capability directory", "directory") +
      btn("How Web Studio works", "growth") +
      '<a href="../#/system/evidence" target="_parent">Workspace evidence →</a></div>',
  );
}
function configure() {
  popup(
    tag("01  /  Before design") +
      '<h2>Set the research brief</h2><p>These choices shape the next agent request. The guide is a local preview. No search starts here.</p><div id="request"></div><details><summary>Read the research instructions</summary><p id="policy"></p></details><div class="row">' +
      btn("View agent brief", "receipt", "primary") +
      btn("Research notes", "sources") +
      "</div>",
  );
  const root = $("#request");
  const repaint = () => {
    const scroll = $("dialog").scrollTop;
    inputForm(root, briefEngine, request, (next) => {
      const current = document.activeElement?.name;
      if (!updateBrief(next)) {
        repaint();
        return;
      }
      repaint();
      root
        .querySelector('[name="' + current + '"]')
        ?.focus({ preventScroll: true });
    });
    $("#policy").textContent =
      policies[briefEngine.resolve(request).values.research];
    $("dialog").scrollTop = scroll;
    draw();
  };
  repaint();
}
function sources() {
  const notes = [...studies]
    .reverse()
    .map(({ name, url, candidate, limit, observed, check }) => [
      name,
      url,
      candidate + " " + limit,
      observed,
      check,
    ]);
  popup(
    tag("Research notes  /  Fieldwork") +
      "<h2>What changed before the build</h2><p>The prior guide restarted its whole scene on save. We kept the illustrated plates, separated save feedback from navigation and added a route profile that supports dragging, tapping and keyboard control.</p>" +
      notes
        .map(
          ([name, url, body, observed, check]) =>
            "<details open><summary>" +
            esc(name) +
            "</summary><p>" +
            esc(body) +
            "</p><p>" +
            esc(check) +
            "</p>" +
            (/^https?:\/\//.test(url)
              ? '<a href="' +
                esc(url) +
                '" target="_blank" rel="noopener noreferrer">Read source ↗</a>'
              : esc(url)) +
            " · " +
            esc(observed) +
            "</details>",
        )
        .join("") +
      "<h3>Image Tools · FLUX.2 klein 4B</h3><p>Three local 1280 × 640 prints, seeds 552–554. Generation fixes the scene lighting. Pick a vector method for adjustable sun placement and depth.</p><p>These are candidates. No independent comparison has established a creative winner.</p>" +
      btn("Configure research", "configure"),
  );
}

function heading(title, body) {
  return (
    '<div class="lead">' +
    tag("Web Studio / How it works") +
    "<h1>" +
    title +
    "</h1><p>" +
    body +
    "</p></div>"
  );
}
function sessionView() {
  return (
    heading(
      "Your field notes",
      "Opening a work or reloading clears these notes and directions. Download each brief you want to keep.",
    ) +
    '<div class="grid"><div class="box">' +
    tag("Directions · " + drafts.length) +
    "<h2>Choose a handoff</h2>" +
    drafts
      .map(
        (d, i) =>
          '<button class="record" data-action="receipt ' +
          i +
          '">' +
          esc(d.title) +
          " · Seed " +
          d.seed +
          " <span>Brief ↗</span></button>",
      )
      .join("") +
    "<p>Each brief includes the shared research settings, this direction’s choices and any notes attached to it.</p>" +
    btn("Compare directions", "compare") +
    '</div><div class="box">' +
    tag("Review notes · " + flags.length) +
    "<h2>What needs another pass?</h2>" +
    (flags.length
      ? flags
          .map(
            (x, i) =>
              "<h3>" +
              esc(x.key + " · " + x.choice) +
              "</h3><p>" +
              esc(x.comment) +
              "</p>" +
              pairs([
                [
                  "At review",
                  x.snapshots
                    .map((y) => y.title + " · Seed " + y.seed)
                    .join(", "),
                ],
                ["Retest", x.test],
              ]) +
              btn("Remove note", "removeNote " + i),
          )
          .join("")
      : "<p>Try finding the shortest trail and saving it. If you lose your place, note which control or transition got in the way.</p>") +
    btn("Review " + active().title, "feedback", "primary") +
    "</div></div>"
  );
}
function draw() {
  stopPlayback();
  if (document.body.classList.contains("preview")) {
    $("#page").innerHTML = '<div class="stage" id="output">' + specimen(active(), cur) + "</div>";
    mountMotion();
    return;
  }
  if (document.body.classList.contains("reading")) {
    // The guide shares the working specimen, without mounting an invisible editor.
    $("#page").innerHTML =
      '<div class="grid"><div class="rack"><div class="stage" id="output">' +
      specimen(active(), cur) + "</div></div></div>";
    mountMotion();
    return;
  }
  $("header h1").textContent =
    which === "edit" ? "Studio" : which === "compare" ? "Compare" : "Notes";
  const d = active();
  let html = "";
  if (which === "edit") {
    html =
      '<div class="grid"><div class="rack"><div class="toolbar"><select aria-label="Direction" data-change="direction">' +
      drafts.map((x, i) => opt(i, x.title, cur)).join("") +
      '</select><button class="expand" data-action="focusGuide"></button></div><div class="stage" id="output">' +
      specimen(d, cur) +
      '</div><div class="bottom"><label>Seed <input type="number" min="0" max="999999" aria-label="Seed" value="' +
      d.seed +
      '" data-change="seed"></label>' +
      btn("Shuffle unlocked", "shuffle") +
      btn("Use in new brief", "useTreatment", "primary") +
      '</div></div><div class="controls">' +
      controls(d) +
      identityControl(d) +
      (Object.values(d.choices).some((c) => c.mode === "Seeded")
        ? btn("Reroll seeded choices only", "vary", "reroll")
        : "") +
      "</div></div>";
  } else if (which === "compare") {
    html =
      btn("← Back to studio", "returnToDesk", "return") +
      '<div class="cards">' +
      drafts
        .map(
          (d, i) =>
            '<div class="box">' +
            tag("Direction " + String(i + 1).padStart(2, "0")) +
            '<div class="stage">' +
            specimen(d, i) +
            "</div><h2>" +
            d.title +
            "</h2><p>" +
            [get(d, "flow"), get(d, "style"), get(d, "art")]
              .map((o) => o[1])
              .join(" · ") +
            '</p><div class="split">' +
            btn("Edit decisions", "edit " + i, "dark") +
            btn("Compare", "diff " + i) +
            "</div></div>",
        )
        .join("") +
      "</div>";
  } else
    html = btn("← Back to studio", "returnToDesk", "return") + sessionView();
  $("#page").innerHTML = html;
  mountMotion();
}
function diff(i, j = i === 0 ? 1 : 0) {
  const a = drafts[i],
    b = drafts[j];
  popup(
    tag("Compare decisions") +
      "<h2>" +
      a.title +
      ' vs.</h2><select aria-label="Compare to" data-change="comparison" data-index="' +
      i +
      '">' +
      drafts.map((x, n) => (i === n ? "" : opt(n, x.title, j))).join("") +
      "</select>" +
      pairs(
        fields
          .filter(
            (f) =>
              a.choices[f[0]].mode !== "Inactive" &&
              b.choices[f[0]].mode !== "Inactive" &&
              get(a, f[0])[0] !== get(b, f[0])[0],
          )
          .map((f) => [f[1], get(a, f[0])[1] + " → " + get(b, f[0])[1]]),
      ) +
      "<p>Only differences between active choices are listed. Multiple differences prevent attributing a preference to one decision.</p>",
  );
}
function directory() {
  popup(
    tag("Fieldwork decision catalog") +
      "<h2>" +
      fields.length +
      " decisions across " +
      families.length +
      " capabilities</h2><p>The rendered options are a curated subset. The current project also defines " +
      library.kits.length +
      " design kits and " +
      library.archetypes.length +
      " product archetypes.</p>" +
      families
        .map(
          (g, i) =>
            '<button class="record" data-action="inspect ' +
            i +
            '">' +
            g.name +
            " · " +
            g.fields.reduce((n, f) => n + f[3].length, 0) +
            " options ↗</button>",
        )
        .join("") +
      pairs(library.archetypes.map((x) => [x.id, x.mobileComposition])) +
      "<p>Design kits · " +
      library.kits.join(", ") +
      "</p>",
  );
}
function growth() {
  popup(
    tag("From brief to review") +
      "<h2>How Web Studio works</h2>" +
      pairs([
        [
          "Define the task",
          "Set the research limits and describe what a visitor must accomplish. Here, try finding the shortest trail and saving it.",
        ],
        [
          "Research first",
          "By default the agent looks for strong examples and better tools before building. It records what to try, what could go wrong and how to test it. Research notes show the sources behind this example.",
        ],
        [
          "Compare directions",
          "Try the same task in the trail index and the illustrated atlas. Keep a copy, then change one choice to see what helped.",
        ],
        [
          "Hand off the design",
          "Add review notes and download the decision file from Brief. Use it with your task brief to compose inputs for the person or agent building the page.",
        ],
        [
          "Review a version",
          "Once the work is built, sync the work folder in Web Studio. Capture the version, check it at phone and desktop sizes and attach feedback to that version.",
        ],
        [
          "Improve the checks",
          "Use browser findings and independent critiques to locate weak spots. When a defect slips through, test the check on both a broken and a working example. Your ratings are optional and count only when you set them.",
        ],
        [
          "Check the revision",
          "Repeat the task on the next version. If a change helps, try it on a second brief before making it a default.",
        ],
      ]) +
      btn("Research notes", "sources") +
      btn("Set the brief", "configure", "primary") +
      btn("Export " + active().title, "receipt"),
  );
}
// Templates carry data only. Keep interaction handlers here so a catalog
// entry can never inject JavaScript into a button.
const actions = new Map(
  Object.entries({
    help,
    inspect,
    entry,
    applyRef,
    useRef,
    configure,
    sources,
    receipt,
    useTreatment,
    feedback,
    downloadDecisions,
    queueIssue,
    branch,
    growth,
    directory,
    vary,
    diff,
    save,
    trail,
    focusGuide,
    setMotion,
    explainMotion,
    togglePlayback,
    toggleMap,
    replay: () => replay(cur),
    guide: () => {
      showGuide();
      $("#desk").focus({ preventScroll: true });
    },
    more,
    history: () => go("history"),
    returnToDesk: () => go("edit"),
    compare: () => go("compare"),
    shuffle: () => vary(true),
    edit(index) {
      $("dialog").close();
      edit(index);
    },
    section(index) {
      tab = tab === index ? -1 : index;
      draw();
      document
        .querySelectorAll(".group > button")
        .item(index)
        ?.focus({ preventScroll: true });
    },
    removeNote(index) {
      flags.splice(index, 1);
      draw();
    },
  }),
);
document.addEventListener("click", (event) => {
  if (event.target.closest("dialog a[target=_parent]")) $("dialog").close();
  const button = event.target.closest("[data-action]");
  if (!button) return;
  const [id, ...args] = button.dataset.action.split(" ");
  if (id === "select") return button.select();
  const handler = actions.get(id);
  if (handler)
    handler(...args.map((arg) => (/^\d+$/.test(arg) ? Number(arg) : arg)));
});
document.addEventListener("change", ({ target }) => {
  const { change, key, index } = target.dataset;
  switch (change) {
    case "direction":
      edit(Number(target.value));
      break;
    case "comparison":
      diff(Number(index), Number(target.value));
      break;
    case "policy":
      setMotion(target.value);
      break;
    case "identity":
      changeIdentity(target.value);
      break;
    case "impact":
      impact();
      break;
    case "seed":
      if (target.value && target.checkValidity()) setSeed(target.valueAsNumber);
      else target.value = active().seed;
      break;
    case "setChoice":
      setChoice(key, target.value);
      break;
    case "changeMode":
      changeMode(key, target.value);
      break;
    default:
      return;
  }
  const replacement = [...document.querySelectorAll("[data-change]")].find(
    (el) => el.dataset.change === change && el.dataset.key === key,
  );
  replacement?.focus({ preventScroll: true });
});
