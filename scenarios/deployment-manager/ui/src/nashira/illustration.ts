import { appIcon } from "./icons";
// Only local geometry, encoded icon URLs and finite poses enter the SVG.
// New shop signs are escaped as SVG text. Never use API strings as markup or element IDs.
export type Pose =
  | "open"
  | "none"
  | "work"
  | "stuck"
  | "ready"
  | "wait"
  | "reported"
  | "listed"
  | "held"
  | "shut"
  | "new"
  | "test"
  | "no";
export interface Front {
  pose: Pose;
  apps: string[];
}
function rnd(seed: number) {
  let x = seed * 9301 + 49297;
  return () => (x = (x * 9301 + 49297) % 233280) / 233280;
}
const ICONLESS = [
  "#C93A22",
  "#0F7F7F",
  "#4A2545",
  "#2436C9",
  "#8A5A00",
  "#2F6B3C",
];
export const buildings = [
  {
    id: "website",
    name: "Your website",
    sign: "YOUR SHOP",
    w: 236,
    fl: 2,
    body: "tomato",
    trim: "ink",
    awn: ["cream", "cobalt"],
    roof: "sign",
    win: "arch",
  },
  {
    id: "ios",
    name: "App Store",
    sign: "APP STORE",
    w: 178,
    fl: 3,
    body: "white",
    trim: "ink",
    awn: ["cobalt", "cobalt"],
    roof: "flat",
    win: "tall",
  },
  {
    id: "play",
    name: "Google Play",
    sign: "PLAY",
    w: 170,
    fl: 2,
    body: "pistachio",
    trim: "teal",
    awn: ["white", "tomato"],
    roof: "gable",
    win: "grid",
  },
  {
    id: "win",
    name: "Windows",
    sign: "WINDOWS",
    w: 200,
    fl: 2,
    body: "cobalt",
    trim: "ink",
    awn: ["yellow", "white"],
    roof: "step",
    win: "quad",
  },
  {
    id: "mac",
    name: "Mac",
    sign: "MAC",
    w: 156,
    fl: 3,
    body: "pink",
    trim: "plum",
    awn: ["plum", "cream"],
    roof: "curve",
    win: "arch",
  },
  {
    id: "linux",
    name: "Linux",
    sign: "LINUX",
    w: 166,
    fl: 1,
    body: "teal",
    trim: "ink",
    awn: ["cream", "tomato"],
    roof: "saw",
    win: "grid",
  },
  {
    id: "chrome",
    name: "Chrome",
    sign: "CHROME",
    w: 150,
    fl: 0,
    body: "cream",
    trim: "tomato",
    awn: ["tomato", "yellow"],
    roof: "dome",
    win: "round",
  },
  {
    id: "vrooli",
    name: "Vrooli",
    sign: "VROOLI",
    w: 164,
    fl: 1,
    body: "plum",
    trim: "ink",
    awn: ["pistachio", "pistachio"],
    roof: "gable",
    win: "round",
  },
  {
    id: "dir",
    name: "AI directories",
    sign: "AI",
    w: 156,
    fl: 0,
    body: "yellow",
    trim: "cobalt",
    awn: ["white", "pink"],
    roof: "stall",
    win: "round",
  },
] as const;
type Building = Omit<(typeof buildings)[number], "id" | "sign"> & {
  id: string;
  sign: string;
};
interface ShopArt {
  id: string;
  name: string;
  building: string;
}
function storefront(shop: ShopArt, index: number): Building {
  const known = buildings.find((b) => b.id === shop.id);
  if (known) return known;
  const template =
    buildings.find(
      (b) =>
        b.roof ===
        (shop.building === "round"
          ? "dome"
          : shop.building === "awning"
            ? "sign"
            : shop.building),
    ) ?? buildings[0];
  return {
    ...template,
    id: "additional" + String(index),
    sign: shop.name.trim().toUpperCase().slice(0, 24) || "SHOP",
  };
}
export function layout(shops: ShopArt[]) {
  let x = 46;
  return shops.map((shop, index) => {
    const building = storefront(shop, index);
    const left = x;
    x += building.w + 24;
    return { building, left };
  });
}
export type Layout = ReturnType<typeof layout>;
const C = {
  tomato: "#F2543D",
  white: "#FFFFFF",
  pistachio: "#A6D08B",
  cobalt: "#2E45E6",
  pink: "#FF9DB6",
  teal: "#0F8A86",
  cream: "#FFF0D2",
  plum: "#4B2548",
  ink: "#131A54",
  yellow: "#FFC930",
};
const G = 118;
function windows(p: Building, H: number, r: () => number) {
  let t = "";
  const cols = p.w > 210 ? 4 : p.w > 160 ? 3 : 2,
    gap = p.w / cols;
  for (let f = 0; f < p.fl; f++)
    for (let i = 0; i < cols; i++) {
      const x = gap * i + gap / 2,
        y = -H + 22 + f * 62,
        on = r() < 0.55 ? " on" : "",
        k = `class="uw${on}"`;
      t +=
        p.win === "arch"
          ? `<path ${k} d="M${x - 14} ${y + 42}v-28a14 14 0 0 1 28 0v28z"/>`
          : p.win === "tall"
            ? `<rect ${k} x="${x - 15}" y="${y - 6}" width="30" height="50"/>`
            : p.win === "round"
              ? `<circle ${k} cx="${x}" cy="${y + 20}" r="17"/>`
              : p.win === "quad"
                ? `<g ${k}><rect x="${x - 19}" y="${y}" width="17" height="17"/><rect x="${x + 2}" y="${y}" width="17" height="17"/><rect x="${x - 19}" y="${y + 21}" width="17" height="17"/><rect x="${x + 2}" y="${y + 21}" width="17" height="17"/></g>`
                : `<rect ${k} x="${x - 16}" y="${y}" width="32" height="40"/><path class="ml" d="M${x} ${y}v40M${x - 16} ${y + 20}h32"/>`;
      if (p.win !== "round" && p.win !== "quad")
        t += `<rect class="sill" x="${x - 19}" y="${y + 42}" width="38" height="5"/>`;
    }
  return t;
}
function roof(p: Building, H: number) {
  const w = p.w,
    b = C[p.body],
    t = C[p.trim];
  return {
    flat: `<rect x="-5" y="${-H - 9}" width="${w + 10}" height="13" fill="${t}"/>`,
    sign: `<rect x="-6" y="${-H - 10}" width="${w + 12}" height="14" fill="${t}"/><path d="M${w / 2 - 44} ${-H - 10}v-14M${w / 2 + 44} ${-H - 10}v-14" stroke="${t}" stroke-width="5"/><g class="wv"><rect x="${w / 2 - 62}" y="${-H - 54}" width="124" height="34" rx="17" fill="#fff" stroke="${t}" stroke-width="4"/><text x="${w / 2}" y="${-H - 30}" class="bg" font-size="17" fill="${C.ink}">HELLO</text></g>`,
    gable: `<path d="M-8 ${-H + 1}L${w / 2} ${-H - 58}L${w + 8} ${-H + 1}z" fill="${t}"/><circle class="uw on" cx="${w / 2}" cy="${-H - 22}" r="11"/>`,
    step: `<path d="M0 ${-H + 1}v-16h${w * 0.2}v-16h${w * 0.18}v-15h${w * 0.24}v15h${w * 0.18}v16h${w * 0.2}v16z" fill="${b}"/><path d="M-4 ${-H - 15}h${w * 0.2 + 4}M${w * 0.2} ${-H - 31}h${w * 0.18}M${w * 0.38} ${-H - 46}h${w * 0.24}M${w * 0.62} ${-H - 31}h${w * 0.18}M${w * 0.8} ${-H - 15}h${w * 0.2 + 4}" stroke="${C.yellow}" stroke-width="6"/>`,
    curve: `<path d="M0 ${-H + 1}q0 -44 ${w * 0.3} -44q0 -26 ${w * 0.2} -26q${w * 0.2} 0 ${w * 0.2} 26q${w * 0.3} 0 ${w * 0.3} 44z" fill="${b}"/><path d="M0 ${-H}h${w}" stroke="${t}" stroke-width="7"/>`,
    saw: `<path d="M0 ${-H + 1}${[0, 1, 2].map((i) => `L${(w / 3) * i} ${-H - 40}L${(w / 3) * (i + 1)} ${-H + 1}`).join("")}z" fill="${t}"/>${[0, 1, 2].map((i) => `<path class="uw on" d="M${(w / 3) * i + 5} ${-H - 27}v22h${w * 0.13}z"/>`).join("")}`,
    stall: `<path d="M-10 ${-H + 1}L${w / 2} ${-H - 46}L${w + 10} ${-H + 1}z" fill="${C.pink}"/><path d="M${w * 0.2} ${-H + 1}L${w / 2} ${-H - 46}L${w * 0.4} ${-H + 1}zM${w * 0.6} ${-H + 1}L${w / 2} ${-H - 46}L${w * 0.8} ${-H + 1}z" fill="#fff"/><circle cx="${w / 2}" cy="${-H - 48}" r="6" fill="${t}"/>`,
    dome: `<path d="M-6 ${-H + 1}a${w / 2 + 6} 58 0 0 1 ${w + 12} 0z" fill="${t}"/><path d="M${w / 2} ${-H - 57}v-20" stroke="${C.ink}" stroke-width="4"/><path class="flag" d="M${w / 2} ${-H - 77}h26l-7 8l7 8h-26z" fill="${C.cobalt}"/>`,
  }[p.roof];
}
function awning(p: Building) {
  const n = Math.round(p.w / 22),
    d = (p.w + 12) / n;
  let t = "";
  for (let i = 0; i < n; i++)
    t += `<path d="M${-6 + d * i} ${-G + 8}h${d}v22a${d / 2} 8 0 0 1 ${-d} 0z" fill="${C[p.awn[i % 2 === 0 ? 0 : 1]]}"/>`;
  return `<g class="awn">${t}<rect x="-6" y="${-G + 8}" width="${p.w + 12}" height="6" fill="#0002"/></g>`;
}
const skins = [
    "#8D5A3B",
    "#F0C5A0",
    "#C98B62",
    "#5C3A28",
    "#FFDCC2",
    "#A86F4A",
  ],
  hair = ["#1D1420", "#5A2E17", "#C9742B", "#E9C46A", "#3A3A44"],
  coats = [
    "#F2543D",
    "#2E45E6",
    "#0F8A86",
    "#FFF0D2",
    "#4B2548",
    "#FF9DB6",
    "#131A54",
  ];
function person(i: number, bag = false) {
  const r = rnd(i + 3),
    k = skins[i % 6],
    h = hair[(i * 3) % 5],
    c = coats[(i * 5) % 7],
    long = r() > 0.5;
  return `<g class="per" style="--sp:${(0.42 + r() * 0.16).toFixed(2)}s"><path class="leg a" d="M-2 -19L-3 -1h5" /><path class="leg z" d="M2 -19L1 -1h5"/>${long ? `<path d="M-7 -44q-3 8 -2 15l5 0z" fill="${h}"/>` : ""}<path d="M-7 -34q7 -7 14 0l3 18h-20z" fill="${c}"/><circle cy="-43" r="6.6" fill="${k}"/><path d="M-7 -43a7 7 0 0 1 13.6 -2q-6 2 -8 -1q-1 4 -5.6 3z" fill="${h}"/>${bag ? `<g class="bag"><path d="M8 -20q3 -7 6 0" fill="none" stroke="#131A54" stroke-width="1.6"/><rect x="5" y="-20" width="12" height="14" fill="#FFC930" stroke="#131A54"/></g>` : ""}</g>`;
}
/* The mystery shopper: long coat, hat, dark glasses, notebook. */
function facade(
  p: Building,
  st: { s: Pose },
  apps: string[],
  seed: number,
  big = false,
) {
  const w = p.w,
    H = G + 36 + p.fl * 62,
    r = rnd(seed + 5),
    lit = [
      "open",
      "held",
      "ready",
      "stuck",
      "wait",
      "reported",
      "listed",
      "test",
      "no",
      "new",
    ].includes(st.s),
    opened = ["open", "new"].includes(st.s),
    shut = ["none", "work", "shut"].includes(st.s);
  const dx = w - 52,
    gw = dx - 18,
    per = Math.max(1, Math.floor(gw / 40)),
    rows = apps.length > per ? 2 : 1,
    fit = per * rows,
    show = apps.slice(0, apps.length > fit ? fit - 1 : fit),
    left = apps.length - show.length,
    z = rows > 1 ? 29 : 36;
  const goods =
    show
      .map((a, i) => {
        const x = 14 + (gw / per) * (i % per) + (gw / per - z) / 2,
          y = rows > 1 ? -G + 38 + Math.floor(i / per) * 34 : -G + 50;
        const icon = appIcon(a)
          .replace(/&/g, "&amp;")
          .replace(/"/g, "&quot;")
          .replace(/</g, "&lt;");
        return `<rect x="${x}" y="${y}" width="${z}" height="${z}" rx="8" fill="${ICONLESS[(a.charCodeAt(0) || 0) % 6]}"/><text class="bg" x="${x + z / 2}" y="${y + z * 0.7}" font-size="${z * 0.5}" fill="#fff">${a
          .charAt(0)
          .toUpperCase()
          .replace(
            /[^A-Z0-9]/g,
            "?",
          )}</text><image href="${icon}" x="${x}" y="${y}" width="${z}" height="${z}" style="clip-path:inset(0 round 7px)"/>`;
      })
      .join("") +
    (left
      ? `<text class="bg" x="${14 + (gw / per) * (per - 0.5)}" y="${-G + 93}" font-size="13" fill="${C.ink}">+${left}</text>`
      : "");
  const slats = Array.from(
    { length: 9 },
    (_, i) =>
      `<path d="M10 ${-G + 34 + i * 10}h${w - 20}" stroke="#0003" stroke-width="2"/>`,
  ).join("");
  const id = `c${p.id}${big ? "b" : ""}`;
  return `<g class="fac ${st.s} ${lit ? "lit" : ""} ${opened ? "opened" : ""}">
  <rect class="wall" y="${-H}" width="${w}" height="${H}" fill="${C[p.body]}"/>${roof(p, H)}<path class="shade" d="M${w} ${-H}v${H}h${-w * 0.34}L${w * 0.82} ${-H}z"/>${windows(p, H, r)}
  <rect y="${-G - 32}" width="${w}" height="${G + 32}" fill="${C[p.trim]}"/><text class="bg sg" x="${w / 2}" y="${-G - 8}" font-size="${Math.min(21, ((w - 22) / p.sign.length) * 1.36)}">${p.sign.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;")}</text>
  <clipPath id="${id}"><rect x="10" y="${-G + 24}" width="${w - 20}" height="${G - 24}"/></clipPath>
  <rect class="glass" x="12" y="${-G + 26}" width="${gw}" height="${G - 48}"/><path class="gl" d="M${12 + gw * 0.12} ${-22}L${12 + gw * 0.34} ${-G + 26}h10L${12 + gw * 0.12 + 18} -22z"/><g class="goods">${goods}</g><rect x="12" y="-22" width="${gw}" height="22" fill="${C[p.body]}"/><path d="M12 -22h${gw}" stroke="#0003" stroke-width="3"/>
  <rect class="inside" x="${dx}" y="${-G + 26}" width="40" height="${G - 26}"/><g class="leaf" style="transform-origin:${dx}px 0"><rect x="${dx}" y="${-G + 26}" width="40" height="${G - 26}" fill="${C[p.awn[0]]}" stroke="#131A54" stroke-width="2"/><rect class="glass" x="${dx + 7}" y="${-G + 34}" width="26" height="42"/><circle cx="${dx + 33}" cy="-36" r="3" fill="#131A54"/><g class="tag"><rect x="${dx + 2}" y="${-G + 47}" width="36" height="15" rx="2" fill="${opened ? "#0B7F54" : "#fff"}" stroke="#131A54"/><text class="bg" x="${dx + 20}" y="${-G + 58.5}" font-size="${opened ? 10 : 7.5}" fill="${opened ? "#fff" : "#131A54"}">${opened ? "OPEN" : st.s === "listed" ? "LISTED" : st.s === "reported" ? "CHECK" : "CLOSED"}</text></g></g>
  <g clip-path="url(#${id})"><g class="shut" style="${shut ? "" : `transform:translateY(${-G + 14}px)`}"><rect x="10" y="${-G + 24}" width="${w - 20}" height="${G - 24}" class="slat"/>${slats}<path d="M10 -3h${w - 20}" stroke="#131A54" stroke-width="5"/></g></g>
  ${awning(p)}${props(p, st, dx)}</g>`;
}
function props(p: Building, st: { s: Pose }, dx: number) {
  if (st.s === "work")
    return `<g transform="translate(${p.w - 26} 0)"><path d="M-14 0L4 -84M10 0L-2 -84M-11 -14h19M-8 -30h14M-5 -46h10M-3 -62h7" stroke="#131A54" stroke-width="4" fill="none"/><g transform="translate(0 -60)" class="painter">${person(9)}<path d="M8 -30l16 -8" stroke="#131A54" stroke-width="3"/><rect x="21" y="-46" width="9" height="13" fill="${C.yellow}" stroke="#131A54"/></g></g>`;
  if (["wait", "reported", "listed", "test"].includes(st.s))
    return `<g transform="translate(${dx - 26} 0)" class="insp">${person(7)}<rect x="6" y="-34" width="13" height="17" fill="#fff" stroke="#131A54" stroke-width="1.500"/><path d="M9 -29h7M9 -25h7M9 -21h4" stroke="#131A54"/></g>`;
  if (["stuck", "no", "new"].includes(st.s))
    return `<g class="bell" transform="translate(${p.w - 30} ${-G - 40})"><path d="M0 -30l25 0a4 4 0 0 1 4 4v14a4 4 0 0 1 -4 4h-19l-6 8l-6 -8h-19a4 4 0 0 1 -4 -4v-14a4 4 0 0 1 4 -4z" fill="#D8321C"/><text class="bg" y="-13" font-size="14" fill="#fff">!</text></g>`;
  if (st.s === "held")
    return `<g><path d="M-4 -40h${p.w + 8}" stroke="${C.yellow}" stroke-width="13"/><path d="M-4 -40h${p.w + 8}" stroke="#131A54" stroke-width="13" stroke-dasharray="13 13"/></g>`;
  if (st.s === "none") return "";
  return "";
}
const van = () =>
  `<g class="van"><path d="M0 -14v-44h74v12h22l16 20v12z" fill="#fff" stroke="#131A54" stroke-width="3"/><path d="M80 -40h13l11 14h-24z" fill="#9CC9FF" stroke="#131A54" stroke-width="2"/><rect x="0" y="-26" width="112" height="7" fill="${C.tomato}"/><text class="bg" x="36" y="-34" font-size="15" fill="#131A54">★</text><g class="wh"><circle cx="24" cy="-10" r="10" fill="#131A54"/><circle cx="24" cy="-10" r="4" fill="#fff"/></g><g class="wh"><circle cx="90" cy="-10" r="10" fill="#131A54"/><circle cx="90" cy="-10" r="4" fill="#fff"/></g></g>`;
const tree = (x: number, h: number) =>
  `<g transform="translate(${x} 0)"><path d="M0 0v${-h * 0.5}" stroke="#131A54" stroke-width="6"/><ellipse class="leafy" cy="${-h * 0.72}" rx="${h * 0.26}" ry="${h * 0.38}"/><path d="M0 ${-h * 0.4}l12 -16M0 ${-h * 0.55}l-11 -14" stroke="#131A54" stroke-width="3"/></g>`;
const lamp = (x: number) =>
  `<g transform="translate(${x} 0)"><path d="M0 0v-118" stroke="#131A54" stroke-width="5"/><path d="M-13 -118h26l-6 -22h-14z" class="bulb"/><path class="cone" d="M-12 -118L-60 0h120L12 -118z"/></g>`;
const GOAT = [
  [0, 20],
  [26, 4],
  [92, 26],
  [150, 34],
  [196, 44],
  [214, 40],
  [176, 96],
  [128, 124],
  [96, 108],
  [44, 58],
];
export function panorama(places: Layout, fronts: Front[], W: number) {
  const H = 520,
    y0 = 480;
  let far = "",
    folk = "";
  const r = rnd(11);
  for (let x = -20; x < W; x += 60 + r() * 50) {
    const h = 90 + r() * 190,
      w = 60 + r() * 60;
    far +=
      `<rect x="${x}" y="${y0 - h}" width="${w}" height="${h}"/>` +
      Array.from({ length: Math.floor(h / 40) }, (_, i) =>
        r() < 0.4
          ? `<rect class="fw" x="${x + 12 + r() * (w - 34)}" y="${y0 - h + 16 + i * 36}" width="10" height="15"/>`
          : "",
      ).join("");
  }
  const doors: [number, number][] = [];
  const shops = places
    .map(({ building, left }, i) => {
      const { pose, apps } = fronts[i] ?? { pose: "none", apps: [] };
      if (pose === "open") doors.push([left + building.w - 32, apps.length]);
      return `<g transform="translate(${left} ${y0})">${facade(building, { s: pose }, apps, i)}</g>`;
    })
    .join("");
  const furniture = places
    .map(({ left }, i) =>
      i % 2
        ? lamp(left - 12)
        : i % 4 === 2
          ? tree(left - 12, i === 2 ? 112 : 96)
          : "",
    )
    .join("");
  let k = 0;
  doors.forEach(([x, much]) => {
    for (let j = 0; j < Math.min(3, Math.ceil(much)); j++) {
      const from = x + (k % 2 ? -1 : 1) * (150 + ((k * 53) % 130)),
        to = x + (k % 3 ? 1 : -1) * (170 + ((k * 37) % 120)),
        dur = 11 + ((k * 7) % 6);
      folk += `<g class="visit" style="--a:${from}px;--b:${x}px;--c:${to}px;--fa:${from < x ? 1 : -1};--fc:${to > x ? 1 : -1};animation-duration:${dur}s;animation-delay:${-(k * 3.7) % dur}s">${person(k + 11, true)}</g>`;
      k++;
    }
  });
  for (let i = 0; i < (doors.length ? 4 : 1); i++)
    folk += `<g class="stroll" style="--w:${W}px;--f:${i % 2 ? -1 : 1};animation-direction:${i % 2 ? "reverse" : "normal"};animation-duration:${46 + i * 9}s;animation-delay:${-i * 13 - 6}s"><g style="transform:scaleX(${i % 2 ? -1 : 1})">${person(i + 40)}</g></g>`;
  const stars = GOAT.map(
    ([x, y], i) =>
      `<circle cx="${x}" cy="${y}" r="${i === 4 ? 6 : i === 5 ? 4 : 3}" ${i === 4 ? 'class="nash"' : ""}/>`,
  ).join("");
  return `<svg viewBox="0 0 ${W} ${H}" aria-hidden="true" class="stsvg" preserveAspectRatio="xMidYMax meet">
  <g class="goat" transform="translate(${W - 330} 26)"><path d="M${GOAT.map((q) => q.join(" ")).join("L")}z"/>${stars}</g><circle class="sun" cx="${W - 210}" cy="150" r="74"/>
  <g class="far">${far}</g><rect class="walk" y="${y0 - 2}" width="${W}" height="${H - y0 + 2}"/>
  ${shops}<g transform="translate(0 ${y0})">${furniture}</g>
  <g transform="translate(0 ${y0 + 15})" class="folk">${folk}</g><g transform="translate(0 ${H + 40})" class="vanwrap" style="--w:${W}px">${van()}</g></svg>`;
}

export function closeup(shop: ShopArt, front: Front) {
  const b = storefront(shop, 0);
  const height =
    G +
    36 +
    b.fl * 62 +
    {
      flat: 14,
      sign: 60,
      gable: 62,
      step: 52,
      curve: 74,
      saw: 44,
      dome: 82,
      stall: 62,
    }[b.roof];
  return `<svg class="bigfac" viewBox="-12 ${-height} ${b.w + 24} ${height + 4}" aria-hidden="true" preserveAspectRatio="xMidYMax meet">${facade(
    b,
    { s: front.pose },
    front.apps,
    Math.max(
      0,
      buildings.findIndex((item) => item.id === b.id),
    ),
    true,
  )}</svg>`;
}

// The construction illustration uses the same facade and icons as Street.
// Only confirmed listing checks fill in the corresponding details.
export function construction(
  shop: ShopArt,
  app: string,
  name: string,
  done: (key: string) => boolean,
) {
  const p = storefront(shop, 0),
    b = C[p.body],
    t = C[p.trim];
  const escape = (text: string) =>
    text
      .replace(/&/g, "&amp;")
      .replace(/"/g, "&quot;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;");
  const title = Array.from(name.toUpperCase()).slice(0, 24).join("");
  const A = escape(title);
  const goods = [54, 158, 262]
    .map(
      (x) =>
        `<rect x="${x}" y="146" width="92" height="172" rx="12" class="ghost"/>`,
    )
    .join("");
  return `<svg class="site" viewBox="0 0 720 400" aria-hidden="true"><rect width="720" height="378" fill="${b}"/><path d="M0 0h720v14H0z" fill="${t}"/>
  ${done("sign") ? `<rect x="30" y="26" width="660" height="66" fill="${t}"/><image href="${escape(appIcon(app))}" x="48" y="35" width="48" height="48"/><text class="bg" x="352" text-anchor="middle" y="74" font-size="${Math.min(42, 640 / Math.max(1, title.length))}" fill="#FFC930">${A}</text>` : `<rect x="30" y="26" width="660" height="66" class="ghost"/>${A ? `<text class="bg pencil" x="352" text-anchor="middle" y="74" font-size="${Math.min(42, 640 / Math.max(1, title.length))}">${A}</text>` : ""}`}
  ${Array.from({ length: 15 }, (_, i) => `<path d="M${30 + i * 44} 100h44v20a22 9 0 0 1 -44 0z" fill="${C[p.awn[i % 2 === 0 ? 0 : 1]]}"/>`).join("")}
  <rect x="38" y="134" width="352" height="200" class="glass on"/>${goods}<rect x="38" y="318" width="352" height="16" fill="${t}"/><rect x="38" y="334" width="352" height="44" fill="#0002"/>
  ${done("door") ? `<rect x="446" y="134" width="104" height="244" fill="${C[p.awn[0]] === C[p.body] ? "#fff" : C[p.awn[0]]}" stroke="#131A54" stroke-width="4"/><rect x="462" y="150" width="72" height="120" class="glass on"/><circle cx="534" cy="296" r="6" fill="#131A54"/>` : `<rect x="446" y="134" width="104" height="244" fill="#131A54"/><path d="M440 170h116v26H440zM440 226h116v26H440zM440 282h116v26H440z" fill="#D9A25B" stroke="#8A5A1D" stroke-width="2" transform="rotate(-3 498 240)"/>`}
  <rect x="578" y="224" width="124" height="110" fill="#131A54"/><rect x="570" y="330" width="140" height="14" fill="${t}"/>
  <rect x="602" y="272" width="76" height="56" rx="6" class="ghost lt"/>
  ${[0, 1, 2]
    .map((i) => {
      const on = done("licence"),
        x = 580 + i * 42;
      return on
        ? `<rect x="${x}" y="136" width="36" height="46" fill="#fff" stroke="#131A54" stroke-width="4"/><path d="M${x + 9} 150h18M${x + 9} 157h18" stroke="#545A85" stroke-width="2"/><circle cx="${x + 18}" cy="170" r="5" fill="#FFC930"/>`
        : `<rect x="${x}" y="136" width="36" height="46" class="ghost"/>`;
    })
    .join("")}
  ${done("post") ? `<path d="M402 230a16 16 0 0 1 32 0v46h-32z" fill="#D8321C" stroke="#131A54" stroke-width="3"/><path d="M408 238h20" stroke="#131A54" stroke-width="4"/>` : `<path d="M402 230a16 16 0 0 1 32 0v46h-32z" class="ghost"/>`}
  <path d="M0 378h720v22H0z" class="walk"/><g transform="translate(366 390) scale(1.35)" class="busy">${person(12)}<path d="M8 -28l12 -9" stroke="#131A54" stroke-width="3"/><rect x="18" y="-47" width="8" height="12" fill="#FFC930" stroke="#131A54"/></g></svg>`;
}
