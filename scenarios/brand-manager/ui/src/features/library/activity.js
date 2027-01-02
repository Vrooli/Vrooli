"use strict";
function pendingActivity(){
 return B.flatMap(b=>{
  const items=[];
  if(b.st==="review"&&SV.n_rev)items.push({id:b.id,k:"rev",t:b.name+" is ready for review",d:b.reviewNote||"Check the draft before approval."});
  if(SV.n_drift){
   const app=appsOf(b).find(a=>isBad(ans(a,"ver")));
   if(app)items.push({id:b.id,k:"drift",t:b.name+" needs a file check",d:ans(app,"ver").t});
   else if(behind(b))items.push({id:b.id,k:"upd",t:b.name+" can be updated",d:"Version "+b.ver+" is approved."});
  }
  if(SV.n_site){
   const places=b.places?.filter(p=>p.k==="w");
   if(places?.length)items.push({id:b.id,k:"place",t:b.name+" has places to check",d:places.map(x=>x.n).join(", ")});
  }
  if(b.st==="found"&&SV.n_found)items.push({id:b.id,k:"own",t:b.name,d:"Found an existing logo in the app."});
  return items;
 })
}
function weeklyActivity(need){
 const changes=B.filter(b=>new Date(b.modified)>=alertWeek()).length;
 return (SV.n_week?`<div class="note"><span class="g"><strong>This week</strong> · ${pl(changes,"brand")} changed · ${need.length} waiting for you.</span></div>`:"")+
 `<div id="alert-status" role="status">${alertStatus()}</div>`;
}
V.activity = (m) => {
  const need = pendingActivity(),
    done = ACT.done.filter(([, , id,kind]) => by(id)&&(kind!=="round"||SV.n_done));
  m.innerHTML = `<div class="head hbig"><div><h1>Activity</h1><p class="s">What needs you, what is running, and what happened.</p></div></div>${weeklyActivity(need)}<div class="two"><div><h2 style="margin-bottom:10px">Needs you</h2><div class="tl2">${need.map((n) => `<div>${bic(by(n.id), 52)}<span class="g" style="flex:1"><strong>${esc(n.t)}</strong><br><span class="s">${esc(n.d)}</span></span><button class="btn" data-a="need:${n.k}|${n.id}">${{ rev: "Look", upd: "Update", own: "Take it in",drift:"Review",place:"Check" }[n.k]}</button></div>`).join("") || '<p class="s">Nothing is waiting for you.</p>'}</div><h2 style="margin:36px 0 10px">Happened</h2><div class="tl2">${done.map(([t, w, id]) => `<button data-a="open:${id}">${bic(by(id), 42)}<span style="flex:1">${esc(t)}<br><span class="s sm">${esc(w)}</span></span>${I("next")}</button>`).join("") || '<p class="s">No changes recorded yet.</p>'}</div></div><div class="side"><div class="box"><h3>Running now</h3>${
    ACT.run
      .filter((r) => by(r.id))
      .map(
        (r) =>
          `<div style="display:grid;gap:9px"><div style="display:flex;gap:12px;align-items:center">${bic(by(r.id), 42)}<span>${esc(r.t)}</span></div>${r.w ? `<div class="prog"><i style="--w:${r.w}%"></i></div>` : ""}<p class="s sm" role="status">${esc(r.c)}${r.w ? " · " + r.w + "%" : ""}</p>${r.canStop ? `<button class="btn" data-a="stopRound:${esc(r.id)}">Stop after this batch</button>` : ""}</div>`,
      )
      .join("") || '<p class="s">Nothing is being drawn.</p>'
  }</div><div class="box"><h3>Logo ideas</h3><p class="s">${pl(
    B.reduce((n, b) => n + b.att.length, 0),
    "idea",
  )} in the library.</p><button class="btn" data-a="set:making">Drawing settings</button></div></div></div>`;
};
A.need = (a) => {
  const [k, id] = a.split("|");
  go("brand", { id, tab: ["upd","place","drift"].includes(k) ? "places" : "overview" });
};
const doneNeed = (id, t) => {
  ACT.need = ACT.need.filter((n) => n.id !== id);
  if (t) ACT.done.unshift([t, new Date().toLocaleString(), id]);
};
