"use strict";
function questionRow(q, apps) {
  const answers = apps.map((a) => ans(a, q));
  const n = answers.filter(isBad).length;
  const skipped = answers.filter((answer) => answer.k === "q").length;
  const cells = [
    ["y", answers.length - n - skipped],
    ["b", n],
    ["u", skipped],
  ]
    .map(([k, count]) => `<i class="${k}"></i>`.repeat(count))
    .join("");
  const summary = [
    n && pl(n, "app") + " to fix.",
    skipped && skipped + " skipped.",
    !n && !skipped && "All passed.",
    Q[q].d,
  ]
    .filter(Boolean)
    .join(" ");
  return `<div class="q"><button data-a="askQ:${q}" ${n || skipped ? "" : "disabled"}><strong class="n" style="color:${n || skipped ? "inherit" : "var(--good)"}">${n}</strong><span><h2>${Q[q].h}</h2><span class="s">${summary}</span><span class="cells" aria-hidden="true">${cells}</span></span>${n || skipped ? '<span class="btn">Review</span>' : ""}</button></div>`;
}

function checkNotice() {
  if (checking)
    return '<div class="note" role="status">Checking app files…</div>';
  if (!D.catalogError) return "";
  return `<div class="note w" role="alert"><span class="g">Showing previous results. ${esc(D.catalogError)}</span><button class="btn" data-a="runAll">Retry checks</button></div>`;
}

function unavailableApps(apps) {
  if (!apps.length) return "";
  return `<details class="note w"><summary>Could not check ${pl(apps.length, "app")}</summary>${apps.map((a) => `<p><strong>${esc(a.n)}</strong> · ${esc(a.unavailable)}</p>`).join("")}</details>`;
}

function checksButton(label) {
  return `<button class="btn" data-a="runAll" ${checking ? "disabled" : ""}>${checking ? "Checking…" : label}</button>`;
}
V.checks = (m) => {
  const apps = checkedApps(),
    outside = apps.filter(checkedOutside).length,
    f = S.cf || (outside ? "out" : "all"),
    L = apps
      .filter(
        (a) =>
          f == "all" || (f == "out" ? checkedOutside(a) : issues(a).length),
      )
      .filter(
        (a) =>
          !S.cq ||
          (a.n + " " + a.s + " " + (byApp(a.s)?.name || ""))
            .toLowerCase()
            .includes(S.cq.toLowerCase()),
      )
      .sort(
        (a, b) => issues(b).length - issues(a).length || a.n.localeCompare(b.n),
      );
  const unavailable = D.apps.filter((a) => a.unavailable);
  const incomplete = unavailable.length > 0 || D.catalogError || checking;
  const summary = releaseSummary(apps, unavailable.length);
  const notice = checkNotice() + unavailableApps(unavailable);
  if (!apps.length) {
    m.innerHTML = `${notice}<div class="empty hello"><div><h1>${incomplete ? "No checks available" : "No apps with screens or linked brands found"}</h1><p class="s">Check the scenario catalog and try again.</p>${checksButton("Check every app")}</div></div>`;
    return;
  }
  m.innerHTML = `<div class="head hbig"><div><h1>Checks</h1><b class="hn n" aria-hidden="true">${apps.length}</b><p class="s">Five questions for ${pl(apps.length, "app")}. ${D.catalogCheckedAt ? "Last read " + esc(D.catalogCheckedAt.toLocaleString()) + "." : ""}</p></div>${checksButton("Ask again")}</div>${notice}
 <div class="note ${summary.tone}">${ck(summary.tone === "o" ? "" : summary.tone)}<span class="g"><strong>${summary.headline}</strong> ${summary.detail ? summary.detail + ". " : ""}${pl(outside, "app")} marked for other people.</span>
<button class="btn" data-a="set:apps">Which apps?</button></div>
 <div style="margin-bottom:44px">${QS.map((q) => questionRow(q, apps)).join("")}</div>
 <div class="head"><div><h2>App by app</h2></div>${seg(
   "cf",
   [
     ["out", "Others use"],
     ["bad", "To fix"],
     ["all", "All"],
   ],
   f,
   "Which apps",
 )}</div><div class="tools"><label class="find">${I("search")}<input id="cq" type="search" placeholder="Search apps" aria-label="Search apps" value="${esc(S.cq || "")}"></label></div>
 <div class="mx hd"><span></span>${QS.map((q) => `<span>${Q[q].s}</span>`).join("")}</div>${
   L.map((a) => {
     const b = byApp(a.s),
       R5 = QS.map((q) => ans(a, q)),
       summary = checkSummary(R5);
     return `<button class="mx" data-a="res:${esc(a.s)}" aria-label="${esc(b?.name || a.n)}, ${summary}"><span class="nm">${icon(appIcon(a), 40)}<span><span class="el" style="display:block">${esc(b?.name || a.n)}</span><small class="s">${summary}</small></span></span>${innerWidth <= 700 ? `<span style="display:flex;gap:3px">${R5.map((r) => ck(r.k)).join("")}</span>` : R5.map((r) => ck(r.k)).join("")}</button>`;
   }).join("") || '<p class="s" style="padding:20px 0">No app here.</p>'
 }`;
  $("#cq").oninput = (e) => {
    S.cq = e.target.value;
    clearTimeout(A.cqT);
    A.cqT = setTimeout(() => {
      if (!e.target.isConnected) return;
      draw(1);
      const i = $("#cq");
      if (!i) return;
      i.focus();
      i.setSelectionRange(99, 99);
    }, 180);
  };
};
A.cf = (k) => {
  S.cf = k;
  draw(1);
};
A.res = (s) => go("result", { s });
function redrawChecks() {
  if (["checks", "result"].includes(R.p)) draw(1);
}

A.runAll = async (_, button) => {
  if (checking) return;
  const original = button.textContent;
  checking = button.disabled = true;
  button.textContent = "Checking…";
  redrawChecks();
  try {
    await flushWorkspace();
    await refreshCatalog();
    const count = D.apps.filter((a) => a.unavailable).length;
    say(
      "Checked " +
        pl(checkedApps().length, "app") +
        "." +
        (count ? " Could not inspect " + pl(count, "app") + "." : ""),
    );
  } finally {
    checking = button.disabled = false;
    button.textContent = original;
    redrawChecks();
  }
};
A.askQ = (q) => {
  const list = allBad(q);
  const repairable = repairableApps(q).length;
  const skipped = checkedApps().filter((a) => ans(a, q).k === "q");
  const row = (a) =>
    `<button class="row" data-a="res:${esc(a.s)}">${icon(appIcon(a), 42)}<span class="g"><span class="el">${esc(a.n)}</span><small>${esc(ans(a, q).t)}</small></span></button>`;
  dlg(Q[q].h, {
    wide: 1,
    body: `<p class="s">${Q[q].d}</p><div class="dense" style="max-height:48vh;overflow:auto;margin:0 -8px">${list.map(row).join("")}${skipped.length ? "<h3>Skipped</h3>" + skipped.map(row).join("") : ""}</div>${repairable ? `<button class="btn go" data-a="fixQ:${q}">Preview fixes for ${pl(repairable, "app")}</button>` : ""}`,
  });
};
