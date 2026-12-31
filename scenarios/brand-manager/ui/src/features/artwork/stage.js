"use strict";
/* ---------- the measured drawing ---------- */
/* real edges, centre, corner and margins of a logo. n: 0-100 across the icon */
async function gauge(m) {
  const w = m.whole ? await wholeModel(m) : m,
    y = await Engine.getSym(w),
    [, , bw, bh] = y.box,
    k = (w.size * 100) / Math.max(bw, bh);
  return {
    w: bw * k,
    h: bh * k,
    cx: 50 + (w.x || 0) * 100,
    cy: 50 + (w.y || 0) * 100,
    rot: w.rot || 0,
    r: (w.round ?? 0.2237) * 100,
    size: w.size,
  };
}
const androidGuideRadius = 0.305;
function linesSvg(g, o = {}) {
  const r = Math.min(50, g.r),
    x = g.cx - g.w / 2,
    y = g.cy - g.h / 2,
    L = o.on || SV.lnp,
    c = (a, b) => `<circle cx="${a}" cy="${b}" r="${r}"/>`,
    n1 = (v) => +v.toFixed(1);
  return `${L.corner ? `<g class="gb">${r < 49.5 && r > 0.5 ? c(r, r) + c(100 - r, r) + c(r, 100 - r) + c(100 - r, 100 - r) : '<circle cx="50" cy="50" r="50"/>'}${r > 0.5 && r < 49.5 ? `<path d="M${r} ${r}L${n1(r - r * 0.7071)} ${n1(r - r * 0.7071)}"/>` : ""}</g>` : ""}${L.edge ? '<g class="gb"><path d="M-9 0H109M-9 100H109M0 -9V109M100 -9V109"/></g>' : ""}${L.centre ? `<g class="gd"><path d="M50 -5V105M-5 50H105M0 0L100 100M100 0L0 100"/><circle cx="50" cy="50" r="50"/><circle cx="50" cy="50" r="${n1(Math.hypot(g.w, g.h) / 2)}"/></g>` : ""}${L.safe ? '<g class="gs"><circle cx="50" cy="50" r="${(androidGuideRadius * 100).toFixed(3)}"/></g><text class="ts" x="50" y="17.500" text-anchor="middle">safe on Android</text>' : ""}
 ${L.size ? `<g class="gr"><rect x="${n1(x)}" y="${n1(y)}" width="${n1(g.w)}" height="${n1(g.h)}" transform="rotate(${g.rot} ${n1(g.cx)} ${n1(g.cy)})"/><path d="M${n1(x)} 107H${n1(x + g.w)}M${n1(x)} 105.200V108.800M${n1(x + g.w)} 105.200V108.800M107 ${n1(y)}V${n1(y + g.h)}M105.200 ${n1(y)}H108.800M105.200 ${n1(y + g.h)}H108.800"/></g><text class="tr" x="${n1(g.cx)}" y="113.500" text-anchor="middle">${n1(g.w)}%</text><text class="tr" x="110" y="${n1(g.cy)}" text-anchor="start" dominant-baseline="middle">${n1(g.h)}%</text>` : ""}${L.corner && r > 0.5 ? `<text class="tb" x="-3" y="${n1(Math.max(4, r * 0.35))}" text-anchor="end">${r > 49.5 ? "circle" : n1(r) + "%"}</text>` : ""}${L.centre && (Math.abs(g.cx - 50) > 0.4 || Math.abs(g.cy - 50) > 0.4) ? `<g class="gr"><path d="M50 50H${n1(g.cx)}V${n1(g.cy)}"/></g><text class="tr" x="52" y="-5.500">off centre ${n1(g.cx - 50)}, ${n1(50 - g.cy)}</text>` : ""}`;
}
/* the drawing around a logo that has come apart: posts at the corners, outlines at each height */
function apartSvg(S, v, e, d) {
  if (e < 0.03 || !S) return "";
  const P = (x, y, z) =>
      Scene.project({ ...v, _R: v._R }, x, y, z)
        .map((n) => (n / d).toFixed(1))
        .join(" "),
    Z = v._Z,
    lo = Z[0],
    hi = Z.at(-1),
    c = 0.5,
    h = [
      [-c, -c],
      [c, -c],
      [c, c],
      [-c, c],
    ];
  return `<g class="gb" style="opacity:${e}">${h.map(([x, y]) => `<path d="M${P(x, y, lo)}L${P(x, y, hi)}"/>`).join("")}${S.L.map((l, i) => (i ? `<path d="M${h.map(([x, y]) => P(x, y, Z[i])).join("L")}Z"/>` : "")).join("")}</g><g class="gd" style="opacity:${e}"><path d="M${P(0, 0, lo - 0.12)}L${P(0, 0, hi + 0.16)}"/></g>`;
}

/* what is shown lit: the logo plus how each layer is dressed for the light. Never part of the files */
const dress = (b, m = b.m) =>
  !m?.layers ? m : { ...m, bgMat: b.sh?.bg?.mat, layers: m.layers.map((l) => ({ ...l, ...b.sh?.[l.id] })) };
/* an app's own icon, prepared for the lit view without taking it in */
async function showM(b) {
  const model = look(b);
  if (!model || "h" in model) return model;
  const m = model.whole ? await wholeModel(model) : model;
  if (m.layers !== undefined) return dress(b, m);
  return dress(b, { ...m, layers: await Engine.layersFor(m) });
}

/* one stage for the overview and the bench: flat drawing, lit view, measurements and layer names over each other */
let HERO = null;
const stageIn = (b, flat) =>
  `<canvas class="g3" aria-hidden="true"></canvas><div class="lay">${flat || `<canvas data-l="all" class="l2" width="640" height="640"></canvas>`}</div><svg class="ov" aria-hidden="true"></svg><div class="lbs"></div>`;
const finSeg = () =>
  Scene.ok
    ? seg(
        "fin",
        Scene.FINS.map((f) => [f[0], f[1]]),
        SV.fin,
        "Finish",
      )
    : "";
function mount(el, b, o = {}) {
  HERO?.stop();
  const cv = $(".g3", el),
    lay = $(".lay", el),
    ov = $(".ov", el),
    lb = $(".lbs", el),
    key = (o.key || "h") + b.id,
    ap = () => ((o.vw?.() ?? R.vw) == "apart" ? 1 : 0);
  let M = null,
    G = null,
    sn = null;
  const box = () => {
    const e = el.getBoundingClientRect(),
      r = lay.getBoundingClientRect();
    return {
      t: r.width,
      x: r.left + r.width / 2 - e.left - e.width / 2,
      y: e.top + e.height / 2 - r.top - r.height / 2,
      w: e.width,
      h: e.height,
    };
  };
  let msL = "";
  const ovA = () => {
    let g = ov.firstElementChild;
    if (!g) {
      ov.innerHTML = "<g></g><g></g>";
      msL = "";
    }
    return ov.children;
  };
  function over(v, e, d, ready = false) {
    const q = box(),
      S = Scene.sets.get(key),
      gl = ready && S && (finOn() || e > 0.004 || (v.w < 1 && (v.f0 != "flat" || v.f1 != "flat")));
    el.classList.toggle("g3on", !!gl);
    el.classList.toggle("apart", e > 0.5);
    const A = ovA();
    ov.setAttribute("viewBox", `0 0 ${q.w} ${q.h}`);
    let h = "",
      ms = null;
    if (SV.ln && G && e < 0.98) {
      const s = q.t / 100,
        x = q.w / 2 + q.x - q.t / 2,
        y = q.h / 2 - q.y - q.t / 2;
      ms = [
        1 - Math.min(1, e * 3),
        `<g class="ms ${o.draw && !calm() && !msL ? "dr" : ""}" transform="translate(${x} ${y}) scale(${s})">${linesSvg(G)}${sn ? `<g class="sn">${sn[0] ? '<path d="M50 -9V109"/>' : ""}${sn[1] ? '<path d="M-9 50H109"/>' : ""}</g>` : ""}</g>`,
      ];
    }
    if (gl && e > 0.03 && S.L.length) {
      if (SV.ln) h += apartSvg(S, v, e, d);
      const n = S.L.length,
        P = S.L.map((l, i) => {
          const [a, b] = Scene.project({ ...v }, 0.5, -0.5, v._Z[i]),
            [c, f] = Scene.project({ ...v }, 0.5, 0.5, v._Z[i]);
          return a > c ? [a / d, b / d] : [c / d, f / d];
        }),
        H = 44,
        Y = P.map((p) => p[1]);
      for (let i = n - 2; i >= 0; i--) Y[i] = Math.max(Y[i], Y[i + 1] + H);
      const top = o.top || 26,
        bt = q.h - (o.bot || 26);
      if (Y[0] > bt) {
        Y[0] = bt;
        for (let i = 1; i < n; i++) Y[i] = Math.min(Y[i], Y[i - 1] - H);
      }
      if (Y[n - 1] < top) {
        const g = Math.min(H, (bt - top) / (n - 1 || 1));
        for (let i = n - 1; i >= 0; i--) Y[i] = Math.max(Y[i], top + (n - 1 - i) * g);
      }
      if (lb.childElementCount != n || lb._k != S.L.map((l) => l.id + l.name).join()) {
        lb._k = S.L.map((l) => l.id + l.name).join();
        lb.innerHTML = S.L.map(
          (l) => `<button data-a="${o.pick || "lyGo"}:${esc(l.id)}">${esc(l.name)}</button>`,
        ).join("");
      }
      [...lb.children].forEach((c, i) => {
        c.style.top = Y[i] + "px";
        c.classList.toggle("on", o.sel?.() == S.L[i].id);
        const w = (c._w ||= c.offsetWidth),
          x = q.w - w - 10;
        h += `<path class="ld" style="opacity:${e}" d="M${P[i][0].toFixed(1)} ${P[i][1].toFixed(1)}L${Math.max(P[i][0] + 4, x - 16).toFixed(1)} ${Y[i].toFixed(1)}H${x.toFixed(1)}"/><circle class="ldc" style="opacity:${e}" cx="${P[i][0].toFixed(1)}" cy="${P[i][1].toFixed(1)}" r="3"/>`;
      });
    }
    lb.style.opacity = e;
    lb.style.visibility = e < 0.4 || !gl ? "hidden" : "";
    if (!ms) {
      if (msL) {
        A[0].innerHTML = "";
        msL = "";
      }
    } else {
      A[0].style.opacity = ms[0];
      const k = ms[1].replace("ms dr", "ms ");
      if (k != msL) {
        A[0].innerHTML = ms[1];
        msL = k;
      }
    }
    A[1].innerHTML = h;
    o.on?.(q, G, e);
  }
  const H = (HERO = Lit.hero(cv, {
    key,
    m: () => M,
    fin: () => SV.fin,
    ap,
    box,
    far: () => R.far ?? 1,
    dx: () => -Math.min(110, box().w * (box().w < 460 ? 0.2 : 0.13)),
    shrink: el.clientWidth < 460 ? 1.35 : 1,
    dy: () => o.dy || 0,
    free: o.free,
    drift: o.free,
    sel: o.sel,
    on: over,
  }));
  let loading;
  const load = async (fast) => {
    if (HERO !== H || !el.isConnected) return;
    const token = (loading = Symbol());
    const current = () => loading === token && HERO === H && el.isConnected;
    el.setAttribute("aria-busy", "true");
    H.invalidate();
    let modelReady = false;
    try {
      const m = o.m ? await o.m() : await showM(b);
      if (!current()) return;
      if (lb._n !== m?.layers?.length) {
        lb._n = m?.layers?.length;
        lb._k = "";
      }
      M = m;
      modelReady = true;
      if (Scene.ok) H.refresh(fast);
      const measurement =
        m && !("h" in m)
          ? o.g
            ? await o.g()
            : await gauge(m)
          : { w: 0, h: 0, cx: 50, cy: 50, rot: 0, r: 22.37, size: 0.7 };
      if (!current()) return;
      G = measurement;
      previewIssue(el);
    } catch {
      if (!current()) return;
      G = null;
      if (!modelReady) M = null;
      previewIssue(
        el,
        modelReady
          ? "The guides and resize handles are unavailable."
          : "Could not read the source picture for the layer view.",
        () => load(),
      );
    } finally {
      if (current()) {
        el.removeAttribute("aria-busy");
        H.wake();
      }
    }
  };
  const l2 = $("[data-l=all]", lay);
  if (l2 && !l2.dataset.r) {
    const k = "l" + rn++;
    reg.set(k, { m: o.m ? o.m() : look(b), o: { dpr: 2 } });
    l2.dataset.r = k;
    l2.dataset.p = 1;
    paint1(l2);
  }
  H.load = load;
  H.snap = (v) => {
    sn = v;
    H.wake();
  };
  H.gauge = () => G;
  load();
  if (!Scene.ok) el.classList.add("no3");
  if (!Scene.ok) {
    const f = () => {
      if (HERO != H || !el.isConnected) return;
      el.classList.toggle("apart", !!ap());
      over({ w: 1, f0: "flat", f1: "flat", _Z: [] }, ap(), 1);
    };
    H.wake = f;
    setTimeout(f);
  }
  if (o.free) {
    let p = null;
    el.addEventListener("pointermove", (e) => {
      if (p) {
        H.turn((e.clientX - p[0]) * 0.008, (e.clientY - p[1]) * 0.006);
        p = [e.clientX, e.clientY];
        return;
      }
      if (e.pointerType == "touch") return;
      const r = el.getBoundingClientRect();
      H.tilt(((e.clientX - r.left) / r.width - 0.5) * 0.9, ((e.clientY - r.top) / r.height - 0.5) * 0.8);
    });
    el.addEventListener("pointerleave", () => H.tilt(0, 0));
    el.addEventListener("pointerdown", (e) => {
      if (e.target.closest("button,input") || !ap()) return;
      p = [e.clientX, e.clientY];
      H.hold(1);
      try {
        el.setPointerCapture(e.pointerId);
      } catch {}
    });
    el.addEventListener("pointerup", () => {
      p = null;
      H.hold(null);
    });
    el.addEventListener("pointercancel", () => {
      p = null;
      H.hold(null);
    });
  }
  return H;
}
A.fin = (k) => {
  SV.fin = k;
  $$('[data-a^="fin:"]').forEach((e) => e.setAttribute("aria-pressed", e.dataset.a == "fin:" + k));
  if (HERO && $(".g3")) HERO.wake();
  else draw(1);
  if (R.p == "brand" && $(".band .lit,.band canvas") && (k == "flat") != !$(".band .lit")) draw(1);
  Lit.relight();
};
A.ln = () => {
  SV.ln = !SV.ln;
  $$("[data-a=ln]").forEach((e) => e.setAttribute("aria-pressed", SV.ln));
  if (!SV.ln) $$(".hds").forEach((e) => (e.hidden = true));
  HERO?.wake();
  if (R.lay == "shape") draw(1);
};
A.lyGo = (id) => {
  if (cur.m && !cur.m.whole)
    go("brand", {
      id: cur.id,
      tab: "logo",
      mode: "adjust",
      vw: "apart",
      ...(id == "bg" ? { lay: "bg" } : { ly: id }),
    });
  else go("brand", { id: cur.id, tab: "logo", mode: "adjust" });
};
