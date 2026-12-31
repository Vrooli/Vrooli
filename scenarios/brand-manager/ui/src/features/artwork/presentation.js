"use strict";
/* ---------- the lamp, pictures and clips ---------- */
function lampPad(p) {
  const e = $("#lamp", p);
  if (!e) return;
  const i = $("i", e),
    set = (x, y) => {
      SV.light = [clampv(x, -1, 1), clampv(y, -1, 1)];
      pos();
      HERO?.wake();
      $("[data-a=lampF]", p).setAttribute("aria-pressed", false);
    },
    pos = () => {
      const [x, y] = SV.light || [-0.4, 0.6];
      i.style.left = 50 + x * 42 + "%";
      i.style.top = 50 - y * 42 + "%";
      e.classList.toggle("auto", !SV.light);
    };
  pos();
  e.onpointerdown = e.onpointermove = (v) => {
    if (v.type == "pointermove" && !v.buttons) return;
    const r = e.getBoundingClientRect();
    try {
      e.setPointerCapture(v.pointerId);
    } catch {}
    set(
      ((v.clientX - r.left) / r.width) * 2.3 - 1.15,
      1.15 - ((v.clientY - r.top) / r.height) * 2.3,
    );
  };
  e.onkeydown = (v) => {
    const d = {
      ArrowLeft: [-0.1, 0],
      ArrowRight: [0.1, 0],
      ArrowUp: [0, 0.1],
      ArrowDown: [0, -0.1],
    }[v.key];
    if (!d) return;
    v.preventDefault();
    const [x, y] = SV.light || [-0.4, 0.6];
    set(x + d[0], y + d[1]);
  };
}
A.lampF = () => {
  SV.light = null;
  draw(1);
};
const showCanvas = async (b, z, o = {}) => {
  const c = Engine.mk(z),
    k = "x" + b.id,
    m = await showM(b);
  if (!Scene.ok || (!o.ap && SV.fin == "flat")) {
    await drawAny(c, look(b), { dpr: 1 });
    return c;
  }
  await Scene.skin(k, m, { z: 1024, hz: 256 });
  Scene.render(c, k, {
    f0: o.flat ? "flat" : SV.fin,
    t: z * (o.ap ? 0.6 : 0.74),
    ap: o.ap || 0,
    gap: Math.min(0.52, 1.15 / (m.layers?.length + 1 || 2)),
    ax: o.ap ? -0.98 : 0,
    az: o.ap ? 0.62 : 0,
    lx: (SV.light || [-0.4, 0.6])[0],
    ly: (SV.light || [-0.4, 0.6])[1],
    floor: 1,
    shine: SV.shine,
    rel: SV.depth,
    ks: 14,
    ...o.v,
  });
  return c;
};
const give = (blob, n) => {
    const l = document.createElement("a");
    l.href = URL.createObjectURL(blob);
    l.download = n;
    l.click();
    setTimeout(() => URL.revokeObjectURL(l.href), 20000);
  },
  slug = (b) => b.name.toLowerCase().replace(/[^a-z0-9]+/g, "-");
A.shot = async () => {
  const c = await showCanvas(cur, 1600, { ap: R.vw == "apart" ? 1 : 0 });
  c.toBlob((b) => {
    give(b, `${slug(cur)}-${SV.fin}.png`);
    say("Picture made, 1600 pixels, clear background.");
  });
};
A.clip = async () => {
  const b = cur,
    c = Engine.mk(720);
  if (
    !Scene.ok ||
    !c.captureStream ||
    !window.MediaRecorder ||
    !window.createImageBitmap
  )
    return say("This browser cannot make clips. Save a picture instead.");
  const T = ["video/mp4", "video/webm;codecs=vp9", "video/webm"].find((t) =>
    MediaRecorder.isTypeSupported(t),
  );
  if (!T) return say("This browser cannot encode a clip.");
  const m = await showM(b),
    k = "clip" + b.id;
  await Scene.skin(k, m, { z: 512, hz: 256 });
  const g = c.getContext("2d"),
    q = Engine.mk(720),
    recorderOptions = { mimeType: T, videoBitsPerSecond: 8e6 },
    out = [];
  const bg = getComputedStyle(document.body).backgroundColor;
  const frames = [],
    rate = 15;
  // Prepare frames before recording so software WebGL cannot shorten
  // the clip by spending the first seconds compiling or drawing the scene.
  for (let index = 0; index < 4 * rate; index++) {
    const p = index / (4 * rate),
      a = p * Math.PI * 2,
      o = Math.max(0, Math.sin(a - Math.PI / 2) * 0.5 + 0.5),
      e = o * o * (3 - 2 * o);
    Scene.render(q, k, {
      f0: SV.fin,
      t: 720 * (0.62 - 0.12 * e),
      ap: e,
      gap: Math.min(0.5, 1.15 / (m.layers?.length + 1 || 2)),
      ax: -0.98 * e + (1 - e) * 0.05 * Math.sin(a),
      az: 0.62 * e,
      ay: 0.12 * Math.sin(a) * (1 - e),
      lx: -0.4 + 0.5 * Math.sin(a),
      ly: 0.6,
      floor: 1,
      shine: SV.shine,
      rel: SV.depth,
    });
    frames.push(await createImageBitmap(q));
    if (index % 10 === 0)
      say(
        "Preparing the clip. " +
          Math.round((100 * (index + 1)) / (rate * 4)) +
          "%",
      );
  }
  const rec = new MediaRecorder(c.captureStream(rate), recorderOptions);
  rec.ondataavailable = (e) => e.data.size && out.push(e.data);
  rec.onstop = () => {
    rec.stream.getTracks().forEach((track) => track.stop());
    if (!out.length) return say("Could not record a clip.");
    const f = new Blob(out, { type: T.split(";")[0] });
    give(f, `${slug(b)}-${SV.fin}.${T.includes("mp4") ? "mp4" : "webm"}`);
    say("Clip made, 4 seconds, and it loops.");
  };
  let frame = 0;
  function display() {
    g.fillStyle = bg;
    g.fillRect(0, 0, 720, 720);
    g.drawImage(frames[frame], 0, 0);
    frames[frame++].close();
  }
  say("Recording 4 seconds.");
  rec.start(250);
  const start = performance.now();
  function play() {
    if (frame === frames.length) {
      rec.stop();
      return;
    }
    display();
    setTimeout(
      play,
      Math.max(0, start + (frame * 1000) / rate - performance.now()),
    );
  }
  play();
};

/* ---------- with the name ---------- */
const WF = { w: (v) => v, track: (v) => v + "%", gap: pct };
const ws = (k, l, v, a, b, s) =>
  `<label class="sl"><span>${l}</span><output>${WF[k](v)}</output><input type="range" data-w="${k}" min="${a}" max="${b}" step="${s}" value="${v}" aria-label="${l}"></label>`;
function withName(b, p) {
  const w = b.wd,
    k = kol(b),
    f = wk(b),
    z = clampv(
      (Math.min(innerWidth, 1000) - 90) /
        (b.name.length * 0.62 + (w.lay == "side" ? 2 : 0)),
      20,
      46,
    ),
    s = z * 0.52,
    c = (bg, h, x = "130") =>
      `<div class="scene" style="min-height:${x}px;padding:14px;${bg}">${h}</div>`,
    ln = "background:#fff;box-shadow:inset 0 0 0 1px var(--line)";
  p.innerHTML = `<div class="bench"><div style="display:grid;gap:12px">${c(ln, word(b, z), 230)}<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:12px">${c(`background:${k};color:${f}`, word(b, s, { c: f, io: symb(b) }))}${c("background:#17191b;color:#fff", word(b, s, { c: "#fff" }))}${b.m ? c(ln, word(b, s, { io: plain })) : ""}</div></div>
 <div class="ctl" style="padding:0">${seg(
   "wl",
   [
     ["side", "Side"],
     ["stack", "Stacked"],
     ["name", "Name only"],
   ],
   w.lay,
   "Layout",
 )}<div class="field"><span>Typeface</span><div style="display:grid;gap:4px">${Object.entries(
   FACES,
 )
   .map(
     ([q, l]) =>
       `<button class="row" style="min-height:50px;${w.font == q ? "background:var(--panel)" : ""}" data-a="wf:${q}" aria-pressed="${w.font == q}"><span class="g el" style="font:600 21px/1.3 ${q}">${esc(b.name)}</span><em>${l}</em></button>`,
   )
   .join(
     "",
   )}</div></div>${w.font == "Young" ? "" : ws("w", "Weight", w.w, 400, 800, 10)}${ws("track", "Letter spacing", w.track, -8, 20, 1)}${w.lay == "name" ? "" : ws("gap", "Gap", w.gap, 0.05, 1, 0.05)}<div class="set" style="border:0;padding:0"><div class="g" style="flex-basis:160px"><h3>All capitals</h3></div>${sw(w.up, "All capitals", "wup")}</div><p class="s sm">Every typeface here is free to use in apps, print and logos.</p></div></div>`;
  $$("[data-w]", p).forEach((e) => {
    e.oninput = () => {
      const q = e.dataset.w;
      w[q] = +e.value;
      $$(".word", p).forEach((x) => {
        x.style.fontWeight = w.w;
        x.style.letterSpacing = w.track / 100 + "em";
        x.style.setProperty("--gap", w.gap + "em");
      });
      $("output", e.parentElement).textContent = WF[q](w[q]);
    };
    e.onchange = () => mark(b);
  });
}
const wset = (o) => {
  Object.assign(cur.wd, o);
  mark(cur);
  draw(1);
};
A.wl = (k) => wset({ lay: k });
A.wf = (k) => wset({ font: k, ...(k == "Young" ? { w: 400 } : {}) });
A.wup = () => wset({ up: !cur.wd.up });
