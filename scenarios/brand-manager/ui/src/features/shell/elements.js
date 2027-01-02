"use strict";
const $ = (s, r = document) => r.querySelector(s),
  $$ = (s, r = document) => [...r.querySelectorAll(s)],
  esc = (s) =>
    String(s ?? "").replace(/[&<>"']/g, (c) => "&#" + c.charCodeAt() + ";"),
  pl = (n, a, b = a + "s") => `${n} ${n == 1 ? a : b}`,
  cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
const DPR = () => Math.min(2.5, Math.max(1, devicePixelRatio || 1));
const PATH = {
  eyeoff:
    "M4 4l16 16M9.500 5.900A9 9 0 0 1 12 5.500c6 0 9.500 6.500 9.500 6.500a17 17 0 0 1-3 3.700M6.300 7.500A16.500 16.500 0 0 0 2.500 12S6 18.500 12 18.500a9 9 0 0 0 4-.900M10 10a2.800 2.800 0 0 0 4 4",
  grip: "M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01",
  layers: "M12 3l9 5-9 5-9-5zM3 12.500l9 5 9-5M3 17l9 5 9-5",
  ruler: "M4 4v16h16M4 8h3M4 12h5M4 16h3M8 20v-3M12 20v-5M16 20v-3",
  apart: "M12 9l8 4-8 4-8-4zM12 3v3M12 20v1.500M9.500 4.500L12 2l2.500 2.500",
  lamp: "M12 3v3M4.500 6l2 2M19.500 6l-2 2M12 9a5 5 0 0 0-2.500 9.300V21h5v-2.700A5 5 0 0 0 12 9z",
  flip: "M12 3v18M8 7l-5 10h5zM16 7l5 10h-5z",
  type: "M5 6V4h14v2M12 4v16M9 20h6",
  cut: "M4 12h16M7 7l-3 5 3 5M17 7l3 5-3 5",
  film: "M4 5h16v14H4zM8 5v14M16 5v14M4 12h16",
  search: "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14ZM20 20l-4-4",
  plus: "M12 5v14M5 12h14",
  gear: "M4 7h9M17 7h3M4 17h3M11 17h9M15 4.5v5M9 14.500v5",
  check: "M5 12.500l4.500 4.500L19 7.500",
  x: "M6 6l12 12M18 6L6 18",
  lib: "M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z",
  eye: "M2.500 12S6 5.500 12 5.500 21.500 12 21.500 12 18 18.500 12 18.500 2.500 12 2.500 12ZM12 9.200a2.800 2.800 0 1 0 0 5.600 2.800 2.800 0 0 0 0-5.600Z",
  bell: "M6 16V11a6 6 0 0 1 12 0v5l1.500 2h-15zM10 20.500h4",
  back: "M14.500 5.500L8 12l6.500 6.500",
  next: "M9.500 5.500L16 12l-6.500 6.500",
  undo: "M8 5L4 9l4 4M4 9h10a6 6 0 0 1 0 12h-3",
  redo: "M16 5l4 4-4 4M20 9H10a6 6 0 0 0 0 12h3",
  more: "M5 12h.01M12 12h.01M19 12h.01",
  down: "M12 4v11M7 11l5 5 5-5M5 20h14",
  copy: "M9 9h11v11H9zM5 15H4V4h11v1",
  lock: "M6 11h12v9H6zM8.500 11V8a3.500 3.500 0 0 1 7 0v3",
  open: "M6 11h12v9H6zM8.500 11V8a3.500 3.500 0 0 1 6.800-1",
  up: "M12 20V6M6 11l6-6 6 6",
  warn: "M12 8v5M12 16.500h.01M12 3.500L2.500 20h19z",
  phone: "M7 3h10v18H7zM11 18h2",
  mon: "M3 5h18v12H3zM9 21h6M12 17v4",
  file: "M6 3h8l4 4v14H6zM14 3v4h4",
  star: "M12 4l2.400 5 5.600.700-4.100 3.800 1.100 5.500-5-2.800-5 2.800 1.100-5.500L4 9.700 9.600 9z",
  robot: "M5 9h14v10H5zM12 9V5M9.500 13.500v1M14.500 13.500v1M9 5h6",
  folder: "M3 6h6l2 2h10v11H3z",
  shape: "M4 4h16v16H4z",
  drop: "M12 3.500s6 6.500 6 11a6 6 0 0 1-12 0c0-4.500 6-11 6-11z",
  sun: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8ZM12 2.500v2M12 19.500v2M2.500 12h2M19.500 12h2M5 5l1.500 1.500M17.500 17.500L19 19M5 19l1.500-1.500M17.500 6.500L19 5",
  world:
    "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18ZM3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18",
  bulb: "M9 18h6M10 21h4M12 3a6 6 0 0 0-3.500 10.900V15h7v-1.100A6 6 0 0 0 12 3Z",
  swap: "M4 8h14M14 4l4 4-4 4M20 16H6M10 12l-4 4 4 4",
};
const I = (n) =>
  `<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="${PATH[n]}"/></svg>`;
const ck = (k = "") =>
  `<span class="ck ${k}">${I(k == "b" ? "x" : k == "w" ? "warn" : k == "q" ? "more" : "check")}</span>`;
const safe = (f, d) => {
  try {
    return f();
  } catch {
    return d;
  }
};

/* ---------- brands ---------- */
const ST = {
    live: ["Live", "#1a9a5a"],
    approved: ["Approved", "#3b5bfd"],
    review: ["In review", "#a34bdc"],
    draft: ["Draft", "#df9310"],
    found: ["Found in app", "#7d8488"],
    none: ["No brand", "#d5472d"],
    name: ["Name only", "#b3b0a8"],
  },
  ORD = ["live", "approved", "review", "draft", "found", "none", "name"];
const NIGHT = { kind: "linear", a: "#15243c", b: "#0b1728", ang: 180 };
const K = (...a) => a.map(([h, n, r]) => ({ h, n, r }));

const FACES = {
  Ui: "Instrument Sans",
  Archivo: "Archivo",
  Bricolage: "Bricolage Grotesque",
  Literata: "Literata",
  Young: "Young Serif",
  Familjen: "Familjen Grotesk",
  Jet: "JetBrains Mono",
};
const base = (src, bg, o = {}) => ({
  src,
  bg,
  size: 0.7,
  x: 0,
  y: 0,
  rot: 0,
  round: 0.2237,
  glow: 0,
  small: 0,
  ...o,
});
const D = { apps: [] },
  APP = Object.create(null),
  WEB = [],
  OUT = new Set();
const HUE = [
    "#c2452a",
    "#2b5fc9",
    "#1e7a5a",
    "#8a3fb0",
    "#a86f12",
    "#1b7c90",
    "#b03a6b",
    "#4a4fb8",
    "#5b7a20",
    "#76513a",
  ],
  hash = (s) => [...s].reduce((a, c) => (a * 31 + c.charCodeAt()) >>> 0, 7);
let B = [],
  FAM = {};
const words = (o = {}) => ({
  lay: "side",
  font: "Ui",
  w: 640,
  track: -2,
  gap: 0.3,
  up: false,
  ...o,
});
function discovered(a) {
  const m = a.icon && a.k !== "tpl" ? { src: a.icon, whole: 1 } : null;
  let id = a.s;
  while (by(id)) id = "app-" + id;
  return {
    id,
    name: a.n,
    line: a.d,
    apps: [a.s],
    st: a.k === "own" ? "found" : a.k === "na" ? "name" : "none",
    ver: 0,
    cols: [],
    voice: { say: "", words: [] },
    type: { h: "Ui", b: "Ui" },
    wd: words(),
    hist: [],
    lock: {},
    att: [],
    m,
    pub: structuredClone(m),
    house: null,
    k0: a.k0,
  };
}
const by = (id) => B.find((b) => b.id == id),
  appsOf = (b) => b.apps.map((s) => APP[s]).filter(Boolean),
  kindLabel = {
    tpl: "Starter icon",
    part: "Part starter",
    broken: "Broken link",
    missing: "No icon",
  };
// Colours derived for a cover or banner are view state. Opening a
// discovered app must never promote it to a managed document.
const bannerColours = new WeakMap();
async function paintBanner(b,element) {
  const model=b.m;
  if(!element || !model?.whole || b.k0)return;
  let colour=bannerColours.get(model);
  if (!colour) {
    try {
      const split=await Engine.getSplit(model);
      colour=split.bg ? Engine.mix(split.bg.a,split.bg.b,0.55) : "#e9e6de";
      bannerColours.set(model,colour);
    } catch {
      // The icon renderer owns preview errors. Keep the neutral banner.
      return;
    }
  }
  if(element.isConnected && model===b.m && !b.k0) {
    element.style.setProperty("--k",colour);
    element.style.setProperty("--f",onK(colour));
  }
}
const kol = (b) =>
  !b.m && b.house
    ? HUE[b.house.h]
    : !b.m
      ? "#dedbd3"
      : b.m.whole
        ? b.k0 || bannerColours.get(b.m) || "#20262e"
        : b.m.bg && b.m.bg.kind != "none"
          ? Engine.mix(b.m.bg.a, b.m.bg.b, 0.55)
          : "#e9e6de";
/* the brand's own light colour for its name, when it reads well at that size */
const wk = (b) => {
  const k = kol(b),
    c = b.cols.find((c) => c.r == "On main")?.h;
  return c && Engine.contrast(k, c) >= 2.85 ? c : onK(k);
};
const onK = (k) =>
  Engine.contrast(k, "#ffffff") >= 3.4 ? "#ffffff" : "#17191b";

