"use strict";

// A catalog scan is evidence about installed files. Keep it separate from
// editable documents and their save baselines until someone accepts a repair.
function releaseGap(app) {
  if (
    !app?.verifiedLock ||
    app.unavailable ||
    !app.brand ||
    !Number.isSafeInteger(app.version) ||
    app.version < 1
  )
    return;
  const brand = by(app.brand);
  if (!brand || !managed.has(brand.id) || brand.ver < app.version) return;
  const owners = B.filter((b) => managed.has(b.id) && b.apps.includes(app.s));
  const pin = (b) =>
    b.applied?.[app.s] ?? (b.apps.length === 1 ? b.inApp : null);
  if (owners.length === 1 && owners[0] === brand && pin(brand) === app.version)
    return;
  const current = owners
    .map((b) => b.name + (pin(b) ? " version " + pin(b) : ""))
    .join(", ");
  return {
    app,
    brand,
    text:
      app.n +
      (app.n.toLowerCase() === app.s ? "" : " (" + app.s + ")") +
      " has " +
      brand.name +
      " version " +
      app.version +
      ". " +
      (current
        ? "The library lists " + current + "."
        : "The library has no saved link for this app."),
  };
}

function releaseGapsFor(b) {
  return Object.values(APP)
    .filter((a) => a.brand === b.id || b.apps.includes(a.s))
    .map(releaseGap)
    .filter(Boolean);
}

function releaseNotice(gap) {
  return (
    '<div class="note w"><span class="g">' +
    esc(gap.text) +
    '</span><button class="btn" data-a="reviewLink:' +
    esc(gap.app.s) +
    '">Review link</button></div>'
  );
}

A.reviewLink = (scenario) => {
  const gap = releaseGap(APP[scenario]);
  if (!gap) return say("The app link changed. Refresh the checks.");
  dlg("Update the library link?", {
    body:
      "<p>" +
      esc(gap.text) +
      "</p><p>Keep the installed files and all draft edits. Only the library link will change.</p>" +
      '<button class="btn go" data-a="repairLink:' +
      esc(scenario) +
      '" data-brand="' +
      esc(gap.brand.id) +
      '" data-version="' +
      gap.app.version +
      '">Update library link</button>',
  });
};

A.repairLink = async (scenario, button) => {
  if (button.disabled) return;
  const { brand, version } = button.dataset;
  const b = by(brand);
  if (!b) return say("The brand is no longer in the library.");
  button.disabled = true;
  button.textContent = "Checking installed files…";
  try {
    const [app, approval] = await Promise.all([
      api("/catalog/" + encodeURIComponent(scenario)),
      loadVersion(b, version),
    ]);
    if (!releaseDialogOpen(button)) return;
    const gap = releaseGap(app);
    if (
      !gap ||
      gap.brand !== b ||
      app.s !== scenario ||
      app.version !== Number(version) ||
      approval?.id !== brand ||
      approval.ver !== app.version
    )
      throw Error(
        "The installed version or library link changed. Refresh the checks before updating the link.",
      );
    button.textContent = "Saving the link…";
    linkApp(b, scenario, app.version);
    await flushWorkspace();
    if (releaseDialogOpen(button)) go("brand", { id: b.id, tab: "places" });
    say("Library link updated. The installed files are unchanged.");
  } catch (error) {
    if (!releaseDialogOpen(button)) throw error;
    dlg("Could not update the link", {
      body:
        '<p role="alert">' +
        esc(error.message) +
        "</p><p>The installed files are unchanged.</p>",
    });
  } finally {
    button.disabled = false;
    button.textContent = "Update library link";
  }
};
