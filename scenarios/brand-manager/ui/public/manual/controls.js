"use strict";
/* ---------- controls shared by the bench and families ---------- */
const pct = (v) => Math.round(v * 100) + "%",
  deg = (v) => v + "°";
const fmt = {
  rot: deg,
  lift: (v) =>
    v > 0 ? "+" + Math.round(v * 10) / 10 : Math.round(v * 10) / 10,
  "bg.ang": deg,
  tol: (v) => (v < 0.8 ? "Keep more" : v > 1.3 ? "Trim more" : "Even"),
  round: (v) =>
    v == 0 ? "Square" : v >= 0.5 ? "Circle" : Math.round(v * 200) + "%",
  small: (v) => (v ? "+" + pct(v) : "Off"),
};
const slider = (k, l, v, a, b, s, sc = "m") =>
  `<label class="sl"><span>${l}</span><output>${(fmt[k] || pct)(v)}</output><input type="range" data-k="${k}" data-sc="${sc}" min="${a}" max="${b}" step="${s}" value="${v}" aria-label="${l}"></label>`;
const inkRow = (k, sc, v, l, x = "") =>
  `<div class="col"><input type="color" data-k="${k}" data-sc="${sc}" value="${v}" aria-label="${l}"><span class="g"><strong>${l}</strong><br><code class="s">${v}</code></span>${x}</div>`;
const bgCtl = (g, sc) =>
  `<div style="display:grid;gap:14px">${seg(
    "bk",
    [
      ["linear", "Fade"],
      ["radial", "Glow"],
      ["solid", "Plain"],
      ["none", "None"],
    ],
    g?.kind || "none",
    "Background",
  )}${!g || g.kind == "none" ? '<p class="s">Just the symbol. Phones and shops will not accept this, so pick a colour before using it in an app.</p>' : g.kind == "solid" ? inkRow("bg.a", sc, g.a, "Colour") : inkRow("bg.a", sc, g.a, g.kind == "radial" ? "Middle" : "Start", `<button class="sq" data-a="bswap" aria-label="Swap colours">${I("swap")}</button>`) + inkRow("bg.b", sc, g.b, g.kind == "radial" ? "Edge" : "End") + (g.kind == "linear" ? slider("bg.ang", "Direction", g.ang, 0, 360, 5, sc) : "")}</div>`;
const scOf = () => (R.p == "family" ? "fam" : "m"),
  tgt = (sc) =>
    sc == "fam"
      ? R.f
      : sc == "l"
        ? lyr()
        : sc == "sv"
          ? SV
          : sc == "sh"
            ? ((cur.sh ??= {})[R.ly] ??= {})
            : cur.m;
function wire(root, sc) {
  $$("[data-k]", root).forEach((e) => {
    if (e.dataset.sc != sc) return;
    if (sc == "l" && lyr()?.lock) {
      e.disabled = true;
      return;
    }
    let on = 0;
    e.oninput = () => {
      if (!on) {
        on = 1;
        if (sc == "m" || sc == "l") push("m");
      }
      const k = e.dataset.k,
        v = e.type == "range" ? +e.value : e.value,
        o = tgt(sc);
      if (k.startsWith("bg.")) {
        o.bg[k.slice(3)] = v;
        if (o.bg.kind == "solid") o.bg.b = o.bg.a;
      } else if (k.startsWith("rc:") || k.startsWith("lc:"))
        o.recol = { ...o.recol, [k.slice(3)]: v };
      else o[k] = v;
      if (sc == "fam")
        reg.forEach((r) => {
          if (r.m.bg === o.bg)
            Object.assign(r.m, { glow: o.glow, round: o.round });
        });
      const w = e.closest(".sl,.col"),
        q = $("output", w),
        c = $("code", w);
      if (q) q.textContent = (fmt[k] || pct)(v);
      if (c) c.textContent = v;
      // A change in threshold recomputes the mask. Wait for the slider to
      // settle instead of queuing a megapixel analysis for every pointer step.
      if (k !== "tol")
        sc == "sv" || sc == "sh" ? (HERO?.load(1), Lit.relight()) : live();
    };
    e.onchange = () => {
      on = 0;
      if (sc == "fam") return draw(1);
      if (e.type == "color" || e.dataset.k == "tol") draw(1);
      else {
        HERO?.load();
        measure();
      }
    };
  });
}
/* repaint what is on screen now, the rest when it scrolls in */
let raf = 0;
const live = () => {
  cancelAnimationFrame(raf);
  raf = requestAnimationFrame(() => {
    HERO?.load(1);
    $$("canvas[data-r]").forEach((c) => {
      const r = c.getBoundingClientRect();
      if (r.bottom > -100 && r.top < innerHeight + 300) paint1(c);
      else io.observe(c);
    });
  });
};
function push(sc) {
  if (sc == "fam") return;
  const b = cur;
  (b.u ??= []).push(JSON.stringify(b.m));
  if (b.u.length > 60) b.u.shift();
  b.rd = [];
  mark(b);
  $$("[data-a=bundo]").forEach((e) => (e.disabled = false));
}
const step = (f, t) => {
  const b = cur;
  if (!b[f]?.length) return;
  (b[t] ??= []).push(JSON.stringify(b.m));
  b.m = JSON.parse(b[f].pop());
  draw(1);
};
A.bundo = () => step("u", "rd");
A.bredo = () => step("rd", "u");
document.addEventListener("keydown", (e) => {
  if (
    R.p == "brand" &&
    R.mode == "adjust" &&
    (e.metaKey || e.ctrlKey) &&
    e.key.toLowerCase() == "z" &&
    !/TEXTAREA|INPUT/.test(e.target.tagName)
  ) {
    e.preventDefault();
    e.shiftKey ? A.bredo() : A.bundo();
  }
});
A.bk = (k) => {
  const sc = scOf(),
    o = tgt(sc);
  push(sc);
  o.bg = { a: "#1c2b33", b: "#0e161b", ang: 180, ...o.bg, kind: k };
  if (k != "solid" && o.bg.a == o.bg.b)
    o.bg.b = Engine.mix(o.bg.a, "#000000", 0.28);
  draw(1);
};
A.bswap = () => {
  const sc = scOf(),
    o = tgt(sc);
  push(sc);
  o.bg = { ...o.bg, a: o.bg.b, b: o.bg.a };
  draw(1);
};
A.bgset = (v) => {
  push("m");
  const [a, b, kind, g] = v.split("|");
  cur.m.bg = { kind, a, b, ang: +g || 180 };
  draw(1);
};

