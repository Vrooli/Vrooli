import { esc as e, pageURL } from "./workspace.js";
import { icon, spot } from "./art.js";

export const tasks = (c) => c.strategy?.tasks || [];
const card = (html) => '<section class="box pad stack">' + html + "</section>";
const block = (title, text) =>
  '<div class="stack tight"><h2>' +
  e(title) +
  "</h2><p>" +
  e(text) +
  "</p></div>";
const hint = (text) => '<div class="eyebrow">' + e(text) + "</div>";
const cue = (text) => '<div class="origin9">' + e(text) + "</div>";
const button = (c, text, run, cls = "btn", glyph = "") =>
  '<button type="button" class="' +
  cls +
  '" data-action="' +
  c.action(run) +
  '">' +
  (glyph ? icon(glyph, 17) : "") +
  e(text) +
  "</button>";
const item = (c, title, text, run, glyph = "", suffix = "") =>
  '<button type="button" class="item" data-action="' +
  c.action(run) +
  '">' +
  (glyph ? '<span class="badge">' + icon(glyph, 21) + "</span>" : "") +
  '<span class="grow"><b>' +
  e(title) +
  "</b><small>" +
  e(text) +
  "</small></span>" +
  suffix +
  icon("chevron-right") +
  "</button>";
const field = (name, title, value = "", type = "text", required = true) =>
  "<label>" +
  e(title) +
  '<input type="' +
  type +
  '" name="' +
  name +
  '" value="' +
  e(value) +
  '" maxlength="2000" ' +
  (required ? "required" : "") +
  "></label>";
const select = (name, title, items, value) =>
  "<label>" +
  e(title) +
  '<select name="' +
  name +
  '">' +
  items
    .map(
      (x) =>
        "<option " + (x === value ? "selected" : "") + ">" + e(x) + "</option>",
    )
    .join("") +
  "</select></label>";
const read = (el) => {
  const form = el.closest("form");
  if (form.reportValidity())
    return Object.fromEntries(
      [...new FormData(form)].map(([k, v]) => [
        k,
        typeof v === "string" ? v.trim() : v,
      ]),
    );
};
function form(c, body, label, save) {
  const submit = "action-" + id();
  return (
    '<form class="stack strategyForm" data-submit="' +
    submit +
    '">' +
    body +
    '<button class="primary" type="button" id="' +
    submit +
    '" data-action="' +
    c.action(async (ev, el) => {
      const data = read(el);
      if (data) await save(data);
    }) +
    '">' +
    e(label) +
    "</button></form>"
  );
}
const rows = (c, kind) =>
  c.list(kind).sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
const preview = (c, body) =>
  c.api("/api/v1/projects/" + c.project.id + "/strategy", {
    method: "POST",
    body,
  });
async function update(c, kind, key, data) {
  if (data) await c.save(kind, key, data);
  else await c.remove(kind, key);
  c.close();
  await c.reload();
}
const id = () => crypto.randomUUID();
const stateText = {
  unknown: "Unknown",
  conflict: "Conflict",
  fail: "Needs work",
  pass: "Passed",
  stale: "Expired",
};
const state = (x) =>
  '<span class="state10 ' +
  e(x.state) +
  '">' +
  e(stateText[x.state]) +
  "</span>";
const checkList = (d) => d.path.flatMap((s) => s.checks);
function strategy(c, d = c.strategy) {
  const current = d.path[d.active];
  const map = d.path
    .map(
      (g, i) =>
        '<div class="station10 ' +
        (i === d.active ? "current10" : !g.open ? "clear10" : "") +
        '"><div class="row"><i>' +
        (g.open ? i + 1 : icon("check", 17)) +
        "</i><h3>" +
        e(g.name) +
        "</h3></div>" +
        g.checks
          .map((x) =>
            item(c, x.label, x.seen, () => inspect(c, x), "", state(x)),
          )
          .join("") +
        "</div>",
    )
    .join("");
  const choices =
    button(c, "Edit goal", () => c.editGoal(), "btn", "pencil") +
    button(
      c,
      "Compare projects",
      () =>
        c.modal(
          "Choose a project",
          c.projects
            .map((p) =>
              item(
                c,
                p.name,
                p.goal,
                () => {
                  c.close();
                  return c.switchProject(p.id);
                },
                p.id === c.project.id ? "check" : "globe",
              ),
            )
            .join(""),
        ),
      "btn",
      "layers",
    );
  const header =
    '<div class="between wrap head9"><div>' +
    hint(c.project.name + " / Strategy") +
    "<h1>" +
    e(d.goal) +
    '</h1></div><div class="wrap">' +
    choices +
    "</div></div>";
  const journey = card(
    hint("The customer journey") +
      "<h2>" +
      e(d.audience) +
      '</h2><small>Choose a step to see the evidence or try a different result.</small><div class="map10">' +
      map +
      "</div>",
  );
  const question = card(
    hint("A question worth testing") +
      block(d.question, d.asset) +
      cue(d.rival) +
      button(c, "Compare search evidence", () => c.go("AI answers"), "quiet"),
  );
  const decision = card(
    hint("Decision") +
      block(
        current ? "First, " + current.name.toLowerCase() : "Ready for review",
        d.stop,
      ) +
      button(
        c,
        "See suggested work",
        () => c.go("Now"),
        "primary",
        "arrow-left",
      ),
  );
  const measure = card(
    block("What counts", d.measure) +
      button(c, "Review results", () => c.go("Results"), "link"),
  );
  const method = card(
    block(
      "How Trace decides",
      "Resolve the earliest unproven step. Later work stays visible. A private repair never changes public evidence.",
    ) +
      button(c, "Test a new method", () => c.go("Methods")) +
      button(c, "Edit strategy", () => edit(c), "link"),
  );
  const owner = d.owner
    ? card(
        block(d.milestone, d.risk) +
          "<small>" +
          e(d.owner) +
          " · " +
          e(d.review) +
          "</small>",
      )
    : "";
  return (
    '<div class="compass10">' +
    header +
    (d.warning ? cue(d.warning) : "") +
    '<div class="split9"><div class="stack">' +
    journey +
    question +
    '</div><div class="stack">' +
    decision +
    measure +
    owner +
    method +
    "</div></div></div>"
  );
}
const planLabels = {
  audience: "Who needs this?",
  question: "What would they ask?",
  asset: "What can we show?",
  rival: "What could they do instead?",
  measure: "What counts as success?",
  stop: "When should we stop?",
};
function edit(c) {
  const d = c.strategy;
  const saved = c.get("roadmap", "current");
  const plan =
    saved?.goal === d.goal
      ? saved
      : {
          goal: d.goal,
          path: d.path.filter((s) => !s.checks[0].id.startsWith("capture-")),
          ...Object.fromEntries(Object.keys(planLabels).map((k) => [k, d[k]])),
        };
  const fields = Object.entries(
    plan.owner
      ? {
          ...planLabels,
          owner: "Owner",
          review: "Review date or trigger",
          milestone: "Milestone",
          risk: "Risk",
        }
      : planLabels,
  )
    .map(([k, v]) => field(k, v, plan[k]))
    .join("");
  const checks =
    '<details><summary>Journey steps · JSON</summary><label>Check IDs must be unique<textarea name="path" rows="9">' +
    e(JSON.stringify(plan.path, null, 2)) +
    "</textarea></label></details>";
  const importPlan =
    "<details><summary>Use a research plan</summary>" +
    form(
      c,
      '<label>Strategy file<input required type="file" name="file" accept=".json"></label>',
      "Review plan",
      async ({ file }) => {
        const data = JSON.parse(await file.text());
        await preview(c, { plan: data });
        c.modal(
          "Replace this strategy?",
          block(data.audience, data.question) +
            cue(data.stop) +
            button(
              c,
              "Use this plan",
              () => update(c, "roadmap", "current", data),
              "primary",
            ),
        );
      },
    ) +
    "</details>";
  c.modal(
    "Edit strategy",
    cue(
      "A new revision needs fresh observations. Prior evidence stays in history.",
    ) +
      form(c, fields + checks, "Save strategy", async (values) => {
        const data = { ...plan, ...values, path: JSON.parse(values.path) };
        await preview(c, { plan: data });
        await update(c, "roadmap", "current", data);
      }) +
      importPlan,
  );
}
function inspect(c, x) {
  const capture = x.id.startsWith("capture-");
  const history = rows(c, "evidence").filter((y) => y.data.id === x.id);
  const controls = ["pass", "fail", "unknown"]
    .map((v) =>
      button(c, stateText[v], async () => {
        const d = await preview(c, { id: x.id, state: v });
        c.modal(
          "What if · Simulated evidence",
          cue(x.label + " · " + stateText[v]) +
            block(
              d.path[d.active]?.name || "Ready for review",
              d.tasks[0].title,
            ) +
            button(c, "Restore evidence", () => c.close(), "primary"),
        );
      }),
    )
    .join("");
  const detail =
    state(x) +
    block(x.label, x.seen) +
    "<small>" +
    e(x.source || "No source yet") +
    " · " +
    e(x.at || "Undated") +
    "</small>" +
    block("Next action", x.action) +
    cue(x.test);
  const prior = history.length
    ? "<details><summary>History · " +
      history.length +
      "</summary>" +
      history
        .map(
          ({ data: y }) =>
            "<p>" +
            e(y.at) +
            " · " +
            e(y.state) +
            " · " +
            e(y.seen) +
            " · " +
            e(y.source) +
            "</p>",
        )
        .join("") +
      "</details>"
    : "";
  c.modal(
    "Check the evidence",
    detail +
      (capture
        ? button(
            c,
            "Capture again",
            () => {
              c.close();
              c.go("Checks");
            },
            "primary",
          )
        : button(c, "Record observation", () => record(c, x), "primary")) +
      hint("What if") +
      '<div class="wrap">' +
      controls +
      "</div>" +
      prior,
  );
}
function record(c, x) {
  const fields =
    select("state", "Result", ["unknown", "fail", "pass"]) +
    field("seen", "What happened?") +
    field("source", "Evidence reference") +
    field("at", "Observed on", new Date().toISOString().slice(0, 10), "date") +
    field("ttl", "Valid for how many days?", 7, "number");
  c.modal(
    "Record observation",
    cue(x.test) +
      form(c, fields, "Save observation", async (data) => {
        if (
          !Number.isInteger(+data.ttl) ||
          +data.ttl < 1 ||
          +data.ttl > 365 ||
          Date.parse(data.at) > Date.now() ||
          !data.seen ||
          !data.source
        )
          throw Error("Use a past or current date, a source and 1–365 days.");
        await update(c, "evidence", id(), {
          ...data,
          ttl: +data.ttl,
          id: x.id,
          signal: x.signal,
          goal: c.strategy.goal,
          planRevision: c.strategy.planRevision,
        });
      }),
  );
}

const probes = [
  ["Page loads, handoff fails", "journey", "fail", true],
  ["Page loads, handoff works", "journey", "pass", false],
  ["Receipt missing", "journey", "unknown", false],
  ["Previous build only", "journey", "stale", false],
  ["Other project · booking fails", "journey", "fail", true],
  ["Share image missing", "share_card", "fail", false],
].map(([name, signal, state, expect]) => ({ name, signal, state, expect }));
function report(trial) {
  const matched = trial.rows.filter((x) => x.actual === x.expect).length;
  return (
    '<div class="noTop">' +
    trial.rows
      .map(
        (x) =>
          '<div class="between test10"><span>' +
          e(x.name) +
          '</span><b class="' +
          (x.actual === x.expect ? "good" : "bad") +
          '">' +
          (x.actual !== x.expect ? "Missed" : x.actual ? "Suggest" : "Skip") +
          "</b></div>",
      )
      .join("") +
    "</div>" +
    cue(
      matched +
        " of " +
        trial.rows.length +
        " examples matched. " +
        (trial.ok
          ? "Eligible for private suggestions. Customer benefit is still unknown."
          : "Rejected. A working page can hide a broken task."),
    )
  );
}
async function replay(c, revised = false) {
  const rule = {
    signal: revised ? "journey" : "page_load",
    when: "fail",
    action: "Replay the last action",
  };
  const d = await preview(c, { rule, probes });
  c.modal(
    "Test a new method",
    hint(revised ? "Revision" : "First idea") +
      block(
        "When should we replay a task?",
        revised
          ? "Look for a failed visitor action."
          : "Look for a failed page load.",
      ) +
      report(d.trial) +
      button(
        c,
        revised ? "Try on this project" : "Try revised rule",
        () => (revised ? compose(c) : replay(c, true)),
        "primary",
      ),
  );
}
function compose(c) {
  const signals = [...new Set(checkList(c.strategy).map((x) => x.signal))];
  const cases =
    '<details><summary>Use independent examples</summary><label>Expected results · JSON<textarea rows="6" name="cases" placeholder="Optional list of positive and negative examples"></textarea></label></details>';
  c.modal(
    "Try a private rule",
    form(
      c,
      select("signal", "When this check fails", signals, "journey") +
        field(
          "action",
          "Suggest this investigation",
          "Replay the last action",
        ) +
        cases,
      "Compare decisions",
      async (data) => {
        const { cases: raw, ...candidate } = data;
        const rule = { ...candidate, when: "fail" };
        const proposal = { rule, probes: raw ? JSON.parse(raw) : [] };
        const d = await preview(c, proposal);
        const added = d.tasks.find((x) => x.id.startsWith("method-"));
        c.modal(
          "Compare decisions",
          block(
            rule.action,
            added
              ? added.description
              : "No current match. Future matching observations can suggest this task.",
          ) +
            report(d.trial) +
            (d.trial.ok
              ? button(
                  c,
                  "Start private trial",
                  () => update(c, "trial", "current", proposal),
                  "primary",
                )
              : button(c, "Revise rule", () => compose(c))),
        );
      },
    ),
  );
}
function methods(c) {
  const trial = c.strategy.trial;
  return (
    '<div class="compass10"><div class="head9">' +
    hint(c.project.name) +
    '<h1>Methods</h1></div><div class="split9">' +
    card(
      hint("Private investigations") +
        block(
          "Can a better rule catch what we missed?",
          "Replay an example against known failures, successful actions and missing evidence.",
        ) +
        button(c, "Test a new method", () => replay(c), "primary") +
        button(c, "Create a rule", () => compose(c)),
    ) +
    card(
      trial
        ? hint("Active trial · " + trial.rule.signal) +
            block(
              trial.rule.action,
              "Suggest when the result is " + trial.rule.when + ".",
            ) +
            report(trial) +
            button(c, "Roll back trial", () => update(c, "trial", "current"))
        : spot("check", 160) +
            block(
              "No active trial",
              "A trial can add private suggestions. It cannot skip release checks, change permissions or publish.",
            ),
    ) +
    "</div></div>"
  );
}

// The destination key keeps path and query. A second anchor on the same
// publisher page is one lead. Distinct publisher pages can share a host.
export function destination(raw) {
  const u = new URL(pageURL(raw));
  u.hash = "";
  return u.href;
}
function host(url) {
  try {
    return new URL(url).hostname.replace(/^www\./, "");
  } catch {
    return "";
  }
}
export function discover(c) {
  const own = host(c.project.url);
  const known = new Map();
  for (const r of rows(c, "lead")) {
    try {
      known.set(destination(r.data.url), { ...r.data, key: r.key });
    } catch {}
  }
  const candidates = [];
  // Never send a search query or carry over sources from a former property.
  if (c.capture?.url === c.project.url)
    for (const x of c.capture.links || []) {
      if (!x.resolved && !x.href) continue;
      let address;
      try {
        address = new URL(x.resolved || x.href, c.project.url).href;
      } catch {
        continue;
      }
      candidates.push({
        address,
        name: x.label,
        origin: c.capture.url,
        kind: "Mentioned on your page",
        at: c.capture.observedAt,
      });
    }
  for (const { data: x } of rows(c, "answer")) {
    if (x.citation && x.question === c.strategy?.question)
      candidates.push({
        address: x.citation,
        origin: x.engine,
        kind: "Cited answer",
        at: x.at,
      });
  }
  for (const stage of c.strategy?.path || [])
    for (const x of stage.checks) {
      if (x.source)
        candidates.push({
          address: x.source,
          origin: x.label,
          kind: "Research source",
          at: x.at,
        });
    }
  const topic = c.strategy?.question || c.project.goal || c.project.name;
  const audience = c.strategy?.audience;
  for (const { address, name, origin, kind, at } of candidates) {
    try {
      const u = new URL(address);
      if (
        !/^https?:$/.test(u.protocol) ||
        !host(u) ||
        host(u) === own ||
        !host(u).includes(".")
      )
        continue;
      const key = destination(u.href);
      if (known.has(key)) continue;
      const label = name || host(u);
      const editorial =
        /contribut|submit|guideline|showcase|case.stud|write.for.us|examples|directory/i.test(
          label + " " + u.pathname,
        );
      const restricted = /sponsor|advertis|affiliate|paid.listing/i.test(
        label + " " + u.pathname,
      );
      const evidence =
        kind + " · " + origin + (at ? " · " + at.slice(0, 10) : "");
      const fit =
        kind === "Cited answer"
          ? "This page appears in an answer to “" +
            topic +
            "”. Compare the claim with your own evidence."
          : "Would readers of “" +
            label +
            "” benefit from an example that answers “" +
            topic +
            "”?";
      known.set(key, {
        name: label,
        url: u.href,
        source: origin,
        kind: restricted
          ? "Paid route · hold"
          : editorial
            ? "Possible contribution"
            : kind,
        fit,
        evidence,
        next: restricted
          ? "Check for a separate, unpaid editorial route. Do not buy a placement."
          : (editorial
              ? "Check who can contribute to "
              : "Identify the readers of ") +
            host(u) +
            ". " +
            (audience ? "Test reader fit with " + audience + ". " : "") +
            "Compare their existing examples with " +
            c.project.url +
            ".",
        stop: "Stop if the same material already exists, the publisher prohibits promotion or the placement requires payment.",
        priority: restricted
          ? 3
          : editorial
            ? 0
            : kind === "Cited answer"
              ? 1
              : 2,
      });
    } catch {}
  }
  return [...known.values()].sort(
    (a, b) => (a.priority ?? -1) - (b.priority ?? -1),
  );
}
function addLead(c, x = {}) {
  const fields =
    field("name", "Publisher or directory", x.name) +
    field("url", "Publisher page", x.url, "url") +
    field("fit", "Why would readers care?", x.fit) +
    field("evidence", "Eligibility or evidence", x.evidence, "text", false) +
    field("next", "What would help them?", x.next, "text", false) +
    field("stop", "Reason to stop", x.stop, "text", false) +
    select(
      "kind",
      "Stage",
      [
        ...new Set(
          [
            x.kind,
            "Research",
            "Eligible",
            "Draft ready",
            "Submitted by owner",
            "Declined",
          ].filter(Boolean),
        ),
      ],
      x.kind,
    );
  c.modal(
    "Opportunity",
    cue("Track what you know. Nothing is sent from this form.") +
      form(c, fields, "Save opportunity", async (data) => {
        const u = destination(data.url);
        if (!host(c.project.url) || host(u) === host(c.project.url))
          throw Error(
            "Use another website and a project with a public address.",
          );
        if (
          rows(c, "lead").some(
            (y) => y.key !== x.key && destination(y.data.url) === u,
          )
        )
          throw Error("This publisher page is already tracked.");
        await update(c, "lead", x.key || id(), {
          ...x,
          ...data,
          url: pageURL(data.url),
        });
      }),
  );
}
function queue(c, title, description, check, source) {
  return button(
    c,
    "Add to Now",
    async () => {
      await c.addTask({
        id: "research-" + id(),
        title,
        description,
        check,
        source,
      });
      c.close();
      c.go("Now");
    },
    "primary",
    "plus",
  );
}
function reportDetails(x) {
  return (
    block(x.result, x.detail) +
    (x.eligibility ? cue(x.eligibility) : "") +
    (x.browser
      ? "<small>Desktop · " +
        e(x.browser) +
        " · Phone · " +
        e(x.mobile) +
        "</small>"
      : "") +
    "<small>" +
    e(x.observedAt) +
    " · " +
    e(x.coverage) +
    " source links checked" +
    (x.exact ? " · " + e(x.exact) + " exact" : "") +
    "</small>" +
    (x.placement
      ? cue(
          "Location · " +
            x.placement +
            " · Relationship · " +
            (x.rel || "unspecified"),
        )
      : "") +
    (Array.isArray(x.clues) ? x.clues : []).map(cue).join("") +
    '<details><summary>Source evidence</summary><p class="traceField">' +
    e(x.source) +
    '</p><p class="traceField">' +
    e(x.target) +
    '</p><small class="traceField">SHA-256 · ' +
    e(x.sourceDigest) +
    "</small></details>"
  );
}
async function checkPublisher(c, x) {
  const target = destination(c.project.url);
  const source = destination(x.url);
  c.modal(
    "Check the publisher",
    cue(host(source)) + '<div class="loadingPanel"></div>',
  );
  try {
    const report = await c.api(
      "/api/v1/projects/" + c.project.id + "/strategy/publisher",
      { method: "POST", body: { source, target } },
    );
    if (c.isCurrent && !c.isCurrent()) return;
    const data = { ...report, kind: "Publisher source" };
    await c.save("referral", id(), data);
    if (c.isCurrent && !c.isCurrent()) return;
    c.render();
    c.modal(
      "Publisher evidence",
      reportDetails(data) +
        cue(
          "Source text alone cannot establish editorial eligibility, a visible link or a referral.",
        ) +
        button(
          c,
          "Compare with Device Control",
          () => referral(c, data),
          "primary",
        ) +
        button(c, "Back to opportunity", () => leadDetail(c, x)),
    );
  } catch (err) {
    if (c.isCurrent && !c.isCurrent()) return;
    c.modal(
      "Publisher unavailable",
      cue(err.message) +
        button(c, "Try again", () => checkPublisher(c, x)) +
        button(c, "Enter an observation", () =>
          referral(c, { source, target }, true),
        ),
    );
  }
}
function leadDetail(c, x) {
  const latest = rows(c, "referral")
    .map((r) => r.data)
    .find((r) => {
      try {
        return (
          destination(r.source) === destination(x.url) &&
          destination(r.target) === destination(c.project.url)
        );
      } catch {
        return false;
      }
    });

  c.modal(
    x.name,
    block(x.kind, x.fit) +
      "<small>" +
      e(x.url) +
      "</small>" +
      cue(x.evidence || "Eligibility unknown.") +
      "<small>" +
      e(x.source) +
      " " +
      e(x.asof) +
      "</small>" +
      (latest?.sourceDigest
        ? "<details><summary>" +
          e(latest.result) +
          " · " +
          e(latest.observedAt?.slice(0, 10)) +
          "</summary>" +
          reportDetails(latest) +
          "</details>"
        : "") +
      button(
        c,
        "Check publisher page",
        () => checkPublisher(c, x),
        "btn",
        "scan-line",
      ) +
      block(
        "Next action",
        x.next || "Compare the publisher’s requirements with a useful example.",
      ) +
      cue(x.stop || "Stop if there is no useful contribution.") +
      button(c, x.key ? "Edit opportunity" : "Track opportunity", () =>
        addLead(c, x),
      ) +
      (x.kind === "Declined" || x.kind === "Paid route · hold" || latest?.exact
        ? cue("Hold new listing work. Review the existing evidence first.")
        : queue(
            c,
            "Research " + x.name,
            [
              x.fit,
              x.next,
              "Private draft only. Do not contact or submit.",
            ].join(" "),
            x.stop || "Check eligibility, evidence and duplicates.",
            x.url,
          )),
  );
}
let tab = 0,
  query = "",
  lastLinkProject;
function links(c) {
  if (!c.project.url || c.settings?.policy?.exposure === "private")
    return card(
      spot("connect") +
        block(
          "Keep this project private",
          "Public discovery is off. Review the intended audience and exposure before checking external pages.",
        ) +
        button(c, "Review strategy", () => c.go("Strategy"), "primary"),
    );
  if (lastLinkProject !== c.project.id) {
    tab = 0;
    query = "";
    lastLinkProject = c.project.id;
  }
  const leads = discover(c);
  const history = rows(c, "referral");
  const list = leads.filter((x) =>
    [x.name, x.kind, x.fit, x.url]
      .join(" ")
      .toLowerCase()
      .includes(query.toLowerCase()),
  );
  const header =
    '<div class="between wrap head9"><h1>Links to ' +
    e(c.project.name) +
    "</h1>" +
    button(
      c,
      tab ? "Track a link" : "Add opportunity",
      () => (tab ? referral(c) : addLead(c)),
      "primary",
      "plus",
    ) +
    '</div><div class="between wrap sub9"><div class="seg">' +
    ["Opportunities", "Backlinks"]
      .map((v, i) =>
        button(
          c,
          v,
          () => {
            tab = i;
            c.render();
          },
          tab === i ? "on" : "",
        ),
      )
      .join("") +
    "</div>" +
    button(
      c,
      "How discovery works",
      () =>
        c.modal(
          "How discovery works",
          cue(
            "Trace compares saved leads, external links on your page, research sources and citations for the current question. Contribution pages come before generic mentions. A mention is a research lead. Check the reader, publisher rules, duplicate listings and benefit before making a draft. No one is contacted.",
          ),
        ),
      "link",
      "circle-help",
    ) +
    "</div>";
  const check = card(
    spot("check", 140) +
      block(
        "Check a referring page",
        "Check whether another site links to your exact page. A missing link in a partial capture is inconclusive.",
      ) +
      button(c, "Check with Device Control", () => referral(c), "primary"),
  );
  if (tab)
    return (
      header +
      '<div class="cols">' +
      card(
        block(
          "Who links here?",
          "A backlink is a link from another website to yours.",
        ) +
          (history
            .map(({ data: x, updatedAt }) =>
              item(
                c,
                x.source,
                x.result + " · " + updatedAt.slice(0, 10),
                () => referral(c, x),
                "link",
              ),
            )
            .join("") || cue("No observed links yet.")) +
          button(c, "Enter an observation", () => referral(c, {}, true)),
      ) +
      check +
      "</div>"
    );
  const filter = button(
    c,
    query ? "Clear filter" : "Filter",
    () => {
      if (query) {
        query = "";
        c.render();
        return;
      }
      c.modal(
        "Filter opportunities",
        form(c, field("query", "Name, stage or audience"), "Apply", (d) => {
          query = d.query;
          c.close();
          c.render();
        }),
      );
    },
    "link",
    "list-filter",
  );
  const first =
    list.find((x) => x.kind !== "Declined" && x.kind !== "Paid route · hold") ||
    list[0];
  const content = first
    ? '<div class="split9"><section class="box list9"><div class="between select9"><h2>' +
      list.length +
      " places to explore</h2>" +
      filter +
      '</div><div class="leads9">' +
      list
        .map((x) =>
          item(
            c,
            x.name,
            x.kind + " · " + host(x.url),
            () => leadDetail(c, x),
            "globe",
          ),
        )
        .join("") +
      '</div></section><div class="stack">' +
      card(
        hint("Buyer fit unproven") +
          block(first.name, first.fit) +
          cue(first.evidence || "Check the publisher’s requirements.") +
          button(c, "See the evidence", () => leadDetail(c, first)),
      ) +
      check +
      "</div></div>"
    : card(
        spot("connect") +
          block(
            query ? "No matches" : "Find the sites your visitors use",
            query
              ? "Try a different name or stage."
              : "Start with the sources people already use to answer “" +
                  (c.strategy.question || c.project.goal) +
                  "”. Add a cited page or inspect the links on your website.",
          ) +
          (query
            ? filter
            : button(c, "Check my page", () => c.go("Checks"), "primary") +
              button(c, "Add a cited answer", () => c.go("AI answers")) +
              queue(
                c,
                "Compare sources for “" +
                  (c.strategy.question || c.project.goal) +
                  "”",
                "Find two independent pages used by " +
                  (c.strategy.audience || "visitors") +
                  " and compare them with " +
                  c.project.url +
                  ". Identify a missing example and check editorial requirements. No contact or paid research.",
                "Show dated sources, audience fit, existing mentions and a reason to stop.",
                c.project.url,
              )),
      );
  return (
    header +
    '<p class="intro9">Find places your audience already visits. These are possible introductions. No one has been contacted.</p>' +
    content
  );
}
function referral(c, x = {}, manual = false) {
  const fields =
    field("source", "Referring page", x.source, "url") +
    field(
      "target",
      "Destination to look for",
      x.target || c.project.url,
      "url",
    ) +
    (manual
      ? select("result", "Result", [
          "Seen manually",
          "Not seen manually",
          "Inconclusive",
        ]) + field("detail", "Evidence reference")
      : "");
  c.modal(
    "Check a referring page",
    (x.sourceDigest
      ? reportDetails(x)
      : x.result
        ? block(x.result, x.detail)
        : "") +
      form(
        c,
        fields,
        manual ? "Record observation" : "Check now",
        async (data) => {
          const source = pageURL(data.source),
            target = destination(data.target);
          if (
            host(source) === host(target) ||
            host(target) !== host(c.project.url)
          )
            throw Error(
              "Use another website as the source and a project page as the destination.",
            );
          if (manual)
            return update(c, "referral", id(), { ...data, source, target });
          const a = await c.api("/api/capture", {
            method: "POST",
            body: { url: source, projectId: c.project.id, refresh: true },
          });
          const match = a.links?.find((l) => {
            try {
              return (
                destination(new URL(l.resolved || l.href, a.url).href) ===
                target
              );
            } catch {
              return false;
            }
          });
          const result =
            match && a.source?.status === "ok"
              ? "Link observed in source"
              : "Inconclusive";
          const detail = match
            ? match.label + " · " + match.href
            : "No exact match in captured links. Verify rendering and redirects before marking a link lost.";
          await update(c, "referral", id(), {
            source,
            target,
            result,
            detail,
            observedAt: a.observedAt,
            status: a.status,
            sourceDigest: a.source?.sha256,
            coverage: a.links?.length,
            exact: result === "Link observed in source" ? 1 : 0,
            browser: a.browser?.status,
            mobile: a.mobile?.status,
          });
          c.toast(result);
        },
      ),
  );
}
let selectedQuestion = "";
function answers(c) {
  const history = rows(c, "answer").map((r) => r.data);
  const qs = [
    ...new Set(
      [c.strategy.question, ...history.map((o) => o.question)].filter(Boolean),
    ),
  ];
  const question = qs.includes(selectedQuestion) ? selectedQuestion : qs[0];
  const runs = history.filter((x) => x.question === question);
  const questions = card(
    '<div class="between wrap"><h2>Buyer questions</h2>' +
      button(
        c,
        "Add observation",
        () => answerForm(c, question),
        "link",
        "plus",
      ) +
      '</div><div class="noTop">' +
      qs
        .map((q) =>
          item(
            c,
            q,
            history.filter((o) => o.question === q).length + " observations",
            () => {
              selectedQuestion = q;
              c.render();
            },
            question === q ? "check" : "message-circle",
          ),
        )
        .join("") +
      "</div>" +
      cue(
        "Repeat the same wording, engine, market, language and account state. A citation alone tells us nothing about visits or sales.",
      ),
  );
  const claims = card(
    '<div class="between"><h2>Check the claim</h2>' +
      icon("messages-square") +
      '</div><div class="quote7">' +
      e(question) +
      "</div>" +
      (runs
        .map((x) =>
          item(c, x.engine + " · " + x.result, x.at + " · " + x.answer, () =>
            answerDetail(c, x),
          ),
        )
        .join("") ||
        cue(
          "No answers recorded. Compare a response with a source you can verify.",
        )) +
      button(c, "Record answer", () => answerForm(c, question), "primary"),
  );
  return '<div class="cols even">' + questions + claims + "</div>";
}
function answerForm(c, q) {
  const fields =
    field("question", "Question", q) +
    field("engine", "Engine and model") +
    field("context", "Market, language and sign-in state") +
    field("at", "Observed on", new Date().toISOString().slice(0, 10), "date") +
    field("answer", "Claim or missing result") +
    field("citation", "Cited page, if any", "", "url", false) +
    field("proof", "Independent evidence or missing information") +
    select("result", "Comparison", [
      "Unverified",
      "Accurate",
      "Incorrect",
      "No answer",
    ]);
  c.modal(
    "Record answer",
    form(c, fields, "Save observation", async (d) => {
      if (Date.parse(d.at) > Date.now())
        throw Error("Choose an observation date up to today.");
      if (d.citation) pageURL(d.citation);
      selectedQuestion = d.question;
      await update(c, "answer", id(), d);
    }),
  );
}
function answerDetail(c, x) {
  c.modal(
    x.result,
    block(x.question, x.answer) +
      "<small>" +
      e(x.engine + " · " + x.context + " · " + x.at) +
      "</small>" +
      cue(x.citation || "No citation recorded") +
      block("Independent evidence", x.proof) +
      button(c, "Repeat observation", () => answerForm(c, x.question)) +
      queue(
        c,
        "Check the answer to “" + x.question + "”",
        x.answer + " · Compare with " + x.proof,
        "Repeat on " +
          x.engine +
          " · " +
          x.context +
          ". Record both accuracy and citations.",
        x.citation || x.engine,
      ),
  );
}
function risks(c) {
  const custom = rows(c, "risk");
  const open = checkList(c.strategy).filter((x) => x.state !== "pass");
  const add = button(c, "Add risk", () => riskForm(c), "primary", "plus");
  const own = custom
    .map(({ key, data: x }) =>
      item(
        c,
        x.title,
        x.owner + " · " + x.status,
        () => riskForm(c, x, key),
        "flag",
      ),
    )
    .join("");
  const checks = open
    .map((x) => item(c, x.label, x.seen, () => inspect(c, x), "", state(x)))
    .join("");
  return (
    '<div class="between wrap head9"><h1>Risks</h1>' +
    add +
    '</div><div class="cols even">' +
    card(
      block("What could stop a visitor?", c.strategy.stop) +
        (checks ||
          cue(
            "All current checks passed. Revisit them when evidence expires.",
          )),
    ) +
    card(
      block(
        "Other assumptions",
        "Record what would prove an assumption wrong and who can check it.",
      ) +
        (own || spot("check", 140)) +
        button(c, "Review strategy", () => c.go("Strategy")),
    ) +
    "</div>"
  );
}
function riskForm(c, x = {}, key = id()) {
  const fields =
    field("title", "What might go wrong?", x.title) +
    field("owner", "Who can check?", x.owner) +
    field("test", "How could we disprove it?", x.test) +
    select(
      "status",
      "Decision",
      ["Open", "Investigating", "Controlled"],
      x.status,
    ) +
    field("proof", "Evidence", x.proof, "text", false);
  c.modal(
    "Investigate a risk",
    form(c, fields, "Save risk", async (d) => {
      if (d.status === "Controlled" && !d.proof)
        throw Error("Add evidence before marking this risk controlled.");
      await update(c, "risk", key, d);
    }) +
      (x.title
        ? queue(
            c,
            x.title,
            "Owner · " + x.owner,
            x.test,
            x.proof || "Owner observation",
          )
        : ""),
  );
}
export const views = {
  Strategy: strategy,
  Methods: methods,
  Links: links,
  "AI answers": answers,
  Risks: risks,
};
