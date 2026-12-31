"use strict";
A.takeOut = () =>
  dlg("Detach " + esc(cur.name) + "?", {
    body: `<p>The brand keeps all its versions. The app keeps the finished files.</p>${cur.apps.map((s) => `<button class="btn" data-a="takeGo:${esc(s)}">Detach from ${esc(real(s))}</button>`).join("")}`,
  });
async function deliver(body) {
  const result = await api("/delivery", { method: "POST", body });
  if (
    result?.scenario !== body.scenario ||
    result.brand !== body.brand ||
    result.version !== (body.version ?? 0) ||
    !Array.isArray(result.files) ||
    !result.files.length
  )
    throw Error(
      "The delivery receipt did not match the request. Check the app before trying again.",
    );
  return result;
}

function releaseDialogOpen(button) {
  return button.isConnected && Dg().open;
}

// Keep an earlier failure visible even when rescanning the app also fails.
async function refreshAfterRelease() {
  try {
    await refreshCatalog();
    return "";
  } catch (error) {
    return " Checks may be out of date. " + error.message;
  }
}
function unlinkApp(b, scenario) {
  b.apps = b.apps.filter((s) => s !== scenario);
  if (b.applied) delete b.applied[scenario];
  if (b.apps.length)
    b.inApp = Math.min(
      ...b.apps.map((s) => b.applied?.[s] ?? APP[s]?.version ?? b.inApp ?? 0),
    );
  if (!b.apps.length) {
    b.inApp = null;
    if (b.st === "live") b.st = "approved";
  }
}
A.takeGo = async (scenario, button) => {
  const b = cur;
  if (button.disabled || !b.apps.includes(scenario)) return;
  const label = button.textContent;
  button.disabled = true;
  button.textContent = "Detaching…";
  try {
    // A local draft can refer to an app that has never been delivered.
    if (APP[scenario]?.unavailable) throw Error(APP[scenario].unavailable);
    const linked = APP[scenario]?.brand;
    if (linked) await deliver({ scenario, brand: b.id, detach: true });
    unlinkApp(b, scenario);
    try {
      await flushWorkspace();
    } catch (error) {
      if (!linked) throw error;
      throw Error(
        "Detached from " +
          real(scenario) +
          ". Workspace changes are unsaved. " +
          error.message +
          (await refreshAfterRelease()),
        { cause: error },
      );
    }
    const warning = await refreshAfterRelease();
    if (!warning && APP[scenario] && !APP[scenario].unavailable) {
      const app = discovered(APP[scenario]);
      B.push(app);
      saved.set(app.id, serialize(app));
    }
    if (releaseDialogOpen(button)) go("brand", { id: b.id, tab: "places" });
    say("Detached from " + real(scenario) + "." + warning);
  } finally {
    button.disabled = false;
    button.textContent = label;
  }
};
A.useIn = () => {
  const b = cur;
  if (!b.m && !b.house) return say("Choose or bring a logo first.");
  dlg("Use " + esc(b.name) + " in an app", {
    body: `<label class="find">${I("search")}<input id="uq" type="search" placeholder="Search apps" aria-label="Search apps"></label><div class="pick" id="up"></div>`,
    after(d) {
      const f = () => {
        const q = $("#uq").value.toLowerCase();
        $("#up").innerHTML =
          WEB.filter((a) => (a.n + " " + a.s).toLowerCase().includes(q))
            .sort((a, b) => a.n.localeCompare(b.n))
            .map(
              (a) =>
                `<button class="row" data-a="usel:${esc(a.s)}">${icon(appIcon(a), 42)}<span class="g el">${esc(a.n)}</span><em>${esc(a.s)}</em></button>`,
            )
            .join("") || '<p class="s">No app by that name.</p>';
        paint(d);
      };
      f();
      $("#uq").oninput = f;
    },
  });
};
A.usel = (scenario) => deliverBrands([{ b: cur, scenario }]);
A.updApp = () =>
  deliverBrands(
    cur.apps
      // A partial batch can leave some targets already current. Retry only
      // the remaining apps. A deliberate single-app delivery stays available.
      .filter((s) => {
        const app = APP[s];
        return (
          app &&
          app.k !== "na" &&
          !(app.verifiedLock && app.brand === cur.id && app.version === cur.ver)
        );
      })
      .map((scenario) => ({ b: cur, scenario })),
  );

function deliveryPreview({ scenario, b, files, version, review, images }) {
  const a = APP[scenario],
    before = appIcon(a),
    after = b.m || b.house;
  const tab = (model, name) =>
    `<div class="tabx">${icon(model, 16)}<span class="el">${esc(name)}</span></div>`;
  const phone = (model, name) =>
    `<span class="home">${icon(model, 64)}${esc(name.slice(0, 15))}</span>`;
  const pairs = [
    ["On a phone", phone(before, a.hm || a.n), phone(after, b.name)],
    [
      "In a browser tab",
      tab(appIcon(a, true), a.ti || a.n),
      tab(after, b.name),
    ],
  ];
  if (a.t.includes("desktop"))
    pairs.push(["On the desktop", icon(before, 64), icon(after, 64)]);
  return `<section>${reviewBox(review)}<h3>${esc(b.name)} · Version ${version} → ${esc(scenario)}</h3><div style="display:grid;gap:14px;grid-template-columns:repeat(auto-fit,minmax(min(100%,260px),1fr))">${pairs
    .map(
      ([label, now, next]) =>
        `<div><h3 style="margin:8px 0">${label}</h3><div class="pair">${[
          ["Now", now],
          ["After", next],
        ]
          .map(
            ([caption, content]) =>
              `<figure><figcaption>${caption}</figcaption><div class="pic" style="min-height:128px;--b:var(--panel2)">${content}</div></figure>`,
          )
          .join("")}</div></div>`,
    )
    .join("")}</div><div class="pair">${[
    ["Light", "#faf9f5", images.approvedIcon],
    ["Dark", "#202024", images.approvedDark || images.approvedIcon],
  ]
    .map(
      ([label, background, src]) =>
        `<figure><figcaption>${label}</figcaption><div class="pic" style="min-height:96px;background:${background}"><img width="64" height="64" alt="${label} app icon" src="${esc(src)}"></div></figure>`,
    )
    .join(
      "",
    )}</div><details><summary style="padding:14px 0;cursor:pointer">What gets written to the app · ${files.length} files</summary><pre>${esc(files.join("\n"))}</pre></details></section>`;
}
let deliveryPlan = [];
async function deliverBrands(targets, reviewed) {
  deliveryPlan = [];
  if (!targets.length) return say("Choose an app with screens.");
  const plan = [],
    skipped = [],
    reviews = new Map(),
    art = new Map();
  if (reviewed) {
    reviews.set(reviewed.brand, reviewed.report);
    art.set(reviewed.brand, reviewed.images);
  }
  dlg("Preparing preview", {
    body: '<p id="preparing" role="status">Checking the destination files…</p>',
  });
  const progress = $("#preparing");
  for (const { b, scenario } of targets) {
    try {
      if (!progress.isConnected || !Dg().open) return;
      progress.textContent =
        plan.length +
        skipped.length +
        1 +
        " of " +
        targets.length +
        " · " +
        scenario;
      if (APP[scenario]?.unavailable) throw Error(APP[scenario].unavailable);
      const approve =
        !b.ver || !b.approvedIcon || ["draft", "review"].includes(b.st);
      const version = b.ver + Number(approve);
      const gap = releaseGap(APP[scenario]);
      if (!approve && gap?.brand === b && gap.app.version === version)
        throw Error(
          "This version is already installed. Review the library link in Places.",
        );
      if (!art.has(b))
        art.set(
          b,
          !approve && b.approvedIcon
            ? { approvedIcon: b.approvedIcon, approvedDark: b.approvedDark }
            : await approvedArtwork(b),
        );
      if (!releaseDialogOpen(progress)) return;
      const images = art.get(b);
      const request = {
        scenario,
        version,
        brand: b.id,
        icon: images.approvedIcon,
        dark: images.approvedDark,
        name: b.name,
        description: b.line,
      };
      const { files } = await deliver({ ...request, preview: true });
      if (!releaseDialogOpen(progress)) return;
      if (approve && SV.second && !reviews.has(b)) {
        progress.textContent = "Reviewing " + b.name + "…";
        reviews.set(b, await secondReview(b, images));
      }
      plan.push({
        b,
        scenario,
        version,
        images,
        approve,
        request,
        files,
        review: reviews.get(b),
      });
    } catch (error) {
      skipped.push(scenario + " · " + error.message);
    }
  }
  if (!progress.isConnected || !Dg().open) return;
  const blocked = skipped.length
    ? `<p>These apps will be skipped.</p><pre>${esc(skipped.join("\n"))}</pre>`
    : "";
  if (!plan.length) return dlg("Could not prepare delivery", { body: blocked });
  deliveryPlan = plan;
  dlg(
    "Use in " +
      (plan.length === 1
        ? esc(real(plan[0].scenario))
        : pl(plan.length, "app")) +
      "?",
    {
      wide: 1,
      body:
        blocked +
        plan.map(deliveryPreview).join("") +
        `<div class="acts"><button class="btn go" data-a="useGo">${plan.some((p) => p.approve) ? "Approve and use it" : "Use it"}</button><button class="btn" data-a="closeD">Cancel</button></div>`,
    },
  );
}
async function prepareRelease({ b, scenario, approve, version, images }) {
  const previewSource = by(b.id);
  if (previewSource !== b) {
    if (previewSource) B = B.map((x) => (x === previewSource ? b : x));
    else B.push(b);
  }
  const previous = B.filter((x) => x !== b && x.m && x.apps.includes(scenario));
  for (const prior of previous) {
    await keepSource(prior);
    if (prior.st === "found") prior.st = "draft";
  }
  if (previous.length) await flushWorkspace();
  if (approve && b.ver !== version)
    await approveBrand(b, "Approved for " + scenario, images);
}

function linkApp(b, scenario, version) {
  // Keep every edited document. Only an untouched catalog projection
  // disappears when a managed brand claims its app.
  for (const other of B) {
    if (other === b || !other.apps.includes(scenario)) continue;
    if (!managed.has(other.id) && saved.get(other.id) === serialize(other))
      B = B.filter((x) => x !== other);
    else unlinkApp(other, scenario);
  }
  if (!b.apps.includes(scenario)) b.apps.push(scenario);
  (b.applied ??= {})[scenario] = version;
  b.inApp = Math.min(...b.apps.map((s) => b.applied[s] ?? b.inApp ?? 0));
  if (b.st === "approved") b.st = "live";
}

A.useGo = async (_, button) => {
  if (button.disabled || !deliveryPlan.length) return;
  button.disabled = true;
  const plan = deliveryPlan;
  deliveryPlan = [];
  const updated = [];
  const cancel = $('[data-a="closeD"].btn', Dg());
  if (cancel)
    cancel.textContent = plan.length > 1 ? "Stop remaining apps" : "Close";
  let failure = "",
    attempted = false;
  for (const item of plan) {
    const { scenario, request } = item;
    if (!releaseDialogOpen(button)) {
      failure = "Stopped before " + scenario + ".";
      break;
    }
    button.textContent = "Applying to " + scenario + "…";
    let stage = "Preparing " + scenario;
    try {
      await prepareRelease(item);
      if (!releaseDialogOpen(button)) {
        failure = "Stopped before writing to " + scenario + ".";
        break;
      }
      attempted = true;
      stage = "Check " + scenario + " before retrying";
      await deliver(request);
      updated.push(scenario);
      stage = "Workspace changes for " + scenario + " may be unsaved";
      linkApp(item.b, scenario, item.version);
      doneNeed(
        item.b.id,
        item.b.name + " version " + item.version + " applied to " + scenario,
      );
      await flushWorkspace();
    } catch (error) {
      failure = stage + ". " + error.message;
      break;
    }
  }
  const warning = attempted ? await refreshAfterRelease() : "";
  const active = releaseDialogOpen(button);
  if (failure || warning) {
    const summary =
      updated.length +
      " of " +
      plan.length +
      (plan.length === 1 ? " app updated" : " apps updated") +
      (updated.length ? " (" + updated.join(", ") + ")" : "") +
      ". ";
    const message = summary + failure + warning;
    if (!active) return say(message);
    draw(1);
    return dlg("Delivery needs attention", {
      body: '<p role="alert">' + esc(message) + "</p>",
    });
  }
  if (active) {
    closeD();
    if (R.p === "brand") go("brand", { id: plan[0].b.id, tab: "places" });
    else draw(1);
  }
  say("Updated " + pl(updated.length, "app") + ". Checks refreshed.");
};
