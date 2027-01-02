"use strict";

// Workspace keys remain stable when a local upload first becomes a candidate.
const originLabel = (value) =>
  ({
    GENERATED: "Drawn",
    IMPORTED: "Imported",
    EDITED: "Edited",
    OBJECT_REMOVED: "Area removed",
    BACKGROUND_REMOVED: "Background removed",
    VECTORIZED: "Vectorized",
  })[value?.replace(/^CANDIDATE_ORIGIN_/, "")] || "Original";

function candidateLineage(c) {
  const parent = cur.att.find((x) => x.k === c.parent);
  const children = cur.att.filter((x) => x.parent === c.k);
  const link = (item, label) =>
    `<button class="btn" data-a="relativeIdea" data-v="${esc(item.k)}">${aimg(item, 22)}${label}</button>`;
  const details = [
    c.note,
    c.prompt,
    c.model,
    c.role,
    c.seed && c.seed !== "0" && "Seed " + c.seed,
  ].filter(Boolean);
  return `<div style="display:grid;gap:8px;overflow-wrap:anywhere">
    <span class="sm s">${[originLabel(c.origin), (c.createdAt || c.t || "").slice(0, 10)].filter(Boolean).map(esc).join(" · ")}</span>
    ${parent || children.length ? `<div class="acts">${parent ? link(parent, "From this") : ""}${children.map((child, i) => link(child, "Change " + (i + 1))).join("")}</div>` : ""}
    ${details.length ? `<details class="sm"><summary style="cursor:pointer">How it was made</summary>${details.map((line) => `<p>${esc(String(line))}</p>`).join("")}</details>` : ""}
  </div>`;
}

A.relativeIdea = (_, button) => {
  const item = cur.att.find((x) => x.k === button.dataset.v);
  if (!item) return;
  closeD();
  R.cmp = null;
  R.pick = item.k;
  if (item.s === "R") R.aside = true;
  draw(1);
  A.pickA(item.k);
  $$(".cand")
    .find((el) => el.dataset.a === "pickA:" + item.k)
    ?.scrollIntoView({ block: "nearest" });
};

const candidateCall = async (method, body) => {
  const response = await api(
    "/vrooli.brand_manager.v1.candidates.CandidatesService/" + method,
    { method: "POST", body, timeoutMs: imageJobTimeout },
  );
  return validCandidate(response.candidate);
};

async function uploadRefinement(brandId, canvas, label) {
  const { asset } = await api(
    "/vrooli.brand_manager.v1.assets.AssetsService/UploadAsset",
    {
      method: "POST",
      body: {
        brandId,
        filename: label + "-" + Date.now() + ".png",
        mimeType: "image/png",
        content: canvas.toDataURL("image/png").split(",")[1],
      },
    },
  );
  if (!asset?.id) throw Error("The image could not be saved.");
  return asset.id;
}

async function sourceCandidate(brandId, c) {
  if (c.candidateId) return c.candidateId;
  if (c.assetId) return c.k;
  // Files brought straight to the bench have a browser key but no RPC record.
  const img = await Engine.load(c.src);
  const pixels = Engine.mk(
    img.naturalWidth || img.width,
    img.naturalHeight || img.height,
  );
  pixels.getContext("2d").drawImage(img, 0, 0);
  const assetId = await uploadRefinement(brandId, pixels, "original");
  const item = await candidateCall("ImportCandidate", {
    brandId,
    assetId,
    concept: c.c || "Imported logo",
  });
  c.assetId = item.assetId;
  c.candidateId = item.id;
  c.origin = "IMPORTED";
  await flushWorkspace();
  return item.id;
}

async function refineIdea(b, c, action, form) {
  if (!c) throw Error("Choose an idea first.");
  if (ACT.run.some((job) => job.id === b.id && job.source === c.k)) {
    const message =
      "This idea already has a change in progress. Follow it in Activity.";
    if (!form) throw Error(message);
    $("output", form).textContent = message;
    return;
  }
  const ensureSource = () => {
    if (by(b.id) !== b || !b.att.includes(c))
      throw Error("The source idea changed while the edit was running.");
  };
  const view = R;
  const brandId = b.legacyId || b.id;
  const job = startDrawingJob(b, action.instruction || "Refine logo", {
    source: c.k,
  });
  let child, failure;
  try {
    if (form) {
      form.disabled = true;
      $("output", form).textContent =
        "Making a new idea… You can close this window.";
    } else {
      closeD();
      say("Making a new idea for " + b.name + ".");
    }
    await flushWorkspace();
    ensureSource();
    const candidateId = await sourceCandidate(brandId, c);
    const edit = action.mask
      ? { maskAssetId: await uploadRefinement(brandId, action.mask, "brush") }
      : action;
    ensureSource();
    job.c = "Editing locally";
    refreshDrawingActivity();
    const result = await candidateCall("RefineCandidate", {
      candidateId,
      ...edit,
    });
    ensureSource();
    if (b.att.some((item) => item.k === result.id))
      throw Error("The editor returned an existing idea.");
    child = candidateIdea(result, c);
    b.att.push(child);
    job.c = "Saving the change";
    refreshDrawingActivity();
    await flushWorkspace();
    ensureSource();
  } catch (error) {
    failure = child
      ? "Change may be unsaved. Check Ideas before repeating the edit. " +
        error.message
      : error.message;
    if (form?.isConnected && Dg().open) {
      $("output", form).textContent = failure;
      form.disabled = !!child;
      return;
    }
    if (child) throw Error(failure, { cause: error });
    throw error;
  } finally {
    finishDrawingJob(
      job,
      failure ? job.t : b.name + " · " + originLabel(child.origin),
      failure,
    );
  }
  if (
    R === view &&
    cur === b &&
    R.mode === "explore" &&
    R.pick === c.k &&
    !R.cmp &&
    (form
      ? form.isConnected && Dg().open
      : !Dg().open &&
        (!$("#ch")?.value || $("#ch").value.trim() === action.instruction))
  ) {
    closeD();
    R.pick = child.k;
    draw(1);
    A.pickA(child.k);
  }
  say("Change saved. The original is still in Ideas.");
}

function attachBrush(overlay, slider, onPaint) {
  const ctx = overlay.getContext("2d");
  let last = null;
  function stroke(e) {
    const rect = overlay.getBoundingClientRect();
    const x = ((e.clientX - rect.left) * overlay.width) / rect.width;
    const y = ((e.clientY - rect.top) * overlay.height) / rect.height;
    ctx.lineWidth = (Number(slider.value) * overlay.width) / rect.width;
    ctx.lineCap = "round";
    ctx.strokeStyle = "#fff";
    ctx.beginPath();
    ctx.moveTo(last?.x ?? x, last?.y ?? y);
    ctx.lineTo(x, y);
    ctx.stroke();
    last = { x, y, id: e.pointerId };
    onPaint();
  }
  overlay.onpointerdown = (e) => {
    if (e.button !== 0 || last || overlay.closest("fieldset").disabled) return;
    overlay.setPointerCapture(e.pointerId);
    stroke(e);
  };
  overlay.onpointermove = (e) => {
    if (last?.id === e.pointerId) stroke(e);
  };
  overlay.onlostpointercapture =
    overlay.onpointercancel =
    overlay.onpointerup =
      (e) => {
        if (last?.id === e.pointerId) last = null;
      };
  return {
    clear: () => ctx.clearRect(0, 0, overlay.width, overlay.height),
    mask() {
      const cv = Engine.mk(overlay.width, overlay.height);
      const g = cv.getContext("2d");
      g.fillStyle = "#000";
      g.fillRect(0, 0, cv.width, cv.height);
      g.drawImage(overlay, 0, 0);
      return cv;
    },
  };
}

A.refineCandidate = async (_, button) => {
  const b = cur,
    c = b.att.find((x) => x.k === button.dataset.v);
  if (!c) return;
  dlg("Refine this idea", {
    wide: 1,
    body: `<fieldset id="refinement" disabled style="border:0;min-width:0;padding:0;margin:0;display:grid;gap:16px;grid-template-columns:repeat(auto-fit,minmax(min(100%,270px),1fr))">
      <div style="display:grid;align-content:start;gap:10px">
        <div style="position:relative;overflow:hidden;border-radius:var(--r);background:var(--panel);max-height:40vh;max-width:100%;justify-self:center">
          <img data-idea alt="Original logo" style="display:block;max-width:100%;max-height:40vh;background:#14243b" src="${esc(Engine.url(c.src))}">
          <canvas aria-label="Paint over the area to remove" style="position:absolute;inset:0;width:100%;height:100%;touch-action:none;cursor:crosshair;opacity:.8;filter:brightness(0) saturate(100%) invert(49%) sepia(98%) saturate(2408%) hue-rotate(329deg)"></canvas>
        </div>
        <label class="field"><span>Brush size</span><input type="range" min="3" max="84" value="22" style="width:100%"></label>
        <div class="acts"><button class="btn" id="clearBrush" disabled>Clear</button><button class="btn" id="removeArea" disabled>Remove painted area</button></div>
      </div>
      <div style="display:grid;align-content:start;gap:12px">
        <p class="s">Paint over a detail to remove it, or describe a change. Edits run locally and keep the original.</p>
        <label class="field"><span>Ask for a change</span><textarea placeholder="Make the lines thicker"></textarea></label>
        <button class="btn go" id="editIdea" disabled>Make a new idea</button>
        <button class="btn" id="cutout">Remove background</button>
        ${c.v ? '<span class="s sm">This idea is already a vector.</span>' : '<button class="btn" id="traceIdea">Vectorize</button>'}
        <output aria-live="polite" class="s sm" style="overflow-wrap:anywhere">Loading the original…</output>
      </div>
    </fieldset>`,
  });
  const form = $("#refinement"),
    img = $("img", form),
    canvas = $("canvas", form);
  const instruction = $("textarea", form),
    submit = $("#editIdea", form);
  const send = (action) => runAction(() => refineIdea(b, c, action, form));
  instruction.oninput = () => (submit.disabled = !instruction.value.trim());
  submit.onclick = () => send({ instruction: instruction.value.trim() });
  $("#cutout", form).onclick = () => send({ removeBackground: true });
  if (!c.v) $("#traceIdea", form).onclick = () => send({ vectorize: {} });
  try {
    await img.decode();
  } catch {
    $("output", form).textContent = "The source image could not be loaded.";
    return;
  }
  if (!form.isConnected) return;
  form.disabled = false;
  $("output", form).textContent = "";
  canvas.width = c.v ? 1024 : img.naturalWidth;
  canvas.height = c.v ? 1024 : img.naturalHeight;
  const clear = $("#clearBrush", form),
    remove = $("#removeArea", form);
  const brush = attachBrush(canvas, $("input", form), () => {
    clear.disabled = remove.disabled = false;
  });
  clear.onclick = () => {
    brush.clear();
    clear.disabled = remove.disabled = true;
  };
  remove.onclick = () => send({ mask: brush.mask() });
};

A.targetSheet = async () => {
  const b = cur;
  const sizes = [16, 32, 64, 180, 192, 512];
  const row = (size) =>
    `<div style="display:grid;gap:8px"><span class="sm s">${size} px</span><div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px">${["#fff", "#17191b"].map((bg, i) => `<div style="display:grid;place-items:center;padding:12px;background:${bg};border-radius:var(--r);overflow:hidden"><div style="width:min(100%,${size}px);aspect-ratio:1"><canvas width="${size}" height="${size}" role="img" aria-label="${size} pixels on ${i ? "dark" : "light"}" style="width:100%;display:block"></canvas></div></div>`).join("")}</div></div>`;
  dlg("Target sizes", {
    wide: 1,
    body: `<p role="status" id="previewState">Preparing previews…</p><p class="s">Light and dark backgrounds. Larger sizes scale down to fit.</p><div id="targetGrid" style="display:grid;gap:12px">${sizes.map(row).join("")}</div>
    <h3>Android safe area</h3>
    <div style="position:relative;width:min(100%,256px);justify-self:center">
      <canvas id="maskPreview" width="512" height="512" aria-label="Maskable Android icon" style="width:100%;display:block"></canvas>
      <div style="position:absolute;inset:10%;border:1px dashed white;box-shadow:0 0 0 1px #0006;border-radius:50%"></div>
    </div>
    <h3>Shared link · 1200 × 630</h3><div id="sharedPreview" style="max-width:480px"></div>`,
  });
  const card = $("#sharedPreview"),
    mask = $("#maskPreview");
  const status = $("#previewState");
  const active = () => status.isConnected && Dg().open;
  try {
    await Promise.all(
      $$("#targetGrid canvas").map((cv) => drawAny(cv, look(b), { dpr: 1 })),
    );
    if (!active()) return;
    mask
      .getContext("2d")
      .drawImage(await shotC(b, 512, { round: 0, fit: 0.61 }), 0, 0);
    if (!active()) return;
    const picture = await wide(b, 1200, 630);
    if (!active()) return;
    picture.style.width = "100%";
    card.append(picture);
    status.remove();
  } catch (error) {
    if (active()) status.textContent = "Previews incomplete. " + error.message;
  }
};
