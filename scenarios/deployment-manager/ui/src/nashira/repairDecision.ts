// Owner decisions require operator action. A transport error instead calls
// for checking the same walk again. Never render remote exception text.
export class RepairDecision extends Error {
  constructor(code: "repair_approval_pending" | "repair_refused") {
    super(
      code === "repair_approval_pending"
        ? "Agent Manager needs your approval. Review the request before trying again."
        : "Agent Manager declined the task. Check your permissions before trying again.",
    );
  }
}
