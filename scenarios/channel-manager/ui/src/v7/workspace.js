import { request } from "./request";

export const loadWorkspace = () => request("/workspace");

// A publication is valid only after its approval has committed. Never collapse
// these snapshots into a debounced last-write-wins update.
export function writer(revision, report) {
  const pending = [];
  let saving = false;
  let failed = false;
  async function flush() {
    if (saving) return;
    saving = true;
    failed = false;
    report({ saving: true });
    try {
      while (pending.length) {
        const result = await request("/workspace", {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ revision, state: pending[0] }),
        });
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
    retry: flush,
    dirty: () => pending.length > 0,
    latest: () => pending.at(-1),
  };
}
