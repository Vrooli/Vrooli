"use strict";
/* ---------- five questions about every app ---------- */
const byApp = (s) =>
    B.find((b) => b.apps.includes(s)) || (APP[s] ? discovered(APP[s]) : null),
  real = (s) => cap(s.replaceAll("-", " ")),
  QS = ["icon", "tab", "name", "link", "ver"];
const Q = {
  icon: {
    h: "Does it have its own icon?",
    s: "Own icon",
    d: "So people can tell it from every other app.",
  },
  tab: {
    h: "Can you find it in a row of tabs?",
    s: "Seen in tabs",
    d: "Visibility on light and dark browsers.",
  },
  name: {
    h: "Does the phone show its real name?",
    s: "Real name",
    d: "The word under the icon, not the code name.",
  },
  link: {
    h: "Does a shared link look right?",
    s: "Shared link",
    d: "The picture and words people see in a chat.",
  },
  ver: {
    h: "Is it the approved version?",
    s: "Up to date",
    d: "Compares the files in the app with the brand.",
  },
};
const MUTE = {};
let checkedAt;
function ans(a, q) {
  const mute = MUTE[a.s + "|" + q];
  if (mute) return { k: "q", t: "Set aside. " + mute, mute: true };
  return a.answers?.[q] || { k: "q", t: "Not checked." };
}
const isBad = (r) => r.k == "b" || r.k == "w",
  issues = (a) => QS.filter((q) => isBad(ans(a, q)));
const badPlaces = (b) =>
  b.apps.reduce(
    (n, s) => n + (!APP[s] || APP[s].k == "na" ? 0 : issues(APP[s]).length),
    0,
  );
const allBad = (q) => WEB.filter((a) => isBad(ans(a, q)));

/* one mark for every app: the good ones first, then what needs work, then what is not judged */
const cellsOf = (q) =>
  WEB.map((a) => {
    const r = ans(a, q);
    return isBad(r) ? 1 : r.k == "q" ? 2 : 0;
  })
    .sort((a, b) => a - b)
    .map((k) => `<i class="${["y", "b", "u"][k]}"></i>`)
    .join("");
V.checks = (m) => {
  const f = S.cf || (OUT.size ? "out" : "all"),
    L = WEB.filter(
      (a) => f == "all" || (f == "out" ? OUT.has(a.s) : issues(a).length),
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
      ),
    fail = WEB.filter((a) => QS.some((q) => ans(a, q).k == "b"));
  checkedAt ??= new Date();
  if (!WEB.length) {
    m.innerHTML = `<div class="empty hello"><div><h1>No apps with screens found</h1><p class="s">Check the scenario catalog and try again.</p><button class="btn go" data-a="runAll">Check every app</button></div></div>`;
    return;
  }
  m.innerHTML = `<div class="head hbig"><div><h1>Checks</h1><b class="hn n" aria-hidden="true">${WEB.length}</b><p class="s">Five questions, asked of ${WEB.length} apps with screens. Last read ${esc(checkedAt.toLocaleString())}.</p></div><button class="btn" data-a="runAll">Ask again</button></div>
 <div class="note ${fail.length ? "b" : "o"}">${ck(fail.length ? "b" : "")}<span class="g"><strong>${fail.length ? `${pl(fail.length, "app")} would stop a release.` : "No release blockers found."}</strong> ${pl(OUT.size, "app")} marked for other people.</span>
<button class="btn" data-a="set:apps">Which apps?</button></div>
 <div style="margin-bottom:44px">${QS.map((q) => {
   const n = allBad(q).length;
   return `<div class="q"><button data-a="askQ:${q}" ${n ? "" : 'aria-disabled="true"'}><strong class="n" style="color:${n ? "inherit" : "var(--good)"}">${n || "0"}</strong><span><h2>${Q[q].h}</h2><span class="s">${n ? `${pl(n, "app")} to fix. ` : "All good. "}${Q[q].d}</span><span class="cells" aria-hidden="true">${cellsOf(q)}</span></span>${n ? '<span class="btn">See and fix</span>' : ""}</button></div>`;
 }).join("")}</div>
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
       n = R5.filter(isBad).length;
     return `<button class="mx" data-a="res:${a.s}" aria-label="${esc(b?.name || a.n)}, ${n ? pl(n, "thing") + " to fix" : "nothing to fix"}"><span class="nm">${icon(appIcon(a), 40)}<span><span class="el" style="display:block">${esc(b?.name || a.n)}</span><small class="s">${n ? pl(n, "thing") + " to fix" : "Nothing to fix"}</small></span></span>${innerWidth <= 700 ? `<span style="display:flex;gap:3px">${R5.map((r) => ck(r.k)).join("")}</span>` : R5.map((r) => ck(r.k)).join("")}</button>`;
   }).join("") || '<p class="s" style="padding:20px 0">No app here.</p>'
 }`;
  $("#cq").oninput = (e) => {
    S.cq = e.target.value;
    clearTimeout(A.cqT);
    A.cqT = setTimeout(() => {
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
A.runAll = async (_, button) => {
  button.disabled = true;
  button.textContent = "Checking…";
  try {
    await flushWorkspace();
    await refreshCatalog();
    checkedAt = new Date();
    draw(1);
    say("Checked " + pl(WEB.length, "app") + ".");
  } finally {
    button.disabled = false;
    button.textContent = "Ask again";
  }
};
A.askQ = (q) => {
  const list = allBad(q);
  if (!list.length) return say("Nothing to fix here.");
  dlg(Q[q].h, {
    wide: 1,
    body: `<p class="s">${Q[q].d}</p><div class="dense" style="max-height:48vh;overflow:auto;margin:0 -8px">${list.map((a) => `<button class="row" data-a="res:${esc(a.s)}">${icon(appIcon(a), 42)}<span class="g"><span class="el">${esc(a.n)}</span><small>${esc(ans(a, q).t)}</small></span></button>`).join("")}</div><button class="btn go" data-a="fixQ:${q}">Preview fixes for ${pl(list.length, "app")}</button>`,
  });
};
let proposals = [],
  pendingDeliveries = [];
async function previewFix(apps, rules) {
  const changes = [],
    skipped = [],
    deliveries = [];
  dlg("Preparing fixes", { body: '<p id="fix-progress">Checking files…</p>' });
  const progress = $("#fix-progress");
  for (const a of apps) {
    if (!progress.isConnected || !Dg().open) return;
    progress.textContent = a.n;
    const needsLogo = rules.some(
      (q) => ["ver", "icon"].includes(q) || !ans(a, q).fixable,
    );
    if (needsLogo) {
      const b = byApp(a.s);
      if ((!b.m && !b.house) || b.st === "none") {
        const draft = {
          ...b,
          st: "draft",
          m: null,
          house: { ...mkHouse(b), v: HS.v },
        };
        draft.cols = houseCols(draft);
        deliveries.push({ b: draft, scenario: a.s });
      } else deliveries.push({ b, scenario: a.s });
      continue;
    }
    try {
      const response = await catalogFix(a.s, rules, false);
      if (response.candidates?.length) changes.push({ a, rules, ...response });
      else
        skipped.push(
          a.n +
            " · " +
            (response.messages || ["No automatic changes available."]).join(
              " ",
            ),
        );
    } catch (e) {
      skipped.push(a.n + " · " + e.message);
    }
  }
  if (!progress.isConnected || !Dg().open) return;
  if (!changes.length && deliveries.length && !skipped.length)
    return deliverBrands(deliveries);
  proposals = changes;
  pendingDeliveries = deliveries;
  dlg("Review fixes", {
    wide: 1,
    body: `${changes.map(({ a, candidates }) => `<h3>${esc(a.n)}</h3>${candidates.map((c) => `<details><summary>${esc(c.path)} · ${esc(c.rule)}</summary><h4>Before</h4><pre>${esc(c.before || "Missing")}</pre><h4>After</h4><pre>${esc(c.after || "")}</pre></details>`).join("")}`).join("")}
 ${skipped.map((t) => `<p class="s">${esc(t)}</p>`).join("")}${deliveries.length ? `<button class="btn" data-a="previewDeliveries">Review full branding for ${pl(deliveries.length, "app")}</button>` : ""}
 ${changes.length ? `<button class="btn go" data-a="acceptFix">Apply to ${pl(changes.length, "app")}</button>` : ""}`,
  });
}
const catalogFix = (s, rules, apply) =>
  api("/catalog/" + encodeURIComponent(s) + "/fix", {
    method: "POST",
    body: { rules, apply },
  });
A.acceptFix = async (_, button) => {
  button.disabled = true;
  const errors = [];
  for (const { a, rules, candidates } of proposals) {
    try {
      const current = await catalogFix(a.s, rules, false);
      if (JSON.stringify(current.candidates) !== JSON.stringify(candidates))
        throw Error("Files changed. Preview again.");
      await catalogFix(a.s, rules, true);
    } catch (e) {
      errors.push(a.n + " · " + e.message);
    }
  }
  closeD();
  await refreshCatalog();
  checkedAt = new Date();
  draw(1);
  if (errors.length)
    dlg("Some fixes need attention", {
      body: `<pre>${esc(errors.join("\n"))}</pre>`,
    });
  else if (pendingDeliveries.length) await deliverBrands(pendingDeliveries);
  else say("Applied changes and refreshed the checks.");
};
A.previewDeliveries = () => deliverBrands(pendingDeliveries);
A.fixQ = (q) => previewFix(allBad(q), [q]);
A.fix1 = (q) => previewFix([APP[R.s]], [q]);
A.fixAll = () => previewFix([APP[R.s]], issues(APP[R.s]));

/* ---------- one app's result ---------- */
const NOPIC =
  '<svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="M5 2h9l5 5v15H5z" fill="none" stroke="#7d8488" stroke-width="1.8"/></svg>';
const HOMEBG = "linear-gradient(160deg,#f3c9ad,#c9cfe9 60%,#a9c4dd)";
function pair(a, q) {
  const b = byApp(a.s),
    before = appIcon(a, q === "tab"),
    metadataOnly = ans(a, q).fixable,
    after = metadataOnly
      ? before
      : b.st === "none" || !look(b)
        ? mkHouse(b)
        : b.m || b.house;
  const figure = (label, visual, bg) =>
    `<figure><figcaption>${label}</figcaption><div class="pic" style="--b:${bg}">${visual}</div></figure>`;
  const visual = (next) => {
    const model = next ? after : before;
    const name = next ? (metadataOnly ? a.n : b.name) : a.hm || a.s;
    if (q === "tab")
      return `<div style="display:grid;gap:34px">${["#fff", "#202124"].map((bg) => `<div class="tabx" style="--p:${bg};--c:${onK(bg)}">${model ? icon(model, 16) : NOPIC}<span class="el">${esc(next ? b.name : a.ti || a.n)}</span></div>`).join("")}</div>`;
    if (q === "link")
      return next
        ? linkCard(
            metadataOnly
              ? { ...b, name: a.n, line: a.d, m: before, house: null }
              : {
                  ...b,
                  m: b.st === "none" ? null : b.m,
                  house: b.st === "none" || !b.m ? after : null,
                },
          )
        : `<span class="el">${NOPIC} ${esc(a.s)}</span>`;
    return `<span class="home">${icon(model, 68)}<span class="el" style="max-width:130px">${esc(name)}</span></span>`;
  };
  const bg = q === "tab" ? "linear-gradient(#dee1e6 50%,#202124 50%)" : HOMEBG;
  return `<div class="pair">${figure("In the app", visual(false), bg)}${figure("Proposed", visual(true), bg)}</div>`;
}
const actionsFor = (q) => [
  ["Preview fix", "fix1:" + q],
  ...(q === "icon" ? [["Draw a logo", "drawFor"]] : []),
];
V.result = (m) => {
  const a = APP[R.s];
  if (!a) return go("checks");
  const b = byApp(a.s),
    L = QS.map((q) => [q, ans(a, q)]),
    bad = L.filter(([, r]) => isBad(r)),
    good = L.filter(([, r]) => !isBad(r)),
    stop = bad.filter(([, r]) => r.k == "b").length,
    name = b.name;
  m.innerHTML = `<button class="back" data-a="go:checks">${I("back")}Checks</button><div class="head"><div style="display:flex;gap:18px;align-items:center">${icon(appIcon(a), 72)}<div><h1>${esc(name)}</h1><p class="s">${name.toLowerCase() != real(a.s).toLowerCase() ? esc(real(a.s)) + ". " : ""}${OUT.has(a.s) ? "Marked for external use." : "Marked for internal use."}</p></div></div><div class="acts"><button class="btn" data-a="openChecked">Open the brand</button>${bad.length > 1 ? `<button class="btn go" data-a="fixAll">Fix ${bad.length == 2 ? "both" : "all " + bad.length}</button>` : ""}</div></div>
 <div class="note ${stop ? "b" : bad.length ? "w" : "o"}">${ck(stop ? "b" : bad.length ? "w" : "")}<span class="g"><strong>${stop ? `${pl(stop, "thing")} would stop a release.` : bad.length ? `${pl(bad.length, "thing")} worth fixing.` : "Nothing to fix."}</strong> ${stop ? "People outside would see " + (stop == 1 ? "it" : "them") + "." : bad.length ? "These findings are advisory." : "The current checks found no issues."}</span></div>
 ${bad
   .map(
     ([q, r]) =>
       `<section class="iss"><div><h2>${esc(r.t)}</h2><p>${esc(Q[q].d)}</p><div class="acts" style="margin-top:16px">${actionsFor(
         q,
       )
         .map(
           ([l, x], i) =>
             `<button class="btn ${i ? "" : "go"}" data-a="${x}">${l}</button>`,
         )
         .join(
           "",
         )}<button class="btn" data-a="notP:${q}">Not a problem</button></div></div>${pair(a, q)}</section>`,
   )
   .join("")}
 <section style="border-top:1px solid var(--line);padding-top:24px;display:grid;gap:4px"><h2 style="margin-bottom:6px">${bad.length ? "The rest" : "What was checked"}</h2>${good.map(([q, r]) => `<div class="li">${ck(r.k)}<span style="flex:1"><strong>${Q[q].s}</strong><br><span class="s">${esc(r.t)}</span></span>${r.mute ? `<button class="btn" data-a="unmute:${q}">Count it again</button>` : ""}</div>`).join("")}</section>
 <details style="border-top:1px solid var(--line);margin-top:20px"><summary style="min-height:56px;display:flex;align-items:center;cursor:pointer;font-weight:620">What the tests are told</summary><p class="s" style="margin-bottom:12px">These are the five checks used by the branding phase.</p><pre>${esc(JSON.stringify(a.answers, null, 2))}</pre></details>`;
};

// An ignored fixture can still be inspected from Checks. Do not create a
// managed record until the operator edits the discovered row.
A.openChecked = (tab = "overview") => {
  const b = byApp(R.s);
  if (!b) return go("checks");
  if (!by(b.id)) {
    B.push(b);
    saved.set(b.id, serialize(b));
  }
  go("brand", { id: b.id, tab });
};
A.drawFor = () => {
  A.openChecked("logo");
  A.more6();
};
A.notP = (q) =>
  dlg("Why is it not a problem?", {
    body: `<div class="feel">${["It is on purpose", "The app is being retired", "Nobody sees it there"].map((t, i) => `<button data-a="one" aria-pressed="${!i}">${t}</button>`).join("")}</div><label class="field"><span>Anything to add?</span><input id="nr" autocomplete="off"></label><p class="s">This excludes the finding from checks and Test Genie until you count it again.</p><button class="btn go" data-a="muteGo:${q}">Set it aside</button>`,
  });
A.muteGo = async (q) => {
  MUTE[R.s + "|" + q] =
    ($("#nr").value.trim() || $(".dl .feel [aria-pressed=true]").textContent) +
    ".";
  closeD();
  await reloadAnswers();
};
A.unmute = async (q) => {
  delete MUTE[R.s + "|" + q];
  await reloadAnswers();
};
async function reloadAnswers() {
  await flushWorkspace();
  await refreshCatalog();
  checkedAt = new Date();
  draw(1);
}
