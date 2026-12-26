// Provider dates are calendar days. Never shift a date-only value into the
// previous evening when the device is west of UTC.
export function questionDeadline(due: string, now = new Date()) {
  const date = new Date(due + "T00:00:00Z");
  if (!Number.isFinite(date.getTime())) return "Check the store deadline";
  const label = date.toLocaleDateString("en-US", {
    month: "long",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });
  const today = now.toISOString().slice(0, 10);
  if (due < today) return "Overdue since " + label;
  if (due === today) return "Due today";
  return "Answer by " + label;
}
