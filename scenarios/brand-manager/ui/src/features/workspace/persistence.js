"use strict";

const api = services.brandRequest;
const revisions = new Map();

// Record revisions separately so approval and layer comparisons exclude
// transport metadata. Never advance a baseline on a proxy's generic 200.
async function writeDocument(id, body) {
  const prior = revisions.get(id);
  const headers = prior
    ? { "If-Match": '"' + prior + '"' }
    : { "If-None-Match": "*" };
  const path =
    id === "$settings"
      ? "/workspace/settings"
      : "/workspace/brands/" + encodeURIComponent(id);
  const archive = body === undefined;
  await api(
    path,
    { method: archive ? "DELETE" : "PUT", body, headers },
    (response, data) => {
      const next = response.headers.get("ETag");
      if (
        !next ||
        !/^"[^"]+"$/.test(next) ||
        data[archive ? "archived" : "saved"] !== true
      )
        throw Object.assign(
          Error(
            "The server did not confirm this change. Download your edits and check the library before trying again.",
          ),
          { code: "save_unconfirmed" },
        );
      revisions.set(id, next.slice(1, -1));
    },
  );
}

function settingsDocument() {
  return {
    ...SV,
    families: FAM,
    activity: { ...ACT, run: [] },
    outside: [...OUT],
    house: HS,
    muted: MUTE,
    disabledTypes: [...offT],
    customTypes: Object.fromEntries(
      Object.entries(TYPE).filter(([, v]) => v[3]),
    ),
    view: S.view,
    show: S.show,
  };
}

// A catalog row becomes a managed record only when edited. Keep separate
// baselines for unsaved discoveries so undo never deletes a real app.
const saved = new Map(),
  managed = new Set();
let savedSettings;
const serialize = (b) =>
  JSON.stringify(b, (key, value) =>
    ["_sm", "u", "rd"].includes(key)
      ? undefined
      : key === "m" || key === "pub"
        ? serializableModel(value)
        : value,
  );
async function saveChanges(onWrite) {
  // Freeze membership, bodies and settings together. A new brand added
  // while a PUT is pending must never be archived by the same pass.
  const ids = new Set(B.map((b) => b.id));
  const settings = JSON.stringify(settingsDocument());
  const edits = [];
  for (const b of B) {
    let body = serialize(b);
    if (saved.get(b.id) === body) continue;
    b.modified = new Date().toISOString();
    edits.push([b.id, serialize(b)]);
  }
  for (const [id, body] of edits) {
    onWrite();
    await writeDocument(id, body);
    saved.set(id, body);
    managed.add(id);
  }
  for (const id of managed) {
    if (ids.has(id)) continue;
    onWrite();
    await writeDocument(id);
    managed.delete(id);
    saved.delete(id);
  }
  if (settings !== savedSettings) {
    onWrite();
    await writeDocument("$settings", settings);
    savedSettings = settings;
  }
}

const saves = services.createSaveQueue(
  saveChanges,
  services.publishSaveStatus,
);
const flushWorkspace = saves.flush;
const scheduleSave = saves.schedule;
A.retrySave = () => {
  // The queue owns failure feedback and the final receipt. Starting the flush
  // here folds the dispatcher's pending change check into this same pass.
  void saves.retry().catch(() => {});
};

// Generate the copy on demand. It includes edits made since the failed write
// and any later documents that were waiting behind it in the queue.
A.downloadEdits = () => {
  const brands = B.filter((b) => saved.get(b.id) !== serialize(b)).map((b) =>
    JSON.parse(serialize(b)),
  );
  const archive = [...managed].filter((id) => !by(id));
  const settings = settingsDocument();
  const data = JSON.stringify(
    {
      brands,
      archive,
      settings:
        JSON.stringify(settings) === savedSettings ? undefined : settings,
    },
    null,
    2,
  );
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([data], { type: "application/json" }),
  );
  link.download = "brand-manager-edits.json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
};
