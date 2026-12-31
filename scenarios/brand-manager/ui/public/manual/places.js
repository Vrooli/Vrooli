"use strict";
/* ---------- places ---------- */

function plCard(l, s, pic, bg) {
  return `<div class="plc"><div class="pic" style="--b:${bg}">${pic}</div><div class="x"><strong>${l}</strong><span class="li sm" style="padding:0">${ck(s.k)}<span>${esc(s.t)}</span></span></div></div>`;
}
function places(b, p) {
  const ext = b.places || [];
  p.innerHTML =
    (b.apps.length
      ? b.apps
          .map((s) =>
            APP[s]
              ? appPlaces(b, APP[s])
              : `<p class="s">${esc(s)} is missing from the app catalog.</p>`,
          )
          .join("")
      : `<div class="empty"><h2>Not in any app</h2><p class="s">Put it in one and Brand Manager writes the right files for browsers, phones and desktops, then keeps checking them.</p><button class="btn go" data-a="useIn">Use in an app</button></div>`) +
    `<div class="sec"><div><h2>Somewhere else</h2><p>Track websites, signs and shop pages you check yourself.</p></div><button class="btn" data-a="extNew">${I("plus")}Add a place</button></div>${ext.length ? `<div class="tl2">${ext.map((x, i) => `<div>${ck(x.k)}<span style="flex:1"><strong>${esc(x.n)}</strong><br><span class="s">${esc(x.d)}</span></span>${x.k == "w" ? `<button class="btn" data-a="files">Get files</button>` : ""}<button class="btn" data-a="extOk:${i}">${x.k ? "It is right now" : "Check again"}</button></div>`).join("")}</div>` : '<p class="s">None added.</p>'}`;
}
function appPlaces(b, a) {
  const s = a.s,
    hn = a.hm || a.n,
    na = a.k == "na",
    t = (n) =>
      `<div class="tabx" style="--p:${n ? "#35363a" : "#fff"};--c:${n ? "#e8eaed" : "#202124"}">${icon(appIcon(a, true), 16)}<span class="el">${esc(a.ti && !a.ti.startsWith("__") ? a.ti : b.name)}</span></div>`,
    q = (k) => ans(a, k);
  return `
<div class="sec"><div><h2>${esc(cap(s.replaceAll("-", " ")))}</h2><p>${a.t
    .map((x) => TYPE[x]?.[0])
    .filter(Boolean)
    .join(
      ", ",
    )}${a.version ? `. Has version ${a.version}${behind(b) ? `, the brand is at ${b.ver}` : ""}` : ""}</p></div>${na ? "" : `<button class="btn" data-a="res:${s}">See its checks</button>`}</div>
 ${na ? '<p class="s">No screens to show a logo on.</p>' : `<div class="pl six">${plCard("Phone home screen", q("icon"), `<span class="home">${icon(appIcon(a), 60)}</span>`, "linear-gradient(160deg,#f3c9ad,#c9cfe9)")}${plCard("Name under the icon", q("name"), `<strong style="font-size:18px;padding:0 10px;text-align:center;overflow-wrap:break-word;max-width:100%">${esc(hn)}</strong>`, "linear-gradient(160deg,#f3c9ad,#c9cfe9)")}${plCard("Light browser tab", q("tab"), t(0), "#dee1e6")}${plCard("Dark browser tab", q("tab"), t(1), "#202124")}${plCard("Shared link", q("link"), a.og ? `<div style="background:${kol(b)};width:84%;height:80%;border-radius:10px;display:grid;place-items:center">${bic(b, 44, symb(b))}</div>` : `<div style="background:#fff;border-radius:10px;padding:12px 16px;width:84%;color:#5c6064;font-size:14px">${ghost(4)}<span class="el" style="display:block;margin-top:6px;font-weight:400">${esc(s)}</span></div>`, "#e8e9ee")}${a.t.includes("desktop") ? plCard("Desktop and taskbar", q("icon"), `<div style="display:flex;gap:14px;align-items:center">${icon(appIcon(a), 60)}${icon(appIcon(a), 24)}</div>`, "linear-gradient(150deg,#7f9ad0,#d8a5b0)") : ""}</div>`}`;
}
A.extNew = () =>
  dlg("Add a place", {
    body: `<label class="field"><span>What is it?</span><input id="en" placeholder="Shop front sign, or a web address" autocomplete="off"></label><p class="s">Keep a reminder here and confirm when the approved logo is in place.</p><button class="btn go" data-a="extGo">Add it</button>`,
  });
A.extGo = () => {
  const n = $("#en").value.trim();
  if (!n) return $("#en").focus();
  (cur.places ??= []).push({ n, d: "Not checked yet", k: "q" });
  closeD();
  draw(1);
};
A.extOk = (i) => {
  const x = cur.places[i];
  x.k = "";
  x.d = "Checked " + brandDate();
  x.ver = cur.ver;
  draw(1);
};

