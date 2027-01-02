import { esc } from "./workspace.js";
import { crossing, icon } from "./art.js";
const root = "/api/v1/execution/";
const active = (batch) =>
  ["queued", "running", "stopping", "reconciling"].includes(batch?.state);
const effects = {
  draft: [
    "Prepare private drafts",
    "Create a brief from each observation and its acceptance check.",
  ],
  patch: [
    "Edit a private copy",
    "Replace only the selected links in the captured document.",
  ],
  test: [
    "Run local checks",
    "Compare visitor behavior before and after the private repair.",
  ],
  agent: [
    "Start a protected agent",
    "Send the reviewed brief to Agent Manager.",
  ],
};
// Credentials stay in the installation’s sign-in page. Only open the
// discovered loopback port on this same host, so its HttpOnly cookie can
// reach this tab. A sign-in never starts a run.
function ownerLink(value) {
  if (!value) return "";
  let url;
  try { url = new URL(value); } catch { return ""; }
  if (url.protocol !== "http:" || url.hostname !== location.hostname ||
    !["127.0.0.1", "localhost", "[::1]"].includes(url.hostname) ||
    url.pathname !== "/auth/login" || url.username || url.password ||
    url.hash || url.search || !url.port) return "";
  return '<a class="link" target="_blank" rel="noopener noreferrer" href="' +
    esc(url.href) + '">Sign in to Vrooli ↗</a>';
}
export async function review(c, chosen, note = "", previous) {
  const { api, button, project, modal } = c;
  const tasks = chosen.map(({ id, title, description, check, source }) => ({
    id,
    title,
    description,
    check,
    source,
  }));
  const r = await api(root + "review", {
    method: "POST",
    body: {
      projectId: project.id,
      goal: project.goal,
      tasks,
      note,
      captureId: c.capture?.id,
    },
  });
  if (c.isCurrent && !c.isCurrent()) return;
  const enabled = new Set(r.effects.filter((e) => previous ? previous.has(e) : e !== "agent"));
  const recheck = () => review(c, chosen, document.getElementById("runNote").value, enabled);
  const requestId = crypto.randomUUID();
  function draw() {
    const toggle = (key) =>
      button(
        '<span class="grow"><b>' +
          esc(effects[key][0]) +
          "</b><small>" +
          esc(effects[key][1]) +
          '</small></span><i class="toggle8"></i>',
        () => {
          if (document.getElementById("runNote").value !== note)
            throw Error("Review the updated brief before changing access.");
          if (enabled.has(key)) {
            enabled.delete(key);
            if (key === "patch") enabled.delete("test");
          } else {
            enabled.add(key);
            if (key === "test") enabled.add("patch");
          }
          draw();
        },
        "item",
        "",
        'role="switch" aria-checked="' + enabled.has(key) + '"',
      );
    modal(
      "Review agent access",
      `<div class="tight stack"><div class="eyebrow">${esc(project.name)} · ${chosen.length} selected</div>
 <div class="targets9">${chosen.map((t) => "<b>" + icon("check", 16) + esc(t.title) + "</b>").join("")}</div>
 <small>No publishing, external messages or purchases.</small></div>
 <div class="noTop gates9">${r.effects.map(toggle).join("")}</div>
 <small>${esc(r.runner)}</small>
 ${r.missingScopes ? '<details><summary>Which permissions?</summary><p>The owner can grant these account permissions from a local terminal. They apply across Agent Manager.</p><pre class="traceProof">scenario-authenticator auth grant-scope --sign-in --scope agent-manager:read\nscenario-authenticator auth grant-scope --sign-in --scope agent-manager:write</pre></details>' : ""}
 ${r.effects.includes("agent") ? "" : '<div class="between wrap">'+ownerLink(r.signInUrl)+button("Check agent access", recheck, "link")+"</div>"}
 <details><summary>Limits and instructions</summary><p>${esc(r.limits)}</p><p>${esc(project.goal)}</p>
 <label>Additional context<textarea id="runNote">${esc(note)}</textarea></label>${button("Review updated brief", recheck)}</details>
 <div class="between wrap">${button("Site permissions", () => c.go("Settings"), "link")}
 ${!r.effects.length ? "" : button(
   icon("play") + (enabled.has("agent") ? "Start agent" : "Start private work"),
   async () => {
     if (!enabled.size) throw Error("Select at least one permission.");
     if (document.getElementById("runNote").value !== note)
       throw Error("Review the updated brief before starting.");
     c.batch = await api(root + "start", {
       method: "POST",
       body: {
         projectId: project.id,
         reviewId: r.reviewId,
         revision: r.revision,
         requestId,
         effects: [...enabled],
       },
     });
     c.go("Run");
     watch(c, c.isCurrent);
   },
   "primary",
 )}</div>`,
    );
  }
  draw();
}
const watchers = new WeakMap();
export function watch(c, current) {
  clearTimeout(watchers.get(c));
  if (!active(c.batch)) return;
  const id = c.batch.batchId;
  async function poll() {
    if (!current() || id !== c.batch?.batchId || !active(c.batch)) return;
    try {
      const result = await c.api(root + id + "?projectId=" + c.project.id);
      if (!current() || id !== c.batch?.batchId) return;
      c.batch = result;
      if (c.route === "Run" || (!active(result) && c.route === "Now"))
        c.render();
      if (!active(result)) return;
    } catch (err) {
      c.toast("Reconnecting to progress · " + err.message);
    }
    watchers.set(c, setTimeout(poll, 2500));
  }
  watchers.set(c, setTimeout(poll, 1200));
}
export function runView(c) {
  const { batch: b, button, go, api, project } = c;
  if (!b)
    return (
      "<h1>No runs yet</h1>" +
      button("Choose tasks", () => go("Now"), "primary")
    );
  const live = active(b);
  const protectedRun = b.effects.includes("agent");
  const pendingOwner = b.state === "reconciling" || b.state === "stopping";
  const status = b.state === "stopping" ? "Confirming the stop" :
    b.state === "reconciling" ? "Checking the original run" :
    b.ownerState === "failed" ? "Agent Manager couldn’t finish" :
    b.state === "stopped" ? "Work stopped" : "";
  const unfinished = b.items.filter((t) =>
    ["queued", "running", "failed", "blocked", "stopped"].includes(t.state),
  );
  const done = b.items.length - unfinished.length;
  const recheck = async () => {
    const result = await api(root + b.batchId + "?projectId=" + project.id);
    if (!c.isCurrent() || b.batchId !== c.batch?.batchId) return;
    c.batch = result;
    c.render();
    watch(c, c.isCurrent);
  };
  const retryAgent = () => {
    const selected = c.tasks.filter(t => b.items.some(i => i.id === t.id));
    if (!selected.length) return go("Now");
    return review(c, selected, "", new Set());
  };
  const retry = () => {
    const todo = c.tasks.filter((t) => unfinished.some((i) => i.id === t.id));
    if (!todo.length) return go("Now");
    return review(c, todo);
  };
  const stop = async () => {
    c.batch = await api(root + b.batchId + "/stop", {
      method: "POST",
      body: { projectId: project.id },
    });
    c.render();
  };
  return `<div class="flight9"><section class="hero9"><div class="copy9"><div class="eyebrow">${esc(project.name)} / ${esc(b.state)}</div>
 <h1>${status || (live ? "Work in progress" : unfinished.length ? "Some work is still open" : "Review the findings")}</h1><p>${live ? "You can keep exploring while the work continues." : "Private results have no effect on the public page. Verify any release separately."}</p>
 ${button(icon("arrow-left") + "All tasks", () => go("Now"), "link")}</div><div class="art9" aria-hidden="true">${crossing(live ? "work" : "ready")}</div></section>
 <div class="split9 space"><section class="box pad stack"><div class="between wrap"><h2>${done} of ${b.items.length} ready for review</h2>
 ${live ? (b.state === "stopping" ? "" : button("Stop", stop)) : unfinished.length ? button("Retry unfinished", retry, "primary") : ""}</div>
 <div class="bar9"><i style="width:${(100 * done) / b.items.length}%"></i></div>
 ${b.items.map((item) => button('<span class="grow"><b>' + esc(item.title) + "</b><small>" + esc(item.detail || item.state) + "</small></span>" + icon("chevron-right"), () => c.modal(item.title, "<p>" + esc(item.detail) + '</p><pre class="traceProof">' + esc([item.artifact,item.check].filter(Boolean).join("\n\n")) + "</pre>"), "item")).join("")}
 <div aria-live="polite">${(b.events || []).map((e) => "<p>" + esc(e.message) + "</p>").join("")}</div></section>
 <div class="stack"><section class="box pad stack">
 ${protectedRun ? '<h2>Protected agent</h2><p aria-live="polite">' + esc(pendingOwner ? "Waiting for Agent Manager to confirm the original request." : b.ownerState || "Connecting") +
 (b.ownerState === "running" && Number.isFinite(b.progress) ? " · " + esc(b.progress) + "%" : "") + '</p>' +
 (pendingOwner ? '<div class="between wrap">'+ownerLink(b.signInUrl)+button("Check progress", recheck, "link")+'</div>' : "") +
 (b.ownerState==="failed" && !unfinished.length ? button("Review agent access",retryAgent,"link") : "") : ""}
 <h2>Run access</h2>${b.effects.map((e) => "<b>" + esc(effects[e]?.[0] || e) + "</b>").join("")}
 ${b.reviewUrl && /^https?:\/\//.test(b.reviewUrl) ? '<a class="link" target="_blank" rel="noopener noreferrer" href="' + esc(b.reviewUrl) + '">Open Agent Manager</a>' : ""}
 ${b.candidate ? button("Review repair", () => c.modal("Private repair", b.candidate.changes.map((x) => '<div class="diff9"><del>' + esc(x.from) + "</del><ins>" + esc(x.to) + "</ins></div>").join("") + '<pre class="traceProof">' + esc(b.candidate.checks?.join("\n")) + "</pre>"), "primary") : ""}
 ${button("Run history", async () => {
   const history = await api(root + "history?projectId=" + project.id);
   if (!c.isCurrent()) return;
   c.modal(
     "Recent runs",
     history
       .map(
         (entry) =>
           "<details><summary>" +
           esc(new Date(entry.events[0].at).toLocaleString()) +
           " · " +
           esc(entry.state) +
           "</summary>" +
           entry.items
             .map(
               (t) =>
                 "<h3>" +
                 esc(t.title) +
                 "</h3><p>" +
                 esc(t.detail) +
                 '</p><pre class="traceProof">' +
                 esc([t.artifact,t.check].filter(Boolean).join("\n\n")) +
                 "</pre>",
             )
             .join("") +
           entry.events
             .map((event) => "<small>" + esc(event.message) + "</small>")
             .join("") +
           "</details>",
       )
       .join("") || "No runs yet.",
   );
 })}
 ${button("Export evidence", () => {
   const a = document.createElement("a");
   a.href = URL.createObjectURL(
     new Blob([JSON.stringify(b, null, 2)], { type: "application/json" }),
   );
   a.download = "trace-" + b.batchId + ".json";
   a.click();
   setTimeout(() => URL.revokeObjectURL(a.href), 1000);
 })}
 </section></div></div></div>`;
}
