"use strict";
/* ---------- the screen ---------- */
const isDraft = (b) => !b.ver || ["draft", "review"].includes(b.st);
V.files = (m) => {
  const b = cur;
  prepareExport(b).then((y) => {
    if (y && R.p == "files" && cur == b && !$("#sv")?.disabled) draw(1);
  }).catch(error=>say(error.message));
  R.aud ??= "dev";
  const T = typesOf(R.aud).filter(k=>TF(k,b).length),
    all = T.flatMap((k) => TF(k, b));
  if (!all.some((f) => f[0] == R.f))
    R.f = (all.find((f) => f[0].includes("512")) ||
      all.find((f) => f[0].startsWith("print")) ||
      all.find((f) => f[1]) ||
      all[0])[0];
  const th = (f) =>
    f[1]
      ? icon(
          mdl(b),
          40,
          typeof f[3] == "object" ? { ...f[3], pad: undefined, fit: undefined, back: undefined } : {},
        )
      : `<span class="s">${I("file")}</span>`;
  m.innerHTML = `<button class="back" data-a="open:${b.id}">${I("back")}${esc(b.name)}</button><div class="head"><div><h1>Get files</h1><p class="s">${esc(b.name)}, ${isDraft(b) ? "draft" : "version " + b.ver}. ${pl(all.length, "file")}.</p></div><div class="acts">${b.apps.length ? "" : `<button class="btn" data-a="useIn">Put it in an app</button>`}<button class="btn go" id="sv" data-a="saveZip">${I("down")}Save the folder</button></div></div>
 ${b.st == "draft" || b.st == "review" ? `<div class="note w">${ck("w")}<span class="g">This is not approved yet, so the files are marked as a draft.</span><button class="btn" data-a="approve">Approve it first</button></div>` : ""}
 <div class="field" style="margin-bottom:20px"><h2 style="margin-bottom:4px">Who is it for?</h2><div class="feel">${Object.entries(
   AUD,
 )
   .map(([k, v]) => `<button data-a="aud:${k}" aria-pressed="${R.aud == k}">${v[0]}</button>`)
   .join("")}</div><p class="s">${AUD[R.aud][1]}.</p></div>
 <div class="files"><div>${T.map(
   (k) =>
     `<section class="fgrp"><h3 style="margin-bottom:6px">${TYPE[k][0]}</h3><div class="fls">${TF(k, b)
       .map(
         (f) =>
           `<button class="fl" data-a="fsel:${f[0]}" aria-pressed="${R.f == f[0]}"><span class="th">${th(f)}</span><span style="flex:1"><span class="el" style="display:block">${f[2]}</span><small class="s">${f[0].split("/").pop()}${f[1] ? ` · ${f[1]} px` : ""}</small></span></button>`,
       )
       .join("")}</div></section>`,
 ).join("")}</div><div class="side dsk" id="fp" style="position:sticky;top:78px"></div></div>`;
  if (innerWidth > 900) fprev();
};
const fileOf = (p) =>
  Object.keys(TYPE)
    .flatMap((k) => TF(k, cur))
    .find((f) => f[0] == p);
async function fprev(into = $("#fp")) {
  const b = cur,
    f = fileOf(R.f);
  into.innerHTML = `<div class="box"><h3>${esc(f[2])}</h3><div id="fv" style="min-height:240px;border-radius:14px;display:grid;place-items:center;background:conic-gradient(var(--card) 25%,var(--panel2) 0 50%,var(--card) 0 75%,var(--panel2) 0) 0 0/20px 20px;padding:14px;overflow:hidden"></div><code>${esc(f[0])}</code>${/\.(md|json|html|txt|webmanifest)$/.test(f[0]) ? '<button class="btn" data-a="cpy:ft">Copy</button>' : ""}</div>`;
  const preview = $("#fv", into);
  try {
    const d = await make(b, f),
      v = $("#fv", into);
    if (!v || preview !== v) return;
    if (typeof d == "string" && !f[0].endsWith(".svg")) {
      v.style.cssText = "";
      v.innerHTML = `<pre id="ft" style="max-height:380px;background:var(--card)">${esc(d)}</pre>`;
    } else {
      const isPic = f[0].endsWith(".png");
      if (isPic && f[0].startsWith("show/")) v.style.background = "var(--panel2)";
      if (isPic || f[0].endsWith(".svg")) {
        const u = URL.createObjectURL(new Blob([d], { type: isPic ? "image/png" : "image/svg+xml" })),
          i = new Image();
        i.alt = f[2];
        i.style.cssText = `max-width:100%;max-height:260px;${f[1] <= 48 ? `width:${f[1]}px` : ""}`;
        i.onload = () => URL.revokeObjectURL(u);
        i.src = u;
        v.append(i);
      } else {
        v.innerHTML = `<div style="display:flex;gap:12px;align-items:end;flex-wrap:wrap;justify-content:center">${[96, 48, 32, 16].map((z) => icon(mdl(b), z)).join("")}</div>`;
        paint(v);
      }
    }
  } catch {
    const v = $("#fv", into);
    if (v && preview === v) v.innerHTML = '<p class="s">This one could not be drawn.</p>';
  }
}
A.files = () => go("files", { id: cur.id });
A.aud = (k) => {
  R.aud = k;
  draw(1);
};
A.fsel = (p) => {
  R.f = p;
  $$(".fl").forEach((e) => e.setAttribute("aria-pressed", e.dataset.a == "fsel:" + p));
  if (innerWidth > 900) fprev();
  else {
    dlg("File", { body: '<div id="fp2"></div>' });
    fprev($("#fp2"));
  }
};
A.saveZip = async () => {
  const b = structuredClone(cur),
    s = $("#sv"),
    audience = R.aud,
    out = [];
  s.disabled = true;
  try {
    await prepareExport(b);
    const L = typesOf(audience).flatMap((k) => TF(k, b));
    for (const [i, f] of L.entries()) {
      s.textContent = `Making ${i + 1} of ${L.length}`;
      out.push([f[0], f[3] === "readme" ? readme(b, audience) : await make(b, f)]);
      await new Promise((r) => setTimeout(r));
    }
    const z = Engine.zip(out),
      n = `${b.name.toLowerCase().replace(/[^a-z0-9]+/g, "-")}-${isDraft(b) ? "draft" : "v" + b.ver}-${audience}.zip`,
      l = document.createElement("a");
    l.href = URL.createObjectURL(z);
    l.download = n;
    l.click();
    setTimeout(() => URL.revokeObjectURL(l.href), 20000);
    say(`${pl(out.length, "file")} made, ${(z.size / 1048576).toFixed(1)} MB.`);
  } catch (error) {
    say("Could not build the folder. " + error.message);
  }
  if ($("#sv") == s) {
    s.disabled = false;
    s.innerHTML = I("down") + "Save the folder";
  }
};
