"use strict";
/* ---------- making the files ---------- */
const blobOf = async (c) => {
  const blob = await new Promise((resolve) => { c.toBlob(resolve, "image/png"); });
  if (!blob) throw Error("Could not encode the picture");
  return new Uint8Array(await blob.arrayBuffer());
};

// Unedited images go straight from their source to the output canvas. Only
// separate them if this file actually needs a mask or special appearance.
async function shotC(b, z, o = {}) {
  let m = look(b);
  if (!m) throw Error("Choose a logo before making pictures.");
  if (m.whole && (o.layer || o.look || o.fit)) m = exportModels.get(m) || await wholeModel(m);
  const c = Engine.mk(z),
    g = c.getContext("2d");
  if (o.pad) {
    const inner = await shotC(b, Math.round(z * o.pad), { ...o, pad: 0 });
    g.drawImage(inner, (z - inner.width) / 2, (z - inner.height) / 2);
    return c;
  }
  if ("h" in m) {
    house(c, { ...m, round: o.round ?? m.round }, o.layer || (o.look === "one" ? "symbol" : undefined));
    if (o.look === "one") {
      g.globalCompositeOperation = "source-in";
      g.fillStyle = o.ink || "#17191b";
      g.fillRect(0, 0, z, z);
      g.globalCompositeOperation = "source-over";
    }
  } else {
    await drawAny(c, m, {
      dpr: 1,
      ...o,
      size: o.fit ? (o.fit > 0.9 ? o.fit : Math.min(m.size || 1, o.fit)) : undefined,
    });
  }
  if (o.darkTab && Engine.seenOn(c, "#202124") < 0.1) {
    return shotC(b, z, { back: "#ffffff" });
  }
  if (o.back) {
    g.globalCompositeOperation = "destination-over";
    g.fillStyle = o.back;
    g.fillRect(0, 0, z, z);
    g.globalCompositeOperation = "source-over";
  }
  return c;
}

async function wide(b, W, H, o = {}) {
  const c = Engine.mk(W, H),
    g = c.getContext("2d"),
    k = o.k ?? kol(b),
    f = o.f || onK(k);
  const w = b.wd,
    n = w.up ? b.name.toUpperCase() : b.name,
    stack = w.lay === "stack",
    nameOnly = w.lay === "name";
  if (k) {
    g.fillStyle = k;
    g.fillRect(0, 0, W, H);
  }
  let s = H * (o.s || 0.2);
  const set = () => {
    g.font = `${w.w} ${s}px ${w.font}`;
    if ("letterSpacing" in g) g.letterSpacing = (s * w.track) / 100 + "px";
  };
  await document.fonts.load(`${w.w} 32px ${w.font}`, n);
  set();
  const size = () => (nameOnly ? 0 : s * (stack ? 2.3 : 1.5));
  const gap = () => (nameOnly ? 0 : s * w.gap);
  const width = () => g.measureText(n).width + (stack ? 0 : size() + gap());
  while (s > 1 && (width() > W * 0.86 || (stack && size() + gap() + s > H * 0.86))) {
    s *= 0.94;
    set();
  }
  const x = (W - width()) / 2;
  if (!nameOnly) {
    const i = await shotC(b, Math.max(1, Math.round(size())), o.io || (b.m ? symIo : {}));
    g.drawImage(i, stack ? (W - size()) / 2 : x, stack ? (H - size() - gap() - s) / 2 : (H - size()) / 2);
  }
  g.fillStyle = f;
  g.textBaseline = "middle";
  g.fillText(n, stack ? x : x + size() + gap(), (H + (stack ? size() + gap() : 0)) / 2 + s * 0.04);
  return c;
}
/* icon containers: the pictures are plain PNGs behind a short index */
const cat = (L) => {
  const o = new Uint8Array(L.reduce((n, a) => n + a.length, 0));
  let p = 0;
  for (const a of L) {
    o.set(a, p);
    p += a.length;
  }
  return o;
};
async function ico(b, Z) {
  const P = await Promise.all(Z.map(async (z) => blobOf(await shotC(b, z)))),
    h = new DataView(new ArrayBuffer(6 + 16 * Z.length));
  h.setUint16(2, 1, true);
  h.setUint16(4, Z.length, true);
  let at = h.byteLength;
  P.forEach((p, i) => {
    const o = 6 + i * 16;
    h.setUint8(o, Z[i] % 256);
    h.setUint8(o + 1, Z[i] % 256);
    h.setUint16(o + 4, 1, true);
    h.setUint16(o + 6, 32, true);
    h.setUint32(o + 8, p.length, true);
    h.setUint32(o + 12, at, true);
    at += p.length;
  });
  return cat([new Uint8Array(h.buffer), ...P]);
}
async function icns(b) {
  const L = [];
  for (const [t, z] of [
    ["ic11", 32],
    ["ic12", 64],
    ["ic07", 128],
    ["ic08", 256],
    ["ic09", 512],
    ["ic10", 1024],
  ]) {
    const p = await blobOf(await shotC(b, z, { pad: 0.82 })),
      h = new DataView(new ArrayBuffer(8));
    [...t].forEach((c, i) => h.setUint8(i, c.charCodeAt()));
    h.setUint32(4, p.length + 8);
    L.push(new Uint8Array(h.buffer), p);
  }
  const body = cat(L),
    h = new DataView(new ArrayBuffer(8));
  [..."icns"].forEach((c, i) => h.setUint8(i, c.charCodeAt()));
  h.setUint32(4, body.length + 8);
  return cat([new Uint8Array(h.buffer), body]);
}
/* a layered picture any design tool opens: header, one packed picture per layer, then the flat one */
async function psd(b) {
  const Z = 1024;
  let m = await showM(b);
  const L = [],
    hs = "h" in m,
    sh = async (n, o, op = 1) => {
      const c = Engine.mk(Z);
      if (hs) house(c, m, o.p);
      else await Engine.draw(c, m, { round: 0, ...o });
      L.push([n, c, op]);
    };
  if (hs) {
    await sh("Background", { p: "bg" });
    await sh("Mark", { p: "symbol" });
  } else {
    if (m.bg && m.bg.kind != "none") await sh("Background", { layer: "bg" });
    if (m.layers?.length)
      for (const l of m.layers)
        await sh(l.name, { layer: "symbol", shape: false, only: l.id }, l.hide ? 0 : 1);
    else await sh("Symbol", { layer: "symbol", shape: false });
  }
  const u = [],
    w = (v, n) => {
      for (let i = n - 1; i >= 0; i--) u.push((v >>> (i * 8)) & 255);
    },
    be = (v, n) => {
      const o = [];
      for (let i = n - 1; i >= 0; i--) o.push((v >>> (i * 8)) & 255);
      return o;
    };
  const pack = (r) => {
    const o = [];
    let i = 0;
    while (i < r.length) {
      let n = 1;
      while (i + n < r.length && n < 128 && r[i + n] == r[i]) n++;
      if (n > 2) {
        o.push(257 - n, r[i]);
        i += n;
      } else {
        let j = i;
        while (j < r.length && j - i < 128 && !(j + 2 < r.length && r[j] == r[j + 1] && r[j] == r[j + 2]))
          j++;
        o.push(j - i - 1);
        for (let k = i; k < j; k++) o.push(r[k]);
        i = j;
      }
    }
    return o;
  };
  const chan = (d, k) => {
    const cs = [],
      body = [];
    for (let y = 0; y < Z; y++) {
      const r = new Uint8Array(Z);
      for (let x = 0; x < Z; x++) r[x] = d[(y * Z + x) * 4 + k];
      const p = pack(r);
      cs.push(...be(p.length, 2));
      body.push(Uint8Array.from(p));
    }
    return cat([Uint8Array.from(cs), ...body]);
  };
  const px = (c) => c.getContext("2d").getImageData(0, 0, Z, Z).data,
    rec = [],
    img = [];
  for (const [n, c, op] of L) {
    const d = px(c),
      C = [3, 0, 1, 2].map((k) => chan(d, k)),
      nm = [...new TextEncoder().encode(n)].slice(0, 60),
      ps = [nm.length, ...nm];
    while (ps.length % 4) ps.push(0);
    const un = n.slice(0, 100).split(""),
      lu = [...be(un.length, 4), ...un.flatMap((q) => be(q.charCodeAt(), 2))];
    if (lu.length % 4) lu.push(0, 0);
    const ex = [
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      0,
      ...ps,
      ...[..."8BIMluni"].map((q) => q.charCodeAt()),
      ...be(lu.length, 4),
      ...lu,
    ];
    rec.push(
      ...be(0, 4),
      ...be(0, 4),
      ...be(Z, 4),
      ...be(Z, 4),
      ...be(4, 2),
      ...[65535, 0, 1, 2].flatMap((id, i) => [...be(id, 2), ...be(C[i].length + 2, 4)]),
      ...[..."8BIMnorm"].map((q) => q.charCodeAt()),
      255,
      0,
      op ? 0 : 2,
      0,
      ...be(ex.length, 4),
      ...ex,
    );
    for (const q of C) img.push(Uint8Array.of(0, 1), q);
  }
  let ln = 2 + rec.length + img.reduce((a, q) => a + q.length, 0);
  const pad = ln % 2;
  ln += pad;
  const flat = Engine.mk(Z);
  if (hs) house(flat, { ...m, round: 0 });
  else await Engine.draw(flat, m, { round: 0 });
  const fd = px(flat);
  w(0x38425053, 4);
  w(1, 2);
  w(0, 4);
  w(0, 2);
  w(4, 2);
  w(Z, 4);
  w(Z, 4);
  w(8, 2);
  w(3, 2);
  w(0, 4);
  w(0, 4);
  w(ln + 8, 4);
  w(ln, 4);
  w(-L.length, 2);
  const F = [0, 1, 2, 3].map((k) => chan(fd, k)),
    H2 = 2 * Z;
  return cat([
    Uint8Array.from(u),
    Uint8Array.from(rec),
    ...img,
    new Uint8Array(pad),
    Uint8Array.of(0, 0, 0, 0, 0, 1),
    ...F.map((f) => f.subarray(0, H2)),
    ...F.map((f) => f.subarray(H2)),
  ]);
}
const drawnSvg = async (b) => {
  const m = await showM(b),
    c = await shotC(b, 1024),
    g = "h" in m ? { w: 0, h: 0, cx: 50, cy: 50, rot: 0, r: 22.37 } : await gauge(m);
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-26 -14 152 132" width="1520" height="1320" font-family="Archivo,Arial,sans-serif" font-size="3.4" font-weight="600"><style>g{fill:none;stroke-width:.4}.gb{stroke:#3a9fd6}.gd{stroke:#3a9fd6;stroke-dasharray:1.200 1}.gr{stroke:#e0301c}.tr{fill:#c4260f}.tb{fill:#1c6d9c}</style><image href="${c.toDataURL()}" width="100" height="100"/>${linesSvg(g, { on: { size: 1, corner: 1, edge: 1, centre: 1 } })}</svg>`;
};
const MAKE = {
  psd,
  fin: (b) => showCanvas(b, 2048),
  apart: (b) => showCanvas(b, 2048, { ap: 1 }),
  lines: drawnSvg,
  ico: (b) => ico(b, [16, 32, 48]),
  ico2: (b) => ico(b, [16, 24, 32, 48, 64, 128, 256]),
  icns,
  link: (b) => wide(b, 1200, 630),
  banner: (b) => wide(b, 1024, 500),
  header: (b) => wide(b, 1500, 500),
  lock: (b) => wide(b, 2400, 900, { k: "", f: "#17191b", s: 0.32, io: {} }),
  lock1: (b) => wide(b, 2400, 900, { k: "", f: "#17191b", s: 0.32, io: plain }),
  manifest: (b) =>
    JSON.stringify(
      {
        name: b.name,
        short_name: b.name.slice(0, 12),
        description: b.line,
        theme_color: kol(b),
        background_color: b.cols.find((c) => c.r == "Background")?.h || "#ffffff",
        icons: [
          { src: "icon-192.png", sizes: "192x192", type: "image/png" },
          { src: "icon-512.png", sizes: "512x512", type: "image/png" },
          { src: "icon-maskable-512.png", sizes: "512x512", type: "image/png", purpose: "maskable" },
        ],
      },
      null,
      2,
    ),
  head: (b) =>
    `<link rel="icon" href="/favicon.ico" sizes="48x48">\n<link rel="icon" href="/icon-32.png" type="image/png" sizes="32x32" media="(prefers-color-scheme: light)">\n<link rel="icon" href="/icon-dark-32.png" type="image/png" sizes="32x32" media="(prefers-color-scheme: dark)">\n<link rel="apple-touch-icon" href="/apple-touch-icon.png">\n<link rel="manifest" href="/site.webmanifest">\n<meta name="theme-color" content="${kol(b)}">\n<meta property="og:title" content="${esc(b.name)}">\n<meta property="og:description" content="${esc(b.line)}">\n<meta property="og:image" content="https://YOUR-SITE/link-1200x630.png">\n`,
  plug: (b) =>
    JSON.stringify({ name: b.name, description: b.line, color: kol(b), icon: "icon-256.png" }, null, 2),
  cli: (b) => `${b.name}\n${b.line}\naccent ${b.cols.find((c) => c.r == "Accent")?.h || kol(b)}\n`,
  md: mdOf,
  tok: tokOf,
  readme,
};
function readme(b, plan) {
  const sections = plan.groups
    .map(({ title, files }) => {
      const rows = files
        .filter(([path]) => path !== "README.md")
        .map(
          ([path, size, purpose]) =>
            `- \`${path}\`${size ? ", " + size + " px" : ""} — ${purpose}`,
        );
      return rows.length ? "## " + title + "\n" + rows.join("\n") : "";
    })
    .filter(Boolean);
  return `# ${b.name}, ${isDraft(b) ? "draft" : "version " + b.ver}

For ${AUD[plan.audience][0].toLowerCase()}.${plan.files.some(([, size]) => size) ? " Use the supplied sizes to preserve detail in small icons." : ""}

${sections.join("\n\n")}

## Colours
${b.cols.map((c) => `- ${c.n} ${c.h}`).join("\n") || "None yet."}
`;
}
const make = async (b, f, plan) => {
  const o = f[3];
  if (typeof o == "string") {
    if (!Object.hasOwn(MAKE, o)) throw Error("Unknown file format.");
    const r = await MAKE[o](b, plan);
    return r instanceof HTMLCanvasElement ? blobOf(r) : r;
  }
  const opaque =
    /^(?:shops\/(?:app-store|google-play)|ios\/icon-|web\/apple-touch)/.test(
      f[0],
    );
  return blobOf(await shotC(b, f[1], opaque ? { back: kol(b), ...o } : o));
};
