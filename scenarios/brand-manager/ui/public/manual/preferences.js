"use strict";
V.settings = (m) => {
  const ph = innerWidth <= 700,
    k = R.sec || (ph ? null : "library"),
    s = SETS.find((x) => x[0] == k);
  if (!k) {
    m.innerHTML = `<div class="head"><h1>Settings</h1></div><div>${SETS.map((x) => `<button class="row" data-a="set:${x[0]}"><span class="sq" style="background:var(--panel)">${I(x[2])}</span><span class="g el">${x[1]}</span>${I("next")}</button>`).join("")}</div>`;
    return;
  }
  m.innerHTML = `${ph ? `<button class="back" data-a="setHome">${I("back")}Settings</button>` : '<div class="head"><h1>Settings</h1></div>'}<div class="sets in"><nav aria-label="Settings">${SETS.map((x) => `<button data-a="set:${x[0]}" ${x[0] == k ? 'aria-current="page"' : ""}>${I(x[2])}${x[1]}</button>`).join("")}</nav><div><h2 style="font-size:24px;margin-bottom:14px">${s[1]}</h2>${SEC[k]()}</div></div>`;
  storageDetails();
  if (k === "agents") A.agentRefresh();
  $$(".sets p").forEach(
    (p) =>
      p.closest(".set") ||
      p.classList.contains("s") ||
      (p.style.cssText = "color:var(--soft);margin-bottom:14px"),
  );
  $$("[data-sv]").forEach(
    (e) =>
      (e.onchange = () => {
        SV[e.dataset.sv] = e.value;
        draw(1);
      }),
  );
  $$("[data-m]").forEach(
    (e) =>
      (e.onchange = () => {
        SV.m[e.dataset.m] = e.value;
        runAction(applyPolicy);
      }),
  );
};
A.setHome = () => go("settings");
A.viewS = (k) => {
  S.view = k;
  draw(1);
};
const theme = () => {
  const d =
    SV.theme == "dark" ||
    (SV.theme == "auto" && matchMedia("(prefers-color-scheme:dark)").matches);
  document.documentElement.dataset.theme = d ? "dark" : "light";
};
A.thm = (k) => {
  SV.theme = k;
  theme();
  draw(1);
};
matchMedia("(prefers-color-scheme:dark)").addEventListener("change", theme);
A.outT = (s) => {
  OUT.delete(s);
  draw(1);
  return applyPolicy();
};
A.outAdd = () =>
  dlg("Which app do other people use?", {
    body: `<div class="pick">${WEB.filter((a) => !OUT.has(a.s) && byApp(a.s))
      .map((a) => row(byApp(a.s), "Add", "outP:" + a.s))
      .join("")}</div>`,
  });
A.outP = (s) => {
  OUT.add(s);
  closeD();
  draw(1);
  return applyPolicy();
};
A.unm = (k) => {
  delete MUTE[k];
  draw(1);
  return applyPolicy();
};
A.reloadCatalog = async () => {
  await flushWorkspace();
  location.reload();
};
A.cpLib = async () => {
  await flushWorkspace();
  const link = document.createElement("a");
  link.href = "./api/v1/intake/library.zip";
  link.download = "brand-library.zip";
  link.click();
};
A.bigLib = async () => {
  const info = await api("/intake/storage");
  dlg("What takes space", {
    body:
      Object.entries(info.folders)
        .sort((a, b) => b[1] - a[1])
        .map(([n, size]) => line(esc(n), "", sizeText(size)))
        .join("") || '<p class="s">The library is empty.</p>',
  });
};
A.startDrawing = () => {
  NW = { door: "idea", name: "", what: "", feel: [] };
  go("new");
};
A.allHouse = () => {
  BK = { off: new Set(), all: B.filter((b) => b.st === "none") };
  bulk();
};
A.readWorkspace = async () => {
  const result = await api("/workspace");
  dlg("Workspace", {
    body: `<p>${pl(result.brands.length, "managed brand")}</p><div class="pick">${result.brands.map((b) => row(b, ST[b.st][0])).join("")}</div>`,
  });
};
A.tyT = (k) => {
  offT.has(k) ? offT.delete(k) : offT.add(k);
  draw(1);
};
A.tySee = (k) => {
  const t = TYPE[k];
  dlg(t[0], {
    body: `<table><tr><th>File</th><th>Size</th><th>For</th></tr>${t[2].map((f) => `<tr><td><code>${f[0].split("/").pop()}</code></td><td class="n" style="white-space:nowrap">${f[1] || "Several"}</td><td>${f[2]}</td></tr>`).join("")}</table>`,
  });
};
A.tyNew = () =>
  dlg("Add a kind", {
    body: `<label class="field"><span>What is it?</span><input id="tn" maxlength="80" placeholder="Podcast cover" autocomplete="off"></label><div style="display:grid;grid-template-columns:1fr 1fr;gap:12px"><label class="field"><span>Size in pixels</span><input id="ts" type="number" min="16" max="4096" value="3000"></label><label class="field"><span>Corners</span><select id="tr" style="width:100%"><option value="0">Square</option><option value="0.2237">Round</option><option value="0.5">Circle</option></select></label></div><p class="s">It joins the exports for every brand.</p><button class="btn go" data-a="tyGo">Add it</button>`,
  });
A.tyGo = () => {
  const n = $("#tn").value.trim(),
    z = +$("#ts").value;
  if (!n) return $("#tn").focus();
  if (!(Number.isInteger(z) && z >= 16 && z <= 4096))
    return say("Pick a size from 16 to 4096.");
  const s = n.toLowerCase().replace(/[^a-z0-9]+/g, "-"),
    k = "c-" + s;
  if (!s.replaceAll("-", "") || TYPE[k])
    return say("Choose a unique name with letters or numbers.");
  TYPE[k] = [
    esc(n),
    "plus",
    [[`${s}/${s}-${z}.png`, z, esc(n), { round: +$("#tr").value }]],
    1,
  ];
  closeD();
  draw(1);
  say(`${n} is in every export now.`);
};

A.addConflict = () =>
  dlg("Add a name", {
    body: `<label class="field"><span>Name</span><input id="conflictName" maxlength="150"></label><label class="field"><span>Where did you see it?</span><textarea id="conflictNote" maxlength="500"></textarea></label><button class="btn go" data-a="saveConflict">Add to name checks</button>`,
  });
A.saveConflict = () => {
  const name = $("#conflictName").value.trim(),
    note = $("#conflictNote").value.trim();
  if (!canonicalName(name)) return $("#conflictName").focus();
  if (!note) return $("#conflictNote").focus();
  SV.conflicts.push({ name, note });
  closeD();
  draw(1);
};
A.removeConflict = (i) => {
  SV.conflicts.splice(Number(i), 1);
  draw(1);
};

function agentChoice(key, title) {
  const value = SV[key] ?? (key === "a_pay" ? "ask" : "yes");
  return `<select data-sv="${key}" aria-label="${title}">${[
    ["yes", "Yes"], ["ask", "Ask me first"], ["no", "No"],
  ].map(([k, label]) => `<option value="${k}" ${value === k ? "selected" : ""}>${label}</option>`).join("")}</select>`;
}
A.agentRefresh = async () => {
  const panel = $("#agentRequests");
  if (!panel) return;
  try {
    const items = await api("/agent-requests");
    panel.innerHTML = items.map((item) =>
      line(esc(item.action),
        `<span style="overflow-wrap:anywhere">${esc(item.subject)}<br>Run ${esc(item.run)} · Until ${new Date(item.deadline).toLocaleTimeString()}</span>`,
        `<div class="acts">${sB("Decline", "agentDecline:" + item.id)}${sB("Allow", "agentAllow:" + item.id)}</div>`)
    ).join("") || '<p class="s">No requests are waiting.</p>';
  } catch (error) {
    panel.textContent = error.message;
  }
};
async function decideAgentRequest(id, decision) {
  await api("/agent-requests/" + encodeURIComponent(id) + "/" + decision, {method:"POST", body:{}});
  await A.agentRefresh();
  say(decision === "allow" ? "Allowed. The agent can retry." : "Request declined.");
}
A.agentAllow = (id) => decideAgentRequest(id, "allow");
A.agentDecline = (id) => decideAgentRequest(id, "deny");
