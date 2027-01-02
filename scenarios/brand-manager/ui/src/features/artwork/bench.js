"use strict";
/* ---------- the bench ---------- */
const sw = (on, l, a) =>
  `<button class="tg" role="switch" aria-checked="${!!on}" aria-label="${l}" data-a="${a}"></button>`;
const swRow = (h, on, a, d = "") =>
  `<div class="set mini"><div class="g"><h3>${h}</h3>${d ? `<p>${d}</p>` : ""}</div>${sw(on, h, a)}</div>`;
const PADS = {
  default: "#e9e6de",
  dark: "#22262c",
  "tint-l": "#dfe6ea",
  "tint-d": "#22262c",
  "clear-l": "linear-gradient(150deg,#e98f6b,#7f8fd6)",
  "clear-d": "linear-gradient(150deg,#3b2a55,#173a55)",
  themed: "#d7ecf6",
  one: "#fff",
};
const lyr = () => cur.m?.layers?.find((l) => l.id == R.ly),
  only = (id) => ({ only: id, layer: "symbol", shape: false }),
  chip = (b, h) => `<span class="th" style="--k:${kol(b)}">${h}</span>`;
/* the list of layers, top one first, the way they lie */
function layerList(b, m) {
  const L = m.layers || [],
    eye = (l) =>
      `<button class="sq" data-a="leye:${esc(l.id)}" aria-label="${l.hide ? "Show" : "Hide"} ${esc(l.name)}" aria-pressed="${!l.hide}">${I(l.hide ? "eyeoff" : "eye")}</button>`;
  return `<div class="lyh"><h3>Layers <span class="s n">${(L.length || 1) + (m.bg && m.bg.kind != "none" ? 1 : 0)}</span></h3><div class="acts"><button class="btn" data-a="lsplitD">${I("cut")}Split</button><button class="btn" data-a="ladd">${I("plus")}Add</button></div></div>
 <div class="lyl" role="group" aria-label="Layers, top one first">${
   L.length
     ? [...L]
         .reverse()
         .map(
           (l) =>
             `<div class="lyr ${R.ly == l.id ? "on" : ""} ${l.hide ? "off" : ""}" data-id="${esc(l.id)}"><button class="sq gr" aria-label="Move ${esc(l.name)}. Drag, or use the up and down arrows">${I("grip")}</button><button class="nm" data-a="ly:${esc(l.id)}" aria-pressed="${R.ly == l.id}">${chip(b, icon(m, 30, { ...only(l.id), size: 0.94 }))}<span class="el">${esc(l.name)}</span>${l.lock ? `<span class="s">${I("lock")}</span>` : ""}</button>${eye(l)}</div>`,
         )
         .join("")
     : ""
 }
 <div class="lyr all ${lyr() ? "" : "on"}"><button class="nm" data-a="ly:all" aria-pressed="${!lyr()}">${chip(b, icon(m, 30, { ...symIo, size: 0.94 }))}<span class="el">${L.length ? "All of the symbol" : "Symbol, in one piece"}</span></button></div>
 <div class="lyr"><button class="nm" data-a="lay:bg">${chip(b, icon(m, 38, { layer: "bg", round: 0 }))}<span class="el">Background</span><span class="s">${I("next")}</span></button></div></div>`;
}
const LFIN = () =>
  `<label class="field ln1"><span>Finish</span><select data-sh="mat">${[["", "Same as the rest"], ...Scene.FINS].map(([v, l]) => `<option value="${v}" ${(cur.sh?.[R.ly]?.mat || "") == v ? "selected" : ""}>${l}</option>`).join("")}</select></label>`;
const layerCtl = (b, m, l) => {
  const i = m.layers.indexOf(l);
  return `<div class="lyc"><div class="lct"><h3 class="el">${esc(l.name)}</h3><button class="sq" data-a="lname" aria-label="Rename">${I("type")}</button><button class="sq" data-a="llock" aria-label="${l.lock ? "Unlock" : "Lock"}" aria-pressed="${!!l.lock}">${I(l.lock ? "lock" : "open")}</button><button class="sq" data-a="ldel" aria-label="Remove this layer">${I("x")}</button></div><div id="pal" style="min-height:48px;display:grid;gap:8px"></div>${slider("size", "Size", l.size ?? 1, 0.2, 2.5, 0.01, "l")}${slider("rot", "Turn", l.rot || 0, -180, 180, 1, "l")}${slider("op", "Strength", l.op ?? 1, 0, 1, 0.05, "l")}${slider("glow", "Glow", l.glow ?? m.glow ?? 0, 0, 1, 0.05, "l")}
 <div class="g4"><button class="btn" data-a="lup" ${i == m.layers.length - 1 ? "disabled" : ""}>${I("up")}Up</button><button class="btn" data-a="ldn" ${i ? "" : "disabled"}>${I("up").replace('class="i"', 'class="i dn"')}Down</button><button class="btn" data-a="lflip">${I("flip")}Flip</button><button class="btn" data-a="lcen">${I("ruler")}Centre</button></div>
 ${Scene.ok ? `<div class="g2">${slider("lift", "Height", cur.sh?.[l.id]?.lift || 0, -1, 3, 0.1, "sh")}${LFIN()}</div><p class="s sm">Height and finish only change how it is shown.</p>` : ""}
 ${swRow("Show it at tiny sizes", l.tiny !== false, "ltiny", "32 pixels and under.")}${l.p ? swRow("Fill in behind the layers above", l.fill, "lfill", "Closes the holes they leave.") : ""}
 <div class="g2"><button class="btn" data-a="ldup">Duplicate</button><button class="btn" data-a="ljoin" ${i ? "" : "disabled"}>Join with below</button><button class="btn" data-a="lsplit">${l.of ? "Separate again" : "Split into pieces"}</button><button class="btn" data-a="lreset">Put back as it was</button></div></div>`;
};
const finCtl = () =>
  `${
    Scene.ok
      ? `<div class="fins" role="group" aria-label="Finish">${Scene.FINS.map(([k, l, d]) => `<button data-a="fin:${k}" aria-pressed="${SV.fin == k}"><i class="f-${k}" style="--k:${kol(cur)}"></i><span><strong>${l}</strong><small class="s">${d}</small></span></button>`).join("")}</div>
 <div class="field"><span>Lamp<button class="btn" data-a="lampF" aria-pressed="${!SV.light}">Follow me</button></span><div class="lamp" id="lamp" tabindex="0" role="slider" aria-label="Where the lamp is" aria-valuetext="Drag, or use the arrow keys"><i></i></div></div>${slider("shine", "Shine", SV.shine, 0, 2, 0.05, "sv")}${slider("depth", "Depth", SV.depth, 0, 2, 0.05, "sv")}<p class="s">A finish is for showing a logo off. App icons, tabs and print always get the flat one. The pictures under “Showing it off” in the files use it.</p><div class="g2"><button class="btn" data-a="shot">${I("down")}Save a picture</button><button class="btn" data-a="clip">${I("film")}Save a short clip</button></div>`
      : '<p class="s">This device cannot show the lit finishes, so everything is drawn flat.</p>'
  }`;
const LNP = [
  ["size", "Size and margins"],
  ["corner", "Corners"],
  ["edge", "Edges"],
  ["centre", "Centre"],
  ["safe", "Android’s safe area"],
];
function adjust(b, p) {
  const m = b.m;
  if (!m) {
    p.innerHTML = `<div class="empty">${icon(b.house, 96)}<h2>This is a house mark</h2><p class="s">It is drawn from the name, so there is nothing to take apart. Draw or bring a logo to use the bench.</p><div class="acts"><button class="btn go" data-a="more6">Draw a logo</button><button class="btn" data-a="door2:file">Bring a logo</button></div></div>`;
    return;
  }
  if (m.whole) {
    p.innerHTML = `<div class="empty" style="justify-items:center;text-align:center">${bic(b, 150)}<h2>Take it apart</h2><p class="s">Right now this is one flat picture. Split it, and you can resize the symbol, change the background and make every phone version.</p><button class="btn go" data-a="splitIt">Split symbol and background</button></div>`;
    return;
  }
  const l = lyr();
  if (!l) R.ly = null;
  const L = R.lay || "symbol",
    orig = m.src,
    vw = R.vw == "orig" && !orig ? "whole" : R.vw || "whole",
    f = FAM[b.fam]?.bg;
  const ctl = {
    symbol: () =>
      layerList(b, m) +
      (l
        ? layerCtl(b, m, l)
        : `<div id="pal" style="min-height:48px;display:grid;gap:8px"></div>${slider("size", "Size", m.size, 0.2, 1, 0.01)}${slider("glow", "Glow", m.glow || 0, 0, 1, 0.05)}${slider("rot", "Turn", m.rot || 0, -45, 45, 1)}<div class="acts"><button class="btn" style="flex:1" data-a="cen:eye">Centre by eye</button><button class="btn" style="flex:1" data-a="cen:box">Exact centre</button></div><button class="btn ${R.pc ? "go" : ""}" data-a="pieces" aria-pressed="${!!R.pc}">${R.pc ? "Done" : "Remove a piece"}</button>${m.drop?.length ? `<button class="btn" data-a="undrop">Bring back ${pl(m.drop.length, "piece")}</button>` : ""}${orig ? slider("tol", "Edges of the cut-out", m.tol ?? 1, 0.2, 2, 0.1) : ""}`),
    bg: () =>
      `${bgCtl(m.bg, "m")}<div class="field"><span>Quick picks</span><div class="feel">${orig ? '<button data-a="bgorig">As in the original</button>' : ""}${f ? `<button data-a="bgset:${f.a}|${f.b}|${f.kind}|${f.ang}">${esc(FAM[b.fam].n)}</button>` : ""}${b.cols
        .slice(0, 4)
        .map(
          (c) =>
            `<button data-a="bgset:${c.h}|${c.h}|solid|180" style="display:flex;gap:8px;align-items:center;--c:${c.h}"><i class="dot" style="width:16px;height:16px;box-shadow:0 0 0 1px var(--line)"></i>${esc(c.n)}</button>`,
        )
        .join("")}</div></div>`,
    shape: () =>
      `<div class="lays shp">${[
        [0, "Square"],
        [0.12, "Soft"],
        [0.2237, "Phone"],
        [0.5, "Circle"],
      ]
        .map(
          ([r, l]) =>
            `<button data-a="rnd:${r}" aria-pressed="${Math.abs(m.round - r) < 0.01}">${icon({ ...m, round: r }, 28)}${l}</button>`,
        )
        .join(
          "",
        )}</div>${slider("round", "Corners", m.round, 0, 0.5, 0.01)}<p class="s">This shape is for browser tabs and Windows. iPhone, Android and Mac cut their own.</p><div class="field"><span>Measurements${sw(SV.ln, "Measurements", "ln")}</span><div class="feel">${LNP.map(([k, t]) => `<button data-a="${k == "safe" ? "safeA" : "lnp:" + k}" aria-pressed="${!!SV.lnp[k]}">${t}</button>`).join("")}</div></div><p class="s">With measurements on, drag the square on the logo to resize it, and the dot to round the corners.${SV.lnp.safe ? " Android may cut anything outside the circle." : ""}</p>`,
    small: () =>
      `<p class="s">Thin lines fade at tab size, and small pieces turn to dust. This changes only 32 pixels and under.</p><div style="display:flex;gap:12px">${["Before", "Now"].map((l) => `<div style="display:grid;gap:6px;justify-items:center;flex:1" class="sm s"><canvas class="px" data-px="${l}" width="16" height="16"></canvas>${l}, 16 pixels</div>`).join("")}</div>${slider("small", "Thicker lines", m.small || 0, 0, 1, 0.05)}${swRow("Leave out the smallest pieces", m.simple, "simple")}${
        m.layers?.length
          ? `<div class="field"><span>Which layers to keep</span><div class="feel">${[
              ...m.layers,
            ]
              .reverse()
              .map(
                (l) =>
                  `<button data-a="ltinyOf:${esc(l.id)}" aria-pressed="${l.tiny !== false}">${esc(l.name)}</button>`,
              )
              .join("")}</div></div>`
          : ""
      }`,
    finish: finCtl,
  };
  p.innerHTML = `<div id="unsure"></div><div class="bench"><div class="stw"><div class="stage" tabindex="0" role="group" aria-label="Logo. Drag, or use the arrow keys, to move ${l ? esc(l.name) : "the symbol"}." style="${R.pc ? "cursor:crosshair" : "cursor:grab"}">${stageIn(b, vw == "orig" ? `<img src="${esc(Engine.url(orig))}" alt="The original picture" style="width:100%;border-radius:22%;display:block">` : Scene.ok ? '<canvas data-l="all" class="l2" width="640" height="640"></canvas>' : ["bg", ...(m.layers?.length ? m.layers.filter((l) => !l.hide).map((l) => l.id) : ["symbol"])].map((k, i, a) => `<canvas data-l="${esc(k)}" width="640" height="640" style="--i:${i - (a.length - 1) / 2}"></canvas>`).join(""))}<div class="hds" hidden><button class="hz" aria-label="Resize. Drag, or use the arrow keys"></button><button class="hr" aria-label="Round the corners. Drag, or use the arrow keys"></button></div><div class="tl"><button class="sq" data-a="bundo" aria-label="Undo" ${b.u?.length ? "" : "disabled"}>${I("undo")}</button><button class="sq" data-a="bredo" aria-label="Redo" ${b.rd?.length ? "" : "disabled"}>${I("redo")}</button><button class="sq" data-a="ln" aria-label="Measurements" aria-pressed="${SV.ln}">${I("ruler")}</button></div><label class="far"><span>How far</span><input type="range" min=".15" max="1.6" step=".01" value="${R.far ?? 1}" aria-label="How far apart"></label></div><div class="vw">${seg("vw", [["whole", "Together"], ["apart", "Apart"], ...(orig ? [["orig", "Original"]] : [])], vw, "View")}${finSeg()}</div></div>
 <div class="pan"><div class="lays five" role="group" aria-label="Part">${[
   ["symbol", "Layers", I("layers")],
   ["bg", "Background", icon(m, 28, { layer: "bg" })],
   ["shape", "Shape", I("shape")],
   ["small", "Small", `<span class="sm">${icon(m, 16)}</span>`],
   ["finish", "Finish", I("lamp")],
 ]
   .map(
     ([k, l, i]) =>
       `<button data-a="lay:${k}" aria-pressed="${L == k}">${i}${l}</button>`,
   )
   .join("")}</div><div class="ctl">${ctl[L]()}</div></div>
 <div class="rest"><div class="two"><div><div class="sec"><h2>Every size</h2><button class="btn" data-a="targetSheet">Target sizes</button></div><div style="display:grid;gap:10px">${["#ffffff", "#17191b"].map((c) => `<div class="strip" style="--b:${c};box-shadow:inset 0 0 0 1px var(--line);gap:clamp(9px,2.4vw,24px)">${[...(innerWidth > 420 ? [128] : [76]), 64, 48, 32, 24, 16].map((z) => `<span class="zz">${icon(m, z)}<small>${z}</small></span>`).join("")}</div>`).join("")}</div></div><div><h2 style="margin-bottom:12px">What people will see</h2><ul class="meas" id="ms" style="min-height:190px"></ul></div></div>
 <div><h2 style="margin-bottom:12px">Every look a phone can ask for</h2><div class="looks">${Engine.LOOKS.map(([k, l]) => `<div><span class="pad" style="--b:${PADS[k]}${k == "one" ? ";box-shadow:inset 0 0 0 1px var(--line)" : ""}">${icon(m, 72, k == "one" ? plain : { look: k, tint: b.cols.find((c) => Engine.lum(c.h) < 0.7 && Engine.lum(c.h) > 0.05)?.h })}</span>${l}</div>`).join("")}</div></div></div></div>`;
  if (l?.lock)
    $$(".lyc button:not([data-a=llock]),.lyc input,.lyc select", p).forEach(
      (e) => (e.disabled = true),
    );
  stage();
  wire(p, "m");
  wire(p, "l");
  wire(p, "sh");
  wire(p, "sv");
  measure();
  const el = $(".stage", p);
  if (vw == "orig") {
    HERO?.stop();
    el.classList.add("org");
  } else {
    mount(el, b, {
      key: "k",
      m: () => dress(b),
      g: () => gaugeSel(b),
      sel: () => (L == "symbol" ? R.ly : null),
      pick: "ly",
      top: 34,
      bot: 70,
      dy: 8,
      on: handles,
    });
    drag(b);
  }
  const far = $(".far input", p);
  far.oninput = () => {
    R.far = +far.value;
    HERO?.wake();
  };
  grips(p);
  lampPad(p);
  $$("[data-sh]", p).forEach(
    (e) =>
      (e.onchange = () => {
        (b.sh ??= {})[R.ly] = {
          ...b.sh[R.ly],
          [e.dataset.sh]: e.value || undefined,
        };
        HERO?.load();
      }),
  );
  analyzeBench(b, l, $("#unsure", p));
}

async function analyzeBench(b, l, notice) {
  const m = b.m;
  const { src, tol, edge } = m;
  const current = () =>
    notice.isConnected &&
    cur === b &&
    b.m === m &&
    m.src === src &&
    m.tol === tol &&
    m.edge === edge &&
    (!l || lyr() === l);
  const palette = $("#pal");
  if (palette)
    palette.innerHTML = '<span class="s" role="status">Reading colours…</span>';
  try {
    if (m.layers === undefined) {
      await findLayers(b, false, current);
      if (!current()) return;
      if (m.layers) return draw(1);
    }
    const s = await Engine.getSplit(m);
    if (!current()) return;
    if (m.src && (s.share < 0.25 || s.fitErr > 0.01 || s.ink < 0.001))
      notice.innerHTML = `<div class="note w">${ck("w")}<span class="g"><strong>This one is hard to split.</strong> Compare the edges and background with the original. Adjust them here or ask for a simpler drawing.</span><button class="btn" data-a="more6">Redraw it</button></div>`;
    const e = $("#pal");
    if (!e) return;
    const pal = l
        ? (await Engine.layerCv(m, l.recol ? { ...l, recol: null } : l)).pal
        : s.pal,
      rc = (l || m).recol;
    if (!current() || $("#pal") !== e) return;
    e.innerHTML = pal
      .map((h, i) => {
        const v = rc?.[h] || h;
        return inkRow(
          (l ? "lc:" : "rc:") + h,
          l ? "l" : "m",
          v,
          pal.length > 1 ? "Colour " + (i + 1) : "Colour",
          v != h
            ? `<button class="btn" data-a="${l ? "lcx" : "rcx"}:${h}">Reset</button>`
            : "",
        );
      })
      .join("");
    wire(e, "m");
    wire(e, "l");
  } catch (error) {
    if (!current()) return;
    if (palette?.isConnected) palette.replaceChildren();
    notice.innerHTML = `<div class="note w" role="alert"><span class="g">Could not finish checking the layers and colours. ${esc(error.message)}</span><button class="btn" data-a="retryBench">Retry</button></div>`;
  }
}
A.retryBench = () => draw(1);
function stage() {
  const put = (c, k, m, o) => {
    reg.set(k, { m, o });
    c.dataset.r = k;
    c.dataset.p = 1;
    paint1(c);
  };
  $$(".stage canvas[data-l]").forEach((c) => {
    const k = c.dataset.l;
    put(c, "s" + k, cur.m, {
      dpr: 2,
      ...(k == "all"
        ? {}
        : k == "bg" || k == "symbol"
          ? { layer: k }
          : { layer: "symbol", only: k }),
    });
  });
  $$("canvas.px").forEach((c) =>
    put(
      c,
      "p" + c.dataset.px,
      c.dataset.px == "Before"
        ? {
            ...cur.m,
            small: 0,
            simple: false,
            layers: cur.m.layers?.map((l) => ({ ...l, tiny: true })),
          }
        : cur.m,
      { dpr: 1 },
    ),
  );
}
