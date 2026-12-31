"use strict";
/* ---------- the screen ---------- */
V.files = (m) => {
  const b = cur,
    route = R;
  const audience = (R.aud ??= "dev");
  let plan, error;
  try {
    plan = exportPlan(b, audience);
  } catch (cause) {
    error = cause.message;
  }
  const all = plan?.files || [];
  if (!all.some(([path]) => path === R.f))
    R.f = (all.find(([path]) => path.includes("512")) ||
      all.find(([path]) => path.startsWith("print")) ||
      all.find(([, size]) => size) ||
      all[0])?.[0];
  const th = (f) =>
    f[1]
      ? icon(
          look(b),
          40,
          typeof f[3] == "object"
            ? { ...f[3], pad: undefined, fit: undefined, back: undefined }
            : {},
        )
      : `<span class="s">${I("file")}</span>`;
  m.innerHTML = `<button class="back" data-a="open:${b.id}">${I("back")}${esc(b.name)}</button><div class="head"><div><h1>Get files</h1><p class="s">${esc(b.name)}, ${isDraft(b) ? "draft" : "version " + b.ver}. ${pl(all.length, "file")}.</p></div><div class="acts">${b.apps.length ? "" : `<button class="btn" data-a="useIn">Put it in an app</button>`}<button class="btn go" id="sv" data-a="saveZip" ${all.length ? "" : "disabled"}>${I("down")}Save the folder</button></div></div>
 ${b.st == "draft" || b.st == "review" ? `<div class="note w">${ck("w")}<span class="g">This is not approved yet, so the files are marked as a draft.</span><button class="btn" data-a="approve">Approve it first</button></div>` : ""}
 <div class="field" style="margin-bottom:20px"><h2 style="margin-bottom:4px">Who is it for?</h2><div class="feel">${Object.entries(
   AUD,
 )
   .map(
     ([k, v]) =>
       `<button data-a="aud:${k}" aria-pressed="${R.aud == k}">${v[0]}</button>`,
   )
   .join(
     "",
   )}</div><p class="s">${look(b) ? AUD[R.aud][1] + "." : "Only text files are available until you choose a logo."}</p></div>
 <div id="exportStatus" role="status"></div>`;
  if (!all.length) {
    m.insertAdjacentHTML(
      "beforeend",
      `<div class="note w"><span class="g">${esc(error || (look(b) ? "No file types are enabled for this recipient." : "Choose a logo to export pictures, or select a recipient with text files."))}</span><button class="btn" data-a="set:types">File settings</button><button class="btn" data-a="open:${esc(b.id)}">Open brand</button></div>`,
    );
    return;
  }
  m.insertAdjacentHTML(
    "beforeend",
    `<div class="files"><div>${plan.groups
      .map(
        ({ title, files }) =>
          `<section class="fgrp"><h3 style="margin-bottom:6px">${title}</h3><div class="fls">${files
            .map(
              (f) =>
                `<button class="fl" data-a="fsel:${f[0]}" aria-pressed="${R.f == f[0]}"><span class="th">${th(f)}</span><span style="flex:1"><span class="el" style="display:block">${f[2]}</span><small class="s">${f[0].split("/").pop()}${f[1] ? ` · ${f[1]} px` : ""}</small></span></button>`,
            )
            .join("")}</div></section>`,
      )
      .join(
        "",
      )}</div><div class="side dsk" id="fp" style="position:sticky;top:78px"></div></div>`,
  );
  const button = $("#sv");
  const current = () =>
    R === route && cur === b && R.aud === audience && button.isConnected;
  prepareExport(b, audience)
    .then((changed) => {
      if (changed && current() && !button.disabled) draw(1);
    })
    .catch((error) => {
      if (current() && !button.disabled)
        $("#exportStatus").textContent =
          "Could not prepare the logo layers. " + error.message;
    });
  if (innerWidth > 900) fprev($("#fp"), plan);
};

async function fprev(into = $("#fp"), plan = exportPlan(cur, R.aud)) {
  const b = cur,
    route = R;
  const f = plan.files.find(([path]) => path === R.f);
  if (!into || !f) return;
  into.innerHTML = `<div class="box"><h3>${esc(f[2])}</h3><div id="fv" role="status" style="min-height:240px;border-radius:14px;display:grid;place-items:center;background:conic-gradient(var(--card) 25%,var(--panel2) 0 50%,var(--card) 0 75%,var(--panel2) 0) 0 0/20px 20px;padding:14px;overflow:hidden">Preparing preview…</div><code>${esc(f[0])}</code></div>`;
  const preview = $("#fv", into);
  const current = () =>
    preview.isConnected &&
    R === route &&
    b === cur &&
    R.f === f[0] &&
    R.aud === plan.audience &&
    (into.id !== "fp2" || Dg().open);
  try {
    const data = await make(b, f, plan);
    if (!current()) return;
    const svg = f[0].endsWith(".svg");
    if (typeof data === "string" && !svg) {
      preview.style.cssText = "";
      preview.innerHTML = `<pre id="ft" style="max-height:380px;background:var(--card)">${esc(data)}</pre>`;
      preview.parentElement.insertAdjacentHTML(
        "beforeend",
        '<button class="btn" data-a="cpy:ft">Copy</button>',
      );
    } else if (svg || f[0].endsWith(".png")) {
      const url = URL.createObjectURL(
        new Blob([data], { type: svg ? "image/svg+xml" : "image/png" }),
      );
      try {
        const image = new Image();
        image.alt = f[2];
        image.style.cssText = `max-width:100%;max-height:260px;${f[1] && f[1] <= 48 ? `width:${f[1]}px` : ""}`;
        image.src = url;
        await image.decode();
        if (!current()) return;
        if (f[0].startsWith("show/"))
          preview.style.background = "var(--panel2)";
        preview.replaceChildren(image);
      } finally {
        URL.revokeObjectURL(url);
      }
    } else {
      preview.innerHTML = `<div style="display:flex;gap:12px;align-items:end;flex-wrap:wrap;justify-content:center">${[96, 48, 32, 16].map((z) => icon(look(b), z)).join("")}</div>`;
      paint(preview);
    }
  } catch (error) {
    if (!current()) return;
    preview.innerHTML = `<div><p role="alert">Preview unavailable. ${esc(error.message)}</p><button class="btn" type="button">Retry preview</button></div>`;
    $("button", preview).onclick = () => fprev(into, plan);
  }
}
A.files = () => go("files", { id: cur.id });
A.aud = (k) => {
  R.aud = k;
  draw(1);
};
A.fsel = (p) => {
  R.f = p;
  $$(".fl").forEach((e) =>
    e.setAttribute("aria-pressed", e.dataset.a == "fsel:" + p),
  );
  if (innerWidth > 900) return fprev();
  dlg("File", { body: '<div id="fp2"></div>' });
  return fprev($("#fp2"));
};
// The originating button owns this attempt. Leaving Files or switching
// recipients detaches it, so a late result cannot start a download.
A.saveZip = async () => {
  const button = $("#sv");
  if (!button || button.disabled || R.p !== "files") return;
  const source = cur,
    route = R,
    audience = R.aud,
    status = $("#exportStatus");
  const current = () =>
    button.isConnected &&
    R === route &&
    R.p === "files" &&
    R.id === source.id &&
    cur === source &&
    R.aud === audience;
  const cancel = document.createElement("button");
  cancel.className = "btn";
  cancel.textContent = "Cancel";
  cancel.onclick = () => {
    cancel.disabled = true;
    if (status)
      status.textContent = "Folder cancelled. Nothing was downloaded.";
  };
  button.after(cancel);
  const active = () => current() && !cancel.disabled;
  button.disabled = true;
  button.setAttribute("aria-busy", "true");
  button.textContent = "Preparing files…";
  if (status) status.textContent = "";
  let path;
  try {
    const b = structuredClone(source);
    await prepareExport(b, audience);
    if (!active()) return;
    const plan = exportPlan(b, audience);
    if (!plan.files.length)
      throw Error("No files are enabled for this recipient.");
    const out = [];
    for (const [i, f] of plan.files.entries()) {
      path = f[0];
      button.textContent = `Making ${i + 1} of ${plan.files.length}`;
      const data = await make(b, f, plan);
      if (!active()) return;
      if (!data?.length) throw Error("The file was empty.");
      out.push([path, data]);
      await new Promise((resolve) => { setTimeout(resolve); });
      if (!active()) return;
    }
    path = null;
    const zip = Engine.zip(out);
    const name = slug(b).replace(/^-+|-+$/g, "") || "brand";
    give(zip, `${name}-${isDraft(b) ? "draft" : "v" + b.ver}-${audience}.zip`);
    say(
      `${pl(out.length, "file")} made, ${(zip.size / 1048576).toFixed(1)} MB.`,
    );
  } catch (error) {
    if (!active()) return;
    const message =
      (path
        ? "Could not make " + path + ". "
        : "Could not build the folder. ") + error.message;
    if (status) status.textContent = message;
    else say(message);
  } finally {
    cancel.remove();
    button.removeAttribute("aria-busy");
    button.disabled = false;
    button.innerHTML = I("down") + "Save the folder";
  }
};
