"use strict";
/* ---------- approve and versions ---------- */
const mark = (b) => {
  if (b.st !== "draft") {
    b.st = "draft";
    const c = $("#stc");
    if (c) c.textContent = "Draft";
    // Keep the active field focused when a change starts a draft.
    const primary = $(".band .btns .go");
    if (primary && cur === b) {
      primary.dataset.a = "approve";
      primary.textContent = "Approve";
    }
    say(b.ver ? `Draft started. Version ${b.ver} is safe.` : "Draft started.");
  }
};
async function secondReview(b, images) {
  await keepSource(b);
  const report = await api(
    "/workspace/brands/" + encodeURIComponent(b.id) + "/review",
    {
      method: "POST",
      body: serialize({ ...b, ...images, ver: b.ver + 1 }),
    },
  );
  if (typeof report?.text !== "string" || !report.text.trim())
    throw Error(
      "The review came back empty. Request another review before approval.",
    );
  return report;
}
const reviewBox = (report) =>
  report
    ? `<div class="box"><h3>Second review</h3><p style="white-space:pre-wrap">${esc(report.text)}</p></div>`
    : "";
let reviewedApproval;
A.approve = async () => {
  const b = cur,
    bare = b.m && !b.m.whole && (!b.m.bg || b.m.bg.kind == "none");
  reviewedApproval = null;
  let review;
  if (SV.second) {
    dlg("Reviewing the guide", {
      body: '<p id="review-progress" role="status">Waiting for the local review agent…</p>',
    });
    const progress = $("#review-progress");
    try {
      const images =
        b.m || b.house
          ? await approvedArtwork(b)
          : { approvedIcon: null, approvedDark: null };
      if (!progress.isConnected || !Dg().open) return;
      review = await secondReview(b, images);
      if (!progress.isConnected || !Dg().open) return;
      reviewedApproval = { brand: b, images, report: review };
    } catch (error) {
      if (progress.isConnected && Dg().open)
        dlg("Review unavailable", {
          body:
            '<p role="alert">' +
            esc(error.message) +
            '</p><button class="btn" data-a="approve">Try again</button>',
        });
      return;
    }
  }
  dlg(`Approve ${esc(b.name)}?`, {
    body: `${reviewBox(review)}<div class="swap">${b.pub && b.ver && chg(b) ? icon(b.pub, 92) + I("next") : ""}${bic(b, 92)}</div>${bare ? `<div class="note w" style="margin:0">${ck("w")}<span class="g">The logo has no background. Phones and shops need one.</span><button class="btn" data-a="fixbg">Add one</button></div>` : ""}<p>This becomes version ${b.ver + 1}. ${b.ver ? `Version ${b.ver} is kept.` : ""}</p>${(b.m || b.house) && b.apps.some((s) => APP[s]?.k !== "na") ? `<div class="set" style="border:0;padding:0"><div class="g"><h3>Put it in the app now</h3><p>${esc(b.apps.map((x) => cap(x.replaceAll("-", " "))).join(", "))}</p></div><button class="tg" id="apn" role="switch" aria-checked="${SV.auto}" aria-label="Put it in the app now" data-a="flip"></button></div>` : ""}<button class="btn go" data-a="approveGo">Approve version ${b.ver + 1}</button>`,
  });
};
A.flip = (_, e) =>
  e.setAttribute("aria-checked", e.getAttribute("aria-checked") != "true");
A.fixbg = () => {
  closeD();
  R.tab = "logo";
  R.mode = "adjust";
  R.lay = "bg";
  cur.m.bg = { ...NIGHT };
  draw(1);
};

// Approval always records flat output. Display lighting and finishes never enter a version.
async function approvedArtwork(b) {
  if (!b.m && !b.house) throw Error("Choose or bring a logo first.");
  const render = async (options = {}) => {
    const canvas = Engine.mk(1024);
    await drawAny(canvas, b.m || b.house, options);
    return canvas.toDataURL("image/png");
  };
  const approvedIcon = await render();
  const approvedDark =
    b.m && !b.m.whole && b.m.bg?.kind !== "none" && Engine.lum(kol(b)) < 0.03
      ? await render({ ...symIo, size: 1 })
      : null;
  return { approvedIcon, approvedDark };
}
async function approveBrand(b, reason, art) {
  await keepSource(b);
  const images =
    art ||
    (b.m || b.house
      ? await approvedArtwork(b)
      : { approvedIcon: null, approvedDark: null });
  const version = b.ver + 1;
  const w = reason || (!b.ver ? "First version" : chg(b) ? "Logo" : "Guide");
  const old = { ...b };
  Object.assign(b, images, {
    ver: version,
    hist: [...b.hist, { v: version, d: brandDate(), w }],
    st: b.apps.length ? "live" : "approved",
    pub: structuredClone(serializableModel(b.m || b.house)),
    u: [],
    rd: [],
    places: (b.places || []).map((p) => ({ ...p, k: "w" })),
    reviewNote: "",
  });
  if (b.apps.length) b.inApp ??= 0;
  try {
    await flushWorkspace();
  } catch (error) {
    // A later settings or brand save can fail after this version was accepted.
    if (saved.get(b.id) === serialize(b))
      throw Error(
        "Version " +
          version +
          " approved. Other workspace changes may be unsaved. " +
          error.message,
        { cause: error },
      );
    for (const key of Object.keys(b)) if (!(key in old)) delete b[key];
    Object.assign(b, old);
    throw error;
  }
  doneNeed(b.id, b.name + " version " + version + " approved");
}
A.approveGo = async (_, button) => {
  const b = cur,
    targets = b.apps.filter((s) => APP[s] && APP[s].k !== "na");
  if (button.disabled) return;
  const review = reviewedApproval?.brand === b ? reviewedApproval : null;
  if (SV.second && !review) return A.approve();
  if (targets.length && $("#apn")?.getAttribute("aria-checked") === "true")
    return deliverBrands(
      targets.map((scenario) => ({ b, scenario })),
      review,
    );
  const label = button.textContent,
    previousVersion = b.ver;
  button.textContent = "Approving…";
  button.disabled = true;
  try {
    await approveBrand(b, undefined, review?.images);
    reviewedApproval = null;
    if (button.isConnected && Dg().open) {
      draw();
      closeD();
    }
    say("Version " + b.ver + " approved.");
  } catch (error) {
    if (button.isConnected && Dg().open && b.ver !== previousVersion) {
      closeD();
      draw();
    }
    throw error;
  } finally {
    button.textContent = label;
    button.disabled = false;
  }
};
A.changes = () =>
  dlg("What should change?", {
    body: `<textarea id="cw" aria-label="What should change"></textarea><button class="btn go" data-a="chGo">Return to draft</button>`,
  });
A.chGo = () => {
  const text = $("#cw").value.trim();
  if (!text) return $("#cw").focus();
  keep();
  cur.st = "draft";
  cur.reviewNote = text;
  doneNeed(cur.id, cur.name + " · " + text);
  closeD();
  draw();
  say("Saved the review note.", 1);
};
A.toReview = () => {
  keep();
  cur.st = "review";
  ACT.need.unshift({
    k: "rev",
    id: cur.id,
    t: cur.name + " is ready to look at",
    d: "Review requested " + brandDate(),
  });
  closeD();
  draw(1);
  say("Ready for review in Activity.", 1);
};
const loadVersion = (b, v) =>
  api(
    "/workspace/brands/" + encodeURIComponent(b.id) + "/versions/" + Number(v),
  );
A.history = () => {
  const b = cur,
    H = [...b.hist].reverse(),
    compare = chg(b) && b.ver;
  dlg("Versions", {
    body: `${compare ? `<div><div class="cs" style="--x:50%">${icon(b.pub, 320)}<div class="cut">${bic(b, 320)}</div><div class="hd"></div></div><p class="s sm" style="text-align:center;margin-top:8px">Drag to compare. Version ${b.ver} left, your draft right.</p></div>` : ""}
 <div class="tl2">${H.map((h) => `<div><span data-version="${Number(h.v)}" role="status">Loading…</span><span style="flex:1"><strong>Version ${Number(h.v)}</strong><br><span class="s sm">${esc(h.w)} · ${esc(h.d)}</span></span><button class="btn" data-a="rest:${Number(h.v)}">Restore</button></div>`).join("") || '<p class="s">No approved version yet.</p>'}</div>`,
    after(d) {
      const c = $(".cs", d);
      if (c) {
        $$("canvas", c).forEach(
          (x) => (x.style.cssText = "width:100%;height:100%"),
        );
        c.onpointerdown = c.onpointermove = (e) => {
          if (e.buttons || e.type === "pointerdown") {
            const r = c.getBoundingClientRect();
            c.style.setProperty(
              "--x",
              clampv(((e.clientX - r.left) / r.width) * 100, 0, 100) + "%",
            );
          }
        };
      }
      $$("[data-version]", d).forEach(async (e) => {
        try {
          const version = await loadVersion(b, e.dataset.version);
          if (e.isConnected) {
            e.innerHTML = icon(version.m || version.house, 42);
            if (version.secondReview?.text) {
              const detail = document.createElement("details");
              detail.innerHTML = `<summary>Second review</summary><p class="s">${esc(version.secondReview.text)}</p>`;
              e.nextElementSibling.append(detail);
            }
            paint(e);
          }
        } catch (error) {
          if (!e.isConnected) return;
          e.textContent = "Preview unavailable";
          e.title = error.message;
          e.parentElement.querySelector("button").textContent = "Retry restore";
        }
      });
    },
  });
};
A.rest = async (v, button) => {
  const b = cur;
  if (button?.disabled) return;
  const label = button?.textContent;
  if (button) {
    button.disabled = true;
    button.textContent = "Restoring…";
  }
  let version;
  try {
    version = await loadVersion(b, v);
  } finally {
    if (button) {
      button.disabled = false;
      button.textContent = label;
    }
  }
  if (cur !== b || (button && (!button.isConnected || !Dg().open))) return;
  keep();
  // A restored draft keeps all later directions, history and app associations.
  for (const key of [
    "m",
    "house",
    "name",
    "line",
    "cols",
    "voice",
    "type",
    "wd",
    "lock",
    "story",
    "nm",
  ])
    b[key] = version[key];
  const chosen = version.att?.find((c) => c.s === "P");
  for (const c of b.att) {
    if (c.s === "P") c.s = "S";
    if (c.k === chosen?.k) c.s = "P";
  }
  b.k0 = null;
  b.u = [];
  b.rd = [];
  b.st = "draft";
  closeD();
  draw(1);
  say("Version " + v + " restored as a draft.", 1);
};
A.copyB = () => {
  keep();
  const c = structuredClone(cur);
  for (const key of [
    "legacyId",
    "approvedIcon",
    "approvedDark",
    "nm",
    "pub",
    "inApp",
    "applied",
  ])
    delete c[key];
  Object.assign(c, {
    id: "copy" + Date.now(),
    name: cur.name + " copy",
    apps: [],
    places: [],
    st: "draft",
    ver: 0,
    hist: [],
    fam: null,
    what: "Copied from " + cur.name,
    mine: 1,
  });
  B.unshift(c);
  go("brand", { id: c.id, tab: "overview" });
  say("Copied. The two no longer affect each other.", 1);
};
A.bin = () =>
  dlg("Move " + esc(cur.name) + " to the bin?", {
    body: '<p>Its designs and version history will leave the library.</p><button class="btn go" data-a="binGo">Move to the bin</button>',
  });
A.binGo = async () => {
  const b = cur;
  if (b.apps.length) throw Error("Detach the brand from its apps first.");
  B = B.filter((x) => x !== b);
  try {
    await flushWorkspace();
  } catch (error) {
    B.unshift(b);
    throw error;
  }
  Object.values(FAM).forEach((f) => (f.ids = f.ids.filter((i) => i !== b.id)));
  go("library");
  say(b.name + " moved to the bin.");
};
