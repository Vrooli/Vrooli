"use strict";
A.vw = (k) => {
  const v = R.vw || "whole";
  R.vw = k;
  R.pc = k == "whole" && R.pc;
  if (k == "orig" || v == "orig" || !$(".g3")) return draw(1);
  $$('[data-a^="vw:"]').forEach((b) =>
    b.setAttribute("aria-pressed", b.dataset.a == "vw:" + k),
  );
  HERO?.wake();
  if (k == "apart" && $(".stage"))
    $(".stage").setAttribute(
      "aria-label",
      "Logo, taken apart. Drag, or use the arrow keys, to turn it.",
    );
};
A.lay = (k) => {
  R.lay = k;
  R.pc = 0;
  draw(1);
};
A.rnd = (r) => {
  push("m");
  cur.m.round = +r;
  draw(1);
};
A.safeA = () => {
  SV.lnp.safe = !SV.lnp.safe;
  SV.ln = true;
  R.vw = "whole";
  draw(1);
};
A.lnp = (k) => {
  SV.lnp[k] = !SV.lnp[k];
  SV.ln = true;
  R.vw = R.vw == "orig" ? "whole" : R.vw;
  draw(1);
};
A.simple = () => {
  push("m");
  cur.m.simple = !cur.m.simple;
  draw(1);
};
A.pieces = () => {
  R.pc = !R.pc;
  R.vw = "whole";
  draw(1);
  if (R.pc) say("Tap any piece of the symbol to remove it.");
};
A.undrop = () => {
  push("m");
  cur.m.drop = [];
  draw(1);
};
A.rcx = (h) => {
  push("m");
  const r = { ...cur.m.recol };
  delete r[h];
  cur.m.recol = r;
  draw(1);
};
A.lcx = (h) => {
  push("m");
  const l = lyr(),
    r = { ...l.recol };
  delete r[h];
  l.recol = r;
  draw(1);
};
/* ---------- layers ---------- */
const lys = () => (cur.m.layers ??= []),
  ledit = (f) => {
    push("m");
    const r = f(lyr(), cur.m.layers);
    draw(1);
    return r;
  };
A.ly = (id) => {
  R.ly = id == "all" || id == "sym" ? null : id;
  if (id == "bg") {
    R.ly = null;
    R.lay = "bg";
  } else R.lay = "symbol";
  draw(1);
};
A.leye = (id) => {
  push("m");
  const l = lys().find((l) => l.id == id);
  l.hide = !l.hide;
  draw(1);
};
A.llock = () => {
  const l = lyr();
  push("m");
  l.lock = !l.lock;
  draw(1);
};
const lmove = (id, to) => {
  const L = lys(),
    i = L.findIndex((l) => l.id === id);
  const position = clampv(to, 0, L.length - 1);
  if (i < 0 || i === position) return;
  if (L[i].lock) return say("This layer is locked.");
  push("m");
  L.splice(position, 0, ...L.splice(i, 1));
  draw(1);
};
A.lup = () => lmove(R.ly, lys().indexOf(lyr()) + 1);
A.ldn = () => lmove(R.ly, lys().indexOf(lyr()) - 1);
A.lflip = () => ledit((l) => (l.flip = !l.flip));
A.lcen = () =>
  readForEdit(
    "lcen",
    "Centring…",
    () => Promise.all([Engine.getSym(cur.m), Engine.layerCv(cur.m, lyr())]),
    ([y, r]) => {
      const m = cur.m,
        l = lyr(),
        [bx, by_, bw, bh] = y.box,
        k = 1 / Math.max(bw, bh),
        a = (-(m.rot || 0) * Math.PI) / 180,
        x = -(m.x || 0) / m.size,
        v = -(m.y || 0) / m.size;
      if (l.lock) return;
      push("m");
      l.x = +(
        x * Math.cos(a) -
        v * Math.sin(a) -
        (r.cx - bx - bw / 2) * k
      ).toFixed(3);
      l.y = +(
        x * Math.sin(a) +
        v * Math.cos(a) -
        (r.cy - by_ - bh / 2) * k
      ).toFixed(3);
      draw(1);
      say("In the middle of the icon.");
    },
  );
A.ltiny = () => ledit((l) => (l.tiny = l.tiny === false));
A.ltinyOf = (id) => {
  push("m");
  const l = lys().find((l) => l.id == id);
  l.tiny = l.tiny === false;
  draw(1);
};
A.lfill = () => ledit((l) => (l.fill = !l.fill));
A.ldup = () =>
  ledit((l, L) => {
    const n = structuredClone(l);
    n.id = "n" + Date.now();
    n.name = l.name + " copy";
    n.x = (l.x || 0) + 0.06;
    n.y = (l.y || 0) + 0.06;
    L.splice(L.indexOf(l) + 1, 0, n);
    R.ly = n.id;
  });
A.ldel = () => {
  const L = lys();
  if (L.filter((l) => !l.hide).length < 2 && !lyr().hide)
    return say("That is the last layer you can see.");
  const n = lyr().name;
  ledit((l, L) => {
    L.splice(L.indexOf(l), 1);
    R.ly = null;
  });
  say(`${n} removed. Undo brings it back.`);
};
A.ljoin = () =>
  lys()[lys().indexOf(lyr()) - 1]?.lock
    ? say("Unlock the layer below first.")
    : ledit((l, L) => {
        const i = L.indexOf(l),
          q = L[i - 1],
          n = {
            id: "n" + Date.now(),
            name: q.name + " and " + l.name.toLowerCase(),
            of: [q, l],
          };
        L.splice(i - 1, 2, n);
        R.ly = n.id;
      });
A.lsplit = () =>
  readForEdit(
    "lsplit",
    "Splitting…",
    () => Engine.splitLayer(cur.m, lyr()),
    (P) => {
      const l = lyr();
      if (l.lock) return;
      if (!P?.length)
        return say(
          l.p
            ? "This layer is a single piece already."
            : "This layer cannot be split.",
        );
      ledit((l, L) => {
        L.splice(L.indexOf(l), 1, ...P);
        R.ly = P[0].id;
      });
      say(`Now ${P.length} layers.`);
    },
  );
A.lreset = () =>
  ledit((l, L) => {
    for (const k of [
      "x",
      "y",
      "rot",
      "size",
      "op",
      "glow",
      "flip",
      "fill",
      "recol",
      "tiny",
    ])
      delete l[k];
    if (cur.sh) delete cur.sh[l.id];
  });
A.lname = () =>
  dlg("Name this layer", {
    body: `<label class="field"><span>Name</span><input id="ln" maxlength="100" value="${esc(lyr().name)}" autocomplete="off"></label><button class="btn go" data-a="lnameGo">Save</button>`,
    after: () => {
      const e = $("#ln");
      e.focus();
      e.select();
      e.onkeydown = (v) => {
        if (v.key == "Enter") A.lnameGo();
      };
    },
  });
A.lnameGo = () => {
  const v = $("#ln").value.trim();
  if (!v) return $("#ln").focus();
  closeD();
  ledit((l) => (l.name = v));
};
A.lsplitD = () =>
  dlg("Split the symbol", {
    body: `<p class="s">Splitting again replaces the current layers with parts from the original symbol. Undo restores your edits.</p><div class="opts">${[
      ["c", "By colour", "One layer for each of its own colours"],
      ["p", "By piece", "One layer for each part that stands alone"],
      [
        "1",
        "Back to one piece",
        "Forget the layers and what was changed on them",
      ],
    ]
      .map(
        ([k, t, d]) =>
          `<button class="row" data-a="lsp:${k}"><span class="g"><span class="el">${t}</span><small>${d}</small></span>${I("next")}</button>`,
      )
      .join("")}</div><output id="splitStatus" role="status"></output>`,
  });
A.lsp = async (k) => {
  const m = cur.m,
    current = benchSelection(),
    dialog = Dg();
  const output = $("#splitStatus", dialog);
  const active = () => current() && dialog.open && output.isConnected;
  const options = $$("[data-a^='lsp:']", dialog);
  let L = null;
  if (k !== "1") {
    output.textContent = "Finding layers…";
    options.forEach((option) => (option.disabled = true));
    try {
      L = await Engine.layersFor(m, k);
    } catch (error) {
      if (active())
        output.textContent = "Could not split the symbol. " + error.message;
      return;
    } finally {
      options.forEach((option) => (option.disabled = false));
    }
    if (!active()) return;
    if (!L?.length) {
      output.textContent =
        k === "c" ? "It has only one colour." : "It is all one piece.";
      return;
    }
  }
  closeD();
  push("m");
  delete m._autoLayers;
  m.layers = L;
  R.ly = null;
  R.vw = L ? "apart" : "whole";
  draw(1);
  say(L ? `${pl(L.length, "layer")} and the background.` : "One piece again.");
};
const addLayer = (o, close = true) => {
  const m = cur.m;
  if (close) closeD();
  push("m");
  if (!m.layers?.length)
    m.layers = [{ id: "c0", name: "Symbol", p: [{ n: [] }], o: 0 }];
  const n = { id: "n" + Date.now(), size: 0.8, ...o };
  m.layers.push(n);
  R.ly = n.id;
  R.vw = "whole";
  R.lay = "symbol";
  draw(1);
  say(`${n.name} is on top. Drag it into place.`);
};
A.ladd = () =>
  dlg("Add a layer", {
    body: `<div class="field"><span>A shape</span><div class="shps">${["circle", "ring", "square", "bar", "triangle", "star", "spark"].map((k) => `<button data-a="laddS:${k}" aria-label="${cap(k)}"><canvas width="64" height="64" data-shp="${k}"></canvas></button>`).join("")}</div></div><div class="field"><span>A letter or number</span><div style="display:flex;gap:8px"><input id="lt" maxlength="3" aria-label="Letters" style="width:92px;flex:none" value="${esc(cur.name[0])}"><select id="lf" aria-label="Typeface" style="flex:1">${Object.entries(
      FACES,
    )
      .map(
        ([f, n]) =>
          `<option value="${f}" ${cur.wd.font == f ? "selected" : ""}>${n}</option>`,
      )
      .join(
        "",
      )}</select><button class="btn go" data-a="laddT">Add</button></div></div><div class="field"><span>Something else</span><label class="btn" style="cursor:pointer"><input type="file" accept="image/*" id="lfi" hidden>${I("up")}Bring a picture</label><button class="btn" data-a="laddD">${I("star")}Have one drawn</button><output class="s" id="layerImport" role="status">A picture loses its background on the way in.</output></div>`,
    after(d) {
      $$("[data-shp]", d).forEach((c) => {
        const g = c.getContext("2d");
        Engine.stampShape(
          Object.assign(g, {
            fillStyle: getComputedStyle(d).color,
            strokeStyle: getComputedStyle(d).color,
          }),
          c.dataset.shp,
          64,
        );
      });
      $("#lfi").onchange = async (event) => {
        const input = event.target,
          file = input.files[0];
        if (!file) return;
        const current = benchSelection(),
          output = $("#layerImport", d);
        const active = () => current() && input.isConnected && d.open;
        input.disabled = true;
        output.textContent = "Preparing the picture…";
        try {
          const src = await readLogoFile(file);
          if (active())
            addLayer({
              name:
                cap(file.name.replace(/\.\w+$/, "").slice(0, 24)) || "Picture",
              src,
            });
        } catch (error) {
          if (active()) output.textContent = error.message;
        } finally {
          input.disabled = false;
          input.value = "";
        }
      };
    },
  });
const inkOf = () => {
  const b = cur;
  return b.cols.find((c) => c.r == "Accent")?.h || onK(kol(b));
};
A.laddS = (k) => addLayer({ name: cap(k), shape: k, ink: inkOf(), size: 0.5 });
A.laddT = () => {
  const t = $("#lt").value.trim();
  if (!t) return $("#lt").focus();
  addLayer({
    name: "Letter " + t,
    text: t,
    font: $("#lf").value,
    ink: inkOf(),
    size: 0.6,
  });
};
A.laddD = () => {
  closeD();
  dlg("Draw one more part", {
    body: `<label class="field"><span>What should it be?</span><textarea id="mb" placeholder="A small star above the wing"></textarea></label><p class="s">${drawingMethod()} It stays in Ideas if you leave the bench.</p><button class="btn go" data-a="drawLayer">Draw it</button>`,
  });
};
A.drawLayer = () => {
  const input = $("#mb");
  if (!input.value.trim()) return input.focus();
  return generateIdeas(cur, input.value.trim(), 1, null, null, true);
};
/* drag a row to restack */
function grips(p) {
  $$(".lyr .gr", p).forEach((g) => {
    const row = g.parentElement,
      id = row.dataset.id,
      L = cur.m.layers;
    g.onkeydown = (e) => {
      const d = { ArrowUp: 1, ArrowDown: -1 }[e.key];
      if (!d) return;
      e.preventDefault();
      lmove(id, L.findIndex((l) => l.id == id) + d);
      $(`.lyr[data-id="${CSS.escape(id)}"] .gr`)?.focus();
    };
    g.onpointerdown = (e) => {
      e.preventDefault();
      if (L.find((l) => l.id === id)?.lock) return say("This layer is locked.");
      const rows = $$(".lyr[data-id]", p),
        h = row.offsetHeight + 4,
        from = rows.indexOf(row),
        y0 = e.clientY;
      let to = from;
      try {
        g.setPointerCapture(e.pointerId);
      } catch {}
      row.classList.add("drag");
      g.onpointermove = (v) => {
        const dy = v.clientY - y0;
        to = clampv(from + Math.round(dy / h), 0, rows.length - 1);
        row.style.transform = `translateY(${dy}px)`;
        rows.forEach((r, i) => {
          if (r != row)
            r.style.transform =
              i > from && i <= to
                ? `translateY(${-h}px)`
                : i < from && i >= to
                  ? `translateY(${h}px)`
                  : "";
        });
      };
      const endDrag = (end) => {
        g.onpointermove = null;
        g.onpointerup = null;
        g.onpointercancel = null;
        g.onlostpointercapture = null;
        row.classList.remove("drag");
        rows.forEach((r) => (r.style.transform = ""));
        if (
          end.type === "pointerup" &&
          to !== from &&
          row.isConnected &&
          cur.m?.layers === L
        )
          lmove(id, rows.length - 1 - to);
      };
      g.onpointerup = endDrag;
      g.onpointercancel = endDrag;
      g.onlostpointercapture = endDrag;
    };
  });
}
