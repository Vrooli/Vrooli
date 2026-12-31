"use strict";
/* ---------- one app's result ---------- */
const NOPIC =
  '<svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><path d="M5 2h9l5 5v15H5z" fill="none" stroke="#7d8488" stroke-width="1.8"/></svg>';
const HOMEBG = "linear-gradient(160deg,#f3c9ad,#c9cfe9 60%,#a9c4dd)";
// Preview the deployed metadata, including missing fields. Only an explicit
// metadata repair may fill blanks from the service description or local art.
function installedLink(a, proposed = false) {
  const preview = a.linkPreview || {};
  const src = (proposed || preview.linked) && preview.image;
  const title = preview.title || (proposed ? a.n : "No link title");
  const description =
    preview.description || (proposed ? a.d : "No description");
  const artwork = src
    ? `<img alt="Link preview" style="display:block;width:100%;aspect-ratio:1.91;object-fit:contain" src="${esc(services.assetURL(src))}">`
    : `<div class="p" style="--k:var(--panel);--f:var(--soft)">${NOPIC}${preview.remote ? "External image" : "No image"}</div>`;
  return `<div class="share">${artwork}<div class="x"><strong>${esc(title)}</strong><small>${esc(description?.slice(0, 80) || "")}</small></div></div>`;
}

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
    if (q === "tab") {
      const tab = (theme, bg) => {
        const image = next ? model : appIcon(a, true, theme);
        return `<div class="tabx" style="--p:${bg};--c:${onK(bg)}">${image ? icon(image, 16) : NOPIC}<span class="el">${esc(next ? b.name : a.ti || a.n)}</span></div>`;
      };
      return `<div style="display:grid;gap:34px">${tab("light", "#fff")}${tab("dark", "#202124")}</div>`;
    }
    if (q === "link") {
      if (!next || metadataOnly) return installedLink(a, next);
      return linkCard({
        ...b,
        m: b.st === "none" ? null : b.m,
        house: b.st === "none" || !b.m ? after : null,
      });
    }
    return `<span class="home">${icon(model, 68)}<span class="el" style="max-width:130px">${esc(name)}</span></span>`;
  };
  const bg = q === "tab" ? "linear-gradient(#dee1e6 50%,#202124 50%)" : HOMEBG;
  return `<div class="pair">${figure("In the app", visual(false), bg)}${figure("Proposed", visual(true), bg)}</div>`;
}
const actionsFor = (q, r, a) =>
  a.k === "na"
    ? []
    : [
        [r.fixable ? "Preview fix" : "Review full branding", "fix1:" + q],
        ...(q === "icon" ? [["Draw a logo", "drawFor"]] : []),
      ];
V.result = (m) => {
  const a = APP[R.s];
  if (!a) return go("checks");
  if (a.unavailable) {
    m.innerHTML = `<button class="back" data-a="go:checks">${I("back")}Checks</button><h1>${esc(a.n)}</h1>${checkNotice()}<p role="alert">Could not inspect this app. ${esc(a.unavailable)}</p>${checksButton("Retry checks")}`;
    return;
  }
  const b = byApp(a.s),
    L = QS.map((q) => [q, ans(a, q)]),
    bad = L.filter(([, r]) => isBad(r)),
    remaining = L.filter(([, r]) => !isBad(r)),
    stop = bad.filter(([, r]) => r.k == "b").length,
    skipped = remaining.filter(([, r]) => r.k === "q").length,
    tone = stop
      ? "b"
      : bad.length
        ? "w"
        : skipped || D.catalogError || checking
          ? "q"
          : "",
    name = b.name;
  m.innerHTML = `<button class="back" data-a="go:checks">${I("back")}Checks</button><div class="head"><div style="display:flex;gap:18px;align-items:center">${icon(appIcon(a), 72)}<div><h1>${esc(name)}</h1><p class="s">${name.toLowerCase() != real(a.s).toLowerCase() ? esc(real(a.s)) + ". " : ""}${checkedOutside(a) ? "Marked for external use." : "Marked for internal use."}</p></div></div><div class="acts"><button class="btn" data-a="openChecked">Open the brand</button>${a.k !== "na" && bad.length > 1 ? `<button class="btn go" data-a="fixAll">Preview fixes for ${bad.length == 2 ? "both" : "all " + bad.length}</button>` : ""}</div></div>
 ${checkNotice()}
 <div class="note ${tone || "o"}">${ck(tone)}<span class="g"><strong>${checking ? "Checking the current files…" : D.catalogError ? "Latest checks unavailable." : stop ? pl(stop, "issue") + " would stop a release." : bad.length ? pl(bad.length, "issue") + " worth fixing." : skipped ? "Some checks were skipped." : "All five checks passed."}</strong> ${skipped ? skipped + " skipped. See the reasons below." : ""}</span></div>
 ${bad
   .map(
     ([q, r]) =>
       `<section class="iss"><div><h2>${esc(r.t)}</h2><p>${esc(Q[q].d)}</p>${r.path ? `<p class="s"><code style="overflow-wrap:anywhere">${esc(r.path)}</code></p>` : ""}<div class="acts" style="margin-top:16px">${actionsFor(
         q,
         r,
         a,
       )
         .map(
           ([l, x], i) =>
             `<button class="btn ${i ? "" : "go"}" data-a="${x}">${l}</button>`,
         )
         .join(
           "",
         )}<button class="btn" data-a="notP:${q}">Not a problem</button></div></div>${a.k === "na" ? '<p class="s">Review these files in the app. Full branding requires a web page.</p>' : pair(a, q)}</section>`,
   )
   .join("")}
 <section style="border-top:1px solid var(--line);padding-top:24px;display:grid;gap:4px"><h2 style="margin-bottom:6px">${bad.length ? "The rest" : "What was checked"}</h2>${remaining.map(([q, r]) => `<div class="li">${ck(r.k)}<span style="flex:1"><strong>${Q[q].s}</strong><br><span class="s">${esc(r.t)}</span></span>${r.mute ? `<button class="btn" data-a="unmute:${q}">Count it again</button>` : ""}</div>`).join("")}</section>
 <details style="border-top:1px solid var(--line);margin-top:20px"><summary style="min-height:56px;display:flex;align-items:center;cursor:pointer;font-weight:620">Catalog evidence</summary><p class="s" style="margin-bottom:12px">The branding phase inspects the files again when it runs.</p><pre>${esc(JSON.stringify(a.answers, null, 2))}</pre></details>`;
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
A.muteGo = async (q, button) => {
  const note =
    $("#nr").value.trim() || $(".dl .feel [aria-pressed=true]").textContent;
  return changeExclusion(q, note, button);
};
A.unmute = (q, button) => changeExclusion(q, "", button);

async function changeExclusion(q, note, button) {
  if (checking) return;
  const key = R.s + "|" + q;
  const label = button.textContent;
  checking = button.disabled = true;
  button.textContent = "Saving…";
  if (note) MUTE[key] = note;
  else delete MUTE[key];
  try {
    await flushWorkspace();
    button.textContent = "Checking…";
    if (note && button.isConnected) closeD();
    await refreshCatalog();
  } finally {
    checking = button.disabled = false;
    button.textContent = label;
    redrawChecks();
  }
}
