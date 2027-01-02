"use strict";
/* ---------- guide ---------- */
const reads = (a, b) => {
  const c = Engine.contrast(a, b);
  return {
    c,
    t:
      c >= 7
        ? "Great for reading"
        : c >= 4.5
          ? "Good for reading"
          : c >= 3
            ? "Big text only"
            : "Not for text",
    k: c >= 4.5 ? "" : c >= 3 ? "w" : "b",
  };
};
A.gm = (k) => {
  R.gm = k;
  draw(1);
};
const bar = (l, r = "") =>
  `<div style="display:flex;flex-wrap:wrap;gap:10px;justify-content:space-between;margin-bottom:18px">${l}${r}</div>`;
function guide(b, p) {
  const g = R.gm || "read";
  p.innerHTML =
    bar(
      seg(
        "gm",
        [
          ["read", "Read"],
          ["edit", "Edit"],
          ["agent", "For agents"],
        ],
        g,
        "Guide",
      ),
      '<button class="btn" data-a="shareG">Share</button>',
    ) + { read: gRead, edit: gEdit, agent: gAgent }[g](b);
  if (g == "edit") gWire(b, p);
  if (g == "read") prepareGuide(b, $(".guide", p));
}
// Bind readiness to this rendered page. Redrawing or changing brands
// discards both the pending diagrams and any pending print request.
const guideReady = new WeakMap();
function prepareGuide(b, page) {
  const figures = $(".how", page);
  if (!figures) return;
  figures.setAttribute("aria-busy", "true");
  const status = document.createElement("p");
  status.setAttribute("role", "status");
  status.textContent = "Preparing drawings…";
  figures.prepend(status);
  const ready = built(b, page)
    .then(
      () => {
        status.remove();
        return true;
      },
      (error) => {
        if (page.isConnected) {
          console.error(error);
          status.setAttribute("role", "alert");
          status.innerHTML =
            'The guide drawings could not be prepared. <button class="btn" data-a="gm:read">Try again</button>';
        }
        return false;
      },
    )
    .finally(() => figures.removeAttribute("aria-busy"));
  guideReady.set(page, ready);
}

/* the two drawings in the guide: measured, and taken apart */
async function built(b, page) {
  const a = $("#gd1", page),
    c = $("#gd2", page);
  if (!a) return;
  const m = await showM(b),
    G =
      "h" in m
        ? { w: 0, h: 0, cx: 50, cy: 50, rot: 0, r: 22.37 }
        : await gauge(m);
  if (!a.isConnected) return;
  a.innerHTML = `${bic(b, 240)}<svg viewBox="-26 -14 152 132" class="ov" aria-hidden="true"><g class="ms">${linesSvg(G, { on: { size: 1, corner: 1, edge: 1, centre: 1 } })}</g></svg>`;
  paint(a);
  if (!Scene.ok) {
    c.innerHTML = bic(b, 200);
    paint(c);
    return;
  }
  const w = c.clientWidth || 340,
    h = 300,
    d = Math.min(2, DPR()),
    v = Engine.mk(Math.round(w * d), Math.round(h * d)),
    k = "g" + b.id;
  await Scene.skin(k, m, { z: 512, hz: 256 });
  if (!c.isConnected) return;
  const n = Scene.sets.get(k).L.length,
    q = {
      f0: SV.fin,
      t: w * d * 0.42,
      ap: 1,
      gap: Math.min(0.5, 1.1 / n),
      ax: -0.98,
      az: 0.62,
      lx: -0.4,
      ly: 0.6,
      floor: 1,
      dx: -w * d * 0.12,
      up: 0,
      rel: SV.depth,
      shine: SV.shine,
    };
  Scene.render(v, k, q);
  if (!c.isConnected) return;
  v.style.cssText = `width:${w}px;height:${h}px;display:block`;
  let Y = 1e9;
  const L = Scene.sets.get(k).L.map((l, i) => {
    const [x, y] = Scene.project(q, 0.5, 0.5, q._Z[i]).map((t) => t / d);
    Y = Math.min(y, Y - 26);
    return `<path class="ld" d="M${x} ${y}L${w - 108} ${Y}H${w - 102}"/><text x="${w - 98}" y="${Y + 5}">${esc(l.name.length > 14 ? l.name.slice(0, 13) + "…" : l.name)}</text>`;
  });
  c.innerHTML = `<svg viewBox="0 0 ${w} ${h}" class="ov">${SV.ln ? apartSvg(Scene.sets.get(k), q, 1, d) : ""}${L.join("")}</svg>`;
  c.prepend(v);
  $("#gd2t", page).textContent =
    `Its ${pl(n, "layer")}, bottom to top: ${Scene.sets
      .get(k)
      .L.map((l) => l.name)
      .join(", ")}.`;
}
const gAgent = (b) =>
  `<div class="two"><pre id="md">${esc(mdOf(b))}</pre><div class="side"><div class="box"><h3>What an agent reads</h3><p class="s">Written fresh from this brand each time it is asked for, so it is never out of date.</p><button class="btn go" data-a="cpy:md">Copy</button></div><div class="box"><h3>How they get it</h3><p class="s">Any agent on this computer can ask by name.</p><code>brand-manager workspace get ${esc(b.id)} --json</code></div><div class="box"><h3>Colour and type file</h3><p class="s">In the open design tokens format, so other tools read it too.</p><button class="btn" data-a="tok">See it</button></div></div></div>`;
function gEdit(b) {
  const lk = (k) =>
    `<button class="lock" data-a="lock:${k}" aria-pressed="${!!b.lock[k]}">${I(b.lock[k] ? "lock" : "open")}${b.lock[k] ? "Agents must ask" : "Agents may edit"}</button>`;
  return `<div class="form"><label class="field"><span>Name</span><input data-g="name" value="${esc(b.name)}"></label><div class="field"><span>One line${lk("line")}</span><input data-g="line" aria-label="One line" value="${esc(b.line)}" placeholder="What it is, in a breath"></div><div class="field"><span>The story${lk("story")}</span><textarea data-g="story" aria-label="The story" placeholder="Why it exists, and why the logo looks the way it does">${esc(b.story || "")}</textarea></div>
 <div class="field"><span>Colours${lk("colours")}</span><div style="display:grid;gap:8px">${b.cols.map((c, i) => `<div class="col" style="gap:8px"><input type="color" value="${c.h}" data-ci="${i}" aria-label="${esc(c.n)}"><input value="${esc(c.n)}" data-cn="${i}" aria-label="Colour name" style="flex:1;padding-inline:10px"><select data-cr="${i}" aria-label="What it is for" style="flex:0 1 128px;padding-inline:8px 2px">${["Main", "On main", "Accent", "Second", "Background", "Panels", "Text"].map((r) => `<option ${r == c.r ? "selected" : ""}>${r}</option>`).join("")}</select><button class="sq" data-a="cdel:${i}" aria-label="Remove ${esc(c.n)}">${I("x")}</button></div>`).join("")}</div><div class="acts"><button class="btn" data-a="cadd">${I("plus")}Add a colour</button>${b.m ? '<button class="btn" data-a="cfrom">Take them from the logo</button>' : ""}</div></div>
 <div class="field"><span>Type${lk("type")}</span><div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">${[
   ["h", "Headings"],
   ["b", "Text"],
 ]
   .map(
     ([k, l]) =>
       `<label class="field"><span style="font-weight:500">${l}</span><select data-ty="${k}" style="width:100%">${Object.entries(
         FACES,
       )
         .map(
           ([f, n]) =>
             `<option value="${f}" ${b.type[k] == f ? "selected" : ""}>${n}</option>`,
         )
         .join("")}</select></label>`,
   )
   .join("")}</div></div>
 <div class="field"><span>How it speaks${lk("voice")}</span><textarea data-v="say" aria-label="How it speaks" placeholder="Like a friend who knows the trade">${esc(b.voice.say || "")}</textarea></div><div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:12px"><label class="field"><span>It would say</span><textarea data-v="yes">${esc(b.voice.yes || "")}</textarea></label><label class="field"><span>It would never say</span><textarea data-v="no">${esc(b.voice.no || "")}</textarea></label></div><button class="btn" data-a="wrt" style="justify-self:start">Suggest wording</button></div>`;
}
function gWire(b, p) {
  // The autosave clock starts on input. Waiting for blur would report a
  // clean workspace while the focused text still existed only in the DOM.
  const on = (selector, update) => {
    for (const field of $$(selector, p)) {
      field.oninput = () => {
        if (update(field) !== false) mark(b);
      };
    }
  };
  on("[data-g]", (field) => {
    const key = field.dataset.g;
    const value = key === "name" ? field.value.trim() : field.value;
    if (key === "name") {
      if (!value) return false;
      if (b.name === value) return false;
      delete b.nm;
      $(".band h1").textContent = value;
    }
    b[key] = value;
    if (key === "line") $(".band .g p").textContent = value;
  });
  const name = $('[data-g="name"]', p);
  if (name)
    name.onchange = () => {
      if (!name.value.trim())
        say("A brand needs a name. The previous name was kept.");
      name.value = b.name;
    };
  on("[data-v]", (e) => (b.voice = { ...b.voice, [e.dataset.v]: e.value }));
  on("[data-ci]", (e) => (b.cols[e.dataset.ci].h = e.value));
  on("[data-cn]", (e) => (b.cols[e.dataset.cn].n = e.value));
  on("[data-cr]", (e) => (b.cols[e.dataset.cr].r = e.value));
  on("[data-ty]", (e) => (b.type = { ...b.type, [e.dataset.ty]: e.value }));
}
function gRead(b) {
  const k = kol(b),
    f = wk(b),
    pr = [];
  for (const x of b.cols)
    for (const y of b.cols)
      if (
        x != y &&
        ["Main", "Background", "Panels", "Accent"].includes(x.r) &&
        pr.length < 6
      ) {
        const q = reads(x.h, y.h);
        if (q.c > 1.8) pr.push([x, y, q]);
      }
  const uses = b.m
    ? [
        ["", "Full icon anywhere", "#f1efe9", bic(b, 84)],
        ["", "Symbol on a brand colour", k, bic(b, 84, symIo)],
        [
          "",
          "One colour, for stamps and engraving",
          "#ffffff",
          bic(b, 84, plain),
        ],
        [
          "b",
          "Never on a busy picture",
          "linear-gradient(45deg,#d98f5c 20%,#5f8d6a 20% 45%,#e2c65f 45% 60%,#7c5a8d 60%)",
          bic(b, 84, symIo),
        ],
        [
          "b",
          "Never stretched",
          "#f1efe9",
          `<span style="transform:scale(1.5,.8)">${bic(b, 64)}</span>`,
        ],
        [
          "b",
          "Never tilted",
          "#f1efe9",
          `<span style="transform:rotate(17deg)">${bic(b, 76)}</span>`,
        ],
      ]
    : [];
  return `<div class="guide"><section class="hero" style="--k:${k};--f:${f}">${look(b) ? word(b, Math.min(clampv(innerWidth / 14, 32, 64), (Math.min(innerWidth, 1200) - 100) / (b.name.length * 0.56 + 1.4)), { c: f, io: symb(b) }) : `<h2 style="font-size:clamp(28px,8vw,44px);overflow-wrap:break-word;min-width:0">${esc(b.name)}</h2>`}<p style="font-family:${b.type.h}">${esc(b.line)}</p></section>
 ${b.story ? `<section><h2 style="margin-bottom:10px">Why it looks like this</h2><p style="max-width:62ch;font-size:18px">${esc(b.story)}</p></section>` : ""}
 <section><h2 style="margin-bottom:16px">Colours</h2>${b.cols.length ? `<div class="big">${b.cols.map((c) => `<div style="--k:${c.h};--f:${onK(c.h)}"><b>${esc(c.n)}</b>${c.h}<br>${c.r}</div>`).join("")}</div>${pr.length ? `<h3 style="margin:26px 0 12px">Which go together</h3><div class="dn">${pr.map(([x, y, q]) => `<figure><div class="pic" style="--b:${x.h};color:${y.h};font:650 30px ${b.type.h}">Aa</div><figcaption>${ck(q.k)}<span>${esc(y.n)} on ${esc(x.n)}<br><span class="s">${q.t}</span></span></figcaption></figure>`).join("")}</div>` : ""}` : '<p class="s">None chosen yet.</p>'}</section>
 <section><h2 style="margin-bottom:16px">Type</h2><p style="font:${b.type.h == "Young" ? 400 : 680} clamp(30px,5vw,54px)/1.08 ${b.type.h};letter-spacing:-.02em;text-wrap:balance">${esc(b.voice.yes || b.line || b.name)}</p><p class="s sm" style="margin:10px 0 22px">Headings: ${FACES[b.type.h]}</p><p style="font:400 18px/1.6 ${b.type.b};max-width:60ch">${esc(b.story || b.voice.say || b.line || b.name)}</p><p class="s sm" style="margin-top:10px">Text: ${FACES[b.type.b]}</p></section>
 <section><h2 style="margin-bottom:10px">Voice</h2><p style="max-width:62ch;font-size:18px">${esc(b.voice.say || "Not written yet.")}</p>${b.voice.yes ? `<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(230px,1fr));gap:14px;margin-top:18px"><div class="box">${ck()}<p style="font-size:18px">“${esc(b.voice.yes)}”</p></div><div class="box">${ck("b")}<p style="font-size:18px">“${esc(b.voice.no)}”</p></div></div>` : ""}</section>
 ${look(b) ? `<section class="how"><h2>How it is built</h2><div class="hw"><figure><div class="dr" id="gd1"></div><figcaption>Its real edges, centre and corners, in percent of the icon.</figcaption></figure><figure><div class="dr" id="gd2"></div><figcaption id="gd2t">Its layers, bottom to top.</figcaption></figure></div></section>` : ""}
 ${uses.length ? `<section><h2 style="margin-bottom:16px">Using the logo</h2><div class="dn">${uses.map(([q, l, c, h]) => `<figure><div class="pic" style="--b:${c};box-shadow:inset 0 0 0 1px var(--line)">${h}</div><figcaption>${ck(q)}<span>${l}</span></figcaption></figure>`).join("")}</div></section>` : ""}</div>`;
}
A.lock = (k) => {
  cur.lock[k] = !cur.lock[k];
  mark(cur);
  draw(1);
};
A.cdel = (i) => {
  keep();
  cur.cols.splice(+i, 1);
  mark(cur);
  draw(1);
  say("Colour removed.", 1);
};
A.cadd = () => {
  cur.cols.push({ h: "#8a8f94", n: "New colour", r: "Accent" });
  mark(cur);
  draw(1);
};
A.cfrom = async (_, button) => {
  const b = cur,
    logo = b.m,
    palette = JSON.stringify(b.cols);
  button.disabled = true;
  button.textContent = "Reading colours…";
  try {
    const s = await Engine.getSplit(logo);
    if (!button.isConnected || cur !== b || logo !== b.m) return;
    if (JSON.stringify(b.cols) !== palette) {
      say("The colours changed while reading the logo. Your edits were kept.");
      return;
    }
    keep();
    const rc = b.m.recol || {},
      bg = b.m.whole ? s.bg : b.m.bg;
    b.cols = K(
      ...[
        bg && bg.kind != "none" && [bg.a, "Background", "Main"],
        ...s.pal.map((h, i) => [
          rc[h] || h,
          i ? "Second colour" : "Symbol",
          i ? "Accent" : "On main",
        ]),
      ].filter(Boolean),
    );
    mark(b);
    draw(1);
    say(`${pl(b.cols.length, "colour")} read from the logo.`, 1);
  } finally {
    button.disabled = false;
    button.textContent = "Take them from the logo";
  }
};
A.wrt = async (_, button) => {
  const b = cur;
  button.disabled = true;
  button.textContent = "Writing…";
  try {
    const { suggestion } = await api("/ideas/voice", {
      method: "POST",
      body: { name: b.name, line: b.line, story: b.story },
    });
    if (!button.isConnected || cur !== b || Dg().open) return;
    if (typeof suggestion !== "string" || !suggestion.trim())
      throw Error(
        "No wording was returned. Add detail to the brief and retry.",
      );
    if (R.tab === "guide")
      dlg("Suggested voice", {
        body: `<textarea id="suggestion" aria-label="Suggested voice">${esc(suggestion)}</textarea><button class="btn go" data-a="acceptVoice">Use this wording</button>`,
      });
  } finally {
    button.disabled = false;
    button.textContent = "Suggest wording";
  }
};
A.acceptVoice = () => {
  keep();
  cur.voice.say = $("#suggestion").value.trim();
  mark(cur);
  closeD();
  draw(1);
};
A.cpy = (id) => {
  const e = $("#" + id),
    sel = () => {
      const r = document.createRange();
      r.selectNodeContents(e);
      getSelection().removeAllRanges();
      getSelection().addRange(r);
      let ok = false;
      try {
        ok = document.execCommand("copy");
      } catch {}
      say(ok ? "Copied." : "Selected. Copy it from the menu.");
    };
  navigator.clipboard?.writeText
    ? navigator.clipboard
        .writeText(e.textContent)
        .then(() => say("Copied."), sel)
    : sel();
};
A.tok = () =>
  dlg("Colour and type file", {
    wide: 1,
    body: `<pre id="tk">${esc(tokOf(cur))}</pre><button class="btn go" data-a="cpy:tk">Copy</button>`,
  });
A.shareG = () =>
  dlg("Share the guide", {
    body: `<div>${[
      [
        "world",
        "Read-only link",
        "A snapshot for 30 days. Recipients need access to this server.",
        "Make a link",
        "guideLink",
      ],
      [
        "copy",
        "Guide text",
        "Markdown with voice, colours and usage rules.",
        "Copy",
        "copyGuide",
      ],
      [
        "file",
        "A PDF",
        "Choose Save as PDF in the print dialog.",
        "Print",
        "printGuide",
      ],
      [
        "robot",
        "For an agent",
        "Download the guide, colours and logos together.",
        "Get files",
        "files",
      ],
    ]
      .map(
        ([i, l, d, t, a]) =>
          `<div class="set"><span class="sq" style="background:var(--panel)">${I(i)}</span><div class="g" style="flex-basis:180px"><h3>${l}</h3><p>${d}</p></div><button class="btn" data-a="${a}">${t}</button></div>`,
      )
      .join("")}</div>`,
  });
A.guideLink = async (_, button) => {
  const b = structuredClone(cur);
  button.disabled = true;
  button.textContent = "Creating link…";
  try {
    const canvas = Engine.mk(256);
    if (look(b)) await drawAny(canvas, look(b), {});
    if (!button.isConnected || !Dg().open) return;
    const { id } = await api("/guides", {
      method: "POST",
      body: {
        title: b.name,
        text: mdOf(b),
        icon: look(b) ? canvas.toDataURL("image/png") : "",
      },
    });
    if (!button.isConnected || !Dg().open) return;
    if (typeof id !== "string" || !id)
      throw Error("No guide link was returned. Try again.");
    const url = new URL(
      "./api/v1/guides/" + encodeURIComponent(id),
      location.href,
    );
    dlg("Read-only guide", {
      body: `<p class="s">This snapshot expires in 30 days. The server’s usual access rules apply.</p><pre id="guide-url">${esc(url.href)}</pre><button class="btn go" data-a="cpy:guide-url">Copy link</button>`,
    });
  } catch (error) {
    if (button.isConnected && Dg().open) {
      const alert = document.createElement("p");
      alert.setAttribute("role", "alert");
      alert.textContent = error.message;
      button.parentElement.querySelector("[role=alert]")?.remove();
      button.after(alert);
    }
  } finally {
    button.disabled = false;
    button.textContent = "Make a link";
  }
};
A.copyGuide = () => {
  closeD();
  R.tab = "guide";
  R.gm = "agent";
  draw();
  A.cpy("md");
};
A.printGuide = async () => {
  closeD();
  R.tab = "guide";
  R.gm = "read";
  draw();
  const page = $(".guide");
  if (!page || (await guideReady.get(page)) === false || !page.isConnected)
    return;
  await Promise.all(
    $$("canvas[data-r]", page).map((c) => {
      const r = reg.get(c.dataset.r);
      if (r) return drawAny(c, r.m, r.o);
    }),
  );
  await document.fonts.ready;
  if (!page.isConnected || Dg().open) return;
  const printRules = document.createElement("style");
  printRules.textContent =
    "@media print { .top,.bot,.bkr,.tabs,.band,#p > :not(.guide),.toast {display:none!important} .guide {print-color-adjust:exact} .guide section,.guide figure {break-inside:avoid} }";
  document.head.append(printRules);
  window.addEventListener("afterprint", () => printRules.remove(), {
    once: true,
  });
  window.print();
};
