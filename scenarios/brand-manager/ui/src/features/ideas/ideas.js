"use strict";
/* ---------- the logo tab: ideas, bench, with the name ---------- */
function logoTab(b, p) {
  if (
    (b.st == "name" && !b.m && !b.house) ||
    !look(b) ||
    (b.st == "none" && !b.house)
  ) {
    p.innerHTML = emptyLogo(b);
    return;
  }
  R.mode ??= b.att.length > 1 ? "explore" : "adjust";
  p.innerHTML =
    bar(
      seg(
        "mode",
        [
          ["explore", "Ideas"],
          ["adjust", "Bench"],
          ["name", "With the name"],
        ],
        R.mode,
        "Logo work",
      ),
      R.mode == "explore" && b.att.length
        ? `<div class="acts">${b.att.length > 1 ? `<button class="btn" data-a="cmpM" aria-pressed="${!!R.cmp}">${R.cmp ? "Stop comparing" : "Compare"}</button>` : ""}<button class="btn go" data-a="more6">${I("plus")}Draw more</button></div>`
        : "",
    ) + '<div id="lg"></div>';
  ({ explore, adjust, name: withName })[R.mode](b, $("#lg"));
}
A.mode = (k) => {
  R.mode = k;
  R.cmp = null;
  draw(1);
};

/* ---------- ideas ---------- */
const ideaM = (c) =>
  c.v
    ? base(c.src, c.bg || { ...NIGHT }, { size: 0.76 })
    : { src: c.src, whole: 1 };
// Thumbnails use the source directly. A round can have dozens of vectors,
// and none of them requires mask analysis until it reaches the bench.
const aimg = (candidate, z) => {
  const size = z
    ? `width:${z}px;height:${z}px;flex:none;border-radius:22%`
    : "width:100%;height:100%";
  return `<img data-idea alt="" width="${z || 112}" height="${z || 112}" style="${size};object-fit:contain;background:#14243b" src="${esc(Engine.url(candidate.src))}" decoding="async">`;
};
document.addEventListener(
  "load",
  ({ target }) => {
    if (!target.matches?.("img[data-idea]")) return;
    // Weigh visible pixels only. Bright transparent linework gets a dark
    // backing, dark ink a light one. Neither changes the source or its export.
    const sample = Engine.mk(48),
      g = sample.getContext("2d");
    g.drawImage(target, 0, 0, 48, 48);
    const data = g.getImageData(0, 0, 48, 48).data;
    let ink = 0,
      luminance = 0;
    for (let i = 0; i < data.length; i += 4) {
      const a = data[i + 3];
      ink += a;
      luminance +=
        a * (0.2126 * data[i] + 0.7152 * data[i + 1] + 0.0722 * data[i + 2]);
    }
    target.style.background = luminance > 136 * ink ? "#14243b" : "#f3f5f8";
  },
  true,
);
document.addEventListener(
  "error",
  ({ target }) => {
    if (target.matches?.("img[data-idea]")) {
      target.style.cssText = "max-width:100%;font-size:13px";
      target.alt = "Picture unavailable";
    }
  },
  true,
);
const ideaT = (k) => cap(k.replace(/\.? ?No (letters|text).*$/i, ""));
function explore(b, p) {
  if (!b.att.length) {
    p.innerHTML = emptyLogo(b);
    return;
  }
  const g = new Map(),
    aside = b.att.filter((c) => c.s == "R").length;
  for (const c of R.aside ? b.att : b.att.filter((c) => c.s != "R")) {
    const k = c.c || "Untitled";
    g.has(k) || g.set(k, []);
    g.get(k).push(c);
  }
  const rank = (l) => (l.some((c) => c.s == "P") ? "z" : l.at(-1).t || ""),
    G = [...g].sort((x, y) => rank(y[1]).localeCompare(rank(x[1])));
  R.pick ??= (b.att.find((c) => c.s == "P") || G[0]?.[1][0])?.k;
  const c = b.att.find((x) => x.k == R.pick);
  p.innerHTML = `<div class="two"><div>${G.map(([k, l]) => `<div class="dir"><header><h3>${esc(ideaT(k))}</h3><span class="s sm n">${l.length}</span></header><div class="cands">${l.map((c) => `<button class="cand ${c.s == "R" ? "x" : ""}" data-a="pickA:${esc(c.k)}" aria-pressed="${R.cmp ? R.cmp.includes(c.k) : R.pick == c.k}" aria-label="${esc(ideaT(k).slice(0, 60))}${c.s == "P" ? ", in use" : ""}">${aimg(c)}${c.s == "P" ? "<b>In use</b>" : ""}</button>`).join("")}</div></div>`).join("")}${aside ? `<button class="btn" data-a="aside2">${R.aside ? "Hide" : "Show"} ${aside} set aside</button>` : ""}</div>
 <div class="side dsk" style="position:sticky;top:78px">${attBox(c)}</div></div>${R.cmp ? `<div class="toast" style="z-index:30"><span>${R.cmp.length ? pl(R.cmp.length, "logo") + " chosen" : "Choose up to 4 logos"}</span><button data-a="cmpGo" ${R.cmp.length < 2 ? 'disabled style="opacity:.4"' : ""}>Compare</button></div>` : ""}`;
}
const attBox = (c) =>
  !c
    ? ""
    : `<div class="box"><h3>${c.s == "P" ? "In use" : c.s == "R" ? "Set aside" : "Try this one"}</h3>${typeof candidateLineage === "function" ? candidateLineage(c) : ""}${c.splitFailed ? '<p class="note w">Could not separate the layers. The original picture is available.</p>' : ""}${c.comparisonIncomplete ? '<p class="note w">Some logos could not be compared. Check for similar marks before approval.</p>' : ""}${c.similar?.length ? `<p class="note w">Looks like ${esc(c.similar.join(", "))}. Compare the marks before approval.</p>` : ""}${["#ffffff", "#17191b"].map((k) => `<div class="strip" style="--b:${k}">${[104, 48, 32, 16].map((z) => aimg(c, z)).join("")}</div>`).join("")}<button class="btn go" data-a="useA:${esc(c.k)}">${c.s == "P" ? "Open on the bench" : "Use this one"}</button><div class="acts"><button class="btn" style="flex:1" data-a="asideA:${esc(c.k)}">${c.s == "R" ? "Bring back" : "Set aside"}</button><button class="btn" style="flex:1" data-a="likeA">More like it</button></div><button class="btn" data-a="refineCandidate" data-v="${esc(c.k)}">Refine</button><label class="field"><span>Ask for a change</span><textarea id="ch" placeholder="Thicker lines, fewer stars"></textarea></label><button class="btn" data-a="askA">Send</button></div>`;
A.pickA = (k) => {
  const b = cur;
  if (R.cmp) {
    R.cmp.includes(k)
      ? (R.cmp = R.cmp.filter((x) => x != k))
      : R.cmp.length < 4
        ? R.cmp.push(k)
        : say("Four at a time is the most.");
    return draw(1);
  }
  R.pick = k;
  const c = b.att.find((x) => x.k == k);
  $$(".cand").forEach((e) =>
    e.setAttribute("aria-pressed", e.dataset.a == "pickA:" + k),
  );
  const s = $(".dsk");
  if (innerWidth <= 900) {
    s.innerHTML = "";
    dlg("Idea", {
      body: attBox(c).replace(
        'class="box"',
        'class="box" style="background:none;padding:0"',
      ),
    });
  } else {
    s.innerHTML = attBox(c);
    paint(s);
  }
};
A.aside2 = () => {
  R.aside = !R.aside;
  draw(1);
};
A.cmpM = () => {
  R.cmp = R.cmp ? null : [];
  draw(1);
};
A.cmpGo = () => {
  const L = R.cmp.map((k) => cur.att.find((c) => c.k == k));
  dlg("Side by side", {
    wide: 1,
    body: `<div class="cmp" style="--c:${L.length}">${L.map((c) => {
      return `<div>${aimg(c, 116)}${["#fff", "#17191b"].map((k) => `<div class="strip" style="--b:${k};justify-content:center;flex-wrap:wrap;width:100%;padding:12px">${aimg(c, 64)}${aimg(c, 32)}${aimg(c, 16)}</div>`).join("")}<button class="btn" style="background:var(--card);width:100%;padding:0 6px" data-a="useA:${esc(c.k)}">Use it</button></div>`;
    }).join("")}</div>`,
  });
};
// Preparing a bitmap may finish after a different choice or navigation.
// Only commit to the bench once both the model and its destination are ready.
let preparingLogo;
function beginLogoChoice() {
  const route = R,
    { tab, mode, pick } = route;
  const choice = () =>
    preparingLogo === choice &&
    R === route &&
    R.tab === tab &&
    R.mode === mode &&
    R.pick === pick;
  preparingLogo = choice;
  return choice;
}
A.useA = async (k) => {
  const b = cur,
    c = b.att.find((x) => x.k === k);
  if (!c) throw Error("Choose an idea first.");
  const current = beginLogoChoice();
  closeD();
  if (c.s === "P") {
    R.cmp = null;
    R.mode = "adjust";
    return draw(1);
  }
  let model;
  try {
    if (c.modelEdit) model = structuredClone(c.modelEdit);
    else if (!SV.clean || c.splitFailed) model = { src: c.src, whole: 1 };
    else if (c.v)
      model = base(c.src, c.bg || structuredClone(b.m?.bg) || { ...NIGHT }, {
        size: b.m?.size || 0.76,
      });
    else {
      say("Preparing this logo for the bench…");
      model = await wholeModel({ src: c.src });
    }
  } catch (error) {
    if (current()) throw error;
    return;
  }
  if (!current() || cur !== b || !b.att.includes(c)) return;
  keep();
  R.cmp = null;
  R.mode = "adjust";
  for (const item of b.att) if (item.s === "P") item.s = "S";
  c.s = "P";
  b.m = model;
  b.k0 = null;
  b.house = null;
  b.st = "draft";
  draw(1);
  say(
    "Chosen as a draft. " +
      (b.apps.length ? "The app keeps its logo until you approve." : ""),
    1,
  );
};
A.asideA = (k) => {
  const c = cur.att.find((x) => x.k == k);
  if (c.s == "P") return say("This one is in use. Choose another first.");
  keep();
  c.s = c.s == "R" ? "N" : "R";
  closeD();
  draw(1);
  say(
    c.s == "R" ? "Set aside. Nothing is deleted." : "Back with the others.",
    1,
  );
};
A.likeA = () => A.more6("like");
A.askA = () => {
  const e = $("#ch");
  if (!e.value.trim()) return e.focus();
  const idea = cur.att.find((c) => c.k === R.pick);
  if (idea?.assetId)
    return refineIdea(cur, idea, { instruction: e.value.trim() });
  return generateIdeas(cur, e.value.trim(), 1, idea);
};
A.more6 = (k) =>
  dlg(k === "like" ? "More like this one" : "Draw logos for " + esc(cur.name), {
    body: `<label class="field"><span>What should it show?</span><textarea id="mb">${k === "like" ? "Same idea, with fewer and thicker lines" : ""}</textarea></label><div class="field"><span>Start from</span><div class="feel">${[["A new idea", k !== "like"], ...(cur.att.length ? [["The one selected", k === "like"]] : []), ...Object.values(FAM).map((f) => [f.n + " look", false])].map(([l, o]) => `<button aria-pressed="${o}" data-a="one">${esc(l)}</button>`).join("")}</div></div><label class="field"><span>How many</span><select id="mn">${[1, 4, 6, 12].map((n) => `<option ${Number(SV.round) === n ? "selected" : ""}>${n}</option>`).join("")}</select></label><p class="s">${drawingMethod()} You can keep working while the round runs.</p><button class="btn go" data-a="mGo">Draw them</button>`,
  });
A.one = (_, e) =>
  $$("button", e.parentElement).forEach((y) =>
    y.setAttribute("aria-pressed", y == e),
  );
A.mGo = () => {
  const start = $(".dl .feel [aria-pressed=true]").textContent;
  const ref =
    start === "The one selected"
      ? cur.att.find((c) => c.k === R.pick) ||
        cur.att.find((c) => c.s === "P") ||
        cur.att[0]
      : null;
  const family = Object.values(FAM).find((f) => f.n + " look" === start);
  return generateIdeas(
    cur,
    $("#mb").value.trim(),
    Number($("#mn").value),
    ref,
    family,
  );
};
