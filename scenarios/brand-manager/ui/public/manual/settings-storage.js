"use strict";

// Nightly retention is opt-in. Changing defaults in a fresh UI must never
// expire a pre-existing archive or a draft before the operator enables it.
Object.assign(SV, { backup: false, copies: "30", bin: "0" });

function storageSettings() {
  queueMicrotask(readBackups);
  return (
    `<p>Brand Manager keeps ideas, drafts, versions and guides together. Apps get only the finished files.</p>
 <div id="storageNotice" role="status"></div>` +
    line(
      "Where it is",
      '<code id="storagePath" style="overflow-wrap:anywhere">Reading folder…</code>',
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

async function readBackups() {
  const list = $("#backupList");
  if (!list) return;
  try {
    const info = await api("/intake/backups");
    if (!list.isConnected) return;
    const date = (s) => new Date(s).toLocaleString();
    $("#backupPath").textContent = info.path;
    $("#lastCopy").textContent = info.copies.length
      ? "Last backup " + date(info.copies[0].date) + "."
      : "No backup yet.";
    const p = info.pending;
    $("#storageNotice").innerHTML =
      (info.error ? `<p class="s">Backup failed. ${esc(info.error)}</p>` : "") +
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
            sB("Cancel", "cancelChange"),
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
  } catch (error) {
    list.textContent = error.message;
  }
}

async function storageAction(fn, title, success = "Storage request updated.") {
  const notice = $("#storageNotice");
  if (notice) notice.textContent = title;
  closeD();
  try {
    await flushWorkspace();
    await fn();
    say(success);
  } catch (error) {
    if (notice) notice.textContent = error.message;
    say(error.message);
    return;
  }
  await readBackups();
}
A.backupNow = () =>
  storageAction(
    () => api("/intake/backups", { method: "POST" }),
    "Saving a backup…",
    "Backup saved.",
  );
A.moveLibrary = () =>
  dlg("Move the library", {
    body: `<label class="field"><span>New folder on this server</span><input id="movePath" autocomplete="off" placeholder="/path/to/new-folder"></label>
 <p class="s">Choose a new absolute folder in an existing directory. At the next restart, Brand Manager copies the library and verifies it before switching. Your previous folder and backup location stay intact.</p>
 <button class="btn go" data-a="scheduleMove">Move at next restart</button>`,
  });
A.scheduleMove = () => {
  const destination = $("#movePath").value.trim();
  if (!destination) return $("#movePath").focus();
  return storageAction(
    () =>
      api("/intake/storage", {
        method: "POST",
        body: { kind: "move", destination, confirmed: true },
      }),
    "Scheduling move…",
  );
};
A.cancelChange = () =>
  storageAction(
    () => api("/intake/storage", { method: "DELETE" }),
    "Cancelling…",
  );
A.chooseBackup = () =>
  dlg("Bring in a library", {
    body: '<label class="field"><span>Brand Manager ZIP, up to 2 GB</span><input type="file" accept=".zip,application/zip" id="importZip"></label><p class="s">Only restore an archive you trust. It contains settings and artwork.</p><button class="btn go" data-a="reviewZip">Continue</button>',
  });
A.reviewZip = () => {
  const file = $("#importZip").files[0];
  if (!file) return $("#importZip").focus();
  if (file.size > 2 * 1024 ** 3)
    return say("Choose a ZIP no larger than 2 GB.");
  return confirmRestore(file.name, async () => {
    const response = await fetch("./api/v1/intake/storage", {
      method: "POST",
      body: file,
      headers: {
        "Content-Type": "application/zip",
        "X-Confirm-Restore": "true",
      },
    });
    if (!response.ok)
      throw Error((await response.json()).error || "Restore failed.");
  });
};
A.restoreCopy = (name) =>
  confirmRestore(name, () =>
    api("/intake/storage", {
      method: "POST",
      body: { kind: "restore", backup: name, confirmed: true },
    }),
  );
function confirmRestore(name, request) {
  dlg("Restore this library?", {
    body: `<p style="overflow-wrap:anywhere">${esc(name)}</p><p class="s">At the next restart the saved library becomes active, including its settings. Changes made since this backup remain only in your current folder. No app files are changed.</p><button class="btn go" id="restoreConfirmed">Restore at next restart</button>`,
    after(d) {
      $("#restoreConfirmed", d).onclick = () =>
        storageAction(request, "Verifying archive…");
    },
  });
}
