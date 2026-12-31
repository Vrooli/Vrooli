"use strict";
/* ---------- library ---------- */
const libraryID = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
    b.toString(16).padStart(2, "0"),
  ).join("");
const inSeg = (b) =>
  S.seg === "all" || (S.seg === "apps") === Boolean(b.apps.length);
const vis = () => {
  const q = S.q.trim().toLowerCase();
  return B.filter(
    (b) =>
      inSeg(b) &&
      (!S.st || (S.st == "upd" ? behind(b) : b.st == S.st)) &&
      (!S.fam || b.fam == S.fam) &&
      (!q ||
        (
          b.name +
          " " +
          b.id +
          " " +
          b.apps
            .map((id) => id + " " + real(id) + " " + (APP[id]?.n || ""))
            .join(" ") +
          " " +
          (b.what || "") +
          " " +
          b.line
        )
          .toLowerCase()
          .includes(q)),
  ).sort(
    (a, b) =>
      (S.sort == "status"
        ? ORD.indexOf(a.st) - ORD.indexOf(b.st)
        : S.sort == "new"
          ? (b.modified || b.hist.at(-1)?.d || "").localeCompare(
              a.modified || a.hist.at(-1)?.d || "",
            )
          : 0) || a.name.localeCompare(b.name),
  );
};
const subOf = (b) =>
  b.apps.length &&
  real(b.apps[0]).toLowerCase() != b.name.toLowerCase() &&
  b.ver
    ? "In " + real(b.apps[0])
    : b.line;
/* how the wall shows each logo: in the chosen finish, with its lines, or on its own colour */
const showAs = () => S.show || "badge",
  tface = (b) =>
    b.wd.font != "Ui"
      ? `style="font-family:${b.wd.font};font-weight:${b.wd.font == "Young" ? 400 : Math.min(700, b.wd.w)}"`
      : "";
const card = (b) =>
  showAs() == "cover"
    ? cover(b)
    : `<button class="card bare" data-a="open:${b.id}"><span class="bd">${badge(b, innerWidth > 700 ? 120 : 96, { lines: 1 })}</span><span class="cap"><strong ${tface(b)}>${esc(b.name)}</strong>${behind(b) ? '<span class="st up">Update waiting</span>' : st(b)}<small>${esc(subOf(b))}</small></span></button>`;
const cover = (b) =>
  `<button class="card" data-a="open:${b.id}"><span class="cover" style="--k:${kol(b)}" data-k="${b.id}">${behind(b) ? '<span class="flag">Update waiting</span>' : ""}${b.wd && !b.apps.length && b.m ? word(b, 24, { c: wk(b), io: { layer: "symbol", shape: false } }) : bic(b, 96)}</span><span class="cap"><strong>${esc(b.name)}</strong>${st(b)}<small>${esc(subOf(b))}</small></span></button>`;
const row = (b, x, a = "open:" + b.id) =>
  `<button class="row" data-a="${a}">${b.st == "name" ? "" : bic(b, 42)}<span class="g"><span class="el">${esc(b.name)}</span></span><em>${x ?? ST[b.st][0]}</em></button>`;
V.library = (m) => {
  const L = B.filter(inSeg),
    n = (k) =>
      k == "upd" ? L.filter(behind).length : L.filter((b) => b.st == k).length;
  m.innerHTML = `<div class="head hbig"><div><h1>Library</h1><b class="hn n" aria-hidden="true">${B.length}</b><p class="s">${B.length} brands. ${B.filter((b) => b.apps.length).length} in apps, ${B.filter((b) => !b.apps.length).length} on their own.</p></div>${seg(
    "seg",
    [
      ["all", "All"],
      ["apps", "In apps"],
      ["ind", "On their own"],
      ["fam", "Families"],
    ],
    S.seg,
    "Show",
  )}</div><div id="lb"></div>`;
  if (S.seg == "fam") return fams($("#lb"));
  $("#lb").innerHTML =
    `<div class="tools"><label class="find">${I("search")}<input id="q" type="search" placeholder="Search brands and apps" aria-label="Search brands and apps" value="${esc(S.q)}"></label><select id="so" aria-label="Sort">${[
      ["status", "Furthest along"],
      ["name", "Name"],
      ["new", "Newest change"],
    ]
      .map(
        ([k, l]) =>
          `<option value="${k}" ${S.sort == k ? "selected" : ""}>${l}</option>`,
      )
      .join("")}</select>${seg(
      "view",
      [
        ["wall", "Covers"],
        ["board", "By status"],
      ],
      S.view,
      "Layout",
    )}${S.view == "wall" ? `<label class="shw"><span class="s">Show logos</span><select id="sa" aria-label="Show logos as">${[...(Scene.ok ? Scene.FINS : Scene.FINS.slice(0, 1)).map((f) => [f[0], f[1]]), ["lines", "Measured"], ["cover", "On their colour"]].map(([k, l]) => `<option value="${k}" ${(showAs() == "badge" ? SV.fin : showAs()) == k ? "selected" : ""}>${l}</option>`).join("")}</select></label>` : ""}</div>
<div class="pills" role="group" aria-label="Status"><button data-a="st:" aria-pressed="${!S.st}">Any status <b class="n">${L.length}</b></button>${n("upd") ? `<button data-a="st:upd" aria-pressed="${S.st == "upd"}">Update waiting <b class="n">${n("upd")}</b></button>` : ""}${ORD.filter(
      n,
    )
      .map(
        (k) =>
          `<button data-a="st:${k}" aria-pressed="${S.st == k}" style="--c:${ST[k][1]}"><i class="dot"></i>${ST[k][0]} <b class="n">${n(k)}</b></button>`,
      )
      .join("")}</div><div id="r"></div>`;
  res();
  $("#q").oninput = (e) => {
    S.q = e.target.value;
    res();
    paint();
  };
  $("#so").onchange = (e) => {
    S.sort = e.target.value;
    res();
    paint();
  };
  const sa = $("#sa");
  if (sa)
    sa.onchange = () => {
      const v = sa.value;
      if (v == "lines" || v == "cover") S.show = v;
      else {
        S.show = "badge";
        SV.fin = v;
      }
      res();
      paint();
    };
};
A.seg = (k) => {
  S.seg = k;
  S.st = "";
  if (R.p != "library") return go("library");
  draw(1);
};
A.view = (k) => {
  S.view = k;
  draw(1);
};
A.st = (k) => {
  S.st = k;
  draw(1);
};
function res() {
  const v = vis(),
    r = $("#r");
  if (!v.length) {
    r.innerHTML = `<div class="empty"><h2>Nothing matches</h2><p class="s">No brand or app has that in its name${S.st ? " with that status" : ""}.</p><div class="acts"><button class="btn" data-a="clr">Clear search</button>${S.q ? `<button class="btn go" data-a="newNamed">Start a brand called ${esc(cap(S.q))}</button>` : ""}</div></div>`;
    return;
  }
  if (S.view == "board") {
    r.innerHTML = `<div class="board">${[
      "none",
      "found",
      "draft",
      "review",
      "approved",
      "live",
      "name",
    ]
      .filter((k) => k != "name" || v.some((b) => b.st == "name"))
      .map((k) => {
        const l = v.filter((b) => b.st == k),
          mx = 8;
        return `<section><header style="--c:${ST[k][1]}"><i class="dot"></i>${ST[k][0]}<b class="n">${l.length}</b></header>${
          l
            .slice(0, S.st ? l.length : mx)
            .map((b) => row(b, behind(b) ? "Update" : ""))
            .join("") ||
          '<p class="s sm" style="padding:6px 8px 12px">None.</p>'
        }${!S.st && l.length > mx ? `<button class="row" data-a="st:${k}"><span class="s">Show all ${l.length}</span></button>` : ""}</section>`;
      })
      .join("")}</div>`;
    kols();
    return;
  }
  const a = v.filter((b) => !["none", "name"].includes(b.st)),
    n = v.filter((b) => b.st == "none"),
    z = v.filter((b) => b.st == "name");
  r.innerHTML =
    (a.length
      ? `<div class="wall ${showAs()}">${a.map(card).join("")}</div>`
      : "") +
    (n.length
      ? `<div class="sec"><div><h2>No brand yet, ${n.length}</h2><p>These apps show the starter icon, or none at all.</p></div><button class="btn go" data-a="bulk">Give them house marks</button></div><div class="dense">${n.map((b) => row(b, b.house ? "House mark" : kindLabel[APP[b.apps[0]]?.k] || "No icon")).join("")}</div>`
      : "") +
    (z.length
      ? `<div class="sec"><div><h2>Name only, ${z.length}</h2><p>These brands have a name but no artwork yet.</p></div></div><div class="dense">${z.map((b) => row(b, "")).join("")}</div>`
      : "");
  kols();
}
/* covers of apps read their colour from the icon itself */
function kols() {
  B.filter(
    (b) =>
      b.m?.whole && !b.k0 && document.querySelector('[data-k="' + b.id + '"]'),
  ).forEach((b) =>
    Engine.getSplit(b.m)
      .then((s) => {
        const bg = s.bg
          ? Engine.mix(s.bg.a, s.bg.b, 0.55)
          : Engine.mix(s.pal[0] || "#888888", "#ffffff", 0.8);
        $$(`[data-k="${b.id}"]`).forEach((e) => e.style.setProperty("--k", bg));
      })
      .catch(() => {}),
  );
}
A.clr = () => {
  S.q = "";
  S.st = "";
  S.fam = "";
  S.seg = "all";
  draw();
};
A.newNamed = () => {
  NW = { door: "idea", name: cap(S.q), what: "", feel: [] };
  S.q = "";
  go("new");
};
/* ---------- house marks in bulk ---------- */
let BK = null;
A.bulk = () => {
  BK = { off: new Set(), all: vis().filter((b) => b.st == "none") };
  bulk();
};
function bulk() {
  const on = BK.all.length - BK.off.size;
  dlg("House marks", {
    wide: 1,
    body: `<p class="s">Each app gets its own colour and letters, worked out from its name, so you can tell them apart. Swap in a real logo whenever one is ready.</p>${seg(
      "hsv",
      [
        ["both", "Letters on shapes"],
        ["letters", "Letters"],
        ["shapes", "Shapes"],
      ],
      HS.v,
      "Style",
    )}<div class="dense" style="max-height:46vh;overflow:auto;margin:0 -8px;grid-template-columns:repeat(auto-fill,minmax(210px,1fr))">${BK.all.map((b) => `<button class="row" data-a="bkt:${b.id}" aria-pressed="${!BK.off.has(b.id)}" style="${BK.off.has(b.id) ? "opacity:.4" : ""}">${icon(mkHouse(b), 44)}<span class="g el">${esc(b.name)}</span>${BK.off.has(b.id) ? "" : ck()}</button>`).join("")}</div><div class="acts"><button class="btn go" data-a="bulkGo" ${on ? "" : "disabled"}>Put them in ${pl(on, "app")}</button><button class="btn" data-a="bulkDraft" ${on ? "" : "disabled"}>Keep as drafts</button></div><p class="s sm">Tap one to leave it out. Review the changes before writing any files.</p>`,
  });
}
A.hsv = (k) => {
  HS.v = k;
  if (BK && Dg().open) bulk();
  else draw(1);
};
A.bkt = (id) => {
  const y = $(".dl .dense").scrollTop;
  BK.off.has(id) ? BK.off.delete(id) : BK.off.add(id);
  bulk();
  $(".dl .dense").scrollTop = y;
};
async function bulkDo(live) {
  const selected = BK.all.filter((b) => !BK.off.has(b.id));
  keep();
  for (const b of selected) {
    b.m = null;
    b.house = mkHouse(b);
    b.st = "draft";
    b.cols = houseCols(b);
  }
  closeD();
  S.st = "";
  draw(1);
  await flushWorkspace();
  if (live)
    return deliverBrands(selected.map((b) => ({ b, scenario: b.apps[0] })));
  say(pl(selected.length, "draft") + " ready. No app was changed.", 1);
}
A.bulkGo = () => bulkDo(true);
A.bulkDraft = () => bulkDo(false);

/* ---------- families ---------- */
function fams(r) {
  r.innerHTML = `<div class="sec" style="margin-top:8px"><div><p>A family shares one background, shape and glow. Change it once and every member follows.</p></div><button class="btn go" data-a="famNew">New family</button></div>${Object.entries(
    FAM,
  )
    .map(
      ([k, f]) =>
        `<button class="card" data-a="fam:${k}" style="margin-bottom:22px"><span class="cover" style="--k:${Engine.mix(f.bg.a, f.bg.b, 0.9)};aspect-ratio:auto;padding:34px 20px;display:flex;flex-wrap:wrap;gap:20px;justify-content:center">${
          f.ids
            .filter(by)
            .map((i) => `<span>${badge(by(i), 84, { key: "fam" })}</span>`)
            .join("") || '<span style="color:#fff">No members yet</span>'
        }</span><span class="cap"><strong>${esc(f.n)}</strong><span class="s sm">${pl(f.ids.length, "brand")}</span></span></button>`,
    )
    .join("")}`;
}
A.famNew = () =>
  dlg("New family", {
    body: `<label class="field"><span>Name</span><input id="fn" autocomplete="off"></label><p class="s">Next, choose who belongs and what they share.</p><button class="btn go" data-a="famMk">Create</button>`,
  });
A.famMk = () => {
  const n = $("#fn").value.trim();
  if (!n) return $("#fn").focus();
  const k = "f" + libraryID();
  FAM[k] = {
    n,
    bg: { kind: "linear", a: "#ff7d4a", b: "#e5431f", ang: 180 },
    glow: 0,
    round: 0.2237,
    ids: [],
  };
  A.fam(k);
};
A.fam = (k) => {
  const f = FAM[k];
  if (f)
    go("family", {
      k,
      f: { ...structuredClone(f), ids: f.ids.filter(by) },
      models: {},
    });
};
const famModel = (b, f) =>
  b.m && !b.m.whole ? { ...b.m, bg: f.bg, glow: f.glow, round: f.round } : b.m;
V.family = (m) => {
  const f = R.f,
    o = FAM[R.k],
    ch =
      JSON.stringify([f.bg, f.glow, f.round, f.ids]) !=
      JSON.stringify([o.bg, o.glow, o.round, o.ids]);
  m.innerHTML = `<button class="back" data-a="seg:fam">${I("back")}Families</button><div class="head"><div><h1>${esc(f.n)}</h1><p class="s">${pl(f.ids.length, "brand")} that should look related.${f.next ? " " + esc(f.next) + " is planned next." : ""}</p></div><button class="btn go" data-a="famSave" ${ch ? "" : "disabled"}>${f.ids.length ? "Start " + pl(f.ids.length, "draft") : "Save family"}</button></div>
<div class="bench"><div><div class="scene" style="min-height:0;background:var(--panel)"><div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(104px,1fr));gap:22px 14px;width:100%">${f.ids
    .filter(by)
    .map(
      (i) =>
        `<div class="home" style="color:var(--ink)">${badge(by(i), 92, { m: famModel({ ...by(i), m: R.models[i] || by(i).m }, f), key: "fe" })}${esc(by(i).name)}<button class="btn" data-a="famRemove:${i}">Remove</button></div>`,
    )
    .join(
      "",
    )}<button class="home" data-a="famAdd" style="color:var(--soft)"><span style="width:92px;height:92px;border-radius:24%;border:2px dashed var(--line);display:grid;place-items:center">${I("plus")}</span>Add</button></div></div><p class="s" style="margin-top:14px">Each member keeps its own symbol. Apps change only after you approve the drafts.</p></div><div class="ctl" style="padding:0">${bgCtl(f.bg, "fam")}${slider("glow", "Glow", f.glow, 0, 1, 0.05, "fam")}${slider("round", "Corners", f.round, 0, 0.5, 0.01, "fam")}</div></div>`;
  wire(m, "fam");
};
A.famAdd = () =>
  dlg("Add to " + esc(R.f.n), {
    body: `<div class="pick">${B.filter((b) => b.m && !R.f.ids.includes(b.id))
      .map((b) => row(b, ST[b.st][0], "famPut:" + b.id))
      .join("")}</div>`,
  });
A.famPut = async (id) => {
  const b = by(id),
    route = R;
  if (b.m.whole) route.models[id] = await wholeModel(b.m);
  if (R !== route || route.f.ids.includes(id)) return;
  route.f.ids.push(id);
  closeD();
  draw(1);
};
A.famRemove = (id) => {
  R.f.ids = R.f.ids.filter((i) => i !== id);
  draw(1);
};
function joinFamily(b, key) {
  for (const [k, f] of Object.entries(FAM))
    if (k !== key) f.ids = f.ids.filter((id) => id !== b.id);
  if (key && !FAM[key].ids.includes(b.id)) FAM[key].ids.push(b.id);
  b.fam = key;
}
A.famSave = async () => {
  const route = R,
    f = route.f;
  const edits = await Promise.all(
    f.ids.map(async (id) => {
      const b = by(id),
        m = route.models[id] || (b.m?.whole ? await wholeModel(b.m) : b.m);
      return [b, structuredClone(famModel({ ...b, m }, f))];
    }),
  );
  if (R !== route) return;
  keep();
  for (const id of FAM[R.k].ids)
    if (!f.ids.includes(id) && by(id)) by(id).fam = "";
  FAM[R.k] = structuredClone(f);
  for (const [b, m] of edits) {
    b.m = m;
    joinFamily(b, R.k);
    b.st = "draft";
  }
  S.seg = "all";
  S.q = "";
  S.st = edits.length ? "draft" : "";
  go("library");
  say(
    edits.length
      ? pl(edits.length, "draft") +
          " started. Apps still show the approved look."
      : "Family saved.",
    1,
  );
};

