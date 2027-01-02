/** Start a checkpoint's useful-state clock before its action can take time. */
export function runUsefulStateAction(markTrigger, action) {
  markTrigger();
  return action();
}
