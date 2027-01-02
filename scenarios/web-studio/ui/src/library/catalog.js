/* global records */
const $ = (s) => document.querySelector(s),
  esc = (x) =>
    String(x)
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll('"', "&quot;");
const featuredNames = [
  "80s synthwave",
  "Swiss /",
  "Botanical (general)",
  "Line and spectrum",
  "Risograph",
  "Supergraphics",
  "Bauhaus",
  "Grainy gradient",
];
const featured = featuredNames
  .map((n) => records.find((r) => r.type === "Styles" && r.name.startsWith(n)))
  .filter(Boolean);
const all = [...featured, ...records.filter((r) => !featured.includes(r))];
const choices = new Map(),
  notes = new Map();
const examples = (r) => r.specimens || [];
const art = (i, j = 0) =>
  '<span class=paper><img loading="lazy" alt="' +
  esc(all[i].name) +
  " · study " +
  (j + 1) +
  '" src="../' +
  esc(examples(all[i])[j].path) +
  '"></span>';
const resource = (r, j) => ({
  kind: r.type,
  id: r.id,
  title: r.name,
  revision: examples(r)[j]?.revision || r.revision,
  specimenId: j == null ? "" : "folio:" + r.id + ":" + j,
});
let lab = {},
  evidence = {},
  overview = {};
function status(message) {
  document.querySelectorAll("output").forEach((o) => (o.textContent = message));
}
async function api(path, data, method = data ? "POST" : "GET") {
  const response = await fetch(new URL("../api/v1/" + path, location.href), {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(data),
  });
  const body = await response.json();
  if (!response.ok)
    throw new Error(
      body.error?.message || body.message || body.error || response.statusText,
    );
  return body;
}
async function refresh() {
  const results = await Promise.allSettled(
    ["lab", "evidence", "overview"].map((path) => api(path)),
  );
  [lab, evidence, overview] = results.map((result) => result.value || {});
  status(
    results.some((r) => r.status === "rejected")
      ? "Some data is unavailable. Refresh to retry."
      : "",
  );
}
async function save(path, data, after, method) {
  const button = document.activeElement;
  button.disabled = true;
  try {
    const response = await api(path, data, method);
    $("dialog").close();
    await refresh();
    after(response);
  } catch (error) {
    status(error.message);
  } finally {
    button.disabled = false;
  }
}
function route(name) {
  if (parent !== window)
    parent.postMessage({ type: "folio-route", page: name }, location.origin);
  if (location.hash === "#" + name) show();
  else location.hash = name;
}
function show() {
  if (location.hash === "#proven" || location.hash === "#explore") {
    filter = "All collections";
    term = "";
    state =
      location.hash === "#proven" ? "Repeated task success" : "No task ratings";
  }
  $("dialog").close();
  if (
    location.hash === "#quality" ||
    (!location.hash && location.search.includes("page=quality"))
  )
    quality();
  else home();
}
window.addEventListener("hashchange", show);
window.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && !$("dialog").open && $("article"))
    $(".hero button").click();
});
let filter = "All collections",
  term = "",
  state = "Any coverage",
  savedY = 0;
const btn = (text, action, css = "") =>
  '<button class="' + css + '" onclick="' + action + '">' + text + "</button>";
function page(html) {
  $("main").innerHTML = html;
  scrollTo(0, 0);
}
const opts = (list, v) =>
  list
    .map(
      (x) => "<option " + (v === x ? "selected" : "") + ">" + x + "</option>",
    )
    .join("");
function home(back = false) {
  page(`<div class="hero row"><h1>Design library</h1>${btn("Plan a batch ↗", "batch()")}</div>
<div class="tools row"><input type=search aria-label="Search" placeholder="Search ${all.length} entries…" value="${esc(term)}" oninput="term=this.value;grid()"><select aria-label="Collection" onchange="filter=this.value;grid()">${opts(["All collections", ...new Set(all.map((r) => r.type))], filter)}</select><select aria-label="Coverage" onchange="state=this.value;grid()">${opts(["Any coverage", "With examples", "Needs example", "Repeated task success", "No task ratings", "Available in Fieldwork", "Pending review", ...verdicts], state)}</select></div><div class="row tools" style="justify-content:space-between"><b id=count></b><small>Vector studies · Independent of task ratings</small></div><div class=grid id=results></div><footer hidden></footer>`);
  grid();
  if (back) scrollTo(0, savedY);
}
function reset() {
  filter = "All collections";
  state = "Any coverage";
  term = "";
  home();
}
const test = (r) =>
  ({
    Styles:
      "Make two posters with different subjects and a third interpretation that avoids the obvious cliché. Check recognition without labels, legibility and originality.",
    Kits: "Build the same form in each supported mode. Exercise focus, errors, recovery and narrow screens.",
    Skills:
      "Compare two runs on the same brief with and without the method. Blind the reviewer to the route. Log time and defects.",
    Archetypes:
      "Show one task on phone and desktop, then repeat with long and missing content.",
    Capabilities:
      "Record the interaction at normal speed and with reduced motion. Test keyboard and touch.",
    Combinations:
      "Compare A alone, B alone and A + B with the same content and constraints.",
    Materials:
      "Compare light and dark surfaces with real text. Measure contrast at the weakest point.",
    History:
      "Verify the date and attribution against a primary source before attaching a historical example.",
    Comparisons:
      "Make matched examples with only the disputed trait changed. Check whether reviewers can distinguish them.",
    Studies:
      "Repeat the observation on a second task. Record where the conclusion breaks down.",
  })[r.type] ||
  "Check provenance and inspect the original. Record what transfers and what fails.";
function modal(x) {
  $("dialog div").innerHTML =
    x + btn("Close", "document.querySelector('dialog').close()");
  $("dialog").showModal();
}
function review(r, j) {
  const ref = resource(r, j);
  return lab.reviews?.find(
    (x) => x.specimenId === ref.specimenId && x.revision === ref.revision,
  );
}
function grid() {
  const matches = all.filter((r) => {
    const covered = examples(r).length > 0;
    const coverage = {
      "With examples": covered,
      "Needs example": !covered,
      "Repeated task success": support(r).some(
        (x) => x.dimensions.effectiveness?.repeated,
      ),
      "No task ratings": !!evidence.support && !support(r).length,
      "Available in Fieldwork": r.apply,
      "Any coverage": true,
      "Pending review": examples(r).some((_, j) => !review(r, j)),
      ...Object.fromEntries(
        verdicts.map((v) => [
          v,
          examples(r).some((_, j) => review(r, j)?.verdict === v),
        ]),
      ),
    };
    return (
      (filter === "All collections" || r.type === filter) &&
      coverage[state] &&
      JSON.stringify([r.name, r.group, r.details, r.id, r.type])
        .toLowerCase()
        .includes(term.trim().toLowerCase())
    );
  });
  $("#count").textContent = matches.length + " entries";
  $(".grid").innerHTML =
    matches
      .map((r) => {
        const i = all.indexOf(r),
          n = examples(r).length;
        const preferred = verdicts.includes(state)
          ? state
          : state === "Pending review"
            ? undefined
            : "Keep";
        const k = examples(r).findIndex(
          (_, j) => review(r, j)?.verdict === preferred,
        );
        const fallback = examples(r).findIndex((_, j) => !review(r, j));
        const index = k >= 0 ? k : Math.max(0, fallback);
        const shown = review(r, index)?.verdict;
        const caption = n
          ? n + " studies · " + (shown || r.type)
          : esc(r.group || "View record") + " ↗";
        return btn(
          (n ? art(i, index) : "<span class=k>" + esc(r.type) + "</span>") +
            "<b>" +
            (choices.has(i) ? "✓ " : "") +
            esc(r.name) +
            "</b><small>" +
            caption +
            "</small>",
          "savedY=scrollY;item(" + i + "," + index + ")",
          "tile " + (n ? "" : "plain"),
        );
      })
      .join("") ||
    (state === "Repeated task success"
      ? "<p>No matching revisions have strong effectiveness ratings on two separate works from the same source.</p>"
      : "") + btn("Clear filters", "reset()");
  $("footer").style.display = choices.size ? "flex" : "none";
  $("footer").innerHTML =
    btn(choices.size + " selected · Preview brief ↗", "brief()", "primary") +
    (choices.size > 1 ? btn("Compare", "compare()") : "") +
    btn("Clear", "choices.clear();grid()");
}
const verdicts = ["Keep", "Revise", "Reject"];
function item(i, j = 0) {
  const r = all[i],
    v = examples(r),
    vote = review(r, j);
  page(
    `<div class="hero row">${location.hash === "#quality" ? btn("← Quality", "quality()") : btn("← Library", "home(true)")}<small>${esc(r.type + " / " + (r.group || r.id))}</small></div><div class=split>
 <div class="art col">${v.length ? art(i, j) + "<div class=row>" + v.map((_, k) => btn(art(i, k), "item(" + i + "," + k + ")", "mini " + (j === k ? "active" : ""))).join("") + "<b>Study " + (j + 1) + "</b></div>" : '<div class="panel col"><span class=k>Example needed</span><h2>What would demonstrate this?</h2><p>' + test(r) + "</p></div>"}</div>
 <article class=col><h2>${esc(r.name)}</h2><p>${esc(
   Object.values(r.details)
     .filter((x) => typeof x === "string")
     .sort((a, b) => b.length - a.length)[0] || r.id,
 ).replaceAll("**", "")}</p>
 <div class=row>${btn(choices.has(i) && choices.get(i) === j ? "Remove from brief" : choices.has(i) ? "Use this study" : "+ Add to brief", "toggle(" + i + "," + j + ")", "primary")}${btn("Plan a test", "batch(" + i + "," + j + ")")}${choices.size ? "" : btn("Use in brief", "choices.set(" + i + "," + j + ");sendBrief()", "use")}${choices.size ? btn("Preview brief · " + choices.size, "brief()") : ""}</div>
 ${v.length ? '<div class="panel col"><b>' + (vote ? esc(vote.verdict + " · " + vote.note) : "Does this represent the style?") + '</b><label>Showcase review<textarea id=reason placeholder="What should change or stay?"></textarea></label><div class=row>' + verdicts.map((x, k) => btn(x, "voteOn(" + i + "," + j + "," + k + ")")).join("") + "</div></div>" : ""}
 ${studyReports(r)}<div class="panel col"><span class=k>Evidence in work</span><b>${summary(r)}</b><p>Each work contributes its latest observation per dimension. Showcase reviews stay separate.</p>${btn("Inspect quality →", "route('quality')")}</div>
 ${r.apply ? '<a target="_parent" href="../#/system/studio/' + encodeURIComponent(r.id) + '">Open in Fieldwork →</a>' : ""}
 ${external(r.url, "Read original ↗")}
 <details><summary>Full library record</summary><p>${esc(r.id + " · " + r.revision)}</p>${Object.entries(
   r.details,
 )
   .map(
     ([k, x]) =>
       "<p><b>" +
       esc(k.replaceAll("_", " ")) +
       "</b><br>" +
       esc(typeof x === "object" ? JSON.stringify(x) : x) +
       "</p>",
   )
   .join("")}</details>
 ${btn("Copy for brief", "copyRecord(" + i + ")")}</article></div>`,
    location.hash === "#quality" ? 1 : 0,
  );
}
function external(url, label) {
  if (url?.startsWith("/api/v1/lab/jobs/"))
    url = new URL(".." + url, location.href).href;
  return /^(https?:\/\/|\/(?![/\\]))/.test(url)
    ? '<a target="_blank" rel="noopener" href="' +
        esc(url) +
        '">' +
        label +
        "</a>"
    : "";
}
function toggle(i, j) {
  if (choices.get(i) === j) choices.delete(i);
  else choices.set(i, j);
  item(i, j);
}
function voteOn(i, j, k) {
  save(
    "lab/reviews",
    { ...resource(all[i], j), verdict: verdicts[k], note: $("#reason").value },
    () => item(i, j),
  );
}
function describe(r) {
  return Object.entries(r.details)
    .map(
      ([k, v]) =>
        k.replaceAll("_", " ") +
        ": " +
        (typeof v === "object" ? JSON.stringify(v) : v),
    )
    .concat(r.url || "")
    .join("\n")
    .replaceAll("**", "");
}
async function copyRecord(i) {
  const r = all[i],
    text = [r.name, r.id, describe(r)].join("\n");
  try {
    await navigator.clipboard.writeText(text);
    status("Copied");
  } catch {
    modal("<textarea readonly>" + esc(text) + "</textarea>");
    $("dialog textarea").select();
  }
}
function brief() {
  modal(
    "<h2>Brief references</h2><p>Describe what to borrow from each.</p>" +
      [...choices]
        .map(
          ([i, j]) =>
            "<label>" +
            esc(all[i].name) +
            (examples(all[i]).length ? " · Study " + (j + 1) : "") +
            '<textarea oninput="notes.set(' +
            i +
            ',this.value)" placeholder="Use only the type treatment…">' +
            esc(notes.get(i) || "") +
            "</textarea></label>",
        )
        .join("") +
      btn("Use in brief", "sendBrief()", "primary") +
      btn("Queue a comparison", "batch(-1)"),
  );
}
function sendBrief() {
  const items = [...choices].map(([i, j]) => {
    const r = all[i];
    return {
      ...resource(r, examples(r).length ? j : undefined),
      revision: r.revision,
      specimenRevision: examples(r)[j]?.revision,
      specimenPath: examples(r)[j]?.path,
      description: [notes.get(i), describe(r)].filter(Boolean).join("\n"),
      recommendation: summary(r),
    };
  });
  parent.postMessage({ type: "brief-library", items }, location.origin);
  choices.clear();
  notes.clear();
  $("dialog").close();
}
function compare() {
  modal(
    "<h2>Compare selections</h2><div class=split>" +
      [...choices]
        .map(
          ([i, j]) =>
            "<div class=col>" +
            (examples(all[i]).length ? art(i, j) : "") +
            "<b>" +
            esc(all[i].name) +
            "</b><p>" +
            summary(all[i]) +
            "</p><small>" +
            test(all[i]) +
            "</small></div>",
        )
        .join("") +
      "</div>" +
      btn("Queue a comparison", "batch(-1)", "primary") +
      btn("Preview brief", "brief()"),
  );
}
let planned = [];
function batch(i, j) {
  const type =
    i == null
      ? filter === "All collections"
        ? "Styles"
        : filter
      : all[i]?.type;
  modal(
    "<span class=k>Lab · Test plan</span><h2>" +
      (i == null
        ? "Plan a batch"
        : i === -1
          ? "Compare selections"
          : esc(all[i].name)) +
      "</h2>" +
      (i == null
        ? '<select aria-label="Batch type" id=kind onchange="plan()">' +
          opts([...new Set(all.map((r) => r.type))], type) +
          '</select><select aria-label="Batch size" id=size onchange="plan()">' +
          opts([3, 5, 10, 25, 100], 3) +
          "</select>"
        : "") +
      "<div id=plan class=col></div><small>Queues work for a reviewer or agent. No ratings change.</small>",
  );
  window.plan = () => {
    const rows =
      i == null
        ? all
            .filter((r) => r.type === $("#kind").value)
            .sort((a, b) => Number(inQueue(a)) - Number(inQueue(b)))
            .slice(0, +$("#size").value)
        : i === -1
          ? [...choices.keys()].map((k) => all[k])
          : [all[i]];
    planned = rows.map((r) =>
      resource(
        r,
        examples(r).length
          ? i === -1
            ? choices.get(all.indexOf(r))
            : j
          : undefined,
      ),
    );
    const promptText =
      (i === -1
        ? "Compare " +
          rows.map((r) => r.name).join(" / ") +
          " on identical content. Change one variable at a time. Blind the reviewer. "
        : "") +
      [...new Set(rows.map(test))].join("\n") +
      " Record inputs, artifacts, failed checks and the revised result.";
    $("#plan").innerHTML =
      "<b>" +
      rows.map((r) => esc(r.name)).join(" · ") +
      "</b><label>Test instructions<textarea rows=6>" +
      esc(promptText) +
      "</textarea></label>" +
      btn("Queue " + rows.length + " in Lab", "queueBatch()", "primary");
  };
  window.plan();
}
function inQueue(r) {
  return (
    lab.jobs?.some(
      (x) =>
        x.kind === r.type && x.resourceId === r.id && x.revision === r.revision,
    ) || false
  );
}
function queueBatch() {
  save(
    "lab/jobs",
    { resources: planned, prompt: $("#plan textarea").value },
    () => (location.hash === "#quality" ? labView() : route("quality")),
  );
}
const dimensions = ["fidelity", "execution", "effectiveness", "reliability"];
function support(r) {
  return (evidence.support || []).filter(
    (row) =>
      row.kind === r.type &&
      row.resourceId === r.id &&
      row.revision === r.revision,
  );
}
function summary(r) {
  if (!evidence.support) return "Evidence unavailable";
  const rows = support(r);
  if (!rows.length) return "No task rating for this revision";
  return rows
    .map((x) => {
      const fields = dimensions
        .filter((d) => x.dimensions[d])
        .map((d) => {
          const m = x.dimensions[d];
          return d + " " + m.strong + "/" + m.works;
        });
      return (
        (x.source === "ai" ? "AI" : "Operator") +
        " · " +
        x.works +
        (x.works === 1 ? " work" : " works") +
        " · 4 or 5 out of 5 for " +
        fields.join(", ")
      );
    })
    .join(" • ");
}
function studyReports(r) {
  const jobs = (lab.jobs || []).filter(
    (job) =>
      job.status === "complete" &&
      job.kind === r.type &&
      job.resourceId === r.id,
  );
  if (!jobs.length) return "";
  return (
    '<div class="panel col"><span class=k>Lab results</span>' +
    jobs
      .map(
        (job) =>
          "<div>" +
          external(job.url, "View study ↗") +
          "<p>" +
          esc(job.note) +
          "</p><small>" +
          esc([job.agent, job.model, job.executionId, job.revision].filter(Boolean).join(" · ")) +
          "</small></div>",
      )
      .join("") +
    "</div>"
  );
}
function assessment(u) {
  const entries = evidence.entries.filter(
    (x) =>
      x.versionId === u.versionId &&
      x.context === u.context &&
      x.kind === u.kind &&
      x.resourceId === u.resourceId &&
      x.revision === u.revision,
  );
  return (
    entries
      .map(
        (x) =>
          "<p>" +
          esc(
            x.source +
              " · " +
              dimensions
                .filter((d) => x[d])
                .map((d) => d + " " + x[d] + "/5")
                .join(" · "),
          ) +
          "</p><small>" +
          esc(x.note) +
          "</small>",
      )
      .join("") +
    btn("Evaluate", "evaluateUse(" + evidence.uses.indexOf(u) + ")")
  );
}
function evaluateUse(i) {
  const u = evidence.uses[i];
  const current = evidence.entries.find(
    (x) =>
      x.versionId === u.versionId &&
      x.context === u.context &&
      x.kind === u.kind &&
      x.resourceId === u.resourceId &&
      x.revision === u.revision &&
      x.source === "operator",
  );
  modal(
    "<span class=k>" +
      esc(u.context + " / " + u.versionId) +
      "</span><h2>" +
      esc(u.resourceId) +
      "</h2><small>" +
      esc(u.revision) +
      "</small><p>Rate observed qualities from 1 (poor) to 5 (excellent). Leave untested qualities blank.</p><div class=split>" +
      dimensions
        .map(
          (d) =>
            "<label>" +
            d +
            '<select id="' +
            d +
            '">' +
            opts(["", 1, 2, 3, 4, 5], current?.[d]) +
            "</select></label>",
        )
        .join("") +
      "</div><label>Observation<textarea id=observation>" +
      esc(current?.note || "") +
      "</textarea></label>" +
      btn("Save operator assessment", "assess(" + i + ")", "primary"),
  );
}
function assess(i) {
  const data = {
    ...evidence.uses[i],
    source: "operator",
    note: $("#observation").value,
  };
  for (const d of dimensions)
    if ($("#" + d).value) data[d] = Number($("#" + d).value);
  save("evidence", data, quality);
}
function work(id, label) {
  return (
    '<a target="_parent" href="../#/work/' +
    encodeURIComponent(id) +
    "/" +
    encodeURIComponent(label) +
    '">' +
    esc((overview.works?.[id]?.title || id) + " · " + label) +
    "</a>"
  );
}
function quality() {
  const q = overview.quality || {},
    jobs = lab.jobs || [],
    schedule = lab.schedule || {};
  const versions = Object.values(overview.works || {})
    .filter((w) => !w.archived)
    .flatMap((w) => w.versions || []);
  const verdict = versions.filter(
    (v) => v.feedback?.recorded && v.feedback.verdict,
  );
  const uses = (evidence.uses || []).filter((x) => x.context === "work");
  const styles = all.filter((r) => r.type === "Styles");
  const specimens = styles.flatMap((r) =>
    examples(r).map((_, j) => [all.indexOf(r), j]),
  );
  const pending = specimens.filter(([i, j]) => !review(all[i], j));
  const bars = [
    ["Recorded verdict", verdict.length],
    ["Confirmed resource use", new Set(uses.map((x) => x.versionId)).size],
    [
      "Operator assessment",
      new Set(
        (evidence.entries || [])
          .filter((x) => x.context === "work" && x.source === "operator")
          .map((x) => x.versionId),
      ).size,
    ],
  ];
  page(
    `<div class="hero row"><h1>Quality</h1>${btn("Refresh", "refresh().then(quality)")}</div>
 <div class=split><div class=col><span class=k>Real work / ${versions.length} versions</span>
 <h2>${verdict.length} verdicts. What helped?</h2>
 <p>${["Approve", "Promising", "Needs work"].map((x) => verdict.filter((v) => v.feedback.verdict === x).length + " " + x).join(" · ")}. A shared verdict cannot isolate one contribution.</p>
 ${bars.map(([a, b]) => '<div><div class=row style="justify-content:space-between"><b>' + a + "</b>" + b + " / " + versions.length + '</div><div class=bar><i style="width:' + (100 * b) / Math.max(1, versions.length) + '%"></i></div></div>').join("")}
 <details class=panel><summary>How much evidence is enough?</summary><p>Inspect the task and the reviewer before reusing a result. We show how many distinct works support each dimension, separately for people and AI. Each work contributes its latest rating on that dimension. Missing ratings have no weight.</p><p>The Library filter for repeated task success requires effectiveness ratings of 4 or 5 on at least two works, with no lower current result from that source on that revision. This is a discovery aid. Check other sources for disagreement.</p></details>
 <h2>Confirmed uses</h2>
 ${uses.map((u) => "<details class=panel><summary>" + esc(u.kind + " · " + u.resourceId) + "</summary>" + work(u.workId, u.versionId.slice(u.workId.length + 2)) + "<p>" + esc(u.revision) + "</p><div class=col>" + assessment(u) + "</div></details>").join("") || "<p>Confirm the exact resource revision on a work version to evaluate it here.</p>"}
 <h2>Who generated the designs?</h2>
 <p>Reported credits for matching work snapshots. Compare task and review context before drawing conclusions about a model.</p>
 ${(q.generators || []).map((g) => {
   const reviewed = g.outcomes.filter((o) => o.verdict);
   const count = new Set(g.outcomes.map((o) => o.workId)).size;
   return `<details class=panel><summary>${esc(g.agent || "Unreported agent")} · ${esc(g.model || "Unreported model")} · ${reviewed.length}/${g.outcomes.length} reviewed</summary>
   <p>${count} distinct work${count === 1 ? "" : "s"} · ${["Approve", "Promising", "Needs work"].map((v) => reviewed.filter((o) => o.verdict === v).length + " " + v).join(" · ")}</p>
   ${g.outcomes.map((o) => "<div class=row>" + work(o.workId, o.label) + "<small>" + esc([o.verdict || "Awaiting verdict", o.executionId].filter(Boolean).join(" · ")) + "</small></div>").join("")}</details>`;
 }).join("") || "<p>No active generation records matched a snapshot.</p>"}
 <h2>Skill history</h2><small>Includes finding owners. Links can overlap across skills.</small>
 ${(q.skills || []).map((s) => "<details class=panel><summary>" + esc(s.name) + " · " + Number(s.reviews || 0) + " linked verdicts</summary><p>" + esc(s.note || "") + "</p><p>" + esc(s.signal || "") + "</p><small>" + Number(s.findingsOpen || 0) + " open · " + Number(s.findingsResolved || 0) + " resolved</small></details>").join("")}
 <h2>Repeated findings</h2>
 ${(q.patterns || []).map((p) => "<details class=panel><summary>" + esc(p.title) + "</summary><div class=col>" + p.examples.map((x) => work(x.workId, x.label)).join("") + "</div></details>").join("") || "<p>No repeated findings.</p>"}
 <details class=panel><summary>Findings by facet</summary>${(q.facets || []).map((f) => "<p>" + esc(f.label + " · " + f.open + " open / " + f.count) + "</p>").join("")}</details>
 </div><div class=col>
 <div class="panel col"><span class=k>Library studies</span><h2>${styles.filter((r) => examples(r).length).length} of ${styles.length} styles illustrated</h2><div class=row>${(pending.length
   ? pending
   : specimens
 )
   .slice(0, 3)
   .map(([i, j]) => btn(art(i, j), "item(" + i + "," + j + ")", "mini"))
   .join(
     "",
   )}<small>${specimens.length - pending.length} / ${specimens.length} reviewed</small></div><p>These studies show what a style looks like. Test it on a task to judge its fit.</p>
 <div class=row>${pending.length ? btn("Review studies", "item(" + pending[0].join(",") + ")", "primary") : ""}${btn("Plan a batch", "batch()")}</div>
 <details><summary>Review history</summary>${(lab.reviews || []).map((v) => "<p>" + esc(v.verdict + " · " + v.specimenId + " · " + v.note) + "</p><small>" + esc(v.createdAt + " · " + v.revision) + "</small>").join("")}</details></div>
 <h2 id=lab>Lab · ${jobs.filter((x) => x.status === "queued").length} queued</h2>
 <p>${schedule.enabled ? "Next batch " + esc(new Date(schedule.nextRun).toLocaleString()) : "Automatic batches are off."}</p>
 <div class=row>${btn("Schedule", "scheduleBatch()")}${btn("Claim next", "claim()")}</div>
 ${jobs.map(jobCard).join("")}
 <h2>Open findings · ${q.fixQueue?.length || 0}</h2>
 ${(q.fixQueue || []).map((f) => "<details class=panel><summary>" + esc(f.where) + "</summary><p>" + esc(f.title) + "</p><small>" + esc(f.severity + " · " + f.findingId + " · " + (f.skill || "Unassigned")) + "</small><p>" + work(f.workId, f.versionLabel) + "</p></details>").join("")}</div></div>`,
    1,
  );
}
function followUp(i) {
  const job = lab.jobs[i];
  planned = [
    {
      kind: job.kind,
      id: job.resourceId,
      title: job.title,
      specimenId: job.specimenId,
      revision: job.revision,
    },
  ];
  modal(
    "<h2>" +
      esc(job.title) +
      "</h2><small>Follow up on " +
      esc(job.id) +
      "</small><div id=plan><label>Test instructions<textarea rows=5>" +
      esc(
        "Replay " +
          job.id +
          " with one change. Check for regressions. " +
          job.note,
      ) +
      "</textarea></label></div>" +
      btn("Queue follow-up", "queueBatch()", "primary"),
  );
}
function jobCard(x, i) {
  const u = evidence.uses?.find(
    (u) => u.context === "showcase" && u.versionId === x.id,
  );
  return (
    '<details class=panel data-job="' +
    esc(x.id) +
    '"><summary>' +
    esc(x.status + " · " + x.title + " · " + x.id.slice(0, 6)) +
    "</summary><div class=col><small>" +
    esc([x.agent, x.model, x.executionId, x.id, x.specimenId, x.revision].filter(Boolean).join(" · ")) +
    "</small><p>" +
    esc((x.checks || []).join(" · ")) +
    "</p><pre>" +
    esc(x.prompt) +
    "</pre>" +
    external(x.url, "View result ↗") +
    "<p>" +
    esc(x.note) +
    "</p>" +
    (x.status === "claimed"
      ? btn("Complete job", "finishJob(" + i + ")")
      : "") +
    (u ? assessment(u) : "") +
    btn("Follow up", "followUp(" + i + ")") +
    "</div></details>"
  );
}
function labView() {
  quality();
  $("#lab").scrollIntoView();
}
function claim() {
  modal(
    "<h2>Claim next job</h2><label>Agent name<input id=agent></label>" +
      btn("Claim", "claimNext()", "primary"),
  );
}
function claimNext() {
  save("lab/claim", { agent: $("#agent").value }, claimed);
}
function claimed(job) {
  labView();
  const row = document.querySelector('[data-job="' + CSS.escape(job.id) + '"]');
  if (row) {
    row.open = true;
    row.scrollIntoView();
  }
}
function finishJob(i) {
  modal(
    "<h2>Complete job</h2><label>Assigned agent<input id=agent></label><label>Generating model (if known)<input id=model></label><label>Execution ID (if known)<input id=execution></label><label>Result URL<input id=url></label><label>Findings<textarea id=result></textarea></label>" +
      btn("Save result", "completeJob(" + i + ")", "primary"),
  );
}
function completeJob(i) {
  save(
    "lab/jobs/" + encodeURIComponent(lab.jobs[i].id) + "/complete",
    {
      agent: $("#agent").value,
      model: $("#model").value,
      executionId: $("#execution").value,
      url: $("#url").value,
      note: $("#result").value,
    },
    labView,
  );
}
function scheduleBatch() {
  const s = lab.schedule || {};
  modal(
    "<h2>Automatic Lab batches</h2><p>Enabling queues the first batch immediately. The schedule rotates through the catalog. " +
      (lab.agentEnabled
        ? "Agent dispatch is enabled for future scheduled batches."
        : "Automatic checks run locally. Creative jobs wait for an agent to claim them.") +
      '</p><label>Hours between batches<input id=hours type=number min=1 max=8760 value="' +
      Number(s.intervalHours || 24) +
      '"></label><label>Jobs per batch<input type=number min=1 max=100 id=batchsize value="' +
      Number(s.batchSize || 5) +
      '"></label><label>Instructions<textarea id=instructions>' +
      esc(s.prompt || "") +
      "</textarea></label>" +
      btn("Enable and queue", "setSchedule(true)", "primary") +
      (s.enabled ? btn("Disable", "setSchedule(false)") : ""),
  );
}
function setSchedule(enabled) {
  save(
    "lab/schedule",
    {
      enabled,
      intervalHours: Number($("#hours").value),
      batchSize: Number($("#batchsize").value),
      prompt: $("#instructions").value,
      resources: lab.schedule?.resources || [],
    },
    labView,
    "PUT",
  );
}
Object.assign(window, {
  followUp,
  reset,
  toggle,
  voteOn,
  copyRecord,
  brief,
  sendBrief,
  compare,
  batch,
  queueBatch,
  evaluateUse,
  assess,
  claim,
  claimNext,
  finishJob,
  completeJob,
  scheduleBatch,
  setSchedule,
});
window.addEventListener("folio-resume", () => refresh().then(show));
refresh().then(show);
