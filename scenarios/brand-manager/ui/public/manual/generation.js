"use strict";
function drawingMethod() {
  return SV.maker === "paid"
    ? "Review the cost before using OpenRouter."
    : SV.maker === "only"
      ? "Drawn on this computer only."
      : "Drawn locally first. Switching to OpenRouter requires your permission.";
}
const dollars = (cents) => "$" + (cents / 100).toFixed(2);
function drawingBalance(budget) {
  return `${dollars(budget.spentMicros / 10000)} recorded in ${budget.month} UTC. ${dollars(budget.committedCents)} reserved for unconfirmed charges.`;
}
async function offerDrawing(b, count, reason, localChoice) {
  const budget = await api("/workspace/drawing");
  const maximum = count * budget.perImageCents;
  const allowed =
    budget.committedCents + budget.spentMicros / 10000 + maximum <=
    budget.limitCents;
  const doubleCheck = maximum > Number(SV.ask) * 100;
  if (Dg().open) return null;
  return new Promise((resolve) => {
    dlg("Drawing for " + esc(b.name), {
      body: `<p>${esc(reason)}</p>
     <p>${esc(drawingBalance(budget))} Monthly limit ${dollars(budget.limitCents)}.</p>
     <p>${allowed ? "OpenRouter receives your description and any reference image." : "This round exceeds the monthly drawing limit."} ${pl(count, "logo")} at up to ${dollars(budget.perImageCents)} each.</p>
     ${allowed && doubleCheck ? `<label class="row"><input type="checkbox" id="cost-ok" style="width:22px;height:22px">I agree to spend up to ${dollars(maximum)} on this round.</label>` : ""}
     <div class="acts">${allowed ? `<button class="btn go" id="paid-draw" ${doubleCheck ? "disabled" : ""}>Pay up to ${dollars(maximum)}</button>` : ""}
     ${localChoice ? `<button class="btn" id="local-draw">Draw locally</button>` : ""}
     <button class="btn" data-a="closeD">Cancel</button></div>`,
      after(d) {
        // The previous dialog can still have a queued close event.
        function cancelled() {
          if (d.open) return;
          d.removeEventListener("close", cancelled);
          resolve(null);
        }
        d.addEventListener("close", cancelled);
        const pay = $("#paid-draw", d),
          check = $("#cost-ok", d),
          local = $("#local-draw", d);
        if (check) check.onchange = () => (pay.disabled = !check.checked);
        if (pay)
          pay.onclick = () => {
            resolve("paid");
            closeD();
          };
        if (local)
          local.onclick = () => {
            resolve("only");
            closeD();
          };
      },
    });
  });
}

// Compare gradient magnitudes on a small raster. Ignoring the absolute hue and
// the outer edge catches recoloured marks without matching every rounded tile.
const symbolSignatures = new Map();
async function signature(model) {
  const key = model.src || JSON.stringify(model);
  if (symbolSignatures.has(key)) return symbolSignatures.get(key);
  const n = 32,
    canvas = Engine.mk(n);
  if (model.src) {
    const img = await Engine.load(model.src);
    canvas.getContext("2d").drawImage(img, 0, 0, n, n);
  } else house(canvas, model);
  const data = canvas.getContext("2d").getImageData(0, 0, n, n).data;
  const values = [];
  let total = 0;
  for (let y = 3; y < n - 3; y++)
    for (let x = 3; x < n - 3; x++) {
      const i = (y * n + x) * 4;
      const value = [0, 1, 2, 3].reduce(
        (sum, k) =>
          sum +
          Math.abs(data[i + k + 4] - data[i + k - 4]) +
          Math.abs(data[i + k + n * 4] - data[i + k - n * 4]),
        0,
      );
      total += value * value;
      values.push(value);
    }
  const normalized = values.map((v) => v / Math.sqrt(total || 1));
  if (symbolSignatures.size >= 160)
    symbolSignatures.delete(symbolSignatures.keys().next().value);
  symbolSignatures.set(key, normalized);
  return normalized;
}
async function similarIdeas(b, c) {
  const target = await signature({ src: c.src });
  const matches = [];
  for (const other of B) {
    if (other === b || !look(other) || other.st === "none") continue;
    const ref = await signature(look(other)).catch(() => null);
    if (!ref) continue;
    const similarity = ref.reduce((sum, x, i) => sum + x * target[i], 0);
    if (similarity > 0.88) matches.push(other.name);
  }
  return matches;
}

async function generateIdeas(
  b,
  prompt,
  count = Number(SV.round),
  reference,
  family,
  asLayer = false,
) {
  const text = prompt || b.line || b.name;
  const style = family?.ids
    .map(by)
    .find((x) => x?.att.some((c) => c.s === "P"));
  const source = reference || style?.att.find((c) => c.s === "P");
  const concept =
    source && !source.assetId
      ? [source.c, text].filter(Boolean).join(". ")
      : text;
  const brief = [
    b.name,
    b.line,
    b.story,
    family?.n,
    style?.cols.map((c) => c.h).join(" "),
    asLayer
      ? "One isolated component for a larger logo. Use a plain background."
      : "A distinctive standalone logo.",
    SV.letters ? "Use only a symbol without lettering." : "",
  ]
    .filter(Boolean)
    .join(". ");
  closeD();
  await flushWorkspace();
  let route = SV.maker || "local";
  if (route === "paid")
    route = await offerDrawing(
      b,
      count,
      "You selected paid drawing first.",
      true,
    );
  if (!route) return;
  const job = {
    id: b.id,
    t: b.name + " · " + text,
    w: 0,
    c: route === "paid" ? "OpenRouter" : "Local",
  };
  ACT.run.unshift(job);
  say("Drawing for " + b.name + ". Follow the round in Activity.");
  let made = 0,
    failure = "";
  const localStart = Date.now();
  try {
    while (made < count) {
      const variations = Math.min(count - made, 4);
      let results = [],
        reason = "";
      try {
        const response = await api(
          "/vrooli.brand_manager.v1.candidates.CandidatesService/ExploreCandidates",
          {
            method: "POST",
            headers: { "X-Brand-Allow-Letters": SV.letters ? "0" : "1" },
            body: {
              brandId: b.legacyId || b.id,
              brief,
              concepts: [concept],
              variations,
              allowByok: route === "paid",
              qualityPolicy: route === "paid" ? "quality" : "balanced",
              fallbackPolicy: route === "paid" ? "cloud_allowed" : "local_only",
              styleReferenceAssetId: source?.assetId,
            },
          },
        );
        results = response.candidates || [];
        reason =
          response.warnings?.join(" ") ||
          "Image Tools did not finish the round.";
      } catch (error) {
        reason = error.message;
      }
      const brand = by(b.id);
      if (!brand) throw Error("This brand is no longer in the library.");
      if (results.length) {
        const created = [];
        for (const item of results) {
          if (brand.att.some((x) => x.k === item.id)) continue;
          const idea = {
            i: item.id,
            k: item.id,
            assetId: item.assetId,
            src: "api/v1/workspace/assets/" + encodeURIComponent(item.assetId),
            s: "N",
            t: item.createdAt,
            c: item.concept || text,
            prompt: item.prompt,
            model: item.model,
            seed: item.seed,
            parent: reference?.k,
            mediaType: item.mediaType,
            origin: item.origin,
            role: item.role,
          };
          created.push(idea);
          brand.att.push(idea);
        }
        made += results.length;
        job.w = Math.round((made / count) * 100);
        if (!asLayer && ["none", "name", "found"].includes(brand.st))
          brand.st = "draft";
        const first = brand.att.find((x) => x.k === results[0].id);
        if (asLayer && cur === brand && brand.m && !brand.m.whole) {
          addLayer({ name: text.slice(0, 40), src: first.src }, false);
        } else if (!look(brand)) {
          brand.m = ideaM(first);
          first.s = "P";
        }
        await flushWorkspace();
        if (!asLayer && R.id === b.id && R.p === "brand") {
          R.tab = "logo";
          R.mode = "explore";
          R.pick = first.k;
          draw(1);
        }
        for (const idea of created) {
          if (SV.clean) {
            try {
              const model = await wholeModel({ src: idea.src });
              model.layers = await Engine.layersFor(model);
              idea.modelEdit = model;
              if (idea.s === "P" && brand.m?.whole && brand.m.src === idea.src)
                brand.m = structuredClone(model);
            } catch {
              idea.splitFailed = true;
            }
          }
          if (SV.alike)
            idea.similar = await similarIdeas(brand, idea).catch(() => []);
        }
        if (R.id === b.id && R.mode === "explore") draw(1);
        await flushWorkspace();
      }
      const partial = results.length < variations;
      const delayed =
        made < count &&
        Number(SV.wait) > 0 &&
        Date.now() - localStart >= Number(SV.wait) * 60000;
      if (route === "local" && (partial || delayed)) {
        const why = partial
          ? reason
          : "You have waited longer than your local drawing preference. Choose how to finish.";
        route = await offerDrawing(b, count - made, why, !partial);
        if (!route)
          throw Error(
            partial ? reason : "The remaining drawings were cancelled.",
          );
        job.c = route === "paid" ? "OpenRouter" : "Local";
      } else if (partial) throw Error(reason);
    }
    say(pl(made, "idea") + " ready for " + b.name + ".");
  } catch (error) {
    failure = error.message;
    say((made ? pl(made, "idea") + " saved. " : "") + failure);
  } finally {
    ACT.run = ACT.run.filter((x) => x !== job);
    ACT.done.unshift([
      b.name +
        " · " +
        made +
        " of " +
        count +
        " ideas drawn" +
        (failure ? " · " + failure : ""),
      new Date().toLocaleString(),
      b.id,
      made === count ? "round" : "incomplete",
    ]);
    if (R.p === "activity") draw(1);
    else shell();
    scheduleSave();
  }
}
