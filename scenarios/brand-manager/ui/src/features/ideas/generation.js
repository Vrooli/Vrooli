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
  if (by(b.id) !== b)
    throw Error("This brand changed while checking the budget.");
  if (
    budget.perImageCents <= 0 ||
    ![
      budget.perImageCents,
      budget.committedCents,
      budget.spentMicros,
      budget.limitCents,
    ].every((amount) => Number.isSafeInteger(amount) && amount >= 0)
  )
    throw Error(
      "Could not verify the drawing budget. Check drawing settings before trying again.",
    );
  const maximum = count * budget.perImageCents;
  const allowed =
    budget.committedCents + budget.spentMicros / 10000 + maximum <=
    budget.limitCents;
  const doubleCheck = !(maximum <= Number(SV.ask) * 100);
  if (Dg().open)
    throw Error("Close the other window before reviewing drawing costs.");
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
            d.removeEventListener("close", cancelled);
            resolve("paid");
            closeD();
          };
        if (local)
          local.onclick = () => {
            d.removeEventListener("close", cancelled);
            resolve("only");
            closeD();
          };
      },
    });
  });
}

// Snapshot the reference and lettering policy once, before cost review.
// Every batch in the round must describe the same requested work.
function drawingRequest(b, text, reference, family, asLayer) {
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
  const request = {
    brandId: b.legacyId || b.id,
    brief,
    concepts: [concept],
    styleReferenceAssetId: source?.assetId,
  };
  const headers = { "X-Brand-Allow-Letters": SV.letters ? "0" : "1" };
  return { request, headers, reference, text };
}

async function drawBatch(
  b,
  { request, headers, reference, text },
  variations,
  paid,
) {
  // The service returns generation failures as warnings. A rejected RPC
  // can mean lost acknowledgement or storage trouble, never consent to retry.
  const response = await api(
    "/vrooli.brand_manager.v1.candidates.CandidatesService/ExploreCandidates",
    {
      method: "POST",
      headers,
      timeoutMs: imageJobTimeout,
      body: {
        ...request,
        variations,
        allowByok: paid,
        qualityPolicy: paid ? "quality" : "balanced",
        fallbackPolicy: paid ? "cloud_allowed" : "local_only",
      },
    },
  );
  if (
    (response.warnings !== undefined &&
      (!Array.isArray(response.warnings) ||
        !response.warnings.every((w) => typeof w === "string"))) ||
    (!response.candidates?.length && !response.warnings?.length)
  )
    throw Error(
      "Image Tools did not confirm the result. Check Ideas before repeating the round.",
    );
  const results = response.candidates ?? [];
  if (!Array.isArray(results) || results.length > variations)
    throw Error("Image Tools returned an unexpected number of ideas.");
  const created = results.map((item) => candidateIdea(item, reference, text));
  const known = new Set(b.att.map((c) => c.k));
  for (const idea of created) {
    if (known.has(idea.k))
      throw Error("Image Tools returned a duplicate idea.");
    known.add(idea.k);
  }
  const reason = response.warnings?.join(" ").trim();
  return { created, reason };
}

// A late batch still belongs in Ideas. Only the original, unchanged editor
// may bring it into focus or attach it to the model as a layer.
function drawingDestination(b, text, asLayer) {
  const view = R,
    target = b.m;
  let { tab, mode, pick } = view;
  const inView = () =>
    R === view &&
    R.p === "brand" &&
    R.id === b.id &&
    R.tab === tab &&
    R.mode === mode &&
    R.pick === pick &&
    !R.cmp &&
    !Dg().open;
  return {
    attach(first) {
      if (
        asLayer &&
        inView() &&
        cur === b &&
        target &&
        target === b.m &&
        !target.whole
      ) {
        addLayer({ name: text.slice(0, 40), src: first.src }, false);
      } else if (!asLayer && !look(b)) {
        b.m = ideaM(first);
        first.s = "P";
      }
    },
    reveal(first) {
      if (asLayer || !inView()) return;
      const unsent = $("#ch")?.value.trim();
      if (unsent && unsent !== text) return;
      R.tab = tab = "logo";
      R.mode = mode = "explore";
      if (first) R.pick = pick = first.k;
      draw(1);
    },
  };
}

async function generateIdeas(
  b,
  prompt,
  count = Number(SV.round),
  reference,
  family,
  asLayer = false,
) {
  if (!Number.isSafeInteger(count) || count < 1 || count > 12)
    throw Error("Choose between 1 and 12 logos.");
  const text = prompt || b.line || b.name;
  if (ACT.run.some((job) => job.id === b.id && job.round))
    throw Error(
      "A drawing round is already running for " + b.name + ". See Activity.",
    );
  const ensureBrand = () => {
    if (by(b.id) !== b)
      throw Error(
        "This brand changed during the round. Check Ideas before drawing again.",
      );
  };
  const plan = drawingRequest(b, text, reference, family, asLayer);
  const destination = drawingDestination(b, text, asLayer);
  let route = SV.maker || "local";
  closeD();
  const job = startDrawingJob(b, text, { round: true });
  say("Preparing a round for " + b.name + ". Follow it in Activity.");
  let made = 0,
    savedCount = 0,
    failure = "";
  try {
    await flushWorkspace();
    ensureBrand();
    if (route === "paid") {
      job.c = "Checking drawing costs";
      refreshDrawingActivity();
      route = await offerDrawing(
        b,
        count,
        "You selected paid drawing first.",
        true,
      );
      if (!route) {
        failure = "Drawing cancelled.";
        say(failure);
        return;
      }
    }
    const localStart = Date.now();
    while (made < count) {
      ensureBrand();
      const variations = Math.min(count - made, 4);
      const paid = route === "paid";
      job.c = paid ? "Drawing with OpenRouter" : "Drawing locally";
      job.canStop = count - made > variations;
      refreshDrawingActivity();
      const { created, reason } = await drawBatch(b, plan, variations, paid);
      ensureBrand();
      if (created.length) {
        const first = created[0];
        b.att.push(...created);
        made += created.length;
        if (!asLayer && ["none", "name", "found"].includes(b.st))
          b.st = "draft";
        destination.attach(first);
        await flushWorkspace();
        savedCount = made;
        ensureBrand();
        job.w = Math.round((made / count) * 100);
        if (SV.clean || SV.alike) {
          if (!job.stopped) job.c = "Preparing ideas";
          refreshDrawingActivity();
          for (const idea of created) {
            ensureBrand();
            await prepareIdea(b, idea);
          }
          ensureBrand();
          await flushWorkspace();
          ensureBrand();
        }
        destination.reveal(made === created.length ? first : null);
      }
      if (job.stopped) throw Error("Stopped after this batch.");
      const partial = created.length < variations;
      const delayed =
        made < count &&
        Number(SV.wait) > 0 &&
        Date.now() - localStart >= Number(SV.wait) * 60000;
      if (partial && !reason)
        throw Error(
          "Image Tools did not confirm the rest of this round. Check Ideas before drawing again.",
        );
      if (route === "local" && (partial || delayed)) {
        ensureBrand();
        const why = partial
          ? reason
          : "You have waited longer than your local drawing preference. Choose how to finish.";
        job.canStop = false;
        job.c = "Checking drawing costs";
        refreshDrawingActivity();
        route = await offerDrawing(b, count - made, why, !partial);
        if (!route)
          throw Error(
            partial ? reason : "The remaining drawings were cancelled.",
          );
      } else if (partial) throw Error(reason);
    }
    say(pl(made, "idea") + " ready for " + b.name + ".");
  } catch (error) {
    failure =
      (made > savedCount ? "New ideas may be unsaved. " : "") + error.message;
    say((savedCount ? pl(savedCount, "idea") + " saved. " : "") + failure);
  } finally {
    finishDrawingJob(
      job,
      b.name + " · " + made + " of " + count + " ideas drawn",
      failure,
    );
  }
}
