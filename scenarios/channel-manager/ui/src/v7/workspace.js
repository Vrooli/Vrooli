import { request } from "./request";

export const loadWorkspace = () => request("/workspace");

// Keep ordered edits separate from the owner-controlled release projection.
export function writer(revision, report) {
  const pending = [];
  const write = (state) => request("/workspace", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ revision, state }),
  });
  let saving = false;
  let failed = false;
  async function flush() {
    if (saving) return;
    saving = true;
    failed = false;
    report({ saving: true });
    try {
      while (pending.length) {
        const result = await write(pending[0]);
        revision = result.revision;
        pending.shift();
      }
      report({});
    } catch (error) {
      failed = error.status || true;
      report({ error });
    } finally {
      saving = false;
    }
  }
  return {
    push(snapshot) {
      // A corrected edit replaces the rejected snapshot. Retrying that invalid
      // revision first would leave the queue permanently stuck.
      if (failed === 422 || failed === 413) {
        pending.length = 0;
        failed = false;
      }
      pending.push(snapshot);
      if (!failed) return flush();
    },
    revision() {
      if (pending.length) throw new Error("Finish saving your changes first.");
      return revision;
    },
    // Only the tab which receives the committed revision may offer the
    // original handoff. A conflict or lost acknowledgement needs a reload.
    async commit(state) {
      const before = this.revision();
      const result = await write(state);
      if (before !== this.revision() || result.revision !== before + 1)
        throw new Error("Check the saved conversation before continuing.");
      revision = result.revision;
      return result.state;
    },
    async reload() {
      const before = this.revision();
      const latest = await loadWorkspace();
      if (before !== this.revision() || latest.revision < before)
        throw new Error("The workspace changed. Check your saved edits before refreshing.");
      revision = latest.revision;
      return latest.state;
    },
    retry: flush,
    dirty: () => pending.length > 0,
    latest: () => pending.at(-1),
  };
}
