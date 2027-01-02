const $ = (id) => document.getElementById(id),
  esc = (x) =>
    String(x ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#39;");
const icon = (name, size = 17) =>
  `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${glyphs[name] || glyphs.Circle}</svg>`;
const time = (s) =>
  new Date(Math.max(0, s || 0) * 1000)
    .toISOString()
    .slice(s >= 3600 ? 11 : 14, 19);
const statuses = ["Needs review", "In revision", "Preferred", "On hold"],
  tone = ["#ffcf83", "#9cbfff", "#cafa78", "#afafbd"];
const chip = (s) =>
  `<span class="chip" style="--tone:${tone[statuses.indexOf(s)]}">${esc(s)}</span>`;
function rec(c) {
  const entry = (store[c.id] ??= {});
  if (!Object.hasOwn(entry, "status"))
    Object.defineProperty(entry, "status", {
      value: statuses[0],
      writable: true,
    });
  return entry;
}
function cutLabel(work, cut) {
  const j = work.cuts.indexOf(cut);
  return (
    { "m0-0": "Descent", "m0-1": "Wait", "m0-2": "Baseline" }[cut.img] ||
    (cut.img === "m5-clean"
      ? "Clean edit"
      : cut.img === "m5-0"
        ? "Text callouts"
        : cut.label || "Cut " + (j + 1))
  );
}
let tid;
function toast(s) {
  clearTimeout(tid);
  $("message").textContent = s;
  $("message").hidden = false;
  tid = setTimeout(() => ($("message").hidden = true), 3200);
}
const menus = new Map();
let last,
  menuID = 0;
function menu(id, choices, current, onchange) {
  if ($(id)?.dataset.mid) menus.delete(+$(id).dataset.mid);
  const k = ++menuID;
  menus.set(k, { choices, current, onchange });
  return `<button type=button id="${esc(id)}" data-mid="${k}" class="pick" aria-expanded=false aria-haspopup=menu onclick="showMenu(this,${k})">${id === "order" ? icon("ArrowDownWideNarrow") : id === "filter" ? icon("ListFilter") : id === "version" ? icon("Layers") : ""}${id === "verdict" ? chip(current) : "<span>" + esc(current) + "</span>"}${icon("ChevronDown", 15)}</button>`;
}
function closeMenu() {
  if (last) last.setAttribute("aria-expanded", "false");
  $("popup").hidden = true;
}
function showMenu(el, k) {
  let p = $("popup"),
    m = menus.get(k);
  if (!p.hidden && last === el) return closeMenu();
  closeMenu();
  last = el;
  el.setAttribute("aria-expanded", "true");
  p.hidden = false;
  p.setAttribute("role", "menu");
  p.innerHTML = m.choices
    .map(
      (s, i) =>
        `<button role="menuitemradio" aria-checked="${m.current === s}">${statuses.includes(s) ? chip(s) : esc(s)}${s === m.current ? "<span class=push>" + icon("Check") + "</span>" : ""}</button>`,
    )
    .join("");
  let b = el.getBoundingClientRect();
  p.style.minWidth = Math.min(innerWidth - 16, Math.max(190, b.width)) + "px";
  p.style.left = "8px";
  p.style.top = "8px";
  p.style.left =
    Math.max(8, Math.min(b.left, innerWidth - p.offsetWidth - 8)) + "px";
  p.style.top =
    Math.max(
      8,
      Math.min(
        innerHeight - p.offsetHeight - 8,
        b.bottom + p.offsetHeight < innerHeight - 8
          ? b.bottom + 6
          : b.top - p.offsetHeight - 6,
      ),
    ) + "px";
  [...p.children].forEach(
    (o, i) =>
      (o.onclick = () => {
        closeMenu();
        el.focus({ preventScroll: true });
        m.onchange(m.choices[i]);
        if (el.isConnected) {
          m.current = m.choices[i];
          const label = el.querySelector("span");
          if (label) label.textContent = m.current;
        }
      }),
  );
  p.children[Math.max(0, m.choices.indexOf(m.current))]?.focus({
    preventScroll: true,
  });
  p.onkeydown = (e) => {
    if (e.key.startsWith("Arrow")) {
      e.preventDefault();
      (e.key === "ArrowDown"
        ? e.target.nextElementSibling || p.firstChild
        : e.target.previousElementSibling || p.lastChild
      ).focus();
    }
  };
}
document.addEventListener("pointerdown", (e) => {
  if (!$("popup").contains(e.target) && !last?.contains(e.target)) closeMenu();
});
window.addEventListener("resize", closeMenu);
window.addEventListener("scroll", closeMenu);
let w,
  c,
  tab,
  active = "Works",
  q = "",
  filter = "All statuses",
  order = "Studio order",
  list = false,
  view = "Original",
  observer,
  returnY = 0;
function nameOf(x) {
  return x.title.split(" · ")[0];
}
const routes = {
  works: "Works",
  library: "Library",
  quality: "Quality",
  how: "How it works",
  brief: "New work",
  settings: "Settings",
};
let navigating = false;
function navigate(path) {
  if (navigating || location.hash === "#" + path) return;
  history.pushState(null, "", location.pathname + "#" + path);
}
function route() {
  navigating = true;
  try {
    const params = new URLSearchParams(location.search);
    const [section, work, version] = location.hash.slice(1).split("/");
    const dest = section || params.get("tab");
    if (dest === "review") order = "Status";
    const id = work ? decodeURIComponent(work) : params.get("work");
    page(
      routes[dest] ||
        (["styles", "captions"].includes(dest) ? "Library" : "Works"),
    );
    if (["styles", "captions"].includes(dest))
      VL.filter(dest[0].toUpperCase() + dest.slice(1));
    if (dest === "library" && id)
      return Entry.restore(id, version, location.hash.split("/")[3]);
    if (id || dest === "chicken") {
      const index = works.findIndex(
        (w) => w.id === (id || "a-chicken-built-a-road"),
      );
      if (index < 0) return toast("This work has no playable cut.");
      const key = version ? decodeURIComponent(version) : params.get("version");
      const cut =
        dest === "chicken"
          ? works[index].cuts.findIndex((x) => x.img === "m5-clean")
          : key
            ? works[index].cuts.findIndex((x) => x.id === key)
            : 0;
      if (cut < 0) return toast("Cut unavailable.");
      openCut(index, cut);
      if (dest === "chicken") panel("Layers");
    }
  } finally {
    navigating = false;
  }
}
function page(name) {
  navigate(Object.keys(routes).find((key) => routes[key] === name) || "works");

  window.unmountSettings?.();
  closeMenu();
  observer?.disconnect();
  menus.clear();
  active = name;
  c = w = null;
  $("app").className = "";
  $("mast").innerHTML =
    `<button class="brand ghost" onclick="page('Works')"><i></i>Video Studio</button><nav>${["Works", "Library", "Quality", "How it works"].map((v) => `<button class="${name === v ? "active" : "ghost"}" onclick="page('${v}')">${v}</button>`).join("")}</nav><button class="push ghost" title="Review settings" aria-label="Review settings" onclick="page('Settings')">${icon("Settings")}</button><button class="primary" onclick="page('New work')">${icon("Plus")} New work</button>`;
  if (name === "Works") shelf();
  else if (name === "Settings") window.showSettings();
  else studioPage(name);
  scrollTo(0, 0);
}
function shelf() {
  $("app").innerHTML =
    `<div class="row shelfTitle"><h1>Works</h1><span class=count id=count></span><span class="muted push" id=summary></span></div>
 <div class="row tools"><div id=find></div>${menu(
   "filter",
   ["All statuses", ...statuses],
   filter,
   (v) => {
     filter = v;
     shelf();
   },
 )}${menu(
   "order",
   [
     "Studio order",
     "Status",
     "Title A–Z",
     "Longest first",
     "Shortest first",
     "Most cuts",
   ],
   order,
   (v) => {
     order = v;
     shelf();
   },
 )}
 <div class="viewmode push">${["LayoutGrid", "List"].map((v, i) => `<button aria-label="${i ? "List" : "Grid"} view" class="${i === Number(list) ? "active" : ""}" onclick="list=${!!i};shelf()">${icon(v)}</button>`).join("")}</div></div><div id=cards></div><div id=briefs></div>`;
  mountSearch($("find"), q, (v) => {
    q = v;
    cards();
  });
  cards();
}
function cards() {
  $("briefs").innerHTML = window.briefCards(q);
  const all = works.filter((x) => x.purpose === "concept");
  const status = (x) => rec(x.cuts[x.latest ?? 0]).status;
  let a = all.filter(
    (x) =>
      (filter === "All statuses" || status(x) === filter) &&
      [
        x.title,
        x.kind,
        x.id,
        ...x.cuts.flatMap((v) => [
          v.id,
          v.label,
          v.version.owner,
          v.version.sha256,
          v.version.deliverable_id,
        ]),
      ]
        .join(" ")
        .toLowerCase()
        .includes(q.trim().toLowerCase()),
  );
  const sort = {
    Status: (x, y) => statuses.indexOf(status(x)) - statuses.indexOf(status(y)),
    "Title A–Z": (x, y) => x.title.localeCompare(y.title),
    "Longest first": (x, y) =>
      y.cuts[y.latest ?? 0].d - x.cuts[x.latest ?? 0].d,
    "Shortest first": (x, y) =>
      x.cuts[x.latest ?? 0].d - y.cuts[y.latest ?? 0].d,
    "Most cuts": (x, y) => y.cuts.length - x.cuts.length,
  };
  if (sort[order]) a.sort(sort[order]);
  $("count").textContent = a.length;
  $("summary").textContent =
    all.reduce((n, x) => n + x.cuts.length, 0) + " cuts";
  $("cards").className = list ? "list" : "";
  $("cards").innerHTML =
    a
      .map(
        (x) =>
          `<button class=filmCard onclick="openCut(${works.indexOf(x)},${x.latest ?? 0})" title="${esc(x.title)}"><span class=poster><img src="${esc(cover(x))}" alt=""><span class=over>${icon("Play", 50)}</span><time>${time(x.cuts[x.latest ?? 0].d)}</time></span><span class=ftext><strong>${esc(nameOf(x))}</strong><span class=row>${chip(status(x))}<em>${esc(x.kind.replaceAll("-", " "))}</em><span class=push>${x.cuts.length} cut${x.cuts.length === 1 ? "" : "s"}</span></span></span></button>`,
      )
      .join("") ||
    "<div class=stack><h3>No films match</h3><button onclick=\"filter='All statuses';q='';shelf()\">Clear filters</button></div>";
}
const tabs = {
  Feedback: "MessageSquare",
  Inputs: "ListTree",
  Results: "ChartNoAxesColumn",
  Storyboard: "PanelsTopLeft",
  Layers: "Layers",
  Covers: "Image",
};
function ctrl(label, g, act, cl = "ghost") {
  return `<button class="${cl}" title="${label}" aria-label="${label}" onclick="${act}">${icon(g, 18)}</button>`;
}
function back() {
  if (active === "Library" && history.state?.entry) {
    location.hash = history.state.entry;
    return;
  }
  page(active);
  scrollTo(0, returnY);
}
function openCut(i, j, retain = false) {
  closeMenu();
  observer?.disconnect();
  if (!retain) returnY = scrollY;
  const at = retain ? $("vid").currentTime : 0;
  w = works[i];
  c = w.cuts[j];
  const entry = location.hash.startsWith("#library/")
    ? location.hash
    : history.state?.entry;
  navigate("work/" + encodeURIComponent(w.id) + "/" + encodeURIComponent(c.id));
  if (entry) history.replaceState({ entry }, "");
  tab = retain ? tab : "Feedback";
  view = "Original";
  const labels = w.cuts.map((x) => cutLabel(w, x));
  for (const [k, label] of labels.entries())
    if (labels.filter((v) => v === label).length > 1)
      labels[k] = label + " · " + w.cuts[k].id;
  loadFeedback(c);
  $("app").className = "edit";
  $("app").innerHTML =
    `<div class="row editHead">${ctrl("Back to " + active, "ArrowLeft", "back()", "back")}<h1 title="${esc(w.title)}">${esc(nameOf(w))}</h1>
 ${menu("version", labels, labels[j], (v) => openCut(i, labels.indexOf(v), true))}${verdict()}<button class=primary onclick="panel('Export')">${icon("Download")}Export</button></div>
 <div class=desk><section class=screen><div id=matte class=matte><div id=stage><video id=vid playsinline preload=auto src="${esc(c.file)}"></video><div id=layer></div><div id=ink></div></div></div>
 <div class="transport row">${ctrl("Play or pause (Space)", "Play", "toggle()", "primary playBtn")}${ctrl("Previous frame (,)", "StepBack", "seek($('vid').currentTime-1/30)", "ghost step")}${ctrl("Next frame (.)", "StepForward", "seek($('vid').currentTime+1/30)", "ghost step")}<time><span id=clock>00:00</span> / ${time(c.d)}</time><span class=push></span>${ctrl("Mute or unmute", "Volume2", "mute(this)", "ghost sound")}${speed()}${ctrl("Full screen", "Maximize", "fullscreen()")}</div>
 <div class=ruler>${Array.from({ length: 6 }, (_, n) => "<span>" + time((c.d * n) / 5) + "</span>").join("")}</div>
 <div class=timeline style="--at:0%"><div role=slider tabindex=0 id=scrub aria-label="Playhead" aria-valuemin=0 aria-valuemax="${c.d}" style="background-image:url(${c.strip || c.img + "-strip.jpg"})"></div><output id=hoverTime hidden></output><div id=needle></div><div id=markers></div></div>
 <div id=cueTrack hidden></div><div class="sourceLine row"><span>${c.size.join(" × ")} · ${c.d}s</span><span class=push>${c.img === "m5-clean" ? "Rebuilt from shot list" : "Source video"}</span></div></section>
 <aside id=editor><nav id=rail></nav><div id=pane></div></aside></div>`;
  let v = $("vid");
  v.onloadedmetadata = () => {
    if (v !== $("vid")) return;
    if (!c.d && Number.isFinite(v.duration)) c.d = v.duration;
    filmstrip(c, v, $("scrub"));
    resizeStage();
    v.currentTime = Math.min(
      at || (!retain && c.img === "m5-clean" ? 0.28 : 0),
      v.duration,
    );
    tick();
  };
  v.onplay = () => {
    document.querySelector(".playBtn").innerHTML = icon("Pause");
    const loop = () => {
      if (v !== $("vid") || v.paused) return;
      tick();
      requestAnimationFrame(loop);
    };
    loop();
  };
  v.onpause = () => {
    if (v === $("vid"))
      document.querySelector(".playBtn").innerHTML = icon("Play");
  };
  v.ontimeupdate = tick;
  v.onclick = () => {
    $("matte").classList.contains("expanded")
      ? $("matte").classList.remove("expanded")
      : toggle();
  };
  v.onerror = () => toast("This review file could not be played.");
  const s = $("scrub"),
    scrubTo = (e) => {
      let b = s.getBoundingClientRect();
      seek(((e.clientX - b.left) * c.d) / b.width);
    };
  s.onpointerdown = (e) => {
    s.setPointerCapture(e.pointerId);
    scrubTo(e);
  };
  s.onpointermove = (e) => {
    if (s.hasPointerCapture(e.pointerId)) scrubTo(e);
    const b = s.getBoundingClientRect(),
      x = Math.min(b.width, Math.max(0, e.clientX - b.left)),
      o = $("hoverTime"),
      t = (x * c.d) / b.width;
    o.hidden = false;
    o.textContent = time(t) + "." + (Math.floor(t * 10) % 10);
    o.style.left = Math.min(b.width - 38, Math.max(38, x)) + "px";
  };
  s.onpointerleave = () => ($("hoverTime").hidden = true);
  s.onpointerup = s.onpointerleave;
  observer = new ResizeObserver(resizeStage);
  observer.observe($("matte"));
  resizeStage();
  panel(tab);
  scrollTo(0, 0);
}
function verdict() {
  return menu("verdict", statuses, rec(c).status, (v) => setReviewStatus(c, v));
}
function speed(rate = "1×") {
  return menu(
    "speed",
    ["0.5×", "0.75×", "1×", "1.25×", "1.5×", "2×"],
    rate,
    (v) => {
      $("vid").playbackRate = parseFloat(v);
      $("speed").outerHTML = speed(v);
    },
  );
}
function fullscreen() {
  if (document.fullscreenElement) document.exitFullscreen();
  else
    $("matte")
      .requestFullscreen()
      .catch(() => {
        $("matte").classList.toggle("expanded");
        resizeStage();
      });
}
function mute(el) {
  let v = $("vid");
  v.muted = !v.muted;
  el.innerHTML = icon(v.muted ? "VolumeX" : "Volume2");
}
function toggle() {
  let v = $("vid");
  if (v.paused) v.play().catch(() => toast("Playback interrupted"));
  else v.pause();
}
function seek(t) {
  let v = $("vid");
  v.pause();
  v.currentTime = Math.max(0, Math.min(t, v.duration || c.d));
  tick();
}
function tick() {
  if (!$("vid")) return;
  const t = $("vid").currentTime;
  $("clock").textContent = time(t) + "." + (Math.floor(t * 10) % 10);
  $("scrub").parentNode.style.setProperty(
    "--at",
    Math.min(100, (t / (c.d || 1)) * 100) + "%",
  );
  $("scrub").setAttribute("aria-valuenow", t.toFixed(2));
  if (tab === "Feedback") reviewTick();
  if (tab === "Layers") {
    layersTick();
    let cues = $("cueTrack").children;
    layerList().forEach((l, i) =>
      cues[i]?.classList.toggle("current", t >= l.start && t < l.end),
    );
  }
  if (tab === "Export") deliveryTick();
  if (tab === "Storyboard")
    document
      .querySelectorAll(".beat")
      .forEach((el, i) =>
        el.classList.toggle(
          "active",
          i === Math.min(9, Math.floor((t * 10) / c.d)),
        ),
      );
  if ($("composite")) {
    let a = $("composite"),
      ctx = a.getContext("2d");
    ctx.clearRect(0, 0, a.width, a.height);
    paintLayers(ctx, t, a.width, a.height);
  }
}
function cropName() {
  return view;
}
function setCrop(name) {
  view = name;
  resizeStage();
}
function ratio() {
  let v = $("vid");
  return v.videoWidth
    ? v.videoWidth / v.videoHeight
    : c.size[0] && c.size[1]
      ? c.size[0] / c.size[1]
      : 16 / 9;
}
function crop() {
  let r = ratio(),
    s =
      view === "Vertical"
        ? 9 / 16
        : view === "Square"
          ? 1
          : view === "Wide"
            ? 16 / 9
            : view === "Feed"
              ? 4 / 5
              : r;
  let w = Math.min(1, s / r),
    h = Math.min(1, r / s);
  return { x: (1 - w) / 2, y: (1 - h) / 2, w, h };
}
function resizeStage() {
  if (!$("stage")) return;
  let m = $("matte"),
    r = crop(),
    a = (ratio() * r.w) / r.h;
  m.classList.toggle("portrait", a < 0.95);
  let b = Math.min(m.clientWidth, m.clientHeight * a);
  Object.assign($("stage").style, {
    width: b + "px",
    height: b / a + "px",
    left: (m.clientWidth - b) / 2 + "px",
    top: (m.clientHeight - b / a) / 2 + "px",
  });
  Object.assign($("vid").style, {
    width: 100 / r.w + "%",
    height: 100 / r.h + "%",
    left: (-100 * r.x) / r.w + "%",
    top: (-100 * r.y) / r.h + "%",
  });
  if ($("composite")) {
    $("composite").width = b * 2;
    $("composite").height = (b * 2) / a;
  }
  tick();
}
function panel(name) {
  tab = name;
  closeMenu();
  $("ink").replaceChildren();
  $("layer").replaceChildren();
  $("pane").replaceChildren();
  $("rail").innerHTML = Object.entries(tabs)
    .map(
      ([t, g]) =>
        `<button onclick="panel('${t}')" class="${t === tab ? "active" : "ghost"}" aria-pressed="${t === tab}">${icon(g, 15)}${t}</button>`,
    )
    .join("");
  if (!["Layers", "Export"].includes(name))
    $("layer").innerHTML =
      '<canvas id=composite style="width:100%;height:100%"></canvas>';
  const fn = {
    Feedback: review,
    Layers: layers,
    Covers: covers,
    Export: delivery,
    Storyboard: board,
    Inputs: inputs,
    Results: results,
  }[name];
  $("editor").scrollTop = 0;
  fn();
  markers();
  refreshCues();
  resizeStage();
  if (innerWidth <= 880 && name === "Export")
    $("editor").scrollIntoView({ block: "start" });
}
function refreshCues() {
  const track = $("cueTrack");
  track.hidden = tab !== "Layers" || !layerList().length;
  if (track.hidden) return;
  const rows = [];
  track.innerHTML = layerList()
    .map((l, i) => {
      let r = rows.findIndex((end) => end <= l.start);
      if (r < 0) r = rows.length;
      rows[r] = l.end;
      return `<button aria-label="Edit ${esc(l.text)}" title="${esc(l.text)}" style="top:${r * 21}px;left:${(100 * l.start) / c.d}%;width:${(100 * (l.end - l.start)) / c.d}%;opacity:${l.hidden ? 0.28 : 1}" onclick="$('lyRoot').querySelector('[data-act=select${i}]').click()">${esc(l.text)}</button>`;
    })
    .join("");
  track.style.height = Math.min(86, rows.length * 21) + "px";
}
function datum(t, x) {
  return `<div class=datum><strong>${esc(t)}</strong><span class=muted>${esc(x)}</span></div>`;
}
async function inputs() {
  const chicken = c.img === "m5-clean";
  $("pane").innerHTML =
    "<h3>Cut record</h3>" +
    datum(
      "Source",
      chicken ? "Reconstructed from cut.json and original soundtrack" : c.id,
    ) +
    datum("Format", w.kind) +
    datum("Owner", c.version?.owner || "Not recorded") +
    datum("Manifest", c.version?.manifest_path || "Not recorded") +
    datum("Origin", c.version?.origin || "Not recorded") +
    datum("Picture fingerprint", c.sha ? c.sha + "…" : "Not recorded") +
    datum(
      "Declared models",
      Object.entries(c.models || {})
        .map(([k, v]) => k + " · " + v)
        .join(", ") || "No attribution recorded",
    ) +
    datum(
      "Timed layers",
      layerList().length + " in this edit" + (chicken ? " · captions.srt" : ""),
    ) +
    datum(
      "Research and production notes",
      chicken
        ? "Village Chicken · source shot list, in-game recording and voice mix. See Minecraft in Library for production guidance."
        : c.version?.summary || w.summary || "No research notes recorded.",
    ) +
    '<button style="margin-top:16px" onclick="page(\'Library\')">Production library ' +
    icon("ArrowUpRight") +
    "</button>";
  const target = c;
  mediaLocations(target);
  try {
    const res = await fetch(
      "/api/v1/quality/snapshots/" + encodeURIComponent(target.id),
    );
    if (!res.ok) return;
    const snapshot = await res.json();
    if (tab !== "Inputs" || c !== target) return;
    for (const [key, label] of Object.entries({
      brief: "Original brief",
      recipe: "Creative choices",
      execution: "Production record",
      evidence: "Checks and provenance",
      unknowns: "Missing evidence",
    })) {
      if (snapshot[key])
        $("pane").insertAdjacentHTML(
          "beforeend",
          '<details class="receipt"><summary>' +
            label +
            "</summary><pre>" +
            esc(JSON.stringify(snapshot[key], null, 2)) +
            "</pre></details>",
        );
    }
  } catch {
    if (c === target) toast("Snapshot unavailable");
  }
}
function results() {
  const a = c.mix ?? levels[c.id],
    v = $("vid");
  $("pane").innerHTML =
    '<div class="row"><h3>Delivery checks</h3><button class="push ghost" onclick="results()">' +
    icon("RefreshCcw") +
    " Refresh</button></div>" +
    datum(
      "Review file",
      v.error
        ? "Playback failed"
        : v.readyState
          ? "Loaded · " +
            v.videoWidth +
            " × " +
            v.videoHeight +
            " · " +
            v.duration.toFixed(1) +
            " seconds"
          : "Loading metadata",
    ) +
    datum(
      "Source mix",
      a?.[0]
        ? a[0] +
            " LUFS · " +
            a[1] +
            " dBTP" +
            (+a[1] >= 0 ? " · check true peak" : "")
        : "No verified loudness measurement",
    ) +
    datum(
      "Framing",
      ratio() > 1
        ? "Landscape · check a vertical crop before short-form delivery"
        : "Portrait or square · check landscape adaptation",
    ) +
    datum(
      "Layer timing",
      layerList().filter((x) => x.end > c.d || x.start < 0 || x.start >= x.end)
        .length + " out of range",
    ) +
    datum(
      "Still to verify",
      "Full decode, text collisions, caption sync, source rights and destination rules.",
    ) +
    '<button style="margin-top:16px" onclick="panel(\'Export\')">Inspect output ' +
    icon("ArrowRight") +
    "</button>";
}
function board() {
  if (!c.d) {
    $("pane").textContent =
      "Waiting for a playable duration. Reopen Storyboard after the video loads.";
    return;
  }
  const beats = (rec(c).beats ??= {});
  $("pane").innerHTML =
    `<div class=stack><h3>Storyboard</h3><p class=muted>Ten samples from this cut. Select a shot to plan a change. The feed image lives in Covers.</p><textarea aria-label="Shot direction" placeholder="Add direction for the selected shot" rows=2 id=direction></textarea><div id=shots class=stack></div></div>`;
  let selected;
  function select(i) {
    selected = i;
    $("direction").value = beats[i] || "";
    $("direction").placeholder = "Shot " + (i + 1) + " · add a direction";
  }
  $("shots").innerHTML = Array.from(
    { length: 10 },
    (_, i) =>
      `<button class=beat><span class=frame style="background-image:url(${c.strip || c.img + "-strip.jpg"});background-position:${(i * 100) / 9}% 50%"></span><span><small>${time(((i + 0.5) * c.d) / 10)}</small><strong>${esc(beats[i] || "Shot " + (i + 1))}</strong></span></button>`,
  ).join("");
  [...$("shots").children].forEach(
    (b, i) =>
      (b.onclick = () => {
        select(i);
        seek(((i + 0.5) * c.d) / 10);
      }),
  );
  $("direction").oninput = (e) => {
    beats[selected] = e.target.value;
    $("shots").children[selected].querySelector("strong").textContent =
      beats[selected] || "Shot " + (selected + 1);
    save();
  };
  select(Math.min(9, Math.floor(($("vid").currentTime * 10) / c.d)));
}
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") {
    if (!$("popup").hidden) last?.focus();
    closeMenu();
    $("matte")?.classList.remove("expanded");
    return;
  }
  if (e.target.closest("textarea,input,select,[contenteditable],#popup"))
    return;
  if (e.key === "/" && $("find")) {
    e.preventDefault();
    $("find").querySelector("input").focus();
  }
  if (!$("vid")) return;
  if (e.key === " " && !e.target.closest("button")) {
    e.preventDefault();
    toggle();
  }
  let delta = { ArrowLeft: -5, ArrowRight: 5, ",": -1 / 30, ".": 1 / 30 }[
    e.key
  ];
  if (delta) {
    e.preventDefault();
    seek($("vid").currentTime + delta);
  }
});
window.startStudio = async function () {
  $("app").textContent = "Opening Video Studio…";
  try {
    await Promise.all([loadCatalog(), workspace.load(), Entry.load()]);
    await loadAllFeedback();

    route();
    window.addEventListener("hashchange", route);
  } catch (err) {
    console.error(err);
    $("app").innerHTML =
      "<h2>Could not open Video Studio</h2><p>" +
      esc(err.message) +
      '</p><button onclick="location.reload()">Try again</button>';
  }
};
