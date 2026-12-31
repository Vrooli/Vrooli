"use strict";
/* ---------- one brand: page, overview, guide, places, approval ---------- */
const chg = (b) =>
  b.pub &&
  JSON.stringify(serializableModel(b.m || b.house)) !==
    JSON.stringify(serializableModel(b.pub));
const symIo = { layer: "symbol", shape: false };
const clampv = (v, a, b) => Math.max(a, Math.min(b, v));
const brandDate = () => new Date().toISOString().slice(0, 10);
function nextOf(b) {
  const a = APP[b.apps[0]];
  if (b.st == "none")
    return {
      t:
        a?.k == "tpl"
          ? `This app shows the same starter icon as ${D.apps.filter((x) => x.k == "tpl").length - 1} others.`
          : a?.k == "broken"
            ? "The app links to an icon file that is not there."
            : "This app has no icon of its own.",
      b: [
        ["Draw a logo", "more6"],
        ["Use a house mark", "house"],
      ],
    };
  if (b.st == "found")
    return {
      t: "This look was found in the app. Take it in to keep versions of it and use it anywhere.",
      b: [["Take it in", "adopt"]],
    };
  if (b.st == "draft")
    return {
      t: b.reviewNote
        ? esc(b.reviewNote)
        : b.ver
          ? `You are changing version ${b.ver}. ${b.apps.length ? "The app keeps its current files until you apply this draft." : "The approved one is safe."}`
          : "This draft has not been approved.",
      b: [["Approve", "approve"]],
    };
  if (b.st == "review")
    return {
      t: "Ready for review.",
      b: [
        ["Approve", "approve"],
        ["Ask for changes", "changes"],
      ],
    };
  if (b.st == "approved")
    return {
      t: "Approved and ready to use.",
      b: [
        ["Use in an app", "useIn"],
        ["Get files", "files"],
      ],
    };
  if (b.st == "name")
    return {
      t: "This brand has a name but no artwork yet.",
      b: [["Give it a logo anyway", "more6"]],
    };
  if (behind(b))
    return {
      t: b.inApp
        ? `The app has version ${b.inApp}. The brand is at version ${b.ver}.`
        : `Version ${b.ver} is ready to put in the app.`,
      b: [
        ["Update app", "updApp"],
        ["Get files", "files"],
      ],
    };
  const unchecked = appsOf(b).find(app=>app.answers?.ver?.k);
  return {
    t: unchecked ? esc(unchecked.n+" · "+ans(unchecked,"ver").t) : "The app shows this version.",
    b: [
      ["Get files", "files"],
      ["Use elsewhere", "useIn"],
    ],
  };
}
V.brand = (m) => {
  const b = cur,
    k = kol(b),
    n = nextOf(b),
    bad = badPlaces(b);
  R.tab ??= "overview";
  const show = R.tab == "overview" && look(b) && (R.scn || "show") == "show",
    Z = innerWidth > 700;
  m.innerHTML = `<div class="bkr"><button class="back" data-a="go:library">${I("back")}Library</button><span class="stp"><button class="sq" data-a="step:-1" aria-label="Previous brand">${I("back")}</button><button class="sq" data-a="step:1" aria-label="Next brand">${I("next")}</button></span></div>
<div class="band ${R.tab == "overview" ? "" : "mini"} ${show ? "noi" : ""}" style="--k:${k};--f:${onK(k)}">${show ? "" : badge(b, R.tab == "overview" ? (Z ? 104 : 76) : 56, { alt: b.name + " icon", key: "band" })}<div class="g"><h1 style="--l:${Math.max(...b.name.split(" ").map((w) => w.length))};--n:${b.name.length}">${esc(b.name)}</h1><p>${esc(b.line || (b.mine ? "Add one line in the guide." : ""))}</p><div class="meta"><span class="chip" id="stc">${ST[b.st][0]}</span>${b.ver ? `<button class="chip" data-a="history">Version ${b.ver}</button>` : ""}${b.fam ? `<button class="chip" data-a="fam:${b.fam}">${esc(FAM[b.fam]?.n || b.fam)}</button>` : ""}</div></div><div class="btns">${(R.tab == "overview" ? n.b : n.b.slice(0, 1)).map(([l, a], i) => `<button class="btn ${i ? "" : "go"}" data-a="${a}">${l}</button>`).join("")}<button class="btn sq" data-a="more" aria-label="More">${I("more")}</button></div></div>
<div class="tabs" role="tablist">${[
    ["overview", "Overview"],
    ["logo", "Logo"],
    ["guide", "Guide"],
    ["places", "Places"],
  ]
    .map(
      ([t, l]) =>
        `<button role="tab" aria-selected="${R.tab == t}" data-a="tab:${t}">${l}${t == "places" && bad ? `<span class="pip" style="background:var(--badbg);color:var(--bad)">${bad}</span>` : ""}</button>`,
    )
    .join("")}</div><div id="p"></div>`;
  ({ overview: ovw, logo: logoTab, guide, places })[R.tab](b, $("#p"), n);
  if (b.m?.whole && !b.k0)
    Engine.getSplit(b.m)
      .then((s) => {
        b.k0 = s.bg ? Engine.mix(s.bg.a, s.bg.b, 0.55) : "#e9e6de";
        b.pal = s.pal;
        const e = $(".band");
        if (e && cur == b) {
          e.style.setProperty("--k", b.k0);
          e.style.setProperty("--f", onK(b.k0));
        }
      })
      .catch(() => {});
};
A.more = () => {
  const b = cur,
    L = [
      ["files", "down", "Get files"],
      ["history", "undo", "Versions"],
    ];
  if (b.st == "draft") L.push(["toReview", "eye", "Mark ready for review"]);
  L.push(
    ["shareG", "world", "Share the guide"],
    ["useIn", "swap", b.apps.length ? "Use elsewhere" : "Use in an app"],
    ["copyB", "copy", "Make a separate copy"],
  );
  if (b.apps.length && (b.ver || b.st === "draft"))
    L.push(["takeOut", "open", "Take it out of the app"]);
  if (!b.apps.length) L.push(["bin", "x", "Move to the bin"]);
  dlg(esc(b.name), {
    body: `<div>${L.map(([a, i, l]) => `<button class="row" data-a="${a}"><span class="sq" style="background:var(--panel)">${I(i)}</span><span class="g el">${l}</span></button>`).join("")}</div>`,
  });
};

/* ---------- overview ---------- */
const appIcon = (a, tab = false) => {
  const src = tab ? a?.tabIcon : a?.icon;
  return src ? { src, whole: 1, bare: tab } : null;
};
const tabIcon = (b, night, z = 16) =>
  night &&
  b.m &&
  !b.m.whole &&
  b.m.bg?.kind != "none" &&
  Engine.lum(kol(b)) < 0.03
    ? icon(b.m, z, { ...symIo, size: 1 })
    : bic(b, z);
const linkCard = (b) => {
  const k = kol(b),
    f = wk(b);
  return `<div class="share" style="--k:${k};--f:${f}"><div class="p">${word(b, 28, { c: f, io: b.house && !b.m ? {} : symIo })}</div><div class="x"><strong>${esc(b.name)}</strong><small>${esc((b.line || "").slice(0, 80))}</small></div></div>`;
};
const ghost = (r) =>
  `<span style="width:16px;height:16px;border-radius:${r}px;background:currentColor;opacity:.35;flex:none"></span>`;
const symb = (b) => (b.m ? symIo : {});
const showScene = (b) =>
  `<div class="scene show"><div class="stage3">${stageIn(b)}</div></div><div class="shb">${finSeg()}<div class="acts"><button class="btn" data-a="apt" aria-pressed="${R.vw == "apart"}">${I("apart")}<span>${R.vw == "apart" ? "Put together" : "Take apart"}</span></button><button class="btn" data-a="ln" aria-pressed="${SV.ln}">${I("ruler")}Measure</button><button class="btn" data-a="shot" aria-label="Save a picture">${I("down")}Picture</button></div></div>`;
A.apt = () => {
  R.vw = R.vw == "apart" ? "whole" : "apart";
  const e = $("[data-a=apt]");
  if (e) {
    e.setAttribute("aria-pressed", R.vw == "apart");
    $("span", e).textContent = R.vw == "apart" ? "Put together" : "Take apart";
  }
  HERO?.wake();
};
/* step through the library in the order it is showing */
A.step = (d) => {
  const L = vis().filter((b) => look(b)),
    i = L.indexOf(cur);
  if (!L.length) return;
  const n = L[(i + +d + L.length) % L.length];
  go("brand", { id: n.id, tab: R.tab, scn: R.scn, vw: R.vw, night: R.night });
};
function scene(b, s) {
  if (s == "show") return showScene(b);
  const nm = esc(b.name.length > 13 ? b.name.split(" ")[0] : b.name),
    k = kol(b),
    f = wk(b),
    nt = R.night,
    i4 = "<i></i>".repeat(4);
  if (s == "browser") {
    const T = (n) =>
      `<div class="brw" style="--t:${n ? "#202124" : "#dee1e6"};--pg:${n ? "#35363a" : "#fff"};--tx:${n ? "#e8eaed" : "#202124"}"><div class="tb"><div class="on">${tabIcon(b, n)}<span class="el">${esc(b.name)}</span></div><div>${ghost(5)}Mail</div><div>${ghost(9)}News</div></div><div class="pg" style="font:${b.wd.w} 20px/1 ${b.wd.font}">${bic(b, 40)}<span class="el">${esc(b.name)}</span></div></div>`;
    return `<div class="scene" style="background:${nt ? "linear-gradient(160deg,#1b2130,#2b2430)" : "linear-gradient(160deg,#cdd6e4,#e9e1d8)"}"><div style="display:grid;gap:24px;width:100%;justify-items:center">${T(0)}${T(1)}</div></div>`;
  }
  if (s == "desktop")
    return `<div class="scene" style="background:${nt ? "linear-gradient(150deg,#1d2747,#432c4a 70%,#5a3b34)" : "linear-gradient(150deg,#7f9ad0,#d8a5b0 70%,#f1cfa5)"}"><div style="display:grid;gap:64px;justify-items:center;width:100%"><div class="dock"><i></i><i></i>${bic(b, 68, { look: nt ? "dark" : undefined })}<i></i></div><div class="bar"><i></i>${bic(b, 28)}<i></i><i></i></div></div></div>`;
  if (s == "shop")
    return `<div class="scene" style="background:#e8e9ee"><div style="display:grid;gap:22px;justify-items:center;width:100%"><div class="shop" style="--k:${k}"><div class="h">${bic(b, 78)}<span style="flex:1"><strong style="font-size:19px">${esc(b.name)}</strong><br><span style="color:#5c6064">${esc((b.line || "").slice(0, 54))}</span></span><span class="get">GET</span></div><div class="sh">${[0, 1, 2].map(() => `<div>${bic(b, 40, symb(b))}</div>`).join("")}</div></div>${linkCard(b)}</div></div>`;
  if (s == "print")
    return `<div class="scene" style="background:linear-gradient(160deg,#d9d3c6,#efeae0)"><div class="paper"><div class="sign" style="--k:${k};--f:${f}">${word(b, clampv(innerWidth / 18, 17, 36), { c: f, io: symb(b) })}</div><div class="bc" style="background:#fff">${word(b, innerWidth > 700 ? 19 : innerWidth > 375 ? 14 : 11)}<span style="color:#5c6064">Sam Example<br><span class="el" style="font-weight:400;display:block">sam@${esc(b.name.toLowerCase().replace(/[^a-z]/g, ""))}.example</span></span></div><div class="bc" style="background:${k};color:${f};justify-content:center;align-items:center">${bic(b, 70, symb(b))}</div></div></div>`;
  return `<div class="scene" style="background:${nt ? "#22262c" : "#e9e6de"}"><div class="ph" style="--wp:${nt ? "linear-gradient(170deg,#232c49,#3d2747 60%,#151a2c)" : "linear-gradient(170deg,#f3c9ad,#c9cfe9 60%,#a9c4dd)"};--ap:${nt ? "#ffffff1f" : "#ffffff80"};--phc:${nt ? "#fff" : "#17191b"}">${i4 + i4}<div class="me">${bic(b, 88, { look: nt ? "dark" : undefined })}${nm}</div>${i4 + i4}<div class="dk">${i4}</div></div></div>`;
}
A.scn = (k) => {
  R.scn = k;
  draw(1);
};
A.night = () => {
  R.night = !R.night;
  draw(1);
};
function ovw(b, p, n) {
  if (!look(b)) {
    p.innerHTML = emptyLogo(b);
    return;
  }
  const s = R.scn || "show";
  p.innerHTML = `<div class="ovw"><div class="note">${ck(["none", "name"].includes(b.st) || behind(b) ? "w" : ["live", "approved"].includes(b.st) ? "" : "q")}<span class="g">${n.t}</span></div><div class="two"><div><div style="display:flex;gap:8px;margin-bottom:12px;justify-content:space-between">${seg(
    "scn",
    [
      ["show", "On display"],
      ["phone", "Phone"],
      ["browser", "Browser"],
      ["desktop", "Desktop"],
      ["shop", "Shop"],
      ["print", "Print"],
    ],
    s,
    "See it on",
  )}${s == "shop" || s == "print" || s == "show" ? "" : `<button class="sq" data-a="night" aria-label="Night" aria-pressed="${!!R.night}" style="${R.night ? "background:var(--panel2)" : ""}">${I("sun")}</button>`}</div>${scene(b, s)}</div>
 <div class="side"><div class="box"><h3>Colours</h3>${b.cols.length ? `<div class="sw">${b.cols.map((c) => `<i style="--k:${c.h}" title="${esc(c.n)}"></i>`).join("")}</div>` : '<p class="s">None chosen yet.</p>'}<button class="btn" data-a="tab:guide">Open the guide</button></div>
 <div class="box"><h3>Voice</h3><p class="s">${esc(b.voice.say || "Not written yet.")}</p></div>
 <div class="box"><h3>Name</h3>${b.nm ? `<div class="li" style="padding:0">${ck(b.nm.ok ? "" : "w")}<span>${esc(b.nm.t)}<br><span class="s sm">Checked ${esc(b.nm.d)}</span></span></div>` : '<p class="s">Not checked for clashes yet.</p>'}<button class="btn" data-a="nameChk2">${b.nm ? "Check again" : "Check the name"}</button></div></div></div></div>`;
  if (s == "show")
    mount($(".stage3", p), b, { free: 1, draw: 1, top: 30, bot: 30 });
}
A.nameChk2 = () => {
  return A.nameChk(cur);
};
const emptyLogo = (b) =>
  `<div class="empty"><h2>No logo yet</h2><p class="s">Draw a first round from what ${esc(b.name)} does, bring one you have, or use a house mark until it earns a real one.</p><div class="acts"><button class="btn go" data-a="more6">Draw a first round</button><button class="btn" data-a="door2:file">Bring a logo</button><button class="btn" data-a="house">Use a house mark</button></div></div>`;
A.door2 = () => {
  const input = document.createElement("input"),
    b = cur;
  input.type = "file";
  input.accept = "image/png,image/jpeg,image/webp,image/svg+xml";
  input.onchange = () =>
    runAction(async () => {
      const file = input.files[0];
      if (!file) return;
      return rd(file, async (src) => {
        const draft = await logoDraft(src, file.name);
        const model = draft.m;
        if (cur !== b) return;
        if (!b.cols.length) b.cols = draft.cols;
        keep();
        for (const item of b.att) if (item.s === "P") item.s = "S";
        const k = "file" + Date.now();
        b.att.push({ i: k, k, src, c: file.name, s: "P", t: brandDate() });
        b.m = model;
        b.house = null;
        b.st = "draft";
        b.k0 = null;
        go("brand", { id: b.id, tab: "logo", mode: "adjust" });
      });
    });
  input.click();
};
const houseCols = (b) =>
  K([HUE[b.house.h], "House colour", "Main"], ["#ffffff", "White", "On main"]);
A.house = () => {
  keep();
  const b = cur;
  b.m = null;
  b.house = { ...mkHouse(b), v: HS.v };
  b.st = "draft";
  b.cols = houseCols(b);
  R.tab = "overview";
  draw();
  say("House mark ready as a draft.", 1);
};
// A managed version cannot depend on a mutable icon in another app.
async function keepSource(b) {
  const src = b.m?.src;
  if (!src || !/^\/?api\/v1\/catalog\//.test(src)) return;
  const response = await fetch(Engine.url(src));
  if (!response.ok) throw Error("The app icon could not be read.");
  const blob = await response.blob();
  const data = await new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result);
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(blob);
  });
  b.m = { ...b.m, src: data };
  for (const item of b.att) if (item.src === src) item.src = data;
}
A.adopt = async () => {
  keep();
  const b = cur;
  await keepSource(b);
  const s = await Engine.getSplit(b.m),
    src = b.m.src;
  b.m = await wholeModel(b.m);
  b.st = "draft";
  b.cols = K(
    [s.bg?.a || "#ffffff", "Background", "Background"],
    ...s.pal.map((h, i) => [
      h,
      i ? "Second colour" : "Symbol",
      i ? "Accent" : "Main",
    ]),
  );
  b.att = [{ i: "o", k: "o", src, c: "Found in the app", s: "P" }];
  if (SV.second) {
    draw();
    return A.approve();
  }
  await approveBrand(b, "Taken in from the app");
  draw();
  say("Taken in as version 1. The app was not touched.");
};

