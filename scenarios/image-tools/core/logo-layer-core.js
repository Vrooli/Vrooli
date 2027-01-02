/**
 * Browser operation for image-tools. Split an icon into an editable gradient
 * and a foreground, then partition the foreground by colour or connectivity.
 * Persist only the source and layer selectors. The component seed offsets are
 * part of the format, so v1 always analyses a 1024 by 1024 raster.
 */
export function createLogoLayers({ resolve = (src) => src, separate } = {}) {
  const N = 1024,
    clamp = (v, a = 0, b = 1) => (v < a ? a : v > b ? b : v),
    mk = (w, h = w) => {
      if (typeof document === "undefined") return new OffscreenCanvas(w, h);
      const c = document.createElement("canvas");
      c.width = w;
      c.height = h;
      return c;
    };
  const LIN = new Float32Array(256).map((_, i) => {
    i /= 255;
    return i <= 0.04045 ? i / 12.92 : ((i + 0.055) / 1.055) ** 2.4;
  });
  const hex = (c) =>
    "#" +
    c
      .slice(0, 3)
      .map((v) =>
        Math.round(clamp(v, 0, 255))
          .toString(16)
          .padStart(2, "0"),
      )
      .join("");
  const rgb = (h) => {
    h = h.replace("#", "");
    if (h.length == 3) h = [...h].map((x) => x + x).join("");
    return [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16));
  };
  const ok = (r, g, b) => {
    const q = (v) => (v <= 0 ? 0 : v >= 255 ? 1 : LIN[v | 0]),
      R = q(r),
      G = q(g),
      B = q(b),
      l = Math.cbrt(0.4122214708 * R + 0.5363325363 * G + 0.0514459929 * B),
      m = Math.cbrt(0.2119034982 * R + 0.6806995451 * G + 0.1073969566 * B),
      s = Math.cbrt(0.0883024619 * R + 0.2817188376 * G + 0.6299787005 * B);
    return [
      0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
      1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
      0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
    ];
  };
  const de = (a, b) => Math.hypot(a[0] - b[0], a[1] - b[1], a[2] - b[2]);
  const lum = (h) => {
      const [r, g, b] = rgb(h);
      return 0.2126 * LIN[r] + 0.7152 * LIN[g] + 0.0722 * LIN[b];
    },
    contrast = (a, b) => {
      a = lum(a);
      b = lum(b);
      return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
    };
  const mix = (a, b, t) => {
    a = rgb(a);
    b = rgb(b);
    return hex(a.map((v, i) => v + (b[i] - v) * t));
  };
  // Keep only the current working set. In particular, do not retain every
  // intermediate mask produced as the tolerance slider moves.
  function memo(limit) {
    const values = new Map();
    return (key, compute) => {
      if (values.has(key)) {
        const hit = values.get(key);
        values.delete(key);
        values.set(key, hit);
        return hit;
      }
      if (values.size >= limit) values.delete(values.keys().next().value);
      const work = compute();
      values.set(key, work);
      work.catch(() => {
        if (values.get(key) === work) values.delete(key);
      });
      return work;
    };
  }
  const imgs = memo(24);

  const url = resolve;
  const load = (src) =>
    imgs(
      src,
      () =>
        new Promise((r, j) => {
          const i = new Image(),
            u = url(src);
          if (!u.startsWith("data:")) i.crossOrigin = "anonymous";
          i.onload = () => r(i);
          i.onerror = () => {
            j(Error("Unable to decode the logo image"));
          };
          i.src = u;
        }),
    );

  /* least squares fit of colour = a + b·x + c·y (or a + b·r + c·r²) over chosen pixels */
  function fit(d, idx, basis) {
    const A = new Float64Array(9),
      B = new Float64Array(9);
    for (const i of idx) {
      const v = basis((i % N) / N, ((i / N) | 0) / N);
      for (let r = 0; r < 3; r++) {
        for (let c = 0; c < 3; c++) A[r * 3 + c] += v[r] * v[c];
        for (let k = 0; k < 3; k++) B[r * 3 + k] += v[r] * d[i * 4 + k];
      }
    }
    for (let k = 0; k < 3; k++) A[k * 4] += 1e-6;
    for (let p = 0; p < 3; p++) {
      let m = p;
      for (let r = p + 1; r < 3; r++) if (Math.abs(A[r * 3 + p]) > Math.abs(A[m * 3 + p])) m = r;
      for (let c = 0; c < 3; c++) {
        [A[p * 3 + c], A[m * 3 + c]] = [A[m * 3 + c], A[p * 3 + c]];
        [B[p * 3 + c], B[m * 3 + c]] = [B[m * 3 + c], B[p * 3 + c]];
      }
      const q = A[p * 4] || 1e-9;
      for (let c = 0; c < 3; c++) {
        A[p * 3 + c] /= q;
        B[p * 3 + c] /= q;
      }
      for (let r = 0; r < 3; r++)
        if (r != p) {
          const f = A[r * 3 + p];
          for (let c = 0; c < 3; c++) {
            A[r * 3 + c] -= f * A[p * 3 + c];
            B[r * 3 + c] -= f * B[p * 3 + c];
          }
        }
    }
    return (x, y) => {
      const v = basis(x, y);
      return [0, 1, 2].map((k) => v[0] * B[k] + v[1] * B[3 + k] + v[2] * B[6 + k]);
    };
  }
  const LINB = (x, y) => [1, x - 0.5, y - 0.5],
    RADB = (x, y) => {
      const r = Math.hypot(x - 0.5, y - 0.5);
      return [1, r, r * r];
    };
  function label(mask) {
    const L = new Int32Array(N * N).fill(-1),
      parts = [],
      st = new Int32Array(N * N);
    for (let s = 0; s < N * N; s++) {
      if (!mask[s] || L[s] >= 0) continue;
      const id = parts.length;
      let n = 0,
        p = 0,
        x0 = N,
        x1 = 0,
        y0 = N,
        y1 = 0;
      st[p++] = s;
      L[s] = id;
      while (p) {
        const i = st[--p],
          x = i % N,
          y = (i / N) | 0;
        n++;
        x < x0 && (x0 = x);
        x > x1 && (x1 = x);
        y < y0 && (y0 = y);
        y > y1 && (y1 = y);
        for (let dy = -1; dy < 2; dy++)
          for (let dx = -1; dx < 2; dx++) {
            const X = x + dx,
              Y = y + dy;
            if (X < 0 || Y < 0 || X >= N || Y >= N) continue;
            const j = Y * N + X;
            if (mask[j] && L[j] < 0) {
              L[j] = id;
              st[p++] = j;
            }
          }
      }
      parts.push({ n, x0, x1, y0, y1, seed: s });
    }
    // A scan starts at a boundary pixel. Persist an interior point instead
    // so antialiasing or a small change in tolerance does not lose a piece.
    for (let i = 0; i < L.length; i++) {
      if (L[i] < 0) continue;
      const part = parts[L[i]];
      const centerDistance = (2 * (i % N) - part.x0 - part.x1) ** 2 + (2 * Math.floor(i / N) - part.y0 - part.y1) ** 2;
      if (centerDistance >= (part.distance ?? Infinity)) continue;
      if (L[i - 1] !== L[i] || L[i + 1] !== L[i] || L[i - N] !== L[i] || L[i + N] !== L[i]) continue;
      part.distance = centerDistance;
      part.seed = i;
    }
    return { L, parts };
  }

  /* returns {rgba, bg, pal, parts, labels, notes, score} */
  function split(img, o = {}) {
    const tol = o.tol ?? 1,
      c = mk(N),
      g = c.getContext("2d", { willReadFrequently: true });
    g.drawImage(img, 0, 0, N, N);
    let D = g.getImageData(0, 0, N, N),
      d = D.data;
    const notes = [];
    const op = () => {
      let n = 0;
      for (let i = 3; i < d.length; i += 4) n += d[i] > 200;
      return n / (N * N);
    };
    let cover = op();
    const at = (x, y) => {
      const i = (((y * N) | 0) * N + ((x * N) | 0)) * 4;
      return [d[i], d[i + 1], d[i + 2], d[i + 3]];
    };
    const edgeMid = [at(0.5, 0.02), at(0.02, 0.5), at(0.98, 0.5), at(0.5, 0.98)].filter(
      (p) => p[3] > 200,
    ).length;
    if (cover < 0.72 && edgeMid < 3) {
      const out = new Uint8ClampedArray(d);
      notes.push("Already on a clear background");
      return finish(out, null, 1);
    }
    /* a tile sitting on a plain page: crop to it */
    const cr = [at(0.01, 0.01), at(0.99, 0.01), at(0.01, 0.99), at(0.99, 0.99)],
      k0 = cr.map((p) => ok(...p));
    if (cr.every((p) => p[3] > 200) && k0.every((q) => de(q, k0[0]) < 0.05)) {
      const pg = k0[0],
        line = (fx, fy) => {
          for (let t = 0; t < N * 0.3; t++) {
            const [x, y] = [fx(t), fy(t)],
              i = (y * N + x) * 4;
            if (de(ok(d[i], d[i + 1], d[i + 2]), pg) > 0.16) return t;
          }
          return 0;
        },
        m = N >> 1,
        L = line(
          (t) => t,
          () => m,
        ),
        Rr = line(
          (t) => N - 1 - t,
          () => m,
        ),
        T = line(
          () => m,
          (t) => t,
        ),
        B = line(
          () => m,
          (t) => N - 1 - t,
        );
      const inn = ok(...at((L + 6) / N, 0.5)),
        big = Math.min(L, Rr, T, B) > N * 0.03 && Math.max(L, Rr, T, B) < N * 0.28 && de(inn, pg) > 0.16;
      const bl = [
        at((L + N * 0.04) / N, 0.3),
        at((L + N * 0.04) / N, 0.7),
        at(1 - (Rr + N * 0.04) / N, 0.3),
        at(1 - (Rr + N * 0.04) / N, 0.7),
      ].map((p) => ok(...p));
      if (big && bl.every((q) => de(q, pg) > 0.16)) {
        const s = img.width / N,
          S = img.height / N,
          c2 = mk(N),
          g2 = c2.getContext("2d", { willReadFrequently: true });
        const pad = 3;
        g2.drawImage(
          img,
          (L + pad) * s,
          (T + pad) * S,
          (N - L - Rr - 2 * pad) * s,
          (N - T - B - 2 * pad) * S,
          0,
          0,
          N,
          N,
        );
        D = g2.getImageData(0, 0, N, N);
        d = D.data;
        notes.push("Found the icon on a plain page and cropped to it");
        cover = op();
      }
    }
    const inside = (i) => {
      const x = i % N,
        y = (i / N) | 0,
        m = N * 0.018,
        r = N * 0.24;
      if (d[i * 4 + 3] < 200 || x < m || y < m || x >= N - m || y >= N - m) return false;
      const cx = x < r ? r - x : x > N - r ? x - N + r : 0,
        cy = y < r ? r - y : y > N - r ? y - N + r : 0;
      return !(cx && cy && Math.hypot(cx, cy) > r - m);
    };
    const IN = new Uint8Array(N * N),
      K = new Float32Array(N * N * 3);
    for (let i = 0; i < N * N; i++) {
      IN[i] = inside(i);
      const q = ok(d[i * 4], d[i * 4 + 1], d[i * 4 + 2]);
      K[i * 3] = q[0];
      K[i * 3 + 1] = q[1];
      K[i * 3 + 2] = q[2];
    }
    /* background = everything you can reach by small colour steps, starting from the commonest colour near the rim */
    const Bl = new Float32Array(N * N * 3);
    for (let y = 1; y < N - 1; y++)
      for (let x = 1; x < N - 1; x++) {
        const i = y * N + x;
        for (let k = 0; k < 3; k++) {
          let v = 0;
          for (let q = -1; q < 2; q++)
            v += K[(i - N + q) * 3 + k] + K[(i + q) * 3 + k] + K[(i + N + q) * 3 + k];
          Bl[i * 3 + k] = v / 9;
        }
      }
    const D3 = (i, j) =>
      Math.hypot(Bl[i * 3] - Bl[j * 3], Bl[i * 3 + 1] - Bl[j * 3 + 1], Bl[i * 3 + 2] - Bl[j * 3 + 2]);
    const flat = (i) => D3(i - 2, i + 2) + D3(i - 2 * N, i + 2 * N);
    const bins = {};
    let tot = 0;
    for (let y = 4; y < N - 4; y += 2)
      for (let x = 4; x < N - 4; x += 2) {
        const i = y * N + x;
        if (!IN[i]) continue;
        tot++;
        if (flat(i) > 0.05) continue;
        const m = Math.min(x, y, N - x, N - y) / N,
          w = m > 0.04 && m < 0.2 ? 4 : 0.5,
          k =
            ((Bl[i * 3] * 12) | 0) +
            "," +
            (((Bl[i * 3 + 1] + 0.4) * 14) | 0) +
            "," +
            (((Bl[i * 3 + 2] + 0.4) * 14) | 0),
          q = (bins[k] ??= [0, []]);
        q[0] += w;
        q[1].push(i);
      }
    const top = Object.values(bins).sort((a, b) => b[0] - a[0])[0];
    const F = new Uint8Array(N * N),
      st = new Int32Array(N * N);
    let sp = 0,
      share = 0;
    if (top)
      for (const i of top[1])
        if (!F[i]) {
          F[i] = 1;
          st[sp++] = i;
        }
    while (sp) {
      const i = st[--sp];
      share++;
      for (const j of [i - 1, i + 1, i - N, i + N])
        if (!F[j] && IN[j] && D3(i, j) < 0.011 && flat(j) < 0.085) {
          F[j] = 1;
          st[sp++] = j;
        }
    }
    share /= IN.reduce((a, b) => a + b, 0) || 1;
    /* smooth field on a coarse grid, holes filled from their neighbours */
    const G = 48,
      cs = N / G,
      Fd = new Float32Array(G * G * 3),
      W = new Float32Array(G * G);
    for (let i = 0; i < N * N; i++)
      if (F[i]) {
        const c = ((((i / N) | 0) / cs) | 0) * G + (((i % N) / cs) | 0);
        W[c]++;
        for (let k = 0; k < 3; k++) Fd[c * 3 + k] += d[i * 4 + k];
      }
    const known = new Uint8Array(G * G);
    const mean = [0, 0, 0];
    let mw = 0;
    for (let c = 0; c < G * G; c++)
      if (W[c] >= 6) {
        known[c] = 1;
        for (let k = 0; k < 3; k++) {
          mean[k] += Fd[c * 3 + k];
          Fd[c * 3 + k] /= W[c];
        }
        mw += W[c];
      }
    for (let c = 0; c < G * G; c++)
      if (!known[c]) for (let k = 0; k < 3; k++) Fd[c * 3 + k] = mean[k] / (mw || 1);
    for (let t = 0; t < 260; t++)
      for (let c = 0; c < G * G; c++) {
        if (known[c] && t < 250) continue;
        const x = c % G,
          y = (c / G) | 0;
        for (let k = 0; k < 3; k++) {
          const v =
            (Fd[(x ? c - 1 : c) * 3 + k] +
              Fd[(x < G - 1 ? c + 1 : c) * 3 + k] +
              Fd[(y ? c - G : c) * 3 + k] +
              Fd[(y < G - 1 ? c + G : c) * 3 + k]) /
            4;
          Fd[c * 3 + k] = known[c] ? Fd[c * 3 + k] * 0.6 + v * 0.4 : v;
        }
      }
    const field = (x, y) => {
      const u = clamp(x / cs - 0.5, 0, G - 1.001),
        v = clamp(y / cs - 0.5, 0, G - 1.001),
        a = u | 0,
        b = v | 0,
        p = u - a,
        q = v - b,
        c = b * G + a;
      return [0, 1, 2].map(
        (k) =>
          (Fd[c * 3 + k] * (1 - p) + Fd[c * 3 + 3 + k] * p) * (1 - q) +
          (Fd[(c + G) * 3 + k] * (1 - p) + Fd[(c + G) * 3 + 3 + k] * p) * q,
      );
    };
    const B3 = new Float32Array(N * N * 3),
      dist = new Float32Array(N * N),
      solid = [];
    for (let i = 0; i < N * N; i++) {
      if (!IN[i]) continue;
      const b = field(i % N, (i / N) | 0);
      B3[i * 3] = b[0];
      B3[i * 3 + 1] = b[1];
      B3[i * 3 + 2] = b[2];
      const q = ok(...b);
      dist[i] = Math.hypot(q[0] - K[i * 3], q[1] - K[i * 3 + 1], q[2] - K[i * 3 + 2]);
    }
    let far = 0;
    {
      const v = [];
      for (let i = 0; i < N * N; i += 7) if (IN[i] && dist[i] > 0.08) v.push(dist[i]);
      v.sort((a, b) => b - a);
      far = v[(v.length * 0.25) | 0] || 0.2;
    }
    for (let i = N * 3; i < N * N - N * 3; i += 2)
      if (IN[i] && dist[i] > Math.max(0.12, far * 0.55) && flat(i) < 0.09)
        solid.push([d[i * 4], d[i * 4 + 1], d[i * 4 + 2]]);
    if (solid.length < 60)
      for (let i = 0; i < N * N; i++)
        if (IN[i] && dist[i] > Math.max(0.1, far * 0.8)) solid.push([d[i * 4], d[i * 4 + 1], d[i * 4 + 2]]);
    const pal0 = palette(solid).map(rgb);
    /* each pixel is background mixed with one of the logo's own colours; what does not fit that keeps its own colour */
    const out = new Uint8ClampedArray(N * N * 4),
      al = new Float32Array(N * N),
      cut = clamp(0.26 * tol, 0, 0.8);
    for (let i = 0; i < N * N; i++) {
      if (!IN[i] || dist[i] < 0.018) continue;
      const r = d[i * 4] - B3[i * 3],
        g = d[i * 4 + 1] - B3[i * 3 + 1],
        b = d[i * 4 + 2] - B3[i * 3 + 2];
      let bt = 0,
        be = 1e9,
        bp = null;
      for (const p of pal0) {
        const x = p[0] - B3[i * 3],
          y = p[1] - B3[i * 3 + 1],
          z = p[2] - B3[i * 3 + 2],
          t = clamp((r * x + g * y + b * z) / (x * x + y * y + z * z + 1)),
          e = Math.hypot(r - t * x, g - t * y, b - t * z) + t * 2;
        if (e < be) {
          be = e;
          bt = t;
          bp = p;
        }
      }
      const own = clamp((be - 34) / 40),
        s = clamp((dist[i] - 0.05) / 0.1),
        a0 = bp ? bt * (1 - own) + s * own : s,
        a = clamp((a0 - cut) / (Math.max(0.5, 0.92) - cut));
      al[i] = a;
      if (a <= 0.01) continue;
      for (let k = 0; k < 3; k++)
        out[i * 4 + k] = (bp ? bp[k] * (1 - own) : 0) + d[i * 4 + k] * (bp ? own : 1);
      out[i * 4 + 3] = a * 255;
    }
    /* drop dust, and the tile's own rim, without touching the symbol */
    const hard = new Uint8Array(N * N);
    for (let i = 0; i < N * N; i++) hard[i] = al[i] > 0.3;
    const { L: LB, parts } = label(hard);
    let edge = 0;
    const kill = new Uint8Array(parts.length),
      rim = N * 0.085;
    const inBand = (p, r) => p.x1 < r || p.y1 < r || p.x0 > N - r || p.y0 > N - r;
    parts.forEach((p, j) => {
      const w = p.x1 - p.x0,
        h = p.y1 - p.y0,
        t = (p.x0 < rim) + (p.y0 < rim) + (p.x1 > N - rim) + (p.y1 > N - rim),
        fill = p.n / ((w + 1) * (h + 1));
      if (p.n < N * N * 0.00016) kill[j] = 1;
      else if (o.edge !== false && t) {
        if (inBand(p, N * 0.12)) {
          kill[j] = 1;
          edge++;
        } else if (t >= 3 && fill < 0.3) {
          kill[j] = 2;
          edge++;
        }
      }
    });
    if (kill.some((k) => k == 2)) {
      const h2 = new Uint8Array(N * N);
      for (let i = 0; i < N * N; i++) {
        const x = i % N,
          y = (i / N) | 0;
        h2[i] = LB[i] >= 0 && kill[LB[i]] == 2 && !(x < rim || y < rim || x > N - rim || y > N - rim);
      }
      const r = label(h2);
      r.parts.forEach((p) => {
        p.dead = inBand(p, N * 0.16) || p.n < N * N * 0.0002;
      });
      for (let i = 0; i < N * N; i++) if (r.L[i] >= 0 && r.parts[r.L[i]].dead) out[i * 4 + 3] = 0;
    }
    for (let i = 0; i < N * N; i++) {
      const x = i % N,
        y = (i / N) | 0,
        inRim = x < rim || y < rim || x > N - rim || y > N - rim,
        l = LB[i];
      if (l >= 0) {
        if (kill[l] == 1 || (kill[l] == 2 && inRim)) out[i * 4 + 3] = 0;
      } else if (edge && inRim) out[i * 4 + 3] = 0;
      else if (out[i * 4 + 3]) {
        let near = 0;
        for (let Y = Math.max(0, y - 3); Y <= Math.min(N - 1, y + 3) && !near; Y++)
          for (let X = Math.max(0, x - 3); X <= Math.min(N - 1, x + 3); X++) {
            const q = LB[Y * N + X];
            if (q >= 0 && !kill[q]) {
              near = 1;
              break;
            }
          }
        if (!near && tol >= 0.9) out[i * 4 + 3] = 0;
      }
    }
    if (edge) notes.push("Trimmed the glow around the tile edge");
    /* describe the field as one gradient */
    const cells = [];
    for (let y = 0; y < G; y += 1)
      for (let x = 0; x < G; x += 1) {
        const i = (((y + 0.5) * cs) | 0) * N + (((x + 0.5) * cs) | 0);
        if (IN[i] && known[y * G + x]) cells.push(i);
      }
    const dd = {};
    let best;
    {
      const q = new Float32Array(N * N * 4);
      for (const i of cells) {
        q[i * 4] = B3[i * 3];
        q[i * 4 + 1] = B3[i * 3 + 1];
        q[i * 4 + 2] = B3[i * 3 + 2];
      }
      for (const [kind, ba] of [
        ["linear", LINB],
        ["radial", RADB],
      ]) {
        const f = fit(q, cells, ba);
        let e = 0;
        for (const i of cells) {
          const c = f((i % N) / N, ((i / N) | 0) / N);
          e += de(ok(...c), ok(q[i * 4], q[i * 4 + 1], q[i * 4 + 2]));
        }
        e /= cells.length || 1;
        const sc = -e - (kind == "radial" ? 0.004 : 0);
        if (!best || sc > best.sc) best = { kind, f, sc, e, share };
      }
    }
    const f = best.f;
    let bg;
    if (best.kind == "linear") {
      const a = f(0.5, 0.5),
        bx = f(1, 0.5).map((v, k) => v - a[k]),
        by = f(0.5, 1).map((v, k) => v - a[k]);
      let k = 0,
        m = -1;
      for (let q = 0; q < 3; q++) {
        const s = Math.hypot(bx[q], by[q]);
        if (s > m) {
          m = s;
          k = q;
        }
      }
      if (m < 2.5) bg = { kind: "solid", a: hex(a), b: hex(a), ang: 180 };
      else {
        const an = Math.atan2(by[k], bx[k]),
          r = Math.abs(Math.cos(an)) / 2 + Math.abs(Math.sin(an)) / 2,
          p = (s) => f(0.5 + Math.cos(an) * r * s, 0.5 + Math.sin(an) * r * s);
        bg = {
          kind: "linear",
          a: hex(p(-1)),
          b: hex(p(1)),
          ang: Math.round(((an * 180) / Math.PI + 90 + 360) % 360),
        };
      }
    } else bg = { kind: "radial", a: hex(f(0.5, 0.5)), b: hex(f(0, 0.5)), ang: 180 };
    return finish(out, bg, share - best.e, best);
    function finish(out, bg, score, best) {
      const hard = new Uint8Array(N * N);
      let ink = 0;
      for (let i = 0; i < N * N; i++) {
        hard[i] = out[i * 4 + 3] > 76;
        ink += hard[i];
      }
      const { L, parts } = label(hard),
        px = [];
      for (let i = 0; i < N * N; i += 17)
        if (out[i * 4 + 3] > 225) px.push([out[i * 4], out[i * 4 + 1], out[i * 4 + 2]]);
      return {
        rgba: out,
        bg,
        pal: palette(px),
        labels: L,
        parts: parts.filter((p) => p.n > N * N * 0.0001),
        notes,
        ink: ink / (N * N),
        fitErr: best?.e ?? 0,
        share: best?.share ?? 1,
        score,
      };
    }
  }
  function palette(px) {
    if (!px.length) return [];
    const step = Math.max(1, (px.length / 3000) | 0),
      P = px.filter((_, i) => i % step == 0).map((p) => [...p, ...ok(...p)]);
    let C = [P[P.length >> 1]];
    while (C.length < 5) {
      let far = null,
        m = 0;
      for (const p of P) {
        const q = Math.min(...C.map((c) => de(c.slice(3), p.slice(3))));
        if (q > m) {
          m = q;
          far = p;
        }
      }
      if (m < 0.12) break;
      C.push(far);
    }
    for (let t = 0; t < 7; t++) {
      const S = C.map(() => [0, 0, 0, 0]);
      for (const p of P) {
        let b = 0,
          m = 9;
        C.forEach((c, i) => {
          const q = de(c.slice(3), p.slice(3));
          if (q < m) {
            m = q;
            b = i;
          }
        });
        S[b][0] += p[0];
        S[b][1] += p[1];
        S[b][2] += p[2];
        S[b][3]++;
      }
      C = C.map((c, i) => {
        const s = S[i];
        if (!s[3]) return c;
        const v = [s[0] / s[3], s[1] / s[3], s[2] / s[3]];
        return Object.assign([...v, ...ok(...v)], { n: s[3] });
      });
    }
    C = C.filter((c) => c.n > P.length * 0.035).sort((a, b) => b.n - a.n);
    const o = [];
    for (const c of C) if (!o.some((q) => de(q.slice(3), c.slice(3)) < 0.09)) o.push(c);
    return o.slice(0, 4).map((c) => hex(c));
  }

  const splits = memo(4),
    syms = memo(6);
  async function getSplit(m) {
    const k = m.src + "|" + (m.tol ?? 1) + "|" + (m.edge !== false);
    return splits(k, async () => {
      const image = await load(m.src);
      return separate ? separate(image, { tol: m.tol, edge: m.edge }) : split(image, m);
    });
  }
  function recolour(out, pal, rc = {}) {
    if (!Object.keys(rc || {}).length || !pal.length) return;
    const P = pal.map((h) => {
      const c = rgb(h);
      return { c, k: ok(...c), t: rc[h] ? rgb(rc[h]) : c };
    });
    for (let i = 0; i < out.length; i += 4)
      if (out[i + 3]) {
        const q = ok(out[i], out[i + 1], out[i + 2]);
        let W = 0,
          r = 0,
          g = 0,
          b = 0;
        for (const p of P) {
          const w = 1 / (de(q, p.k) ** 4 + 1e-6);
          W += w;
          r += w * (p.t[0] - p.c[0]);
          g += w * (p.t[1] - p.c[1]);
          b += w * (p.t[2] - p.c[2]);
        }
        out[i] = out[i] + r / W;
        out[i + 1] = out[i + 1] + g / W;
        out[i + 2] = out[i + 2] + b / W;
      }
  }
  /* the symbol on its own, after recolouring and removing pieces */
  async function getSym(m) {
    const k = JSON.stringify([m.src, m.tol, m.edge, m.recol, m.drop]);
    return syms(k, async () => {
      const s = await getSplit(m),
        out = new Uint8ClampedArray(s.rgba);
      if (m.drop?.length) {
        const dead = new Set(m.drop.map((i) => s.labels[i]));
        for (let i = 0; i < N * N; i++)
          if (dead.has(s.labels[i])) {
            const x = i % N,
              y = (i / N) | 0;
            for (let Y = Math.max(0, y - 3); Y <= Math.min(N - 1, y + 3); Y++)
              for (let X = Math.max(0, x - 3); X <= Math.min(N - 1, x + 3); X++) {
                const j = Y * N + X;
                if (s.labels[j] < 0 || dead.has(s.labels[j])) out[j * 4 + 3] = 0;
              }
          }
      }
      recolour(out, s.pal, m.recol);
      let x0 = N,
        x1 = 0,
        y0 = N,
        y1 = 0,
        sx = 0,
        sy = 0,
        n = 0;
      for (let i = 0; i < N * N; i++)
        if (out[i * 4 + 3] > 90) {
          const x = i % N,
            y = (i / N) | 0;
          x < x0 && (x0 = x);
          x > x1 && (x1 = x);
          y < y0 && (y0 = y);
          y > y1 && (y1 = y);
          sx += x;
          sy += y;
          n++;
        }
      const c = mk(N);
      c.getContext("2d").putImageData(new ImageData(out, N, N), 0, 0);
      if (!n) {
        x0 = y0 = 0;
        x1 = y1 = N;
      }
      return { c, box: [x0, y0, x1 - x0 + 1, y1 - y0 + 1], mass: n ? [sx / n, sy / n] : [N / 2, N / 2] };
    });
  }

  /* ---------- layers: a symbol can be one piece or many ----------
   m.layers lists them from the bottom up. Each says where its pixels come from:
   p: rules on the split symbol ({c:[colours]} {s:[pieces]} {n:[everything but these pieces]}), src: another picture, shape / text: drawn here, of: layers joined together.
   x,y (share of the symbol), size, rot, flip, op, glow, hide, tiny:false, recol apply to that layer alone. */
  const asg = memo(3),
    lays = memo(10);
  async function assign(m) {
    const k = m.src + "|" + (m.tol ?? 1) + "|" + (m.edge !== false);
    return asg(k, async () => {
      const s = await getSplit(m),
        A = s.rgba,
        P = s.pal.map((h) => ok(...rgb(h))),
        n = N * N;
      let col = new Uint8Array(n).fill(255);
      const pc = new Int32Array(n).fill(-1),
        q = new Int32Array(n);
      let a = 0,
        b = 0;
      for (let i = 0; i < n; i++) {
        if (!A[i * 4 + 3]) continue;
        const o = ok(A[i * 4], A[i * 4 + 1], A[i * 4 + 2]);
        let bd = 9;
        P.forEach((p, j) => {
          const d = de(o, p);
          if (d < bd) {
            bd = d;
            col[i] = j;
          }
        });
        if (s.labels[i] >= 0) {
          pc[i] = s.labels[i];
          q[b++] = i;
        }
      }
      /* the soft rim between two colours belongs to whichever has more of the neighbourhood */
      for (let t = 0; t < 2; t++) {
        const nx = col.slice();
        for (let y = 2; y < N - 2; y++)
          for (let x = 2; x < N - 2; x++) {
            const i = y * N + x;
            if (col[i] == 255) continue;
            const c = [0, 0, 0, 0, 0];
            for (let Y = -2; Y < 3; Y++)
              for (let X = -2; X < 3; X++) {
                const v = col[i + Y * N + X];
                if (v < 5) c[v] += A[(i + Y * N + X) * 4 + 3];
              }
            const m = c.indexOf(Math.max(...c));
            if (c[m] > c[col[i]] * 1.6) nx[i] = m;
          }
        col = nx;
      }
      while (a < b) {
        const i = q[a++],
          x = i % N,
          y = (i / N) | 0;
        for (const [X, Y] of [
          [x - 1, y],
          [x + 1, y],
          [x, y - 1],
          [x, y + 1],
        ]) {
          if (X < 0 || Y < 0 || X >= N || Y >= N) continue;
          const j = Y * N + X;
          if (pc[j] < 0 && A[j * 4 + 3]) {
            pc[j] = pc[i];
            q[b++] = j;
          }
        }
      }
      return { col, pc, s };
    });
  }
  /* turn a layer's rules into a test for one pixel. q narrows a rule to the separate pieces of that colour alone */
  const cps = memo(4);
  async function comps(m, p) {
    return cps(JSON.stringify([m.src, m.tol, m.edge, p]), async () => {
      const A = await assign(m),
        t = await rules(m, p),
        K = new Uint8Array(N * N),
        pc = new Int32Array(N * N).fill(-1),
        q = new Int32Array(N * N);
      for (let i = 0; i < N * N; i++) K[i] = A.s.rgba[i * 4 + 3] > 76 && t(i);
      const { L, parts } = label(K);
      let a = 0,
        b = 0;
      for (let i = 0; i < N * N; i++)
        if (L[i] >= 0) {
          pc[i] = L[i];
          q[b++] = i;
        }
      while (a < b) {
        const i = q[a++];
        for (const j of [i - 1, i + 1, i - N, i + N])
          if (j >= 0 && j < N * N && pc[j] < 0 && A.s.rgba[j * 4 + 3] && t(j)) {
            pc[j] = pc[i];
            q[b++] = j;
          }
      }
      return { L, pc, parts: parts.filter((p) => p.n > N * N * 0.00006) };
    });
  }
  async function rules(m, p) {
    const A = await assign(m),
      R = await Promise.all(
        p.map(async (r) => {
          if (r.c) return { c: new Set(r.c) };
          const o = r.q ? await comps(m, r.q) : { L: A.s.labels, pc: A.pc },
            k = r.s || r.n;
          return { pc: o.pc, no: !r.s, v: new Set(k.map((i) => o.L[i])) };
        }),
      );
    return (i) => R.every((r) => (r.c ? r.c.has(A.col[i]) : r.v.has(r.pc[i]) != r.no));
  }
  /* take one layer apart into its pieces */
  async function splitLayer(m, l) {
    if (l.of) return l.of.map((q) => ({ ...q }));
    if (!l.p) return null;
    const { parts } = await comps(m, l.p),
      P = [...parts].sort((a, b) => b.n - a.n);
    if (P.length < 2) return null;
    const top = P.slice(0, P.length > 6 ? 5 : 6),
      rest = P.length - top.length,
      o = top.map((p, i) => ({
        ...l,
        id: l.id + "." + p.seed,
        name: l.name + " " + (i + 1),
        p: [{ q: l.p, s: [p.seed] }],
      }));
    if (rest)
      o.push({
        ...l,
        id: l.id + ".r",
        name: l.name + ", the rest",
        p: [...l.p, { q: l.p, n: top.map((p) => p.seed) }],
      });
    else o[0].p = [...l.p, { q: l.p, n: top.slice(1).map((p) => p.seed) }];
    return o;
  }
  const stampShape = (g, k, S) => {
    const c = S / 2,
      r = S * 0.46;
    g.beginPath();
    if (k == "ring") {
      g.lineWidth = S * 0.11;
      g.arc(c, c, r - S * 0.055, 0, 7);
      return g.stroke();
    }
    if (k == "circle") g.arc(c, c, r, 0, 7);
    else if (k == "square") g.roundRect(c - r, c - r, 2 * r, 2 * r, S * 0.16);
    else if (k == "bar") g.roundRect(c - r, c - S * 0.09, 2 * r, S * 0.18, S * 0.09);
    else {
      const P =
        k == "triangle"
          ? [
              [0, -1],
              [0.92, 0.72],
              [-0.92, 0.72],
            ]
          : Array.from({ length: k == "spark" ? 8 : 10 }, (_, i) => {
              const a = -Math.PI / 2 + (i * Math.PI) / (k == "spark" ? 4 : 5),
                q = i % 2 ? (k == "spark" ? 0.3 : 0.46) : 1;
              return [Math.cos(a) * q, Math.sin(a) * q];
            });
      P.forEach(([x, y], i) => g[i ? "lineTo" : "moveTo"](c + x * r, c + y * r));
      g.closePath();
      g.lineJoin = "round";
      g.lineWidth = S * 0.05;
      g.stroke();
    }
    g.fill();
  };
  /* one layer on its own sheet, in the same place the symbol has it */
  /* up: the layers above it. Only fill hidden areas when explicitly requested. By default masks partition every source pixel exactly once. */
  async function layerCv(m, l, up = []) {
    up = l.p ? up.filter((q) => q.p).map((q) => q.p) : [];
    const k = JSON.stringify([
      up,
      l.fill,
      m.src,
      m.tol,
      m.edge,
      m.recol,
      m.drop,
      l.p,
      l.src,
      l.shape,
      l.text,
      l.font,
      l.ink,
      l.recol,
      l.of,
    ]);
    return lays(k, async () => {
      const c = mk(N),
        g = c.getContext("2d", { willReadFrequently: true }),
        Y = await getSym(m),
        [bx, by, bw, bh] = Y.box,
        mx = bx + bw / 2,
        my = by + bh / 2,
        un = Math.max(bw, bh) * 0.5;
      if (l.of)
        for (const q of l.of)
          if (!q.hide) put(g, await layerCv(m, q, l.of.slice(l.of.indexOf(q) + 1)), q, N, 2 * un, 0, 0);
      if (l.p) {
        const A = await assign(m),
          d = Y.c.getContext("2d").getImageData(0, 0, N, N),
          D = d.data,
          mine = await rules(m, l.p),
          ab = await Promise.all(up.map((p) => rules(m, p)));
        let F = [];
        const far = new Uint8Array(N * N),
          al = new Uint8Array(N * N);
        for (let i = 0; i < N * N; i++) {
          al[i] = D[i * 4 + 3];
          if (!al[i]) continue;
          if (mine(i)) far[i] = 1;
          else D[i * 4 + 3] = 0;
        }
        if (l.fill && ab.length) {
          for (let i = 0; i < N * N; i++) if (far[i] && al[i] > 150) F.push(i);
          const lim = Math.round(N * 0.12);
          for (let t = 2; t <= lim && F.length; t++) {
            const nx = [];
            for (const i of F)
              for (const j of [i - 1, i + 1, i - N, i + N])
                if (j >= 0 && j < N * N && !far[j] && al[j] && ab.some((f) => f(j))) {
                  far[j] = t;
                  D[j * 4] = D[i * 4];
                  D[j * 4 + 1] = D[i * 4 + 1];
                  D[j * 4 + 2] = D[i * 4 + 2];
                  D[j * 4 + 3] = al[j];
                  nx.push(j);
                }
            F = nx;
          }
        }
        g.putImageData(d, 0, 0);
      }
      if (l.src) {
        const q = await getSym({ src: l.src }),
          [x, y, w, h] = q.box,
          z = (2 * un) / Math.max(w, h);
        g.drawImage(q.c, mx - (x + w / 2) * z, my - (y + h / 2) * z, N * z, N * z);
      }
      if (l.shape) {
        g.save();
        g.translate(mx - un, my - un);
        g.fillStyle = g.strokeStyle = l.ink || "#ffffff";
        stampShape(g, l.shape, 2 * un);
        g.restore();
      }
      if (l.text) {
        g.fillStyle = l.ink || "#ffffff";
        g.font = `700 ${un * 2.3}px ${l.font || "Ui"}`;
        g.textAlign = "center";
        g.textBaseline = "alphabetic";
        const t = g.measureText(l.text);
        g.fillText(
          l.text,
          mx + (t.actualBoundingBoxLeft - t.actualBoundingBoxRight) / 2,
          my + (t.actualBoundingBoxAscent - t.actualBoundingBoxDescent) / 2,
        );
      }
      const D = g.getImageData(0, 0, N, N),
        px = [];
      let x0 = N,
        x1 = 0,
        y0 = N,
        y1 = 0,
        n = 0;
      for (let i = 0; i < N * N; i++) {
        if (D.data[i * 4 + 3] > 90) {
          const x = i % N,
            y = (i / N) | 0;
          x < x0 && (x0 = x);
          x > x1 && (x1 = x);
          y < y0 && (y0 = y);
          y > y1 && (y1 = y);
          n++;
          if (D.data[i * 4 + 3] > 225 && !(i % 17))
            px.push([D.data[i * 4], D.data[i * 4 + 1], D.data[i * 4 + 2]]);
        }
      }
      const pal = palette(px);
      if (l.recol && Object.keys(l.recol).length) {
        recolour(D.data, pal, l.recol);
        g.putImageData(D, 0, 0);
      }
      if (!n) {
        x0 = mx - 1;
        x1 = mx + 1;
        y0 = my - 1;
        y1 = my + 1;
      }
      return {
        c,
        pal,
        n,
        box: [x0, y0, x1 - x0 + 1, y1 - y0 + 1],
        cx: (x0 + x1 + 1) / 2,
        cy: (y0 + y1 + 1) / 2,
      };
    });
  }
  /* place a layer sheet: w is how wide the whole sheet is drawn, S how wide the whole symbol is (layers move with it), ox/oy the sheet's top left */
  function put(g, r, l, w, S, ox, oy, im = r.c) {
    const k = w / N,
      x = ox + r.cx * k,
      y = oy + r.cy * k;
    g.save();
    g.globalAlpha *= l.op ?? 1;
    g.translate(x + (l.x || 0) * S, y + (l.y || 0) * S);
    if (l.rot) g.rotate((l.rot * Math.PI) / 180);
    g.scale((l.size || 1) * (l.flip ? -1 : 1), l.size || 1);
    g.translate(-x, -y);
    g.drawImage(im, ox, oy, w, w);
    g.restore();
  }
  const HN = [
    [20, "Pink"],
    [48, "Red"],
    [78, "Orange"],
    [105, "Yellow"],
    [128, "Lime"],
    [162, "Green"],
    [190, "Teal"],
    [225, "Cyan"],
    [275, "Blue"],
    [312, "Violet"],
    [345, "Magenta"],
    [361, "Pink"],
  ];
  const colName = (h) => {
    const [l, a, b] = ok(...rgb(h)),
      c = Math.hypot(a, b),
      q = ((Math.atan2(b, a) * 180) / Math.PI + 360) % 360;
    if (c < 0.035) return l > 0.93 ? "White" : l > 0.75 ? "Pale grey" : l > 0.4 ? "Grey" : "Black";
    if (l > 0.9 && c < 0.09 && q > 50 && q < 110) return "Cream";
    return (l < 0.35 ? "Dark " : "") + HN.find((x) => q < x[0])[1][l < 0.35 ? "toLowerCase" : "toString"]();
  };
  /* layers nobody has changed are drawn as the one original symbol, to the pixel */
  const touched = (m) =>
    m.layers.some(
      (l) =>
        l.partition !== m.layers.length ||
        !l.p ||
        l.x ||
        l.y ||
        l.rot ||
        l.hide ||
        l.flip ||
        l.fill ||
        l.tiny === false ||
        (l.size ?? 1) != 1 ||
        (l.op ?? 1) != 1 ||
        l.glow != null ||
        Object.keys(l.recol || {}).length,
    ) || m.layers.some((l, i) => l.o != null && l.o != i);
  /* suggest layers. how: 'c' by colour, 'p' by piece, '' whichever suits. Untouched, they add up to exactly the same picture */
  async function layersFor(m, how = "") {
    const layers = await partition(m, how);
    return layers?.map((layer, o) => ({ ...layer, o, partition: layers.length })) ?? null;
  }
  async function partition(m, how) {
    const { s, col } = await assign(m),
      tot = s.parts.reduce((n, p) => n + p.n, 0) || 1,
      sh = s.pal.map((_, j) => {
        let n = 0;
        for (let i = 0; i < N * N; i++) n += col[i] == j && s.rgba[i * 4 + 3] > 76;
        return n / tot;
      }),
      cs = sh.map((v, j) => [v, j]).sort((a, b) => b[0] - a[0]),
      big = cs.filter((c) => c[0] > 0.012),
      small = cs.filter((c) => c[0] <= 0.012).map((c) => c[1]);
    const P = [...s.parts].sort((a, b) => b.n - a.n),
      byC = big.length > 1,
      byP = P.length > 1;
    if ((how == "c" && !byC) || (how == "p" && !byP) || (!byC && !byP)) return null;
    if (how == "c" || (!how && byC)) {
      const u = {};
      return big.map(([, j], i) => {
        let n = colName(s.pal[j]);
        u[n] = (u[n] || 0) + 1;
        if (u[n] > 1) n += " " + u[n];
        return { id: "c" + j, name: n, p: [{ c: i ? [j] : [j, ...small, 255] }] };
      });
    }
    const top = P.filter((p, i) => !i || p.n > tot * 0.02).slice(0, P.length > 6 ? 5 : 6),
      rest = P.length - top.length,
      where = (p) => {
        const x = (p.x0 + p.x1) / 2 / N,
          y = (p.y0 + p.y1) / 2 / N,
          Y = y < 0.4 ? "Top" : y > 0.6 ? "Bottom" : "",
          X = x < 0.4 ? "left" : x > 0.6 ? "right" : "";
        return (Y && X ? Y + " " + X : Y || (X ? cap1(X) : "Middle")) + " piece";
      },
      u = {},
      L = top.map((p, i) => {
        let n = i ? where(p) : "Largest piece";
        u[n] = (u[n] || 0) + 1;
        if (u[n] > 1) n += " " + u[n];
        return { id: "p" + p.seed, name: n, p: [{ s: [p.seed] }] };
      });
    if (rest > 0)
      L.push({
        id: "rest",
        name: rest == 1 ? "Small piece" : "Small pieces",
        p: [{ n: top.map((p) => p.seed) }],
      });
    else L[0].p = [{ n: top.slice(1).map((p) => p.seed) }];
    return L;
  }
  const cap1 = (s) => s[0].toUpperCase() + s.slice(1);

  return Object.freeze({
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
  });
}
