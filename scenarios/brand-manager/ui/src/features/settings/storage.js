"use strict";

// Nightly retention is opt-in. Changing defaults in a fresh UI must never
// expire a pre-existing archive or a draft before the operator enables it.
Object.assign(SV, { backup: false, copies: "30", bin: "0" });

function storageSettings() {
  return (
    `<p>Brand Manager keeps ideas, drafts, versions and guides together. Apps get only the finished files.</p>
 <div id="storageNotice" role="status"></div><div id="pendingChange" role="status"></div>` +
    line(
      "Where it is",
      '<code id="storagePath" role="status" style="overflow-wrap:anywhere">Reading folder…</code>',
      sB("Move it", "moveLibrary"),
    ) +
    line(
      "Library files",
      '<span id="storageBytes">Measuring…</span> · Excludes the search index.',
      sB("See what is big", "bigLib"),
    ) +
    line(
      "Back up every night",
      'At 02:10 local server time, or at the next check after that while Brand Manager runs. <span id="lastCopy"></span>',
      tg("backup", SV.backup, "Back up every night"),
    ) +
    line(
      "Keep nightly backups for",
      "Only older nightly copies expire after a successful backup.",
      opt("copies", [
        ["7", "7 days"],
        ["30", "30 days"],
        ["365", "A year"],
      ]),
    ) +
    line(
      "Empty the bin after",
      "Applies to archived drafts after a successful nightly backup. Approved versions always stay.",
      opt("bin", [
        ["30", "30 days"],
        ["90", "90 days"],
        ["0", "Never"],
      ]),
    ) +
    line(
      "Back up now",
      '<span id="backupPath" style="overflow-wrap:anywhere">Reading backup location…</span>',
      sB("Save backup", "backupNow"),
    ) +
    line(
      "Take the library with you",
      "Download a ZIP with brands, settings, assets, studies and a consistent copy of the index.",
      sB("Save a copy", "cpLib"),
    ) +
    line(
      "Bring in a library",
      "Use a ZIP you trust from Brand Manager. The current library stays on disk.",
      sB("Choose ZIP", "chooseBackup"),
    ) +
    '<h2 style="margin-top:28px">Saved backups</h2><div id="backupList" aria-live="polite"></div>'
  );
}

const sizeText = (n) =>
  new Intl.NumberFormat(undefined, {
    style: "unit",
    unit: n >= 1048576 ? "megabyte" : "kilobyte",
    maximumFractionDigits: 1,
  }).format(n / (n >= 1048576 ? 1048576 : 1024));

A.storageDetails = () => {
  const bytes = $("#storageBytes");
  if (!bytes) return;
  bytes.textContent = "Measuring…";
  return readSetting(
    "#storagePath",
    "/intake/storage",
    "Reading folder…",
    (panel, info) => {
      if (!info.path || !Number.isFinite(info.bytes))
        throw Error("The storage details are incomplete.");
      panel.textContent = info.path;
      bytes.textContent = sizeText(info.bytes);
    },
    (panel, error) => {
      bytes.textContent = "Unavailable";
      retrySetting("Could not read storage details.", "storageDetails")(
        panel,
        error,
      );
    },
  );
};

A.cpLib = async () => {
  await flushWorkspace();
  const link = document.createElement("a");
  link.href =
    (services.brandApiBase ?? ".").replace(/\/$/, "") +
    "/api/v1/intake/library.zip";
  link.download = "brand-library.zip";
  link.click();
};

A.bigLib = () => {
  dlg("What takes space", {
    body: '<div id="storageFolders" role="status"></div>',
  });
  return readSetting(
    "#storageFolders",
    "/intake/storage",
    "Measuring folders…",
    (panel, info) => {
      panel.innerHTML =
        Object.entries(info.folders)
          .sort((a, b) => b[1] - a[1])
          .map(([n, size]) => line(esc(n), "", sizeText(size)))
          .join("") || '<p class="s">The library is empty.</p>';
    },
    retrySetting("Could not measure folders.", "bigLib"),
  );
};

function validBackups(info) {
  return (
    typeof info?.path === "string" &&
    (!info.pending ||
      (!!info.pending.id &&
        ["move", "restore"].includes(info.pending.kind) &&
        !!info.pending.destination)) &&
    Array.isArray(info.copies) &&
    info.copies.every(
      (copy) =>
        typeof copy?.name === "string" &&
        Number.isFinite(copy.bytes) &&
        Number.isFinite(Date.parse(copy.date)),
    )
  );
}

function showBackups(list, info) {
  if (!validBackups(info)) throw Error("The backup list is incomplete.");
  const date = (s) => new Date(s).toLocaleString();
  $("#backupPath").textContent = info.path;
  $("#lastCopy").textContent = info.copies.length
    ? "Last backup " + date(info.copies[0].date) + "."
    : "No backup yet.";
  const p = info.pending;
  $("#pendingChange").dataset.blocked = p || info.pendingError ? "true" : "";
  $("#pendingChange").innerHTML =
    (info.error ? `<p class="s">${esc(info.error)}</p>` : "") +
    (info.pendingError ? `<p class="s">${esc(info.pendingError)}</p>` : "") +
    (p
      ? line(
          p.error
            ? "Could not change the library"
            : p.kind === "move"
              ? "Move scheduled"
              : "Restore scheduled",
          p.error
            ? esc(p.error)
            : `Restart Brand Manager to finish. The current folder stays intact. New location <code style="overflow-wrap:anywhere">${esc(p.destination)}</code>`,
          sB("Cancel", "cancelChange:" + p.id),
        )
      : "");
  list.innerHTML =
    info.copies
      .map((c) =>
        line(
          esc(date(c.date)),
          (c.name.startsWith("nightly") ? "Nightly" : "Manual") +
            " · " +
            sizeText(c.bytes),
          sB("Restore", "restoreCopy:" + c.name),
        ),
      )
      .join("") || '<p class="s">No backups in this location.</p>';
  updateStorageControls();
}

let storageProgress = "";
function updateStorageControls() {
  const notice = $("#storageNotice");
  if (!notice) return;
  if (storageProgress) notice.textContent = storageProgress;
  const pending = $("#pendingChange");
  const blocked = !!storageProgress || !!pending.dataset.blocked;
  for (const button of $$(
    '.sets [data-a="backupNow"], .sets [data-a^="cancelChange:"]',
  )) {
    button.disabled = !!storageProgress;
  }
  for (const button of $$(
    '.sets [data-a="moveLibrary"], .sets [data-a="chooseBackup"], .sets [data-a^="restoreCopy:"]',
  )) {
    button.disabled = blocked;
  }
}

A.readBackups = () => {
  if (storageProgress) return updateStorageControls();
  const pending = $("#pendingChange");
  if (pending) {
    pending.textContent = "";
    pending.dataset.blocked = "true";
    updateStorageControls();
  }
  return readSetting(
    "#backupList",
    "/intake/backups",
    "Reading saved backups…",
    showBackups,
    (panel, error) => {
      $("#backupPath").textContent = "Backup location unavailable.";
      $("#lastCopy").textContent = "";
      $("#pendingChange").textContent = "Pending changes unavailable.";
      retrySetting("Could not load backups.", "readBackups")(panel, error);
    },
  );
};

async function storageAction(fn, title, success, confirmed) {
  if (storageProgress) return;
  storageProgress = title;
  const list = $("#backupList");
  if (list) settingsReads.delete(list);
  updateStorageControls();
  closeD();
  let result, message;
  try {
    await flushWorkspace();
    result = await fn();
    if (!confirmed(result)) {
      result = null;
      throw Error(
        "Could not confirm the storage change. Check the refreshed backup list before trying again.",
      );
    }
    message = success;
  } catch (error) {
    message = error.message;
  } finally {
    storageProgress = "";
    updateStorageControls();
  }
  say(message);
  const notice = $("#storageNotice");
  if (!notice) return;
  notice.textContent = message;
  // The backup endpoint returns the updated list. Reconcile other writes
  // (including uncertain failures) with a read, never by repeating the write.
  if (Array.isArray(result?.copies)) showBackups($("#backupList"), result);
  else await A.readBackups();
}

A.backupNow = () =>
  storageAction(
    () => api("/intake/backups", { method: "POST", timeoutMs: 300000 }),
    "Saving a backup…",
    "Backup saved.",
    validBackups,
  );
let moveDestination = "";
A.moveLibrary = () =>
  dlg("Move the library", {
    body: `<label class="field"><span>New folder on this server</span><input id="movePath" value="${esc(moveDestination)}" autocomplete="off" placeholder="/path/to/new-folder"></label>
 <p class="s">Choose a new absolute folder in an existing directory. At the next restart, Brand Manager copies the library and verifies it before switching. Your previous folder and backup location stay intact.</p>
 <button class="btn go" data-a="scheduleMove">Move at next restart</button>`,
  });
A.scheduleMove = () => {
  const destination = $("#movePath").value.trim();
  if (!destination) return $("#movePath").focus();
  moveDestination = destination;
  return storageAction(
    () =>
      api("/intake/storage", {
        method: "POST",
        body: { kind: "move", destination, confirmed: true },
      }),
    "Scheduling move…",
    "Move scheduled for the next restart.",
    (result) => {
      if (result?.kind !== "move" || result.destination !== destination)
        return false;
      moveDestination = "";
      return true;
    },
  );
};
A.cancelChange = (id) =>
  storageAction(
    () =>
      api("/intake/storage", {
        method: "DELETE",
        headers: { "If-Match": '"' + id + '"' },
      }),
    "Cancelling…",
    "Library change cancelled.",
    (result) => result?.cancelled === true,
  );
A.chooseBackup = () =>
  dlg("Bring in a library", {
    body: '<label class="field"><span>Brand Manager ZIP, up to 2 GB</span><input type="file" accept=".zip,application/zip" id="importZip"></label><p class="s">Only restore an archive you trust. It contains settings and artwork.</p><button class="btn go" data-a="reviewZip">Continue</button>',
  });
A.reviewZip = () => {
  const file = $("#importZip").files[0];
  if (!file) return $("#importZip").focus();
  if (!file.size) return say("Choose a ZIP that contains a library.");
  if (file.size > 2 * 1024 ** 3)
    return say("Choose a ZIP no larger than 2 GB.");
  return confirmRestore(file.name, () =>
    api("/intake/storage", {
      method: "POST",
      timeoutMs: 300000,
      body: file,
      headers: {
        "Content-Type": "application/zip",
        "X-Confirm-Restore": "true",
      },
    }),
  );
};
A.restoreCopy = (name) =>
  confirmRestore(name, () =>
    api("/intake/storage", {
      method: "POST",
      timeoutMs: 300000,
      body: { kind: "restore", backup: name, confirmed: true },
    }),
  );
function confirmRestore(name, request) {
  dlg("Restore this library?", {
    body: `<p style="overflow-wrap:anywhere">${esc(name)}</p><p class="s">At the next restart the saved library becomes active, including its settings. Changes made since this backup remain only in your current folder. No app files are changed.</p><button class="btn go" id="restoreConfirmed">Restore at next restart</button>`,
    after(d) {
      $("#restoreConfirmed", d).onclick = () =>
        storageAction(
          request,
          "Verifying archive…",
          "Restore scheduled for the next restart.",
          (result) => result?.kind === "restore",
        );
    },
  });
}
