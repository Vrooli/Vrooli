"use strict";
// A review belongs to the exact dialog that displayed it. Closing or
// replacing the dialog drops its proposals and stops any remaining batch.
const fixReviews = new WeakMap();
const currentReview = (element) => element.isConnected && Dg().open;
async function previewFix(apps, rules) {
  const changes = [],
    skipped = [],
    deliveries = [];
  dlg("Preparing fixes", {
    body: '<p role="status" id="fix-progress">Checking files…</p>',
  });
  const progress = $("#fix-progress");
  for (const a of apps) {
    if (!currentReview(progress)) return;
    progress.textContent = "Checking " + a.n + "…";
    if (!rules.length || rules.some((q) => !isBad(ans(a, q)))) {
      skipped.push(a.n + " · The checks changed. Review the current results.");
      continue;
    }
    const needsLogo = rules.some(
      (q) => ["ver", "icon"].includes(q) || !ans(a, q).fixable,
    );
    if (needsLogo) {
      const b = byApp(a.s);
      if ((!b.m && !b.house) || b.st === "none") {
        const draft = {
          ...b,
          st: "draft",
          m: null,
          house: { ...mkHouse(b), v: HS.v },
        };
        draft.cols = houseCols(draft);
        deliveries.push({ b: draft, scenario: a.s });
      } else deliveries.push({ b, scenario: a.s });
      continue;
    }
    try {
      const response = await catalogFix(a.s, rules, false);
      if (response.candidates?.length) {
        if (response.app?.s !== a.s || !response.revision)
          throw Error("Incomplete preview. Refresh the checks and try again.");
        changes.push({
          a,
          rules,
          candidates: response.candidates,
          revision: response.revision,
        });
      } else
        skipped.push(
          a.n +
            " · " +
            (response.messages || ["No automatic changes available."]).join(
              " ",
            ),
        );
    } catch (e) {
      skipped.push(a.n + " · " + e.message);
    }
  }
  if (!currentReview(progress)) return;
  if (!changes.length && deliveries.length && !skipped.length)
    return deliverBrands(deliveries);
  dlg("Review fixes", {
    wide: 1,
    after(dialog) {
      const review = { changes, deliveries };
      for (const button of dialog.querySelectorAll(
        "[data-a=acceptFix], [data-a=previewDeliveries]",
      ))
        fixReviews.set(button, review);
    },
    body: `${changes.map(({ a, candidates }) => `<h3>${esc(a.n)}</h3>${candidates.map((c) => `<details><summary>${esc(c.path)} · ${esc(c.rule)}</summary><h4>Before</h4><pre>${esc(c.before || "Missing")}</pre><h4>After</h4><pre>${esc(c.after || "")}</pre></details>`).join("")}`).join("")}
 ${skipped.map((t) => `<p class="s">${esc(t)}</p>`).join("")}${deliveries.length ? `<button class="btn" data-a="previewDeliveries">Review full branding for ${pl(deliveries.length, "app")}</button>` : ""}
 ${changes.length ? `<button class="btn go" data-a="acceptFix">Apply to ${pl(changes.length, "app")}</button>` : ""}`,
  });
}
const catalogFix = (s, rules, apply, revision) =>
  api("/catalog/" + encodeURIComponent(s) + "/fix", {
    method: "POST",
    body: { rules, apply, revision },
  });

async function applyFix({ a, rules, revision, candidates }) {
  const result = await catalogFix(a.s, rules, true, revision);
  if (
    result?.app?.s !== a.s ||
    result.candidates?.length !== candidates.length ||
    !result.candidates.every(
      (item, i) =>
        item.applied &&
        item.path === candidates[i].path &&
        item.after === candidates[i].after,
    )
  )
    throw Error(
      "Could not confirm the changes. Check the files before retrying.",
    );
  for (const rule of rules) {
    const answer = ans(result.app, rule);
    if (answer.k !== "") throw Error("Files updated. " + answer.t);
  }
}

A.acceptFix = async (_, button) => {
  const review = fixReviews.get(button);
  if (!review || review.busy || !currentReview(button)) return;
  review.busy = button.disabled = true;
  const { changes, deliveries } = review;
  const errors = [];
  let completed = 0;
  for (const change of changes) {
    if (!currentReview(button)) break;
    button.textContent =
      "Applying " + (completed + 1) + " of " + changes.length + "…";
    try {
      await applyFix(change);
    } catch (e) {
      errors.push(change.a.n + " · " + e.message);
    }
    completed++;
  }
  button.textContent = "Refreshing checks…";
  try {
    await refreshCatalog();
  } catch (error) {
    errors.push("Checks may be out of date. " + error.message);
  }
  redrawChecks();
  if (!currentReview(button)) {
    const remaining = changes.length - completed;
    return say(
      [
        "Processed " + pl(completed, "app") + ".",
        remaining && pl(remaining, "app") + " skipped.",
        errors[0],
      ]
        .filter(Boolean)
        .join(" "),
    );
  }
  if (errors.length)
    return dlg("Some fixes need attention", {
      body: `<pre role="alert">${esc(errors.join("\n"))}</pre>`,
    });
  if (deliveries.length) return deliverBrands(deliveries);
  closeD();
  say("Applied changes and refreshed the checks.");
};
A.previewDeliveries = (_, button) => {
  const review = fixReviews.get(button);
  if (review && !review.busy) return deliverBrands(review.deliveries);
};
A.fixQ = (q) => previewFix(repairableApps(q), [q]);
A.fix1 = (q) => previewFix([APP[R.s]], [q]);
A.fixAll = () => previewFix([APP[R.s]], issues(APP[R.s]));
