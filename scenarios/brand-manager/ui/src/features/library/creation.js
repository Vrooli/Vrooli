"use strict";
/* ---------- start a brand ---------- */
let NW = { door: "", name: "", what: "", feel: [] };
V.new = (m) => {
  const n = NW,
    h = `<button class="back" data-a="${n.door ? "door:" : "go:library"}">${I("back")}${n.door ? "Other ways to start" : "Library"}</button>`;
  if (!n.door) {
    m.innerHTML = `<div class="head"><div><h1>Start a brand</h1><p class="s">For an app, a shop, a book, a client, anything with a name.</p></div></div><div class="doors">
<button class="door" data-a="door:idea"><span class="pic">${icon({ t: "?", h: 4, n: 77, v: "letters" }, 52)}${icon({ t: "", h: 2, n: 2, v: "shapes" }, 52)}</span><h2>From an idea</h2><p class="s">Say what it is. Get a first round of logos.</p></button>
<button class="door" data-a="door:file"><span class="pic">${I("up")}<span class="s">${I("next")}</span>${icon({ t: "", h: 1, n: 4, v: "shapes" }, 58)}</span><h2>From a logo you have</h2><p class="s">Bring any picture. The symbol and background come apart.</p></button>
<button class="door" data-a="door:site"><span class="pic"><span class="tabx" style="--p:var(--card);--c:var(--ink)">${I("world")}<span class="el" style="font-weight:400">https://</span></span></span><h2>From a website</h2><p class="s">Looks for the site icon, colours, type and description.</p></button>
<button class="door" data-a="door:app"><span class="pic">${
      B.filter((b) => b.apps.length && b.m)
        .slice(0, 2)
        .map((b) => bic(b, 52))
        .join("") || I("phone")
    }</span><h2>From an app</h2><p class="s">Takes in the look an app already has.</p></button></div>`;
    return;
  }
  if (n.door == "idea")
    m.innerHTML =
      h +
      `<div class="form"><h1>What is it?</h1><label class="field"><span>Name</span><input id="nn" maxlength="150" autocomplete="off" value="${esc(n.name)}"></label><div id="nc"></div><label class="field"><span>What is it, and who is it for?</span><textarea id="nw" maxlength="2000" placeholder="A workshop where people fix their own bikes">${esc(n.what)}</textarea></label><div class="field"><span>How should it feel?</span><div class="feel">${["Calm", "Bold", "Playful", "Precise", "Warm", "Handmade", "Technical", "Premium"].map((f) => `<button data-a="feel:${f}" aria-pressed="${n.feel.includes(f)}">${f}</button>`).join("")}</div></div><label class="field"><span>Should it match a family?</span><select id="nf"><option value="">No, its own look</option>${Object.entries(
        FAM,
      )
        .map(([k, f]) => `<option value="${k}">${esc(f.n)}</option>`)
        .join(
          "",
        )}</select></label><div class="acts"><button class="btn go" data-a="round1">Draw a first round</button><button class="btn" data-a="mkBlank">Start with a house mark</button></div><p class="s sm">${pl(Number(SV.round), "idea")} with Image Tools. ${drawingMethod()} <button class="s" style="text-decoration:underline;min-height:44px" data-a="set:making">Change how logos are made</button></p></div>`;
  if (n.door == "file")
    m.innerHTML =
      h +
      `<div class="form" style="max-width:none"><h1>Bring a logo</h1><label class="drop" id="dz"><input type="file" accept="image/png,image/jpeg,image/webp,image/svg+xml" id="fi" hidden>${I("up")}<strong>Drop a picture here, or choose one</strong><span class="s">PNG, JPG, WebP or SVG. It is split here on your device.</span></label></div>`;
  if (n.door == "site")
    m.innerHTML =
      h +
      `<div class="form"><h1>Read a website</h1><label class="field"><span>Address</span><input id="ns" placeholder="https://…" inputmode="url" autocomplete="off"></label><div class="acts"><button class="btn go" data-a="readSite">Read it</button></div><div id="so2"></div><p class="s sm">Use this for sites you own or work for. The page is only read, never changed.</p></div>`;
  if (n.door === "site") {
    $("#ns").oninput = () => {
      n.attempt?.abort();
      n.site = null;
      $("#so2").replaceChildren();
    };
  }
  if (n.door == "app")
    ((m.innerHTML =
      h +
      `<div class="form" style="max-width:none"><h1>Which app?</h1><p class="s">Choose an app to take in its existing look or start a draft.</p><div class="wall">${
        B.filter((b) => ["found", "none", "name"].includes(b.st))
          .map(card)
          .join("") || "<p>Every app already has a managed brand.</p>"
      }</div></div>`),
      kols());
  if (n.door == "idea") {
    const f = $("#nn"),
      c = () => {
        n.name = f.value;
        const q = n.name.trim().toLowerCase(),
          hit = q && nameHits(n.name)[0];
        $("#nc").innerHTML = !q
          ? ""
          : hit
            ? `<div class="note w" style="margin:0">${ck("w")}<span class="g">${esc(hit.name)} is already one of yours.</span><button class="btn" data-a="open:${hit.id}">Open it</button><button class="btn" data-a="nameChk">Check it further</button></div>`
            : `<div class="note" style="margin:0">${ck()}<span class="g">Not used by any of your brands or apps.</span><button class="btn" data-a="nameChk">Check it further</button></div>`;
      };
    f.oninput = c;
    $("#nw").oninput = (e) => (n.what = e.target.value);
    c();
  }
  if (n.door == "file") {
    const z = $("#dz");
    $("#fi").onchange = (e) => runAction(() => importLogo(e.target.files[0]));
    z.ondragover = (e) => {
      e.preventDefault();
      z.classList.add("on");
    };
    z.ondragleave = () => z.classList.remove("on");
    z.ondrop = (e) => {
      e.preventDefault();
      runAction(() => importLogo(e.dataTransfer.files[0]));
    };
  }
};
const readLogoFile = async (file) => {
  if (!file) return;
  if (
    !/^image\/(png|jpeg|webp|svg\+xml)$/.test(file.type) ||
    file.size > 12 * 1024 ** 2
  )
    throw Error("Choose a PNG, JPG, WebP or SVG up to 12 MB.");
  const url = URL.createObjectURL(file);
  try {
    const img = new Image();
    img.src = url;
    await img.decode();
    const edge = Math.max(img.width, img.height);
    if (!edge) throw Error();
    const canvas = Engine.mk(Math.min(1536, edge)),
      scale = canvas.width / edge;
    const w = img.width * scale,
      h = img.height * scale;
    canvas
      .getContext("2d")
      .drawImage(img, (canvas.width - w) / 2, (canvas.width - h) / 2, w, h);
    return canvas.toDataURL();
  } catch {
    throw Error("That picture could not be opened. Try a PNG or JPG.");
  } finally {
    URL.revokeObjectURL(url);
  }
};
A.door = (k) => {
  NW.attempt?.abort();
  NW.site = null;
  NW.door = k;
  draw();
};
A.feel = (f) => {
  const L = NW.feel;
  L.includes(f) ? L.splice(L.indexOf(f), 1) : L.push(f);
  $$(".feel button").forEach((b) =>
    b.setAttribute("aria-pressed", L.includes(b.textContent)),
  );
};
const newBrand = (o) => {
  const b = {
    id: "brand-" + libraryID(),
    modified: new Date().toISOString(),
    name: "New brand",
    what: "New brand",
    apps: [],
    st: "draft",
    ver: 0,
    line: "",
    cols: [],
    voice: { say: "", words: [] },
    type: { h: "Ui", b: "Ui" },
    wd: words(),
    hist: [],
    lock: {},
    att: [],
    mine: 1,
    ...o,
  };
  B.unshift(b);
  ACT.done.unshift([b.name + " started", new Date().toLocaleString(), b.id]);
  return b;
};
function startIdea(round) {
  const name = NW.name.trim();
  if (!name) {
    $("#nn").focus();
    return say("Give it a name first.");
  }
  const fam = $("#nf").value;
  const prompt = [NW.what, ...NW.feel].filter(Boolean).join(". ");
  const b = newBrand({
    name,
    line: NW.what.split(".")[0],
    what: NW.what,
    story: NW.what,
    feel: NW.feel,
  });
  if (fam) joinFamily(b, fam);
  b.house = mkHouse(b);
  b.cols = houseCols(b);
  NW = { door: "", name: "", what: "", feel: [] };
  go("brand", {
    id: b.id,
    tab: round ? "logo" : "overview",
    mode: round ? "explore" : null,
  });
  if (round) return generateIdeas(b, prompt, Number(SV.round), null, FAM[fam]);
}
A.mkBlank = () => startIdea(false);
A.round1 = () => startIdea(true);

async function logoDraft(src, description) {
  const m = await wholeModel({ src, whole: 1 }),
    s = await Engine.getSplit({ src });
  const cols = K(
    [m.bg.kind == "none" ? "#ffffff" : m.bg.a, "Background", "Main"],
    ...s.pal.map((h, i) => [
      h,
      i ? "Second colour" : "Symbol",
      i ? "Accent" : "On main",
    ]),
  );
  return {
    m,
    cols,
    orig: src,
    att: [
      {
        i: "f",
        k: "f",
        src,
        c: description,
        s: "P",
        v: 0,
        t: new Date().toISOString(),
      },
    ],
  };
}
async function importLogo(file, brand) {
  if (!file) return;
  const current = beginLogoChoice();
  const drop = brand ? null : $("#dz");
  const active = () =>
    current() &&
    (brand ? cur === brand && by(brand.id) === brand : drop.isConnected);
  let draft;
  say("Preparing the picture…");
  try {
    const src = await readLogoFile(file);
    if (!active()) return;
    draft = await logoDraft(src, brand ? file.name : "Imported logo");
  } catch (error) {
    if (active()) throw error;
    return;
  } finally {
    if (drop?.isConnected && current()) $("#fi").value = "";
  }
  if (!active()) return;
  if (brand) {
    keep();
    if (!brand.cols.length) brand.cols = draft.cols;
    for (const item of brand.att) if (item.s === "P") item.s = "S";
    const k = "file" + Date.now();
    brand.att.push({ ...draft.att[0], i: k, k });
    Object.assign(brand, { m: draft.m, house: null, st: "draft", k0: null });
  } else {
    const name = file.name.replace(/\.[^.]+$/, "") || "Untitled brand";
    brand = newBrand({ name, ...draft });
    NW = { door: "", name: "", what: "", feel: [] };
  }
  go("brand", { id: brand.id, tab: "logo", mode: "adjust", from: "file" });
  say("Logo ready on the bench.");
}
A.readSite = async () => {
  const panel = $("#so2"),
    url = $("#ns").value.trim();
  if (!url) return $("#ns").focus();
  NW.attempt?.abort();
  NW.site = null;
  const attempt = new AbortController();
  const active = () =>
    panel.isConnected && !attempt.signal.aborted && NW.attempt === attempt;
  NW.attempt = attempt;
  panel.innerHTML = '<p role="status">Reading the page…</p>';
  try {
    const site = await api("/intake/site", {
      method: "POST",
      body: { url },
      signal: attempt.signal,
    });
    if (!active()) return;
    if (!site.name || !site.url)
      throw Error(
        "The website returned no usable details. Check the address and try again.",
      );
    let logo;
    if (site.logo)
      try {
        logo = await logoDraft(site.logo, "Site icon");
      } catch {
        // Keep the page details and offer a house mark if its icon cannot be split.
        logo = null;
      }
    if (!active()) return;
    const draft = {
      name: site.name,
      line: site.line,
      site: site.url,
      places: [{ n: site.url, d: "Source website", k: "q" }],
      what: site.line,
      sourceFont: site.font,
      cols: [],
      ...logo,
    };
    if (
      /^#[a-f0-9]{6}$/i.test(site.theme) &&
      !draft.cols.some((c) => c.h === site.theme)
    )
      draft.cols.push({
        h: site.theme,
        n: "Site theme",
        r: logo ? "Accent" : "Main",
      });
    NW.site = draft;
    panel.innerHTML = `<div class="box"><h3>Found on the page</h3><div class="row" style="padding:0">${icon(logo?.m, 56)}<span class="g"><span class="el">${esc(site.name)}</span><small>${logo ? "Site icon" : "No usable icon. Start with a house mark."}${site.font ? " · " + esc(site.font) : ""}</small></span></div><div class="sw">${draft.cols.map((c) => `<i style="--k:${c.h}"></i>`).join("")}</div><p>${esc(site.line)}</p><button class="btn go" data-a="startSite">Start from this</button></div>`;
    paint(panel);
  } catch (error) {
    if (!active()) return;
    NW.site = null;
    panel.innerHTML = '<p role="alert"></p>';
    panel.firstChild.textContent = error.message;
  }
};
A.startSite = () => {
  if (!NW.site) throw Error("Read the website first.");
  const b = newBrand(NW.site);
  if (!b.m) {
    b.house = mkHouse(b);
    if (!b.cols.length) b.cols = houseCols(b);
  }
  NW = { door: "", name: "", what: "", feel: [] };
  go("brand", { id: b.id, tab: "overview" });
};

const canonicalName = (name) =>
  String(name || "")
    .normalize("NFKC")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]/gu, "");
function nameHits(name, except) {
  const term = canonicalName(name);
  return term
    ? B.filter(
        (b) =>
          b !== except &&
          [b.name, ...b.apps.flatMap((id) => [id, APP[id]?.n])].some(
            (n) => canonicalName(n) === term,
          ),
      )
    : [];
}
A.nameChk = async (subject) => {
  const brand = typeof subject === "object" ? subject : null;
  const name = (brand?.name || NW.name).trim();
  const hits = nameHits(name, brand);
  dlg("Check “" + esc(name) + "”", {
    body: '<p id="nameStatus" role="status">Checking selected sources…</p>',
  });
  const panel = $("#nameStatus");
  const rows = [
    {
      source: "Your brands and apps",
      state: hits.length ? "w" : "",
      result: hits.map((b) => b.name).join(", ") || "No other exact match",
    },
  ];
  for (const item of SV.conflicts) {
    if (canonicalName(item.name) === canonicalName(name))
      rows.push({ source: "Names to watch", state: "w", result: item.note });
  }
  try {
    const checks = await api("/intake/name", {
      method: "POST",
      body: {
        name,
        SkipWatchlist: true,
        US: SV.k_us,
        Web: SV.k_web,
        Store: SV.k_store,
      },
    });
    if (!Array.isArray(checks))
      throw Error("The name check returned no usable results.");
    rows.push(...checks);
  } catch (error) {
    rows.push({
      source: "Additional checks",
      state: "q",
      result: error.message,
    });
  }
  if (!panel.isConnected || !Dg().open) return;
  const review = [
    ["k_us", "US", "https://tmsearch.uspto.gov/"],
    ["k_eu", "European Union", "https://euipo.europa.eu/eSearch/"],
    ["k_uk", "United Kingdom", "https://www.gov.uk/search-for-trademark"],
  ].filter(([key]) => SV[key]);
  const warnings = rows.filter((r) => r.state === "w");
  if (brand && brand.name === name) {
    const incomplete = rows.some((r) => r.state === "q");
    brand.nm = {
      ok: !warnings.length && !incomplete,
      t: warnings.length
        ? warnings.map((r) => r.source).join(", ") + " — possible clash"
        : incomplete
          ? "Some name checks could not finish. Review the sources and try again."
          : "No confirmed match. Review trademark registers.",
      d: new Date().toLocaleDateString(),
      rows,
    };
    if (R.id === brand.id) draw(1);
  }
  panel.outerHTML = `<ul class="meas">${rows.map((r) => `<li>${ck(r.state)}<span><strong>${esc(r.source)}</strong><br><span class="s">${esc(r.result)}</span></span></li>`).join("")}</ul><p class="s sm">This screening cannot establish availability. Check similar names and current trademark records separately.</p><div class="acts">${review.map(([, label, link]) => `<a class="btn" href="${link}" target="_blank" rel="noopener noreferrer">${label} register</a>`).join("")}</div>`;
};
