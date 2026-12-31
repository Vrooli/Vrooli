"use strict";
/* where the chosen layer, or the whole symbol, sits: for the drawing and its handles */
async function gaugeSel(b) {
  const m = b.m,
    g = await gauge(m).catch(() => null),
    l = lyr();
  if (!g || !l || (R.lay || "symbol") != "symbol") return g;
  const y = await Engine.getSym(m),
    r = await Engine.layerCv(m, l),
    [bx, by_, bw, bh] = y.box,
    k = m.size / Math.max(bw, bh),
    a = ((m.rot || 0) * Math.PI) / 180,
    z = l.size ?? 1,
    u = (r.cx - bx - bw / 2) * k + (l.x || 0) * m.size,
    v = (r.cy - by_ - bh / 2) * k + (l.y || 0) * m.size;
  return {
    ...g,
    w: r.box[2] * k * z * 100,
    h: r.box[3] * k * z * 100,
    cx: g.cx + (u * Math.cos(a) - v * Math.sin(a)) * 100,
    cy: g.cy + (u * Math.sin(a) + v * Math.cos(a)) * 100,
    rot: (m.rot || 0) + (l.rot || 0),
    size: z,
    ly: 1,
  };
}
/* two handles right on the logo */
function handles(q, G, e) {
  const h = $(".hds");
  if (!h || !G) return;
  h.hidden = !SV.ln || e > 0.02 || R.vw == "orig" || !!R.pc;
  const s = q.t / 100,
    x = q.w / 2 + q.x - q.t / 2,
    y = q.h / 2 - q.y - q.t / 2,
    [z, r] = h.children,
    c = Math.min(50, G.r);
  z.style.transform = `translate(${x + (G.cx + G.w / 2) * s}px,${y + (G.cy + G.h / 2) * s}px)`;
  r.style.transform = `translate(${x + (100 - c) * s}px,${y + c * s}px)`;
}
function wireHandles(b) {
  const h = $(".hds");
  if (!h) return;
  const [z, r] = h.children,
    lay = $(".stage .lay");
  const act = (e, start, mv, key) => {
    e.onpointerdown = (v) => {
      v.preventDefault();
      v.stopPropagation();
      if (e === z && lyr()?.lock) return say("This layer is locked.");
      push("m");
      const s = start(v);
      try {
        e.setPointerCapture(v.pointerId);
      } catch {}
      e.onpointermove = (w) => {
        mv(w, s);
        show();
      };
      e.onpointerup = e.onpointercancel = () => {
        e.onpointermove = null;
        measure();
        HERO?.load();
      };
    };
    e.onkeydown = (v) => {
      const d = { ArrowUp: 1, ArrowRight: 1, ArrowDown: -1, ArrowLeft: -1 }[
        v.key
      ];
      if (!d) return;
      v.preventDefault();
      if (e === z && lyr()?.lock) return say("This layer is locked.");
      push("m");
      key(d);
      show();
      measure();
    };
  };
  const show = () => {
      live();
      const o = lyr() && (R.lay || "symbol") == "symbol" ? lyr() : b.m;
      for (const [k, v] of [
        ["size", o.size ?? 1],
        ["round", b.m.round],
      ]) {
        const e = $(`.ctl [data-k="${k}"]`);
        if (e) {
          e.value = v;
          $("output", e.parentElement).textContent = (fmt[k] || pct)(v);
        }
      }
    },
    T = () =>
      lyr() && (R.lay || "symbol") == "symbol"
        ? [lyr(), 0.2, 2.5]
        : [b.m, 0.2, 1];
  act(
    z,
    (v) => {
      const G = HERO.gauge(),
        q = lay.getBoundingClientRect(),
        cx = q.left + (q.width * G.cx) / 100,
        cy = q.top + (q.height * G.cy) / 100;
      return {
        cx,
        cy,
        d: Math.hypot(v.clientX - cx, v.clientY - cy) || 1,
        o: T()[0].size ?? 1,
      };
    },
    (w, s) => {
      const [t, a, c] = T();
      t.size = +clampv(
        (s.o * Math.hypot(w.clientX - s.cx, w.clientY - s.cy)) / s.d,
        a,
        c,
      ).toFixed(3);
    },
    (d) => {
      const [t, a, c] = T();
      t.size = +clampv((t.size ?? 1) + d * 0.02, a, c).toFixed(3);
    },
  );
  act(
    r,
    () => lay.getBoundingClientRect(),
    (w, q) => {
      const v = clampv(
        (q.right - w.clientX + (w.clientY - q.top)) / 2 / q.width,
        0,
        0.5,
      );
      b.m.round = +(Math.abs(v - 0.2237) < 0.012 ? 0.2237 : v).toFixed(4);
    },
    (d) => {
      b.m.round = +clampv(b.m.round + d * 0.01, 0, 0.5).toFixed(3);
    },
  );
}
async function measure() {
  const e = $("#ms");
  if (!e || !cur.m || cur.m.whole) return;
  const m = cur.m,
    [l, d, i, j] = await Promise.all([
      Engine.seen(m, "#ffffff"),
      Engine.seen(m, "#202124"),
      Engine.inner(m, 16),
      Engine.inner(m, 48),
    ]),
    ds = await Engine.seen(m, "#202124", 16, { ...symIo, size: 1 });
  if ($("#ms") != e) return;
  const none = !m.bg || m.bg.kind == "none",
    wide = m.size / 2 + Math.hypot(m.x || 0, m.y || 0);
  e.innerHTML = [
    [
      l > 0.12,
      "b",
      "Easy to find in a light browser tab",
      "Almost vanishes in a light browser tab",
    ],
    [
      d > 0.12 || ds > 0.09,
      "b",
      d > 0.12
        ? "Easy to find in a dark browser tab"
        : "On dark tabs, the symbol is used without its background",
      "Almost vanishes in a dark browser tab",
    ],
    [
      !none && j.peak > 0.3,
      "w",
      "Symbol stands out from its background",
      none
        ? "No background, so shops will refuse it"
        : "Symbol and background are too close",
    ],
    [
      !none && i.share > 0.085,
      "w",
      "Still reads at 16 pixels",
      none
        ? "Tiny sizes depend on what is behind it"
        : "Lines get faint at 16 pixels. Try Small",
    ],
    [
      wide <= 0.44,
      "w",
      "Safe on every Android shape",
      "Drawn a little smaller on Android, so nothing is cut",
    ],
  ]
    .map(
      ([o, k, y, n]) => `<li>${ck(o ? "" : k)}<span>${o ? y : n}</span></li>`,
    )
    .join("");
}
/* drag moves the symbol, or the chosen layer. When apart, drag turns it round */
function drag(b) {
  const g = $(".stage"),
    mm = () => (lyr() && (R.lay || "symbol") == "symbol" ? lyr() : null),
    mv = (x, y) => {
      const o = mm() || b.m,
        sn = (v) => (Math.abs(v) < 0.014 ? 0 : +v.toFixed(3));
      o.x = sn(x);
      o.y = sn(y);
      HERO?.snap(!mm() ? [!o.x, !o.y] : null);
      live();
    };
  let s = null;
  wireHandles(b);
  g.onpointerdown = (e) => {
    if (e.target.closest("button,label")) return;
    const v = R.vw || "whole",
      r = $(".lay", g).getBoundingClientRect();
    if (v == "apart") {
      s = { sp: 1, x: e.clientX, y: e.clientY };
      HERO?.hold(1);
      try {
        g.setPointerCapture(e.pointerId);
      } catch {}
      return;
    }
    if (v != "whole") return;
    if (R.pc)
      return piece(
        b,
        (e.clientX - r.left) / r.width,
        (e.clientY - r.top) / r.height,
      );
    const o = mm() || b.m;
    s = {
      x: e.clientX,
      y: e.clientY,
      X: o.x || 0,
      Y: o.y || 0,
      w: r.width * (mm() ? b.m.size : 1),
      a: mm() ? (-(b.m.rot || 0) * Math.PI) / 180 : 0,
      mv: 0,
      r,
    };
    try {
      g.setPointerCapture(e.pointerId);
    } catch {}
  };
  g.onpointermove = (e) => {
    if (!s) return;
    if (s.sp) {
      HERO?.turn((e.clientX - s.x) * 0.008, (e.clientY - s.y) * 0.006);
      s.x = e.clientX;
      s.y = e.clientY;
      return;
    }
    const dx = (e.clientX - s.x) / s.w,
      dy = (e.clientY - s.y) / s.w;
    if (!s.mv) {
      if (Math.hypot(e.clientX - s.x, e.clientY - s.y) < 5) return;
      if (mm()?.lock) {
        s = null;
        return say("This layer is locked.");
      }
      s.mv = 1;
      push("m");
    }
    mv(
      s.X + dx * Math.cos(s.a) - dy * Math.sin(s.a),
      s.Y + dx * Math.sin(s.a) + dy * Math.cos(s.a),
    );
  };
  g.onpointerup = g.onpointercancel = (e) => {
    HERO?.snap(null);
    if (s?.sp) HERO?.hold(null);
    if (s?.mv) {
      measure();
      HERO?.load();
    } else if (s && !s.sp && e.type == "pointerup" && b.m.layers?.length)
      hit(b, (s.x - s.r.left) / s.r.width, (s.y - s.r.top) / s.r.height);
    s = null;
  };
  g.onkeydown = (e) => {
    const d = {
      ArrowLeft: [-0.02, 0],
      ArrowRight: [0.02, 0],
      ArrowUp: [0, -0.02],
      ArrowDown: [0, 0.02],
    }[e.key];
    if (!d || e.target != g) return;
    e.preventDefault();
    if ((R.vw || "whole") == "apart") return HERO?.turn(d[0] * 8, d[1] * 6);
    const o = mm() || b.m;
    if (o.lock) return say("This layer is locked.");
    push("m");
    mv((o.x || 0) + d[0], (o.y || 0) + d[1]);
    measure();
    HERO?.snap(null);
  };
}
/* a tap on the logo picks the layer under it */
async function hit(b, x, y) {
  const z = 96,
    m = b.m;
  for (const l of [...m.layers].reverse()) {
    if (l.hide) continue;
    const c = Engine.mk(z);
    await Engine.draw(c, m, { ...only(l.id), noglow: 1 });
    const X = Math.round(x * z),
      Y = Math.round(y * z),
      d = c
        .getContext("2d")
        .getImageData(Math.max(0, X - 2), Math.max(0, Y - 2), 5, 5).data;
    for (let i = 3; i < d.length; i += 4) if (d[i] > 90) return A.ly(l.id);
  }
  if (R.ly) A.ly("all");
}
/* find the piece of the symbol under a tap */
async function piece(b, px, py) {
  const m = b.m,
    s = await Engine.getSplit(m),
    y = await Engine.getSym(m),
    [bx, by_, bw, bh] = y.box,
    N = Engine.N,
    k = m.size / Math.max(bw, bh),
    a = (-(m.rot || 0) * Math.PI) / 180,
    u = px - 0.5 - (m.x || 0),
    v = py - 0.5 - (m.y || 0),
    X = Math.round((u * Math.cos(a) - v * Math.sin(a)) / k + bx + bw / 2),
    Y = Math.round((u * Math.sin(a) + v * Math.cos(a)) / k + by_ + bh / 2),
    gone = new Set((m.drop || []).map((z) => s.labels[z]));
  let hit = -1,
    bd = 99;
  for (let q = -9; q <= 9; q++)
    for (let r = -9; r <= 9; r++) {
      const x = X + r,
        z = Y + q,
        i = z * N + x,
        h = Math.hypot(r, q);
      if (
        x >= 0 &&
        x < N &&
        z >= 0 &&
        z < N &&
        s.labels[i] >= 0 &&
        h < bd &&
        !gone.has(s.labels[i])
      ) {
        bd = h;
        hit = i;
      }
    }
  if (hit < 0) return say("Nothing there. Tap right on a piece.");
  if (s.parts.length - gone.size < 2) return say("That is the last piece.");
  push("m");
  m.drop = [...(m.drop || []), hit];
  draw(1);
}
