"use strict";
/** Brand Manager owns presentation and export. Layer selection and masks
 * are the same Image Tools operation for the bench and every export. */
const Engine = (() => {
  const {
    N,
    url,
    load,
    split,
    getSplit,
    getSym,
    layerCv,
    splitLayer,
    stampShape,
    layersFor,
    palette,
    colName,
    assign,
    touched,
    put,
    contrast,
    mix,
    hex,
    rgb,
    ok,
    de,
    lum,
    mk,
    clamp,
  } = globalThis.LogoLayers;
  /* a soft copy, for glow. Safari has no canvas blur, so there the picture is halved until small, then drawn large again */
  const BLUR = "filter" in CanvasRenderingContext2D.prototype && !/[?&#]noblur/.test(location.href);
  function soft(g, im, x, y, w, r) {
    if (BLUR) {
      g.filter = `blur(${r}px)`;
      g.drawImage(im, x, y, w, w);
      g.filter = "none";
      return;
    }
    const p = r * 3,
      W = w + 2 * p;
    let n = Math.max(8, Math.ceil(W)),
      c = mk(n),
      q = c.getContext("2d");
    q.drawImage(im, (p * n) / W, (p * n) / W, (w * n) / W, (w * n) / W);
    const step = (k) => {
      const d = mk(k),
        e = d.getContext("2d");
      e.imageSmoothingQuality = "high";
      e.drawImage(c, 0, 0, k, k);
      c = d;
      n = k;
    };
    const end = Math.max(4, Math.round(W / (r * 1.5)));
    while (n / 2 > end) step(Math.ceil(n / 2));
    step(end);
    while (n * 2 < W) step(n * 2);
    g.drawImage(c, x - p, y - p, W, W);
  }
  /* pieces too small to survive at tab size */
  async function minor(m) {
    const s = await getSplit(m),
      big = Math.max(...s.parts.map((p) => p.n), 1);
    return s.parts.filter((p) => p.n < big * 0.16).map((p) => p.seed);
  }
  function shape(g, s, r) {
    g.beginPath();
    if (r >= 0.5) g.arc(s / 2, s / 2, s / 2, 0, 7);
    else if (r > 0) g.roundRect(0, 0, s, s, s * r);
    else g.rect(0, 0, s, s);
  }
  function fillBg(g, s, bg, adj = (c) => c) {
    if (!bg || bg.kind == "none") return;
    const a = adj(bg.a),
      b = adj(bg.b);
    if (bg.kind == "solid") {
      g.fillStyle = a;
    } else {
      let q;
      if (bg.kind == "radial") q = g.createRadialGradient(s / 2, s / 2, 0, s / 2, s / 2, s * 0.5);
      else {
        const t = ((bg.ang - 90) * Math.PI) / 180,
          l = (s * (Math.abs(Math.cos(t)) + Math.abs(Math.sin(t)))) / 2,
          x = Math.cos(t) * l,
          y = Math.sin(t) * l;
        q = g.createLinearGradient(s / 2 - x, s / 2 - y, s / 2 + x, s / 2 + y);
      }
      q.addColorStop(0, a);
      q.addColorStop(1, b);
      g.fillStyle = q;
    }
    g.fillRect(0, 0, s, s);
  }
  const tinted = (c, col) => {
    const t = mk(c.width, c.height),
      g = t.getContext("2d");
    g.drawImage(c, 0, 0);
    g.globalCompositeOperation = "source-in";
    g.fillStyle = col;
    g.fillRect(0, 0, t.width, t.height);
    return t;
  };
  const LOOKS = [
    ["default", "As designed"],
    ["dark", "iPhone, dark"],
    ["tint-l", "iPhone, tinted light"],
    ["tint-d", "iPhone, tinted dark"],
    ["clear-l", "iPhone, clear light"],
    ["clear-d", "iPhone, clear dark"],
    ["themed", "Android, themed"],
    ["one", "One colour"],
  ];
  /* model: {src,tol,edge,recol,drop,bg,size,x,y,rot,glow,small,round} */
  async function draw(cv, m, o = {}) {
    const S = cv.width,
      g = cv.getContext("2d"),
      look = o.look || "default",
      r = o.round ?? m.round ?? 0.2237,
      layer = o.layer,
      M = m.simple && S / (o.dpr || 1) <= 32 ? { ...m, drop: [...(m.drop || []), ...(await minor(m))] } : m,
      Y = await getSym(M);
    const LA =
      m.layers?.length && layer != "bg" && (o.only || touched(m))
        ? await Promise.all(
            m.layers
              .filter(
                (l) =>
                  (o.only ? l.id == o.only : !l.hide) &&
                  (o.only || l.tiny !== false || S / (o.dpr || 1) > 32),
              )
              .map(async (l) => ({ l, r: await layerCv(M, l, m.layers.slice(m.layers.indexOf(l) + 1)) })),
          )
        : null;
    if (o.token && cv._tk !== o.token) return;
    g.clearRect(0, 0, S, S);
    g.save();
    let sym = Y.c,
      bg = m.bg,
      adj = (c) => c,
      glow = m.glow,
      ink = "",
      flatG = o.noglow;
    const T = o.tint || "#22b8e6";
    if (look == "dark") {
      adj = (c) => mix(c, "#0b0c0e", lum(c) > 0.03 ? 0.86 : 0.35);
      if (bg && lum(bg.a) > 0.2 && !Object.values(m.recol || {}).length) bg = { ...bg };
    } else if (look == "tint-l") {
      bg = { kind: "linear", a: mix(T, "#ffffff", 0.72), b: mix(T, "#ffffff", 0.5), ang: 180 };
      ink = mix(T, "#101418", 0.55);
      glow = 0;
      flatG = 1;
    } else if (look == "tint-d") {
      bg = { kind: "linear", a: "#2a2c30", b: "#121316", ang: 180 };
      ink = mix(T, "#ffffff", 0.25);
      glow = 0;
      flatG = 1;
    } else if (look == "themed") {
      bg = { kind: "solid", a: mix(T, "#ffffff", 0.76), b: "#fff", ang: 180 };
      ink = mix(T, "#0a1014", 0.62);
      glow = 0;
      flatG = 1;
    } else if (look == "one") {
      bg = null;
      ink = o.ink || "#17191b";
      glow = 0;
      flatG = 1;
    } else if (look[0] == "c") {
      bg = null;
      ink = look == "clear-l" ? "#ffffff" : "#ffffffd9";
      glow = 0;
      flatG = 1;
    }
    if (o.shape !== false) {
      shape(g, S, r);
      g.clip();
    }
    if (look[0] == "c") {
      g.fillStyle = look == "clear-l" ? "#ffffff4d" : "#0000004d";
      g.fillRect(0, 0, S, S);
      const q = g.createLinearGradient(0, 0, S, S);
      q.addColorStop(0, "#ffffff80");
      q.addColorStop(0.35, "#ffffff08");
      q.addColorStop(1, "#ffffff40");
      g.strokeStyle = q;
      g.lineWidth = S * 0.035;
      shape(g, S, r);
      g.stroke();
    }
    if (layer != "symbol") fillBg(g, S, bg, adj);
    if (layer != "bg") {
      const [bx, by, bw, bh] = Y.box,
        U = S * (o.size ?? m.size ?? 0.7),
        k = U / Math.max(bw, bh),
        z = S / (o.dpr || 1),
        cx = S * (0.5 + (m.x || 0)),
        cy = S * (0.5 + (m.y || 0));
      g.translate(cx, cy);
      if (m.rot) g.rotate((m.rot * Math.PI) / 180);
      const X = -bx * k - (bw * k) / 2,
        Yy = -by * k - (bh * k) / 2,
        w = N * k;
      g.imageSmoothingQuality = "high";
      /* step down for tiny sizes so fine lines do not alias */
      const down = (im) => {
        let iw = N;
        if (ink) im = tinted(im, ink);
        while (iw * 0.5 > w && iw > 48) {
          const h = mk(iw >> 1),
            hg = h.getContext("2d");
          hg.imageSmoothingQuality = "high";
          hg.drawImage(im, 0, 0, iw >> 1, iw >> 1);
          im = h;
          iw >>= 1;
        }
        return im;
      };
      const one = (im, gl, l, r) => {
        const pt = (q, X_, Y_, a = 1) => {
          if (l) {
            g.save();
            g.globalAlpha = a;
            put(g, r, o.op1 ? { ...l, op: 1 } : l, w, U, X_, Y_, q);
            g.restore();
          } else {
            g.globalAlpha = a;
            g.drawImage(q, X_, Y_, w, w);
            g.globalAlpha = 1;
          }
        };
        if (gl && layer != "symbol-plain") {
          g.save();
          if (l) {
            const k = w / N,
              x = X + r.cx * k,
              y = Yy + r.cy * k;
            g.translate(x + (l.x || 0) * U, y + (l.y || 0) * U);
            if (l.rot) g.rotate((l.rot * Math.PI) / 180);
            g.scale((l.size || 1) * (l.flip ? -1 : 1), l.size || 1);
            g.translate(-x, -y);
          }
          const op = l?.op ?? 1;
          g.globalAlpha = Math.min(1, gl * 0.9) * op;
          soft(g, im, X, Yy, w, S * 0.022);
          g.globalAlpha = Math.min(1, gl * 0.55) * op;
          soft(g, im, X, Yy, w, S * 0.05);
          g.restore();
        }
        if (layer != "glow") {
          const tk = m.small && z <= 32 ? ((m.small * S) / z) * 0.42 : 0;
          if (tk)
            for (let a = 0; a < 8; a++)
              pt(im, X + Math.cos((a * Math.PI) / 4) * tk, Yy + Math.sin((a * Math.PI) / 4) * tk);
          pt(im, X, Yy);
        }
      };
      if (LA) for (const { l, r } of LA) one(down(r.c), flatG ? 0 : (l.glow ?? glow), l, r);
      else one(down(sym), flatG ? 0 : glow);
    }
    g.restore();
  }

  /* how much of an icon stands out from what is behind it, 0 to 1, measured on the drawn pixels */
  async function seen(m, back, z = 16, o = {}) {
    const c = mk(z * 2);
    await draw(c, m, { dpr: 2, ...o });
    return seenOn(c, back);
  }
  function seenOn(c, back) {
    const g = c.getContext("2d", { willReadFrequently: true }),
      d = g.getImageData(0, 0, c.width, c.height).data,
      b = rgb(back),
      kb = ok(...b);
    let n = 0;
    for (let i = 0; i < d.length; i += 4) {
      const a = d[i + 3] / 255;
      if (a < 0.05) continue;
      if (
        de(ok(d[i] * a + b[0] * (1 - a), d[i + 1] * a + b[1] * (1 - a), d[i + 2] * a + b[2] * (1 - a)), kb) >
        0.14
      )
        n++;
    }
    return n / (c.width * c.height);
  }
  /* how clearly the symbol stands out from its own background at a size */
  async function inner(m, z = 16) {
    const a = mk(z * 2),
      b = mk(z * 2);
    await draw(a, m, { dpr: 2, round: 0 });
    await draw(b, m, { dpr: 2, round: 0, layer: "bg" });
    const p = a.getContext("2d").getImageData(0, 0, z * 2, z * 2).data,
      q = b.getContext("2d").getImageData(0, 0, z * 2, z * 2).data;
    const v = [];
    for (let i = 0; i < p.length; i += 4)
      v.push(de(ok(p[i], p[i + 1], p[i + 2]), ok(q[i], q[i + 1], q[i + 2])));
    v.sort((x, y) => y - x);
    return { peak: v[(v.length * 0.06) | 0], share: v.filter((x) => x > 0.22).length / v.length };
  }

  /* zip, stored without compression */
  const CT = new Uint32Array(256).map((_, n) => {
    for (let k = 0; k < 8; k++) n = n & 1 ? 0xedb88320 ^ (n >>> 1) : n >>> 1;
    return n;
  });
  const crc = (u) => {
    let c = ~0;
    for (const b of u) c = CT[(c ^ b) & 255] ^ (c >>> 8);
    return ~c >>> 0;
  };
  function zip(files) {
    const en = new TextEncoder(),
      parts = [],
      cd = [];
    let off = 0;
    for (const [name, data] of files) {
      const n = en.encode(name),
        u = typeof data == "string" ? en.encode(data) : data,
        c = crc(u),
        h = (sig, extra) => {
          const b = new DataView(new ArrayBuffer(sig == 0x04034b50 ? 30 : 46));
          b.setUint32(0, sig, true);
          let p = 4;
          if (sig != 0x04034b50) {
            b.setUint16(p, 20, true);
            p += 2;
          }
          b.setUint16(p, 20, true);
          b.setUint16(p + 2, 0x800, true);
          b.setUint16(p + 8, 0x5d9e, true);
          b.setUint32(p + 10, c, true);
          b.setUint32(p + 14, u.length, true);
          b.setUint32(p + 18, u.length, true);
          b.setUint16(p + 22, n.length, true);
          if (extra != null) b.setUint32(42, extra, true);
          return new Uint8Array(b.buffer);
        };
      parts.push(h(0x04034b50), n, u);
      cd.push(h(0x02014b50, off), n);
      off += 30 + n.length + u.length;
    }
    const cs = cd.reduce((a, b) => a + b.length, 0),
      e = new DataView(new ArrayBuffer(22));
    e.setUint32(0, 0x06054b50, true);
    e.setUint16(8, files.length, true);
    e.setUint16(10, files.length, true);
    e.setUint32(12, cs, true);
    e.setUint32(16, off, true);
    return new Blob([...parts, ...cd, new Uint8Array(e.buffer)], { type: "application/zip" });
  }
  const png = async (m, z, o) => {
    const c = mk(z);
    await draw(c, m, o);
    const blob = await new Promise((r) => c.toBlob(r, "image/png"));
    if (!blob) throw Error("PNG encoding failed");
    return new Uint8Array(await blob.arrayBuffer());
  };
  return {
    N,
    url,
    load,
    split,
    getSplit,
    getSym,
    layerCv,
    splitLayer,
    stampShape,
    layersFor,
    palette,
    colName,
    assign,
    touched,
    draw,
    seen,
    seenOn,
    inner,
    LOOKS,
    contrast,
    mix,
    hex,
    rgb,
    ok,
    de,
    lum,
    zip,
    png,
    mk,
    shape,
    fillBg,
  };
})();
