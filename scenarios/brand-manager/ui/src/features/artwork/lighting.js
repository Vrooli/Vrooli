"use strict";
/* ---------- how logos are shown: flat, lit, measured, apart ---------- */
const calm = () => !SV.motion || matchMedia("(prefers-reduced-motion:reduce)").matches;
const finOn = () => SV.fin != "flat" && Scene.ok;
/** Discovery must never mutate the approved model or start a draft. */
function serializableModel(m) {
  if (!m || m._autoLayers === undefined) return m;
  const { _autoLayers, ...model } = m;
  if (JSON.stringify(model.layers) === _autoLayers) delete model.layers;
  return model;
}
async function findLayers(b, explicit = false, current = () => true) {
  const m = b.m;
  if (!m || m.whole || m.layers !== undefined) return false;
  const { src, tol, edge } = m;
  const layers = await Engine.layersFor({ src, tol, edge });
  if (!current() || b.m !== m || m.layers !== undefined || src !== m.src || tol !== m.tol || edge !== m.edge)
    return false;
  // This snapshot follows undo/redo copies but stays out of persistent data.
  if (!explicit) m._autoLayers = JSON.stringify(layers);
  m.layers = layers;
  return !!layers;
}
const badge = (b, z, o = {}) => {
  const m = o.m || look(b);
  if (!m) return icon(m, z);
  const ln = o.lines;
  if (!finOn() || m.bare)
    return ln
      ? `<span class="bdg" style="width:${z}px;height:${z}px">${icon(m, z, o)}${miniLines(m)}</span>`
      : icon(m, z, o);
  const k = "r" + rn++,
    d = Math.min(2, DPR()),
    W = Math.round(z * 1.36 * d);
  reg.set(k, { m: m, o: { lit: 1, id: (o.key || "") + b.id, z } });
  return `<span class="bdg lit" style="width:${z}px;height:${z}px"><canvas class="ic" data-r="${k}" width="${W}" height="${W}" style="width:${z * 1.36}px;height:${z * 1.36}px;margin:${-z * 0.18}px" ${o.alt ? `role="img" aria-label="${esc(o.alt)}"` : 'aria-hidden="true"'}></canvas>${ln ? miniLines(m) : ""}</span>`;
};
const miniLines = (m) =>
  `<svg class="mln" viewBox="-14 -14 128 128" aria-hidden="true"><path d="M-14 0H114M-14 100H114M0 -14V114M100 -14V114M50 -9V109M-9 50H109"/><circle cx="50" cy="50" r="50"/><circle cx="22.370" cy="22.370" r="22.370"/><circle cx="77.630" cy="22.370" r="22.370"/><circle cx="22.370" cy="77.630" r="22.370"/><circle cx="77.630" cy="77.630" r="22.370"/></svg>`;

const Lit = (() => {
  /* the view watches its own speed. 0: everything. 1: half the sharpness while it moves, no idle drift. 2: goes straight to the end of a move */
  let lvl = 0,
    ema = 0,
    cnt = 0;
  const fast = () => calm() || lvl > 1,
    time = (f) => {
      const t = performance.now();
      f();
      const d = performance.now() - t;
      ema = ema ? ema * 0.8 + d * 0.2 : d;
      if (++cnt > 5 && ema > (lvl ? 70 : 30) && lvl < 2) {
        lvl++;
        ema = 0;
        cnt = 0;
        heroes.forEach((h) => h.size());
      }
    };
  const lamp = { x: 0.2, y: -0.05, tx: 0.2, ty: -0.05 },
    vis = new Map();
  let raf = 0,
    hov = null,
    moved = 0;
  const kick = () => {
    raf ||= requestAnimationFrame(tick);
  };
  /* the lamp hangs over the page: each badge is lit from where it really is */
  const clampN = (v, a, b) => Math.max(a, Math.min(b, v));
  const at = (c) => {
    const r = c.getBoundingClientRect(),
      s = c.width < 220 ? 0.55 : 1;
    if (SV.light) return [...SV.light, r];
    return [
      clampN((lamp.x - (r.left + r.width / 2) / innerWidth) * 1.5, -1, 1) * s,
      clampN(((r.top + r.height / 2) / innerHeight - lamp.y) * 1.35, -1, 1),
      r,
    ];
  };
  // Scene.skin updates shared textures. Serialize writes for the same key,
  // including when a stage is replaced while its textures are being built.
  const builds = new Map();
  async function prepare(key, model, options, current) {
    const build = () => (current() ? Scene.skin(key, model, options) : null);
    const prior = builds.get(key) || Promise.resolve();
    const pending = prior.then(build, build);
    builds.set(key, pending);
    try {
      return await pending;
    } finally {
      if (builds.get(key) === pending) builds.delete(key);
    }
  }
  const flatWarning = "The 3D finish is unavailable. Showing flat previews.";
  function render(c, key, view) {
    if (!Scene.render(c, key, view)) throw Error("3D rendering unavailable.");
  }
  function drawBadge(c, s) {
    const [lx, ly, r] = lvl && !SV.light ? [-0.25, 0.45, c.getBoundingClientRect()] : at(c);
    if (r.bottom < -60 || r.top > innerHeight + 60) return;
    const W = c.width;
    render(c, "b" + s.id, {
      f0: SV.fin,
      t: W / 1.36,
      lx,
      ly,
      ax: s.y,
      ay: s.x,
      ap: s.ap,
      gap: 0.16,
      floor: 1,
      fz: -0.075,
      shine: SV.shine,
      rel: SV.depth,
      ks: 5,
      warm: 0,
    });
  }
  function tick() {
    raf = 0;
    if (!lvl && Scene.soft()) lvl = 1;
    let on = 0;
    const k = fast() ? 1 : 0.16;
    for (const a of ["x", "y"]) {
      const d = lamp["t" + a] - lamp[a];
      if (Math.abs(d) > 0.002) {
        lamp[a] += d * k;
        on = 1;
      } else lamp[a] = lamp["t" + a];
    }
    for (const [c, s] of vis) {
      if (!c.isConnected) {
        wio.unobserve(c);
        vis.delete(c);
        continue;
      }
      const t = s == hov ? s.to : [0, 0, 0];
      let m = 0;
      [
        ["x", 0],
        ["y", 1],
        ["ap", 2],
      ].forEach(([q, i]) => {
        const d = t[i] - s[q];
        if (Math.abs(d) > 0.001) {
          s[q] += fast() ? d : d * 0.2;
          m = 1;
        } else s[q] = t[i];
      });
      if (m) on = 1;
      if (s.ready && (m || s.dirty || (!lvl && (on || moved)))) {
        s.dirty = 0;
        try {
          time(() => drawBadge(c, s));
        } catch {
          s.ready = false;
          s.flatOnce = true;
          paint1(c);
        }
      }
    }
    moved = 0;
    heroes.forEach((h) => h.lamp());
    if (on) kick();
  }
  const heroes = new Set();
  const mv = (e) => {
    lamp.tx = e.clientX / innerWidth;
    lamp.ty = e.clientY / innerHeight - 0.22;
    if (calm() && e.type == "pointermove") return;
    const c =
        (e.pointerType != "touch" &&
          e.target.closest?.(".card,.home,.band,.lit")?.querySelector?.(".lit canvas")) ||
        (e.target.matches?.(".lit canvas") ? e.target : null),
      s = c && vis.get(c);
    hov = s || null;
    if (s) {
      const r = c.getBoundingClientRect();
      s.to = [
        clampN((e.clientX - r.left - r.width / 2) / r.width, -1, 1) * 0.75,
        clampN((e.clientY - r.top - r.height / 2) / r.height, -1, 1) * 0.75,
        0.62,
      ];
    }
    kick();
  };
  addEventListener("pointermove", mv, { passive: true });
  addEventListener(
    "scroll",
    () => {
      if (vis.size || heroes.size) {
        moved = 1;
        kick();
      }
    },
    { passive: true },
  );
  addEventListener("deviceorientation", (e) => {
    if (e.gamma == null || calm()) return;
    lamp.tx = 0.5 + clampN(e.gamma / 45, -0.6, 0.6);
    lamp.ty = clampN((e.beta - 40) / 70, -0.6, 0.6);
    kick();
  });
  const wio = new IntersectionObserver(
    (es) =>
      es.forEach((e) => {
        const s = e.target._s;
        if (!s) return;
        if (e.isIntersecting) {
          vis.set(e.target, s);
          s.dirty = 1;
          kick();
        } else vis.delete(e.target);
      }),
    { rootMargin: "80px" },
  );
  /* flat first, so nothing is ever empty, then lit */
  async function paint(c, r, current) {
    const s = (c._s ||= { id: r.o.id, x: 0, y: 0, ap: 0, to: [0, 0, 0] });
    s.ready = false;
    const flatOnly = s.flatOnce;
    s.flatOnce = false;
    const W = c.width,
      t = Math.round(W / 1.36),
      f = Engine.mk(t);
    await drawAny(f, r.m, { dpr: DPR() });
    if (!current()) return;
    const g = c.getContext("2d");
    g.clearRect(0, 0, W, W);
    g.drawImage(f, (W - t) / 2, (W - t) / 2);
    if (flatOnly) return flatWarning;
    try {
      const S = await prepare("b" + s.id, r.m, { z: 256, hz: 128, badge: true }, current);
      if (!current()) return;
      if (!S) return flatWarning;
      s.ready = s.dirty = 1;
      wio.observe(c);
      if (!vis.size) vis.set(c, s);
      kick();
    } catch {
      return flatWarning;
    }
  }
  /* a light passes over the page once when it opens */
  let last = "";
  function arrive(m) {
    fly(m);
    const k = R.p + (R.k || "");
    if (k == last) return;
    last = k;
    if (!finOn() || calm() || !$(".lit", m)) return;
    lamp.x = -0.7;
    lamp.y = 0.1;
    lamp.tx = 0.32;
    lamp.ty = -0.05;
    kick();
  }
  /* the logo you press travels to its place on the next page */
  let from = null;
  function leave(id) {
    from = null;
    if (!id || calm()) return;
    const c = $(`[data-a="open:${CSS.escape(id)}"] canvas`, $("#m"));
    if (!c) return;
    const r = c.getBoundingClientRect();
    if (r.width < 34 || r.bottom < 0 || r.top > innerHeight) return;
    const q = Engine.mk(c.width, c.height);
    q.getContext("2d").drawImage(c, 0, 0);
    from = { q, r, lit: !!c.closest(".lit") };
  }
  function fly(m) {
    const f = from;
    from = null;
    if (!f) return;
    const big = $(".show .lay", m),
      c = big || $(".band canvas", m);
    if (!c) return;
    (innerWidth <= 700 ? $("#m") : window).scrollTo(0, 0);
    const t = c.getBoundingClientRect(),
      w = t.width * (big && f.lit ? 1.36 : 1),
      l = t.left + t.width / 2 - w / 2,
      o = t.top + t.height / 2 - w / 2,
      h = big ? big.parentElement.querySelector(".g3") : c;
    f.q.style.cssText = `position:fixed;z-index:40;pointer-events:none;left:${l}px;top:${o}px;width:${w}px;height:${w}px;transform-origin:0 0`;
    document.body.append(f.q);
    if (h) h.style.opacity = 0;
    if (big) big.style.opacity = 0;
    const end = () => {
      if (h) h.style.opacity = "";
      if (big) big.style.opacity = "";
      f.q.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 160, fill: "forwards" }).onfinish = () =>
        f.q.remove();
    };
    const a = f.q.animate(
      [
        { transform: `translate(${f.r.left - l}px,${f.r.top - o}px) scale(${f.r.width / w})` },
        { transform: "none" },
      ],
      { duration: 440, easing: "cubic-bezier(.3,.8,.2,1)" },
    );
    a.onfinish = a.oncancel = end;
  }

  /* ---------- one large logo, alive: tilts, comes apart, changes finish ---------- */
  const keep = {};
  function hero(cv, o) {
    const K = o.key,
      v = (keep[K] ||= { x: 0, y: 0, ap: 0, ax: -0.98, az: 0.62, f0: o.fin(), f1: o.fin(), w: 1 }),
      to = { x: 0, y: 0, ap: o.ap() };
    let r2 = 0,
      dead = 0,
      job,
      ready = false,
      t0 = performance.now(),
      seen = true,
      drag = null,
      done;
    const spd = () => (fast() ? 1 : 0.13);
    if (!lvl && Scene.soft()) lvl = 1;
    const wake = () => {
      if (!dead) r2 ||= requestAnimationFrame(frame);
    };
    function frame(t) {
      r2 = 0;
      if (dead || !cv.isConnected) return stop();
      let on = 0;
      to.ap = o.ap();
      for (const q of ["x", "y", "ap"]) {
        const d = to[q] - v[q];
        if (Math.abs(d) > 0.0015) {
          v[q] += d * spd();
          on = 1;
        } else v[q] = to[q];
      }
      if (v.f1 != o.fin()) {
        v.f0 = v.w > 0.5 ? v.f1 : v.f0;
        v.f1 = o.fin();
        v.w = 0;
      }
      if (v.w < 1) {
        v.w = fast() ? 1 : Math.min(1, v.w + 0.032);
        on = 1;
      }
      const b = o.box(),
        d = cv.width / (cv.clientWidth || 1),
        a = v.ap,
        e = a * a * (3 - 2 * a),
        dr =
          o.drift && (o.fin() != "flat" || v.ap > 0.01) && !calm() && !lvl && seen && !drag && t - t0 < 24000
            ? 1
            : 0,
        q = (t - t0) / 1000,
        s = dr * Math.min(1, q / 1.5),
        [lx, ly] = at(cv);
      if (dr) on = 1;
      const S = Scene.sets.get(K),
        n = S?.L.length || 2,
        sx = o.free ? 1 : 0;
      view = {
        f0: v.f0,
        f1: v.f1,
        w: v.w,
        ap: e,
        gap: Math.min(0.52, 1.15 / n) * (o.far?.() ?? 1),
        ax: e * v.ax + (1 - e) * (v.y + sx * s * 0.05 * Math.sin(q * 0.9)),
        ay: (1 - e) * (v.x + sx * s * 0.09 * Math.sin(q * 0.7)),
        az: e * (v.az + s * 0.1 * Math.sin(q * 0.5)),
        lx: clampN(lx + (v.lk ? 0 : s * 0.42 * Math.sin(q * 0.8)), -1, 1),
        ly: clampN(ly + s * 0.16 * Math.cos(q * 0.8), -1, 1),
        t: b.t * d * (1 - e * 0.24 * (o.shrink ?? 1)),
        dx: (b.x + e * (o.dx?.() || 0)) * d,
        up: (b.y - e * (o.dy?.() || 0)) * d,
        floor: 1,
        fz: -0.075 - e * 0.05,
        shine: SV.shine,
        rel: SV.depth,
        warm: 0,
        sel: o.sel?.(),
        selA: o.sel?.() && e > 0.2 ? 0.6 : 0,
      };
      if (o.lampAt?.()) {
        const [p, w] = o.lampAt();
        view.lx = p;
        view.ly = w;
      }
      if (seen && ready) {
        try {
          time(() => render(cv, K, view));
        } catch {
          unavailable();
        }
      }
      o.on?.(view, e, d, ready && seen);
      if (on) wake();
      else if (done) {
        done();
      }
    }
    let view = {};
    function unavailable() {
      ready = false;
      previewIssue(cv, flatWarning, () => refresh());
    }
    function invalidate() {
      job = null;
      ready = false;
      wake();
    }
    async function refresh(fast) {
      const m = o.m();
      if (!m || dead) return;
      const token = (job = Symbol());
      const current = () => !dead && cv.isConnected && job === token;
      ready = false;
      wake();
      try {
        const options = fast ? { z: 256, hz: 128 } : { z: 512, hz: 256 };
        const skin = await prepare(K, m, options, current);
        if (!current()) return;
        if (!skin) return unavailable();
        ready = true;
        previewIssue(cv);
        wake();
      } catch {
        if (current()) unavailable();
      }
    }
    const size = () => {
      const d = Math.min(2, DPR()) * (lvl ? (lvl > 1 ? 0.6 : 0.75) : 1),
        w = cv.clientWidth,
        h = cv.clientHeight;
      if (!w) return;
      const W = Math.round(Math.min(1800, w * d)),
        H = Math.round((h * W) / w);
      if (cv.width != W || cv.height != H) {
        cv.width = W;
        cv.height = H;
      }
      wake();
    };
    const ro = new ResizeObserver(size),
      vo = new IntersectionObserver((es) => {
        seen = es.at(-1).isIntersecting;
        if (seen) wake();
      });
    function stop() {
      dead = 1;
      ro.disconnect();
      vo.disconnect();
      heroes.delete(api);
    }
    const api = {
      wake,
      size,
      refresh,
      invalidate,
      stop,
      to,
      v,
      lamp: wake,
      view: () => view,
      tilt: (x, y) => {
        to.x = x;
        to.y = y;
        wake();
      },
      turn: (dx, dy) => {
        v.az += dx;
        v.ax = clampN(v.ax + dy, -1.35, -0.35);
        wake();
      },
      hold: (x) => {
        drag = x;
        wake();
      },
      set done(f) {
        done = f;
      },
    };
    heroes.add(api);
    ro.observe(cv);
    vo.observe(cv);
    size();

    return api;
  }
  return {
    paint,
    leave,
    arrive,
    hero,
    kick,
    lamp,
    keep,
    relight: () => {
      for (const s of vis.values()) s.dirty = 1;
      kick();
    },
  };
})();
