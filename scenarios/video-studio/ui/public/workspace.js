// Versioned records keep independent edits on separate cuts from colliding.
const store = Object.create(null);
const workspace = (() => {
  const url = "/api/v1/workspace";
  const revisions = new Map(),
    confirmed = new Map();
  const dirty = new Set();
  let pending = false,
    writing = false,
    timer;
  async function load() {
    const res = await fetch(url);
    if (!res.ok) throw Error("Could not open saved edits");
    for (const { key, value, revision } of await res.json()) {
      store[key] = value;
      revisions.set(key, revision);
      confirmed.set(key, JSON.stringify(value));
    }
  }
  function indicate(message) {
    const el = document.getElementById("sync");
    el.hidden = !message;
    el.textContent = message || "";
  }
  async function flush() {
    if (writing) return;
    writing = true;
    try {
      while (pending) {
        pending = false;
        for (const key of Array.from(dirty)) {
          const value = store[key];
          const snapshot = JSON.stringify(value);
          if (
            snapshot === confirmed.get(key) ||
            (!confirmed.has(key) && snapshot === "{}")
          ) {
            dirty.delete(key);
            continue;
          }
          const res = await fetch(url, {
            method: "PUT",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              key,
              value,
              revision: revisions.get(key) || 0,
            }),
          });
          if (res.status === 409)
            throw Error(
              "Newer edit found. Copy your changes before reloading.",
            );
          if (!res.ok) throw Error("Save failed (" + res.status + ").");
          revisions.set(key, (await res.json()).revision);
          confirmed.set(key, snapshot);
          if (JSON.stringify(store[key]) === snapshot) dirty.delete(key);
        }
      }
      indicate();
    } catch (error) {
      pending = true;
      indicate("Unsaved changes · " + error.message);
      const retry = document.createElement("button");
      retry.textContent = "Retry";
      retry.onclick = flush;
      document.getElementById("sync").append(retry);
    } finally {
      writing = false;
    }
  }
  function schedule(key) {
    dirty.add(key);
    pending = true;
    indicate("Saving…");
    clearTimeout(timer);
    timer = setTimeout(flush, 160);
  }
  window.addEventListener("beforeunload", (e) => {
    if (writing || pending) {
      e.preventDefault();
      e.returnValue = true;
    }
  });
  document.addEventListener("visibilitychange", () => {
    if (document.hidden && pending) flush();
  });
  return { load, schedule };
})();
function save(key = c.id) {
  workspace.schedule(key);
}
