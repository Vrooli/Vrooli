"use strict";
/* ---------- drawing ---------- */
const reg = new Map();
let rn = 0;
const HS = { v: "letters" };
function house(cv, h, part) {
  const S = cv.width,
    g = cv.getContext("2d"),
    v = h.v || HS.v,
    c = HUE[h.h],
    r = h.n;
  g.clearRect(0, 0, S, S);
  g.save();
  if (part != "symbol") {
    Engine.shape(g, S, h.round ?? 0.2237);
    g.clip();
  }
  const q = g.createLinearGradient(0, 0, 0, S);
  q.addColorStop(0, Engine.mix(c, "#ffffff", 0.12));
  q.addColorStop(1, Engine.mix(c, "#000000", 0.1));
  if (part != "symbol") {
    g.fillStyle = q;
    g.fillRect(0, 0, S, S);
  }
  if (part == "bg") return g.restore();
  const lite = "#ffffff";
  if (v != "letters") {
    g.globalAlpha = v == "both" ? 0.13 : 0.95;
    g.fillStyle = lite;
    const k = r % 6,
      u = S / 4;
    if (k == 0) {
      g.beginPath();
      g.arc(
        S * 0.5,
        S * 0.5,
        S * 0.3,
        (Math.PI * (r % 4)) / 2,
        (Math.PI * (r % 4)) / 2 + Math.PI,
      );
      g.fill();
      g.beginPath();
      g.arc(S * 0.5, S * 0.5, S * 0.13, 0, 7);
      g.fill();
    } else if (k == 1) {
      for (let i = 0; i < 3; i++)
        g.fillRect(
          u * (0.75 + i * 0.95),
          u * (1 + ((r >> (i * 3)) % 3) * 0.6),
          u * 0.6,
          u * (3 - ((r >> (i * 3)) % 3) * 0.6 - 0.2),
        );
    } else if (k == 2) {
      g.beginPath();
      g.moveTo(u, u * 3);
      g.lineTo(u * 3, u * 3);
      g.lineTo(u * (r % 2 ? 3 : 1), u);
      g.fill();
    } else if (k == 3) {
      for (let i = 0; i < 4; i++) {
        g.beginPath();
        g.arc(
          u * (1.3 + (i % 2) * 1.4),
          u * (1.3 + (i >> 1) * 1.4),
          u * ((r >> i) % 2 ? 0.58 : 0.3),
          0,
          7,
        );
        g.fill();
      }
    } else if (k == 4) {
      g.save();
      g.translate(S / 2, S / 2);
      g.rotate(Math.PI / 4);
      g.fillRect(-u * 0.95, -u * 0.95, u * 0.85, u * 1.9);
      g.fillRect(u * 0.1, -u * 0.95, u * 0.85, u * 0.85);
      g.restore();
    } else {
      g.lineWidth = u * 0.5;
      g.strokeStyle = lite;
      for (let i = 0; i < 2; i++) {
        g.beginPath();
        g.arc(
          u * (r % 2 ? 1 : 3),
          u * 3,
          u * (1 + i * 1),
          Math.PI * (r % 2 ? 1.5 : 1),
          Math.PI * (r % 2 ? 2 : 1.5),
        );
        g.stroke();
      }
    }
  }
  if (v != "shapes") {
    g.globalAlpha = 1;
    g.fillStyle = lite;
    g.font = `680 ${S * 0.45}px Ui`;
    g.textAlign = "center";
    g.textBaseline = "alphabetic";
    try {
      g.letterSpacing = -S * 0.02 + "px";
    } catch {}
    g.fillText(h.t, S * 0.49, S * 0.655);
  }
  g.restore();
}
const mkHouse = (b) => {
  const w = b.name
    .replace(/[^A-Za-z0-9 ]/g, " ")
    .trim()
    .split(/\s+/);
  return {
    v: HS.v,
    t: ((w[0]?.[0] || "?") + (w[1]?.[0] || w[0]?.[1] || "")).toUpperCase(),
    h: hash(b.id) % 10,
    n: hash(b.id + "x") >>> 3,
  };
};
async function wholeModel(m) {
  const s = await Engine.getSplit(m),
    y = await Engine.getSym({ src: m.src }),
    [x, Y, w, h] = y.box,
    N = Engine.N;
  return base(
    m.src,
    s.bg ? { ...s.bg } : { kind: "none", a: "#ffffff", b: "#ffffff", ang: 180 },
    {
      size: +(Math.max(w, h) / N).toFixed(3),
      x: +((x + w / 2) / N - 0.5).toFixed(3),
      y: +((Y + h / 2) / N - 0.5).toFixed(3),
    },
  );
}
async function drawAny(cv, m, o = {}) {
  if (!m) return;
  if ("h" in m)
    return house(cv, o.round != null ? { ...m, round: o.round } : m);
  if (m.whole) {
    if (!o.look || o.look == "default") {
      const i = await Engine.load(m.src);
      if (o.token && cv._tk !== o.token) return;
      const g = cv.getContext("2d"),
        S = cv.width;
      g.clearRect(0, 0, S, S);
      g.save();
      if (!m.bare) {
        Engine.shape(g, S, o.round ?? 0.2237);
        g.clip();
      }
      g.imageSmoothingQuality = "high";
      let im = i,
        w = i.width;
      while (w * 0.5 > S && w > 40) {
        const c = Engine.mk(w >> 1),
          cg = c.getContext("2d");
        cg.imageSmoothingQuality = "high";
        cg.drawImage(im, 0, 0, w >> 1, w >> 1);
        im = c;
        w >>= 1;
      }
      g.drawImage(im, 0, 0, S, S);
      g.restore();
      return;
    }
    m = await wholeModel(m);
    if (o.token && cv._tk !== o.token) return;
  }
  return Engine.draw(cv, m, o);
}
/* put an icon anywhere in markup */
const icon = (m, z, o = {}) => {
  if (!m)
    return `<span style="width:${z}px;height:${z}px;border-radius:24%;border:2px dashed var(--line);flex:none;display:block"></span>`;
  const k = "r" + rn++;
  reg.set(k, { m, o });
  const d = DPR();
  return `<canvas class="ic" data-r="${k}" width="${Math.round(z * d)}" height="${Math.round(z * d)}" style="width:${z}px;height:${z}px" ${o.alt ? `role="img" aria-label="${esc(o.alt)}"` : 'aria-hidden="true"'}></canvas>`;
};
const look = (b) => b.m || b.house || null;
const bic = (b, z, o) => icon(look(b), z, o);
const io = new IntersectionObserver(
  (es) =>
    es.forEach((e) => {
      if (e.isIntersecting) {
        io.unobserve(e.target);
        paint1(e.target);
      }
    }),
  { rootMargin: "300px" },
);
// A single unavailable image can affect dozens of sizes. Keep one notice in
// its view, and retry just the failed previews that are still on screen.
function previewIssue(element, message, retry) {
  if (!message && !element.dataset.previewError) return;
  const root = element.closest(".dl, #m");
  if (!root) return;
  if (message) {
    element.dataset.previewError = message;
    element._retryPreview = retry;
  } else {
    delete element.dataset.previewError;
    delete element._retryPreview;
  }
  syncPreviewNotice(root);
}
function syncPreviewNotice(root) {
  const failures = $$("[data-preview-error]", root);
  let notice = $("[data-preview-notice]", root);
  if (!failures.length) return notice?.remove();
  if (!notice) {
    notice = document.createElement("div");
    notice.dataset.previewNotice = "";
    notice.className = "note w";
    notice.setAttribute("role", "alert");
    notice.innerHTML =
      '<span class="g"></span><button class="btn" type="button">Retry previews</button>';
    const header = $(":scope > .dh", root);
    if (header) header.after(notice);
    else root.prepend(notice);
  }
  const text = [...new Set(failures.map((c) => c.dataset.previewError))].join(
    " ",
  );
  const label = $("span", notice);
  if (label.textContent !== text) label.textContent = text;
  const button = $("button", notice);
  button.onclick ??= async () => {
    button.disabled = true;
    button.textContent = "Retrying…";
    try {
      const remaining = $$("[data-preview-error]", root);
      await Promise.all(remaining.map((c) => c._retryPreview?.()));
    } finally {
      button.disabled = false;
      button.textContent = "Retry previews";
      if (notice.isConnected) syncPreviewNotice(root);
    }
  };
}
// Only presentation catches image errors. Approval and export need a rejection
// from drawAny so a missing source cannot quietly produce an empty icon.
async function paint1(c) {
  const r = reg.get(c.dataset.r);
  if (!r || !c.isConnected) return;
  const token = (c._tk = Symbol());
  const current = () => c.isConnected && c._tk === token;
  c.setAttribute("aria-busy", "true");
  try {
    let warning;
    if (r.o.lit) warning = await Lit.paint(c, r, current);
    else await drawAny(c, r.m, { dpr: DPR(), ...r.o, token });
    if (!current()) return;
    c.style.removeProperty("outline");
    c.removeAttribute("title");
    previewIssue(c, warning, () => paint1(c));
  } catch (error) {
    if (!current()) return;
    // Reset pixels and drawing state, including an interrupted clip or save.
    c.width = c.width;
    c.style.outline = "1px dashed currentColor";
    c.title = error?.message || "Preview unavailable";
    previewIssue(
      c,
      "Some previews could not be drawn. Check the source picture.",
      () => paint1(c),
    );
  } finally {
    if (current()) c.removeAttribute("aria-busy");
  }
}
function paint(root = document) {
  // Filtering the library replaces just the cards, leaving the page mounted.
  $$("[data-preview-notice]", root).forEach((notice) =>
    syncPreviewNotice(notice.parentElement),
  );
  $$("canvas[data-r]:not([data-p])", root).forEach((c) => {
    c.dataset.p = 1;
    io.observe(c);
  });
}
const st = (b) =>
  `<span class="st" style="--c:${ST[b.st][1]}"><i class="dot"></i>${ST[b.st][0]}</span>`;
const behind = (b) => b.inApp != null && b.st == "live" && b.inApp < b.ver;
const word = (b, z, o = {}) => {
  const w = o.wd || b.wd,
    m = o.m || look(b);
  return `<span class="word ${w.lay == "stack" ? "v" : ""}" style="--gap:${w.gap}em;font:${w.w} ${z}px/1 ${w.font};letter-spacing:${w.track / 100}em;color:${o.c || "inherit"}">${w.lay == "name" ? "" : icon(m, Math.round(z * (w.lay == "stack" ? 2.3 : 1.5)), o.io || {})}<span style="${w.lay == "name" ? "" : "padding-bottom:.06em"}">${esc(w.up ? b.name.toUpperCase() : b.name)}</span></span>`;
};
const plain = { look: "one", shape: false };
