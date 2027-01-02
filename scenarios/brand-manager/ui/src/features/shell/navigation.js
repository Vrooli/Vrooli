"use strict";
/* ---------- shell ---------- */
const S = {
    seg: "all",
    st: "",
    q: "",
    sort: "status",
    view: "wall",
    fam: "",
    sel: null,
    show: "",
  },
  A = {},
  V = {};
let R = { p: "library" },
  cur = null;

const say = (t, undo) => {
  const e = $("#toast");
  e.hidden = false;
  e.innerHTML = `<span>${esc(t)}</span>${undo ? '<button data-a="undoAll">Undo</button>' : '<button data-a="hush" aria-label="Dismiss">OK</button>'}`;
  clearTimeout(say.t);
  say.t = setTimeout(() => (e.hidden = true), undo ? 9000 : 4500);
};

let snap = null;
const keep = () => {
  snap = structuredClone({ B, FAM, ACT: { ...ACT, run: [] }, R });
};
A.undoAll = () => {
  if (!snap) return;
  snap.ACT.run = ACT.run;
  ({ B, FAM, ACT, R } = snap);
  snap = null;
  draw(1);
  say("Undone.");
};
A.hush = () => ($("#toast").hidden = true);
function go(p, o = {}) {
  Lit.leave(o.id);
  R = { p, ...o };
  if (o.id) cur = by(o.id);
  closeD();
  if (!$("#toast [data-a=undoAll]")) $("#toast").hidden = true;
  draw();
}
function draw(stay) {
  const m = $("#m"),
    scroller = innerWidth <= 700 ? m : window,
    y = scroller === window ? scrollY : m.scrollTop;
  if (R.id) cur = by(R.id) || cur;
  reg.clear();
  m.innerHTML = "";
  V[R.p](m);
  shell();
  recordRoute();
  paint();
  reveal();
  Lit.arrive(m);
  scheduleBrandAlerts();
  if (stay) scroller.scrollTo(0, y);
  else {
    scroller.scrollTo(0, 0);
    m.focus({ preventScroll: true });
  }
}
/* bring the chosen tab into view when a row scrolls sideways */
const reveal = () =>
  $$(".seg,.tabs,.pills", $("#m")).forEach((r) => {
    const e = $("[aria-pressed=true],[aria-selected=true]", r);
    if (e && r.scrollWidth > r.clientWidth)
      r.scrollLeft =
        e.offsetLeft - r.offsetLeft - (r.clientWidth - e.offsetWidth) / 2;
  });
const need = () => pendingActivity().length;
function shell() {
  services.renderNavigation(R.p, need(), I);
}
A.go = (p) => go(p);
A.open = (id) => go("brand", { id, tab: "overview" });
A.tab = (t) => {
  R.tab = t;
  R.mode = null;
  draw(1);
  const tb = $(".tabs");
  if (tb && tb.getBoundingClientRect().top < 0) tb.scrollIntoView();
};
const Dg = () => $("#d");
function dlg(h, o = {}) {
  const d = Dg();
  d.className = o.wide ? "wide" : "";
  d.innerHTML = `<div class="dl"><div class="dh"><h2 tabindex="-1">${h}</h2><button class="sq" data-a="closeD" aria-label="Close">${I("x")}</button></div>${o.body || ""}</div>`;
  if (!d.open) d.showModal();
  $("h2", d).focus({ preventScroll: true });
  paint(d);
  o.after?.(d);
}
function closeD() {
  Dg().open && Dg().close();
}
A.closeD = closeD;
document.addEventListener("click", (e) => {
  const t = e.target.closest("[data-a]");
  if (e.target == Dg()) return closeD();
  if (!t || t.disabled) return;
  const s = t.dataset.a,
    k = s.indexOf(":"),
    n = k < 0 ? s : s.slice(0, k),
    a = k < 0 ? undefined : s.slice(k + 1);
  if (Object.hasOwn(A, n)) {
    e.preventDefault();
    runAction(() => A[n](a, t), t);
  }
});
document.addEventListener("keydown", (e) => {
  if (!document.documentElement.dataset.ready) return;
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() == "k") {
    e.preventDefault();
    A.search();
  }
});
A.search = () =>
  dlg("Find a brand, an app or a setting", {
    body: `<label class="find">${I("search")}<input id="sq" type="search" aria-label="Find" autocomplete="off"></label><div class="pick" id="sr"></div>`,
    after(d) {
      const f = () => {
        const q = $("#sq").value.toLowerCase();
        const L = [
          ...B.filter((b) =>
            !q
              ? b.st == "live"
              : (b.name + " " + b.id + " " + (b.what || ""))
                  .toLowerCase()
                  .includes(q),
          )
            .slice(0, 12)
            .map(
              (b) =>
                `<button class="row" data-a="open:${b.id}">${bic(b, 40)}<span class="g el">${esc(b.name)}</span><em>${ST[b.st][0]}</em></button>`,
            ),
          ...SETS.filter(
            (s) => q && (s[1] + " " + s[3]).toLowerCase().includes(q),
          ).map(
            (s) =>
              `<button class="row" data-a="set:${s[0]}"><span class="sq" style="background:var(--panel)">${I(s[2])}</span><span class="g el">${s[1]}</span><em>Settings</em></button>`,
          ),
        ];
        $("#sr").innerHTML =
          L.join("") ||
          '<p class="s" style="padding:12px 8px">Nothing by that name.</p>';
        paint(d);
      };
      f();
      $("#sq").oninput = f;
      $("#sq").focus();
    },
  });
const seg = (a, L, v, l) =>
  `<div class="seg" role="group" aria-label="${l}">${L.map(([k, t]) => `<button data-a="${a}:${k}" aria-pressed="${v == k}">${t}</button>`).join("")}</div>`;
const tg = (k, v, l) =>
  `<button class="tg" role="switch" aria-checked="${!!v}" aria-label="${esc(l)}" data-a="tog:${k}"></button>`;
let ACT = { need: [], run: [], done: [] };

async function runAction(action, trigger) {
  const modal = trigger?.closest(".dl");
  modal?.querySelector("[data-action-error]")?.remove();
  try {
    await action();
  } catch (error) {
    console.error(error);
    const message =
      error?.message || "The action could not be completed. Try again.";
    if (modal?.isConnected && Dg().open) {
      const alert = document.createElement("p");
      alert.dataset.actionError = "";
      alert.setAttribute("role", "alert");
      alert.textContent = message;
      trigger.after(alert);
      alert.scrollIntoView({ block: "nearest" });
    } else if (!modal || !Dg().open) say(message);
  } finally {
    scheduleSave();
  }
}
