import { api, browserStore, esc, pageURL, recordStore } from "./workspace.js";
import { crossing, icon as I, logo, spot } from "./art.js";
import { views as strategies, tasks } from "./strategy.js";
import { views as planning } from "./planning.js";
import { views as results } from "./results.js";
import {
  views as settings,
  notificationCount,
  openSettings,
} from "./settings.js";
import { review, runView, watch } from "./agent.js";

const $ = (id) => document.getElementById(id);
const app = $("app"),
  pop = $("pop");
const views = {
  Now: now,
  Start: start,
  Checks: checks,
  Run: runView,
  ...strategies,
  ...planning,
  ...results,
  ...settings,
};
let ctx,
  epoch = 0,
  serial = 0,
  timer,
  selected = new Set(),
  evidence = false;
const actions = new Map();
const preferencesStore = browserStore(() => localStorage);
const draftStore = browserStore(() => sessionStorage);
function action(fn) {
  const id = String(++serial);
  actions.set(id, fn);
  return id;
}
function button(label, fn, cls = "btn", name = "", extra = "") {
  return `<button type="button" data-action="${action(fn)}" class="${cls}" ${name ? 'aria-label="' + esc(name) + '" title="' + esc(name) + '"' : ""} ${extra}>${label}</button>`;
}
function close() {
  protectToast();
  pop.close();
  pop.replaceChildren();
}
function modal(title, html) {
  protectToast();
  pop.innerHTML = `<div class="between dh"><h2 id="pt">${esc(title)}</h2>${button(I("x", 20), close, "icon", "Close")}</div><div class="dialogbody stack">${html}</div>`;
  if (!pop.open) pop.showModal();
  pop.scrollTop = 0;
  pop.querySelector("[autofocus]")?.focus();
}
function toast(message) {
  clearTimeout(timer);
  const node = $("toast");
  (pop.open ? pop : document.body).append(node);
  node.textContent = message;
  timer = setTimeout(() => (node.textContent = ""), 4500);
}
pop.addEventListener("close", () => {
  if (!pop.open) {
    protectToast();
    pop.replaceChildren();
  }
});
function protectToast() {
  if ($("toast") && pop.contains($("toast"))) document.body.append($("toast"));
}
async function invoke(event, element) {
  const fn = actions.get(element.dataset.action);
  if (!fn || element.ariaBusy === "true") return;
  element.ariaBusy = "true";
  try {
    await fn(event, element);
  } catch (err) {
    toast(err.message);
  } finally {
    element.ariaBusy = "false";
  }
}
function requestedRoute() {
  try {
    return decodeURIComponent(location.hash.slice(1));
  } catch {
    return "";
  }
}
window.addEventListener("hashchange", () => {
  const route = requestedRoute();
  if (app.isConnected && ctx && Object.hasOwn(views, route)) go(route);
});
document.addEventListener("click", (event) => {
  if (!app.isConnected) return;
  const element = event.target.closest("[data-action]");
  if (element) invoke(event, element);
});
document.addEventListener("submit", (event) => {
  if (event.target.dataset.submit) {
    event.preventDefault();
    $(event.target.dataset.submit).click();
  }
});
function go(route) {
  if (!ctx.project && !["Start", "Settings"].includes(route)) route = "Start";
  close();
  ctx.route = route;
  history.replaceState(null, "", "#" + encodeURIComponent(route));
  render();
  window.scrollTo(0, 0);
  $("main")?.focus({ preventScroll: true });
}
const switchProject = async (id) => {
  await reload(id, "Now");
  window.scrollTo(0, 0);
};
async function reload(
  id = ctx?.project?.id,
  route = ctx?.route || requestedRoute(),
) {
  const ticket = ++epoch;
  const unavailable = {};
  // Project membership and permissions are required. A failed projection
  // should only block the actions that depend on it.
  function optional(source, request) {
    return request.catch((err) => {
      if (err.status === 401 || err.status === 403) throw err;
      unavailable[source] = err.message || "Connection interrupted";
      return null;
    });
  }
  close();
  try {
    const { projects = [], deleted = [] } = await api("/api/v1/projects");
    const available = projects || [];
    const saved = id || preferencesStore.read("trace.project");
    let project = available.find((p) => p.id === saved);
    const account = await api(
      "/api/v1/settings" + (project ? "?project=" + project.id : ""),
    );
    if (!project)
      project =
        available.find((p) => p.id === account.account?.preferred) ||
        available[0];
    const base = project && "/api/v1/projects/" + project.id;
    const [detail, strategy, batch, preferences] = project
      ? await Promise.all([
          api(base),
          optional("strategy", api(base + "/strategy")),
          optional(
            "runs",
            api("/api/v1/execution/latest?projectId=" + project.id).catch(
              (e) => {
                if (e.status !== 404) throw e;
                return null;
              },
            ),
          ),
          project.id === saved
            ? account
            : api("/api/v1/settings?project=" + project.id),
        ])
      : [{}, null, null, account];
    if (ticket !== epoch) return;
    project = detail.project;
    const store = recordStore(project, detail.records || []);
    const capture = store
      .list("capture")
      .filter(
        (r) =>
          r.data.url === project?.url &&
          (!r.data.projectId || r.data.projectId === project?.id),
      )
      .sort(
        (a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt),
      )[0]?.data;
    if (ctx?.project?.id !== project?.id) evidence = false;
    const current = {
      isCurrent: () => ctx === current && ticket === epoch,
      ...store,
      project,
      projects: available,
      deleted: deleted || [],
      strategy,
      unavailable,
      capture,
      batch,
      settings: preferences,
      api,
      esc,
      go,
      modal,
      close,
      toast,
      render,
      action,
      button,
      icon: I,
      spot,
      reload,
      switchProject,
      editGoal,
      addTask,
      route:
        Object.hasOwn(views, route) && (project || route === "Settings")
          ? route
          : project
            ? "Now"
            : "Start",
    };
    current.tasks = project
      ? [...tasks(current), ...store.list("task").map((r) => r.data)]
      : [];
    selected = new Set(
      current.tasks.filter((t) => t.recommended).map((t) => t.id),
    );
    ctx = current;
    history.replaceState(null, "", "#" + encodeURIComponent(ctx.route));
    if (project) preferencesStore.write("trace.project", project.id);
    render();
    watch(ctx, () => ctx === current && ticket === epoch);
  } catch (err) {
    if (ticket !== epoch) return;
    ctx = undefined;
    app.innerHTML = `<main class="stack" role="alert">${spot("connect", 300)}<h1>Couldn’t open your workspace</h1><p>${esc(err.message)}</p>${button("Try again", () => reload(id, route), "primary")}</main>`;
  }
}
function routeContent(route) {
  const needsStrategy = [
    "Now",
    "Strategy",
    "AI answers",
    "Risks",
    "Methods",
  ].includes(route);
  const needsRuns = ["Now", "Run"].includes(route);
  const missing =
    (needsStrategy && ctx.unavailable.strategy && "strategy") ||
    (needsRuns && ctx.unavailable.runs && "runs");
  if (!missing) return views[route](ctx);
  const reason =
    missing === "strategy"
      ? "We couldn’t load these recommendations"
      : "We couldn’t confirm the last run";
  return `<section class="box pad stack traceRecovery">
    ${spot("connect", 190)}
    <h1>${reason}</h1>
    <p role="alert">${esc(ctx.unavailable[missing])}</p>
    <p>You can still inspect page evidence and work on your plan.</p>
    <div class="wrap">
    ${button("Try again", () => reload(), "primary")}
    ${button("Page evidence", () => go("Checks"))}
    ${button("Planner", () => go("Planner"))}
    </div></section>`;
}
function render() {
  const focusKey = app.contains(document.activeElement)
    ? document.activeElement.dataset.focusKey
    : null;
  for (const key of actions.keys())
    if (!pop.querySelector('[data-action="' + key + '"]')) actions.delete(key);
  const { route, project } = ctx;
  document.title = [route, project?.name, "Trace"].filter(Boolean).join(" · ");
  try {
    app.innerHTML =
      header() +
      '<main id="main" tabindex="-1">' +
      routeContent(route) +
      "</main>";
    if (focusKey) {
      const target = [...app.querySelectorAll("[data-focus-key]")].find(
        (node) => node.dataset.focusKey === focusKey,
      );
      target?.focus({ preventScroll: true });
    }
  } catch (err) {
    console.error(err);
    app.innerHTML =
      "<main><h1>Couldn’t display " +
      esc(route) +
      "</h1>" +
      button("Reload", () => reload(), "primary") +
      button("Back to start", () => go("Start")) +
      "</main>";
  }
}
function header() {
  const nav = [
    ["Now", "mouse-pointer-click"],
    ["Links", "link-2"],
    ["Strategy", "route"],
    ["Results", "chart-no-axes-combined"],
    ["More", "ellipsis"],
  ];
  const active = ["Start", "Run"].includes(ctx.route)
    ? "Now"
    : nav.some(([n]) => n === ctx.route)
      ? ctx.route
      : "More";
  const count = ctx.project ? notificationCount(ctx) : 0;
  return `<header><div class="mast between"><div class="row brand">${button(logo, () => go("Now"), "logo")}<i class="divider"></i>${button('<span class="siteMark">' + I("globe") + '</span><span class="domain">' + esc(ctx.project?.name || "Projects") + "</span>" + I("chevrons-up-down", 15), sites, "switch")}</div>
 <nav>${nav.map(([n, k]) => button(I(k) + n, () => (n === "More" ? tools() : go(n)), active === n ? "active" : "", "", active === n ? 'aria-current="page"' : "")).join("")}</nav>
 <div class="tools">${button(I("plus", 17) + '<span class="desk">Add site</span>', () => go("Start"), "sample", "Add a site or scenario") + button(I("search", 20), search, "icon", "Search Trace") + button(I("settings", 20) + (count ? esc(count) : ""), () => go("Settings"), "icon pref8", "Settings")}</div></div></header>`;
}
function sites() {
  modal(
    "Your projects",
    ctx.projects
      .map((p) =>
        button(
          '<span class="grow"><b>' +
            esc(p.name) +
            "</b><small>" +
            esc(p.url) +
            "</small></span>" +
            I("chevron-right"),
          () => switchProject(p.id),
          "item",
        ),
      )
      .join("") +
      button("Add a site or scenario", () => go("Start"), "primary"),
  );
}
function tools() {
  modal(
    "More tools",
    '<div class="traceNav">' +
      Object.keys(views)
        .filter(
          (k) => !["Now", "Start", "Results", "Strategy", "Links"].includes(k),
        )
        .map((k) => button(esc(k), () => go(k)))
        .join("") +
      "</div>",
  );
}
function search() {
  modal(
    "Search Trace",
    '<input id="find" autofocus type="search" aria-label="Search projects, pages and tasks" placeholder="Projects, pages and tasks"><div id="matches"></div>',
  );
  const entries = [
    ...ctx.projects.map((p) => [p.name, () => switchProject(p.id)]),
    ...Object.keys(views).map((k) => [k, () => go(k)]),
    ...ctx.tasks.map((t) => [t.title, () => taskDetail(t)]),
  ];
  const update = () =>
    ($("matches").innerHTML =
      entries
        .filter(([n]) =>
          n.toLowerCase().includes($("find").value.toLowerCase()),
        )
        .slice(0, 12)
        .map(([n, f]) => button(esc(n), f, "item"))
        .join("") || "No matches");
  $("find").oninput = update;
  update();
}
function hero(label, title, body, foot = "", state = "rest") {
  return `<section class="hero9"><div class="copy9"><div class="eyebrow">${esc(label)}</div><h1>${esc(title)}</h1><p>${esc(body)}</p>${foot}</div><div class="art9" aria-hidden="true">${crossing(state)}</div></section>`;
}
// Never resume another workspace's unsaved answers. A visitor without
// a workspace can resume while this page remains open.
const firstVisit = crypto.getRandomValues(new Uint32Array(4)).join("-");
function draftKey() {
  return "trace.setup." + (ctx.project?.workspaceId || firstVisit);
}
function savedSetup() {
  try {
    const draft = JSON.parse(draftStore.read(draftKey()) || "null");
    if (
      draft &&
      typeof draft.name === "string" &&
      typeof draft.url === "string" &&
      typeof draft.goal === "string"
    )
      return draft;
  } catch {
    draftStore.write(draftKey(), null);
  }
  return null;
}
function start() {
  const pending = savedSetup();
  return `<div class="flight9 entry9">${hero("Trace / First visit", "Where should we start?", "Choose a project or enter a website. We’ll check what a visitor can actually do.")}
 ${
   pending
     ? '<section class="box pad space between wrap"><div><b>Continue setup</b><small>' +
       esc(pending.name || pending.goal || "Untitled project") +
       '</small></div><div class="wrap">' +
       button(
         "Resume",
         () =>
           setup(
             pending.seed || "",
             pending.scenario
               ? { name: pending.scenario, displayName: pending.name }
               : null,
             pending,
           ),
         "primary",
       ) +
       button(
         "Discard draft",
         () => {
           draftStore.write(draftKey(), null);
           render();
         },
         "link",
       ) +
       "</div></section>"
     : ""
 }
 <div class="cols even space"><section class="box pad stack"><h2>${ctx.projects.length ? "Open a project" : "Pick a scenario"}</h2>
 ${ctx.projects
   .slice(0, 4)
   .map((p) =>
     button(
       '<span class="badge">' +
         I("globe") +
         '</span><span class="grow"><b>' +
         esc(p.name) +
         "</b><small>" +
         esc(p.goal || p.url) +
         "</small></span>" +
         I("chevron-right"),
       () => switchProject(p.id),
       "item",
     ),
   )
   .join("")}
 ${button(I("layers") + "Browse scenarios", catalog, "btn") + button("Plan without a website", () => setup(""), "link") + (ctx.projects.length > 4 ? button("All projects", sites, "link") : "")}</section>
 <section class="box pad stack"><h2>Enter a website</h2><form class="stack" data-submit="startUrl"><label>Public page<input id="url9" inputmode="url" autocomplete="url" autocapitalize="none" spellcheck="false" placeholder="yourwebsite.com/product" maxlength="450"></label>
 ${button("Check with Device Control" + I("arrow-right"), () => setup(pageURL($("url9").value)), "primary", "", 'id="startUrl"')}</form>
 <small>Device Control visits the public page in a clean browser. You can also inspect saved HTML.</small></section></div></div>`;
}
async function catalog() {
  const entries = await api("/api/v1/scenarios");
  modal(
    "Pick a scenario",
    '<input id="filter" type="search" placeholder="Find a scenario" aria-label="Find a scenario" autofocus><div id="catalog"></div>',
  );
  function filter() {
    $("catalog").innerHTML =
      entries
        .filter((s) =>
          (s.name + " " + s.displayName)
            .toLowerCase()
            .includes($("filter").value.toLowerCase()),
        )
        .map((s) =>
          button(
            '<span class="badge">' +
              I("layers") +
              '</span><span class="grow"><b>' +
              esc(s.displayName) +
              "</b><small>" +
              esc(s.name) +
              "</small></span>" +
              I("chevron-right"),
            () => setup("", s),
            "item",
          ),
        )
        .join("") || "No matches";
  }
  $("filter").oninput = filter;
  filter();
}
function setup(url, scenario, resume) {
  const name = scenario?.displayName || (url ? new URL(url).hostname : "");
  const key = draftKey();
  const previous = savedSetup();
  const draft =
    resume ||
    (previous?.seed === url && previous.scenario === scenario?.name
      ? previous
      : {});
  const owner = ctx;
  let saving = false;
  modal(
    "What should visitors do?",
    spot("goal", 200) +
      `<label>Project name<input id="name" autocomplete="off" value="${esc(draft.name || name)}" maxlength="120"></label>
 <label>Public page (optional)<input id="page" inputmode="url" autocapitalize="none" spellcheck="false" placeholder="example.com/product" value="${esc(draft.url || url)}"></label>
 <div class="wrap">${[
   "Try the demo",
   "Book a call",
   "Buy a product",
   "Get a quote",
 ]
   .map((s) =>
     button(s, () => {
       $("aim").value = s;
       remember();
     }),
   )
   .join("")}</div>
 <label>Customer goal<input id="aim" placeholder="Or describe the next step" value="${esc(draft.goal)}" maxlength="300"></label>
 <small id="nextStep" aria-live="polite"></small>
 ${button("Create and check page" + I("arrow-right"), () => create(true), "primary", "", 'id="checkSetup"') + button("Save without visiting", () => create(false), "link", "", 'id="saveSetup"')}`,
  );
  function values() {
    return {
      name: $("name").value.trim(),
      url: $("page").value.trim(),
      goal: $("aim").value.trim(),
      scenario: scenario?.name,
    };
  }
  function preview() {
    const { url } = values();
    $("checkSetup").hidden = !url;
    $("checkSetup").style.display = url ? "" : "none";
    $("saveSetup").className = url ? "link" : "primary";
    $("nextStep").textContent = url
      ? "A check opens this page on desktop and phone. You can also save it privately."
      : "Start with a private plan. Add your website when it’s ready.";
  }
  function remember() {
    preview();
    const data = values();
    // Never persist credentials or malformed addresses from a partially typed field.
    if (data.url) {
      try {
        pageURL(data.url);
      } catch {
        data.url = "";
      }
    }
    draftStore.write(key, JSON.stringify({ ...data, seed: url }));
  }
  preview();
  pop.querySelectorAll("input").forEach((input) => (input.oninput = remember));
  pop.addEventListener(
    "close",
    () => {
      if (owner.isCurrent() && owner.route === "Start" && !saving) render();
    },
    { once: true },
  );
  async function create(visit) {
    if (saving || !owner.isCurrent()) return;
    const data = values();
    for (const [field, message] of [
      ["name", "Give this project a name."],
      ["aim", "Choose a goal or describe what a visitor should do."],
      ...(visit ? [["page", "Enter a public website to check."]] : []),
    ]) {
      if (!$(field).value.trim()) {
        $(field).focus();
        throw Error(message);
      }
    }
    if (data.url) data.url = pageURL(data.url);
    saving = true;
    const controls = [...pop.querySelectorAll(".dialogbody button, input")];
    controls.forEach((control) => (control.disabled = true));
    try {
      const project = await api("/api/v1/projects", {
        method: "POST",
        body: data,
      });
      draftStore.write(key, null);
      if (!owner.isCurrent()) return;
      if (!controls[0]?.isConnected) {
        await reload(owner.project?.id, owner.route);
        toast("Project saved. No visit started.");
        return;
      }
      await switchProject(project.id);
      if (visit && ctx?.project?.id === project.id) await collect();
    } finally {
      saving = false;
      controls.forEach((control) => (control.disabled = false));
    }
  }
}
async function collect(html) {
  if (!ctx.project.url) return editURL();
  if (!html && ctx.settings.policy.exposure !== "public")
    return openSettings(ctx, 6);

  const owner = ctx,
    controller = new AbortController();
  modal(
    "Checking the page",
    spot("check", 260) +
      "<p>" +
      esc(owner.project.url) +
      '</p><div role="status">' +
      (html
        ? "Inspecting saved HTML"
        : "Checking page source and browser behavior") +
      "</div>" +
      button("Cancel", () => {
        controller.abort();
        close();
      }),
  );
  try {
    await api("/api/capture", {
      method: "POST",
      body: {
        projectId: owner.project.id,
        url: owner.project.url,
        refresh: true,
        html,
      },
      signal: controller.signal,
    });
    if (ctx === owner) await reload(owner.project.id, "Checks");
  } catch (err) {
    if (err.name !== "AbortError" && ctx === owner)
      modal(
        "Page check interrupted",
        "<p>" +
          esc(err.message) +
          "</p>" +
          button("Try again", () => collect(html), "primary") +
          button("Inspect saved HTML", importHTML),
      );
  }
}
function importHTML() {
  modal(
    "Inspect saved HTML",
    '<p>Source checks can’t confirm visitor interactions.</p><label>Page HTML<textarea id="markup" rows="8"></textarea></label>' +
      button(
        "Inspect",
        () => {
          const html = $("markup").value.trim();
          if (!html) throw Error("Paste the saved page source.");
          return collect(html);
        },
        "primary",
      ),
  );
}
function editURL() {
  const { project } = ctx;
  modal(
    "Website address",
    spot("connect") +
      '<label>Public page<input id="address" inputmode="url" value="' +
      esc(project.url) +
      '" placeholder="example.com/product"></label>' +
      button(
        "Save address",
        async () => {
          const url = pageURL($("address").value);
          await api("/api/v1/projects/" + project.id, {
            method: "PATCH",
            body: { url, revision: project.revision },
          });
          await reload(project.id, "Checks");
        },
        "primary",
      ),
  );
}
function preview(c) {
  const captures = ["browser", "mobile"].filter((k) =>
    /^data:image\/jpeg;base64,[a-zA-Z0-9+/=]+$/.test(c[k]?.screenshot),
  );
  if (!captures.length) return "";
  return (
    '<div class="pageShots">' +
    captures
      .map((k) => {
        const name = k === "browser" ? "Desktop" : "Phone";
        const img =
          '<img alt="' + name + ' capture" src="' + c[k].screenshot + '">';
        return button(
          "<b>" + name + " " + I("zoom-in", 16) + "</b>" + img,
          () =>
            modal(
              name + " · " + new Date(c.observedAt).toLocaleString(),
              '<div class="fullShot">' + img + "</div>",
            ),
          "pageShot",
          "Inspect " + name + " capture",
        );
      })
      .join("") +
    "</div>"
  );
}
function sharingCard(c) {
  const image = c.image?.screenshot;
  const preview = /^data:image\/jpeg;base64,[a-zA-Z0-9+/=]+$/.test(image)
    ? '<img alt="Sharing image" src="' + image + '">'
    : spot("edit", 135);
  return (
    '<details class="sharingPreview"><summary>Search and sharing preview</summary><div class="cols even space"><div>' +
    preview +
    '</div><div class="stack tight"><small>' +
    esc(c.canonical || c.url) +
    "</small><h3>" +
    esc(c.title || "Missing page title") +
    "</h3><p>" +
    esc(c.description || "Missing search description") +
    "</p><small>" +
    esc(
      c.image?.detail ||
        (c.ogImage ? "Image contents unverified" : "No sharing image declared"),
    ) +
    "</small></div></div></details>"
  );
}
function checkSummary(rows) {
  const count = (status) => rows.filter((row) => row.status === status).length;
  return [
    count("fail") + " failed",
    count("unknown") + " unverified",
    count("pass") + " passed",
  ].join(" · ");
}
function checks() {
  const c = ctx.capture;
  const rules = ctx.settings.policy;
  const allowed =
    rules.exposure === "public" && !rules.disabled?.includes("device-control");
  const rows = [
    ...(c?.checks || []),
    ...(c?.links || []).filter((link) => link.href?.startsWith("#")),
  ];
  return (
    '<div class="flight9">' +
    hero(
      "Visitor checks",
      c?.title || ctx.project.name,
      c
        ? checkSummary(c.checks || [])
        : "Check the public page and see what a visitor can do.",
      button(
        !ctx.project.url
          ? "Add website"
          : allowed
            ? "Check with Device Control"
            : "Review capture access",
        () =>
          !ctx.project.url || allowed
            ? collect()
            : openSettings(ctx, rules.exposure === "public" ? 4 : 6),
        "primary",
      ),
    ) +
    '<div class="between wrap space"><h2>Page evidence</h2>' +
    button(
      "Release rules · " + esc(ctx.settings.policy.exposure),
      () => openSettings(ctx, 6),
      "link",
    ) +
    button("Edit address", editURL, "link") +
    button("Inspect saved HTML", importHTML, "link") +
    button("Back to Now", () => go("Now"), "link") +
    "</div>" +
    (c
      ? '<section class="box pad stack traceField"><b>' +
        esc(c.url) +
        "</b>" +
        "<small>" +
        esc(new Date(c.observedAt).toLocaleString()) +
        " · " +
        esc(c.status === "imported" ? "Saved HTML" : "Public page") +
        "</small>" +
        preview(c) +
        sharingCard(c) +
        ["source", "browser", "mobile"]
          .map(
            (k) =>
              "<p>" +
              esc(k) +
              " · " +
              esc(c[k]?.status) +
              " " +
              esc(c[k]?.detail) +
              "</p>",
          )
          .join("") +
        rows
          .map(
            (r) =>
              '<div class="between"><div><b>' +
              esc(r.label || r.href) +
              "</b><small>" +
              esc(r.detail || r.href) +
              '</small></div><b class="' +
              (r.status === "fail" ? "traceError" : "") +
              '">' +
              esc(r.status) +
              "</b></div>",
          )
          .join("") +
        button("Capture history", historyView) +
        "</section>"
      : "") +
    "</div>"
  );
}
function historyView() {
  const entries = ctx
    .list("capture")
    .map((record) => record.data)
    .sort((a, b) => Date.parse(b.observedAt) - Date.parse(a.observedAt));
  modal(
    "Capture history",
    entries
      .map((data, i) => {
        const prev = entries
          .slice(i + 1)
          .find(
            (p) =>
              p.url === data.url &&
              (p.status === "imported") === (data.status === "imported"),
          );
        const checks = data.checks || [];
        const rows = checks.map((row) => {
          const previous = prev?.checks?.find((prior) => prior.id === row.id);
          return (
            '<div class="between"><span>' +
            esc(row.label) +
            "</span><b>" +
            esc(
              previous && previous.status !== row.status
                ? previous.status + " → "
                : "",
            ) +
            esc(row.status) +
            "</b></div>"
          );
        });
        return (
          "<details><summary>" +
          esc(new Date(data.observedAt).toLocaleString()) +
          " · " +
          esc(data.status === "imported" ? "Saved HTML" : "Public page") +
          '</summary><div class="stack traceField"><small>' +
          esc(data.url) +
          "</small><b>" +
          checkSummary(checks) +
          "</b>" +
          rows.join("") +
          "<small>Source digest · " +
          esc(data.source?.sha256 || "Unavailable") +
          "</small></div></details>"
        );
      })
      .join(""),
  );
}
function editGoal() {
  const { project } = ctx;
  modal(
    "Your goal",
    spot("goal") +
      '<label>What should visitors do?<input id="goal" value="' +
      esc(project.goal) +
      '"></label>' +
      button(
        "Update strategy",
        async () => {
          const goal = $("goal").value.trim();
          if (!goal)
            throw Error("Describe the action you want visitors to take.");
          await api("/api/v1/projects/" + project.id, {
            method: "PATCH",
            body: { goal, revision: project.revision },
          });
          await reload();
        },
        "primary",
      ),
  );
}
async function addTask(task) {
  const id = task.id || crypto.randomUUID();
  await ctx.save("task", id, { ...task, id });
  ctx.tasks = ctx.tasks.filter((t) => t.id !== id).concat({ ...task, id });
  selected.add(id);
  render();
  toast("Added to Now");
}
function createTask() {
  modal(
    "Add a task",
    spot("edit") +
      '<label>What needs to change?<input id="task" autofocus></label><label>What did you notice?<textarea id="detail"></textarea></label><label>How would you check it?<input id="check"></label>' +
      button(
        "Add to Now",
        async () => {
          const title = $("task").value.trim(),
            check = $("check").value.trim();
          if (!title || !check)
            throw Error("Include a task and a way to verify it.");
          await addTask({
            title,
            check,
            description: $("detail").value,
            source: "Your observation",
          });
          close();
        },
        "primary",
      ),
  );
}
function taskDetail(task) {
  modal(
    task.title,
    "<p>" +
      esc(task.description) +
      "</p><h3>How to verify</h3><p>" +
      esc(task.check) +
      "</p><small>" +
      esc(task.source) +
      "</small>" +
      button("Review this task", () => review(ctx, [task]), "primary") +
      (ctx.get("task", task.id)
        ? button("Remove from Now", async () => {
            await ctx.remove("task", task.id);
            await reload();
          })
        : ""),
  );
}
function tick(on, part = false) {
  return (
    '<i class="tick9 ' +
    (on || part ? "yes9" : "") +
    '">' +
    (on ? I("check", 16) : part ? I("minus", 16) : "") +
    "</i>"
  );
}
function now() {
  const { project, tasks: jobs, capture, batch, strategy } = ctx;
  // In guided mode keep the observation beside its task. The full action,
  // test and provenance remain available in the task review.
  const checks = new Map(
    strategy.path?.flatMap((stage) =>
      stage.checks.map((check) => [check.id, check]),
    ),
  );
  const prior =
    jobs.length > 0 &&
    jobs.every((job) =>
      checks.get(job.id)?.seen?.startsWith("Prior research · "),
    );
  function summary(task) {
    const observation = checks.get(task.id)?.seen;
    if (!observation) return task.description;
    return prior ? observation.slice("Prior research · ".length) : observation;
  }
  const chosen = jobs.filter((t) => selected.has(t.id)),
    n = chosen.length,
    first = jobs[0];
  const all = jobs.length > 0 && n === jobs.length;
  const suggested = jobs.every((t) => !!t.recommended === selected.has(t.id));
  const live = ["queued", "running", "stopping", "reconciling"].includes(
    batch?.state,
  );
  const title = live
    ? "Your agent is working"
    : first?.title || "Check the customer journey";
  const text = live
    ? "Follow the work and inspect results as they arrive."
    : evidence && first
      ? first.description
      : strategy.question || project.goal || first?.description;
  const foot = live
    ? button("View progress", () => go("Run"), "primary")
    : button(
        I("route") + "Why this strategy?" + I("chevron-right"),
        () => go("Strategy"),
        "link",
      ) +
      button(
        I("scan-line") + "Capture",
        () => go("Checks"),
        "link phoneCapture10",
      );
  return `<div class="flight9">${hero(project.name + " / " + (prior ? "Prior research" : project.url ? new URL(project.url).hostname : "Private project"), title, text, foot, live ? "work" : "rest")}
 <div class="between wrap sub9"><h2>Start here</h2><div class="seg">${[
   "Guided",
   "Evidence",
 ]
   .map((label, i) =>
     button(
       label,
       () => {
         evidence = !!i;
         render();
       },
       i === +evidence ? "on" : "",
       "",
       'data-focus-key="mode-' +
         i +
         '" aria-pressed="' +
         (i === +evidence) +
         '"',
     ),
   )
   .join("")}</div></div>
 <div class="split9"><section class="box list9"><div class="between select9">
 ${button(
   tick(all, n && !all) +
     (all ? "Clear all" : "Select all") +
     " · " +
     jobs.length,
   () => {
     selected = new Set(all ? [] : jobs.map((t) => t.id));
     render();
   },
   "all9",
   "",
   'data-focus-key="select-all"',
 )}
 ${button(
   suggested ? "Why these?" : "Use suggested",
   () => {
     if (suggested) return go("Strategy");
     selected = new Set(jobs.filter((t) => t.recommended).map((t) => t.id));
     render();
   },
   "link",
 )}</div>
 ${jobs
   .map((t, i) => {
     const on = selected.has(t.id);
     return (
       '<div class="work9 ' +
       (on ? "on9" : "") +
       '">' +
       button(
         tick(on),
         () => {
           on ? selected.delete(t.id) : selected.add(t.id);
           render();
         },
         "cb9",
         t.title,
         'data-focus-key="task-' +
           esc(t.id) +
           '" role="checkbox" aria-checked="' +
           on +
           '"',
       ) +
       button(
         '<span class="grow"><b>' +
           esc(t.title) +
           "</b><small>" +
           esc(evidence ? [t.source, t.check].join(" · ") : summary(t)) +
           "</small></span>" +
           (i === 0 ? '<span class="flag9">First</span>' : "") +
           I("chevron-right"),
         () => taskDetail(t),
         "desc9",
       ) +
       "</div>"
     );
   })
   .join("")}
 <div class="between wrap below9">${button(I("plus") + "Add a task", createTask, "link") + button("Find link opportunities" + I("chevron-right"), () => go("Links"), "link")}</div></section>
 <div class="stack side9"><div class="dock9"><div class="stack tight"><span class="cap9">${I("bot", 22)}Your agent</span><h3 role="status">${live ? "Work in progress" : n + (n === 1 ? " task" : " tasks") + " selected"}</h3><div class="desktop9">${chosen.map((t) => '<div class="line9">' + I("check", 15) + esc(t.title) + "</div>").join("") || "Select tasks to review access."}</div></div>
 ${button((live ? "View progress" : n ? "Set agent access" : "Choose tasks") + I("arrow-right"), () => (live ? go("Run") : n ? review(ctx, chosen) : document.querySelector(".select9").scrollIntoView({ block: "center" })), "primary")}
 <small class="desktop9">Private work · No public changes</small></div>
 ${batch && !live ? button("View last result", () => go("Run"), "quiet") : ""}
 <div class="browser10">${button(I("monitor-smartphone") + (capture ? "See browser capture" : project.url ? "Check with Device Control" : "Add website") + I("chevron-right"), () => (capture || ctx.settings.policy.exposure !== "public" || ctx.settings.policy.disabled?.includes("device-control") ? go("Checks") : collect()), "browserbtn10") + button("Use my own HTML", importHTML, "link")}</div>
 <section class="box pad stack goal9"><div class="between"><h3>Your goal</h3>${button(I("pencil"), editGoal, "icon", "Edit goal")}</div><b>${esc(project.goal)}</b>${button("About " + esc(project.name) + I("chevron-right"), () => go("Strategy"), "link")}</section>
 </div></div></div>`;
}
reload();
