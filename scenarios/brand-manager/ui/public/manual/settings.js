"use strict";
/* ---------- settings ---------- */
const SV = {
  auto: false,
  find:true, fresh:"none", ignore:false,
  m: { icon: "out", tab: "out", name: "out", link: "out", ver: "out" },
  stop: true,
  when_app: true,
  when_ok: true,
  when_night: true,
  maker: "local",
  wait: "20",
  limit: "10",
  ask: "0",
  letters: true,
  alike: true,
  clean: true,
  round: "6",
  second:false,
  n_week:true,
  n_site:true,
  n_done:false,
  n_hub:false,
  n_rev: true,
  n_drift: true,
  n_found: true,
  conflicts: [],
  k_store: false,
  k_web: false,
  k_us: true,
  k_eu: true,
  k_uk: false,
  theme: "light",
  motion: true,
  fin: "flat",
  shine: 1,
  depth: 1,
  light: null,
  ln: true,
  lnp: { size: true, corner: true, edge: true, centre: true, safe: false },
};
function usePref() {
  document.documentElement.dataset.skin = "manual";
  theme();
}
const SETS = [
  ["library", "Library and storage", "folder", "folder backup export where"],
  ["apps", "Apps", "lib", "refresh new found other people release"],
  ["making", "Making logos", "star", "free local paid cloud model draw round budget limit cost spend letters lookalike split"],
  [
    "checks",
    "Checks",
    "eye",
    "tests test genie fail stop release questions nightly",
  ],
  [
    "types",
    "Kinds of app",
    "phone",
    "iphone android windows mac web extension plugin custom size podcast",
  ],
  [
    "house",
    "House marks and families",
    "shape",
    "letters shapes style starter",
  ],
  ["names", "Name checks", "search", "trademark clash store domain country"],
  [
    "agents",
    "Agents and connections",
    "robot",
    "api image tools test genie cli",
  ],
  ["approve", "Approvals and alerts", "bell", "activity review"],
  [
    "look",
    "Look",
    "sun",
    "dark light theme motion finish enamel glass metal paper measurements",
  ],
];
A.set = (k) => {
  closeD();
  go("settings", { sec: k });
};
async function applyPolicy() {
  await flushWorkspace();
  await refreshCatalog();
  draw(1);
}
A.tog = (k) => {
  if(k==="h_auto"){SV.fresh=SV.fresh==="none"?"draft":"none";draw(1);return}
  SV[k] = !SV[k];
  if(k==="ignore")return A.reloadCatalog();
  draw(1);
  if (k === "stop") return applyPolicy();
};
const opt = (k, L) =>
  `<select data-sv="${k}" aria-label="Choose">${L.map(([v, l]) => `<option value="${v}" ${SV[k] == v ? "selected" : ""}>${l}</option>`).join("")}</select>`;
const line = (h, d, c) =>
    `<div class="set"><div class="g"><h3>${h}</h3>${d ? `<p>${d}</p>` : ""}</div>${c}</div>`,
  sB = (l, a) => `<button class="btn" data-a="${a}">${l}</button>`;
const sizeText = (n) =>
  new Intl.NumberFormat(undefined, {
    style: "unit",
    unit: n >= 1048576 ? "megabyte" : "kilobyte",
    maximumFractionDigits: 1,
  }).format(n / (n >= 1048576 ? 1048576 : 1024));
function storageDetails() {
  const p = $("#storagePath"),
    z = $("#storageBytes");
  if (!p) return;
  api("/intake/storage")
    .then((info) => {
      p.textContent = info.path;
      z.textContent = sizeText(info.bytes);
    })
    .catch((error) => {
      p.textContent = error.message;
      z.textContent = "Unavailable";
    });
}
const SEC = {
  library: () => storageSettings(),
  apps: () =>
    `<p>The app list is read from Vrooli when the library opens.</p>` +
    line("Find new apps automatically","Refresh the catalog when you return to the library.",tg("find",SV.find,"Find new apps automatically")) +
    line("Skip test apps","Hide unbranded test, demo and example projects from the library.",tg("ignore",SV.ignore,"Skip test apps")) +
    line("For a new app without an icon","Only applies to apps discovered after you choose this setting. Review delivery before any files change.",opt("fresh",[["none","Leave unbranded"],["draft","Draft a house mark"],["live","Preview a house mark for delivery"]])) +
    line(
      "Refresh the library",
      pl(D.apps.length, "app") + " in the catalog.",
      sB("Read apps again", "reloadCatalog"),
    ) +
    line(
      "When you approve a version",
      "Select delivery to linked apps by default. You can review each change before it is applied.",
      tg("auto", SV.auto, "Select delivery by default"),
    ) +
    `<h2 style="margin:34px 0 4px">Other people use these</h2><p class="s" style="margin-bottom:8px">Only these can stop a release. Choose the apps you distribute.</p>${WEB.filter(
      (a) => OUT.has(a.s),
    )
      .map((a) => {
        const b = byApp(a.s);
        return `<div class="row" style="padding-inline:0">${b ? bic(b, 40) : ""}<span class="g el">${esc(b?.name || a.n)}</span><button class="btn" data-a="outT:${a.s}">Remove</button></div>`;
      })
      .join(
        "",
      )}<button class="btn" style="margin-top:10px" data-a="outAdd">${I("plus")}Add an app</button>`,
  making: () => {
    queueMicrotask(async () => {
      const target = $("#drawing-balance");
      if(!target) return;
      try {
        const budget=await api("/workspace/drawing");
        target.textContent = drawingBalance(budget);
      } catch(error) {
        target.textContent = "Cannot read the spending record. Paid drawing is unavailable.";
      }
    });
    return line("Where logos are drawn",
      "Image Tools draws on this computer for free. A paid round sends the brief and any reference image to OpenRouter after you agree.",
      opt("maker", [["local","This computer first"],["paid","Paid first"],["only","This computer only"]])) +
      (SV.maker==="local"?line("If this computer is busy, wait",
        "Between batches, offer to finish with OpenRouter after this wait. Drawings already submitted stay local.",
        opt("wait",[["5","5 minutes"],["20","20 minutes"],["0","Keep waiting"]])):"") +
      line("Most to spend in a month",'<span id="drawing-balance">Reading this month’s spending…</span>',
        opt("limit",[["0","Nothing"],["5","$5"],["10","$10"],["25","$25"],["50","$50"]])) +
      line("Ask me to double-check a round over","Every paid round needs your permission. Above this amount, also confirm its cost.",
        opt("ask",[["0","Any amount"],["0.25","$0.25"],["1","$1"]])) +
      line("Logos in a round","You can change this before drawing.",
        opt("round",[["1","1"],["4","4"],["6","6"],["12","12"]])) +
      line("Never draw letters","Ask for symbols without text. Set names in a real typeface on the bench.",
        tg("letters",SV.letters,"Never draw letters")) +
      line("Warn me about lookalikes","Compare each drawing with logos in your library, including any reference marks you add.",
        tg("alike",SV.alike,"Warn me about lookalikes")) +
      line("Split new logos straight away","Separate the symbol from the background for editing.",
        tg("clean",SV.clean,"Split new logos straight away")) +
      line("Start from an idea","Use the brand’s purpose and mood to guide its first round.",sB("Start a brand","startDrawing"));
  },
  checks: () => {
    queueMicrotask(async () => {
      const status = $("#check-history");
      if (!status) return;
      try {
        const report = await api("/checks/latest");
        status.textContent = report.at
          ? report.reasons.join(" · ") + " · " + new Date(report.at).toLocaleString() +
            " · " + pl(Object.keys(report.results).length, "app") + " checked · " +
            pl(report.blockers, "release blocker")
          : "No automatic checks yet.";
      } catch (error) {
        status.textContent = error.message;
      }
    });
    return `<h2 style="margin-bottom:12px">What counts</h2>` +
    QS.map((q) =>
      line(
        Q[q].h,
        "",
        `<select data-m="${q}" aria-label="${Q[q].h}">${[
          ["out", "Apps others use"],
          ["off", "Never"],
        ]
          .map(
            ([v, l]) =>
              `<option value="${v}" ${SV.m[q] == v ? "selected" : ""}>${l}</option>`,
          )
          .join("")}</select>`,
      ),
    ).join("") +
    line(
      "A problem that counts stops a release",
      "Test Genie hears the result either way.",
      tg("stop", SV.stop, "A problem that counts stops a release"),
    ) +
    `<h2 style="margin:34px 0 6px">When to ask</h2><p class="s">While Brand Manager runs, it looks for changes once a minute. Checks never change your files.</p>` +
    line("After an app is changed", "Watch branding files and linked images.", tg("when_app", SV.when_app, "After an app is changed")) +
    line("After a version is approved", "Compare installed versions with the latest approvals.", tg("when_ok", SV.when_ok, "After a version is approved")) +
    line("Every night", "At 3 am on the server, or the next time it runs that day.", tg("when_night", SV.when_night, "Every night")) +
    line("Last automatic check", '<span id="check-history" role="status">Reading…</span>', sB("Check now", "runAll")) +
    `<h2 style="margin:34px 0 6px">Set aside</h2>${
      Object.keys(MUTE).length
        ? Object.entries(MUTE)
            .map(([k, r]) => {
              const [s, q] = k.split("|");
              return line(
                `${esc(real(s))}: ${Q[q].s.toLowerCase()}`,
                esc(r),
                sB("Count it again", "unm:" + k),
              );
            })
            .join("")
        : '<p class="s">Nothing is set aside.</p>'
    }`;
  },
  types: () =>
    `<p>Choose which sizes and formats to include when exporting files.</p>${Object.entries(
      TYPE,
    )
      .filter(([k]) => k != "guide")
      .map(([k, t]) =>
        line(
          t[0],
          pl(t[2].length, "file") + (t[3] ? ". Added by you" : ""),
          `<button class="btn" data-a="tySee:${k}">See them</button><button class="tg" role="switch" aria-checked="${!offT.has(k)}" aria-label="${t[0]}" data-a="tyT:${k}"></button>`,
        ),
      )
      .join(
        "",
      )}<button class="btn go" style="margin-top:16px" data-a="tyNew">${I("plus")}Add a kind</button>`,
  house: () =>
    `<p>A simple mark made from an app’s name, so nothing has to look like everything else while it waits for a real logo.</p><div class="scene" style="min-height:0;background:var(--panel);margin-bottom:12px"><div style="display:flex;gap:14px;flex-wrap:wrap;justify-content:center">${WEB.slice(
      0,
      8,
    )
      .map((a) => icon(mkHouse({ id: a.s, name: a.n }), 60))
      .join("")}</div></div>` +
    line(
      "Style",
      "",
      seg(
        "hsv",
        [
          ["both", "Both"],
          ["letters", "Letters"],
          ["shapes", "Shapes"],
        ],
        HS.v,
        "Style",
      ),
    ) +
    line("Give new apps a house mark","Create a draft when an app has no icon.",tg("h_auto",SV.fresh!=="none","Give new apps a house mark")) +
    (B.some((b) => b.st === "none")
      ? line(
          "Apps waiting for a logo",
          "Choose which apps get a mark.",
          sB("Choose apps", "allHouse"),
        )
      : "") +
    Object.entries(FAM)
      .map(([k, f]) =>
        line(esc(f.n), `Family of ${f.ids.length}`, sB("Open", "fam:" + k)),
      )
      .join("") +
    line(
      "New family",
      "Brands that share a background, shape and glow.",
      sB("Create", "famNew"),
    ),
  names: () =>
    `<h2>Names to watch</h2><p>Record a potential conflict once to flag it whenever the same name comes up.</p>` +
    SV.conflicts
      .map(({ name, note }, i) =>
        line(esc(name), esc(note), sB("Remove", "removeConflict:" + i)),
      )
      .join("") +
    sB("Add a name", "addConflict") +
    `<h2 style="margin:30px 0 10px">Search sources</h2><p>Local checks always compare names with your brands and apps. Optional online checks send the proposed name to the selected service when you ask for a check.</p>` +
    line(
      "US App Store",
      "Search public software listings.",
      tg("k_store", SV.k_store, "US App Store"),
    ) +
    line(
      "Web addresses",
      "Look up nameservers for .com and .app through DNS.",
      tg("k_web", SV.k_web, "Web addresses"),
    ) +
    `<h2 style="margin:30px 0 10px">Trademark sources</h2><p>Include links to the official registers for manual review.</p>` +
    [
      [
        "k_us",
        "United States",
        "Also check the dated findings in the library audit.",
      ],
      ["k_eu", "European Union", ""],
      ["k_uk", "United Kingdom", ""],
    ]
      .map(([k, l, d]) => line(l, d, tg(k, SV[k], l)))
      .join(""),
  agents: () =>
    '<h2 style="margin-bottom:12px">Agents on this computer may</h2>' +
    '<p>These choices apply to agent requests identified by Vrooli. They cannot expand installation access.</p>' +
    [
      ["a_read", "Read guides and get files", "Includes the library and portable backups."],
      ["a_draft", "Start and change drafts", "Changing a locked guide field always needs review."],
      ["a_draw", "Draw logos for free", "Use the local model."],
      ["a_pay", "Spend money drawing", "Requires an explicit paid request within the drawing budget."],
      ["a_ok", "Approve a version", "Keep an immutable copy of the design."],
      ["a_app", "Change what an app shows", "Includes delivery, detaching and applying fixes."],
    ].map(([key, title, detail]) =>
      line(title, detail, agentChoice(key, title))
    ).join("") +
    line("Allow guide access for outside tools",
      "Share only approved guides and flat logos through the existing Vrooli connection. " +
        (SV.mcp ? '<code style="overflow-wrap:anywhere">GET /api/v1/agent-guide/{id}</code>' : ""),
      tg("mcp", SV.mcp, "Allow guide access for outside tools")) +
    '<h2 style="margin:32px 0 12px">Requests for review</h2>' +
    line("Ask me first", "Verified runs can request a specific action for ten minutes. Allow a single change or repeated reads of the same resource until expiry. The agent must retry.", sB("Refresh", "agentRefresh")) +
    '<div id="agentRequests" aria-live="polite">Loading requests…</div>' +
    '<h2 style="margin:32px 0 12px">Works with</h2>' +
    line("Image Tools", "Draws candidates and separates layers.", sB("Drawing settings", "set:making")) +
    line("Test Genie", "Runs the five branding checks.", sB("Check settings", "set:checks")) +
    line("Graphics Studio", "Reads the brand palette.", "") +
    line("React Component Library", "Uses the assigned name, accent and mark.", "") +
    line("Scenario to Desktop and Android", "Package the delivered artwork.", ""),
  approve: () =>
    line("Who can approve","The operator can always approve. Verified agents follow this policy.",opt("a_ok",[["yes","Operator and agents"],["ask","Ask the operator"],["no","Operator only"]]))+
    line("Always look twice","Request a local review of the guide before approval. You read the findings and make the decision.",tg("second",SV.second,"Always look twice"))+
    line("Approved versions","Approval creates a numbered version. Restore a copy from any brand’s version history.",sB("Open library","go:library"))+
    `<h2 style="margin:34px 0 12px">Tell me when</h2>`+
    [["n_rev","A draft needs review"],["n_drift","An app has changed or fallen behind"],["n_site","A place needs its new logo checked"],["n_found","An app has an unmanaged logo"],["n_done","A round of logos is finished"],["n_week","Weekly summary","Updated on the first visit each week, starting Monday."]]
      .map(([k,l,d])=>line(l,d,tg(k,SV[k],l))).join("")+
    line("Send alerts through Chimesail","While the library is open, send counts and round completion notices to your configured Notification Hub channels. Brand names stay here.",tg("n_hub",SV.n_hub,"Send alerts through Chimesail"))+
    `<button class="btn" data-a="go:activity">Open Activity</button>`,
  look: () =>
    line(
      "Light or dark",
      "",
      seg(
        "thm",
        [
          ["auto", "Auto"],
          ["light", "Light"],
          ["dark", "Dark"],
        ],
        SV.theme,
        "Light or dark",
      ),
    ) +
    line(
      "Show logos as",
      "Everywhere they are on display. Files and app icons are always flat.",
      Scene.ok ? opt("fin", Scene.FINS) : "Flat",
    ) +
    line(
      "Measurements",
      "Edges, corners and margins drawn over a logo.",
      tg("ln", SV.ln, "Measurements"),
    ) +
    line(
      "Movement",
      "Light, tilt and coming apart. Off also when your device asks for less.",
      tg("motion", SV.motion, "Movement"),
    ) +
    line(
      "How the library opens",
      "",
      seg(
        "viewS",
        [
          ["wall", "Covers"],
          ["board", "By status"],
        ],
        S.view,
        "How the library opens",
      ),
    ),
};
