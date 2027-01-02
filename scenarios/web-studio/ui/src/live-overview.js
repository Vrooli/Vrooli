// Background reads yield to foreground refreshes and writes, including ones
// that start and finish while a slow poll is still in flight.
export function liveOverview(read, eligible, apply) {
  let generation = 0;
  let busy = 0;
  let polling = false;
  let snapshot;

  function changed(data) {
    const next = JSON.stringify([data.works, data.workOrder, data.projects,
      data.projectOrder, data.reviews, data.decisions, data.decisionOrder]);
    if (next === snapshot) return false;
    snapshot = next;
    return true;
  }

  return {
    async foreground(request) {
      generation++;
      busy++;
      try { return await request(); }
      finally { busy--; }
    },
    remember: changed,
    async poll() {
      if (busy || polling || !eligible()) return;
      const started = generation;
      polling = true;
      try {
        // Preserve the last good list through temporary network failures.
        const data = await read().catch(() => null);
        if (data && started === generation && eligible() && changed(data)) apply(data);
      } finally {
        polling = false;
      }
    }
  };
}
