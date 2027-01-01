// A scheduled handoff is a moment. A draft is still a wall-clock suggestion.
// Use the selected IANA zone even when it differs from the browser's zone.
function display(instant, zone) {
  const parts = new Intl.DateTimeFormat("sv-SE", {
    timeZone: zone,
    dateStyle: "short",
    timeStyle: "short",
    hourCycle: "h23",
  }).formatToParts(instant);
  const value = (key) => parts.find((x) => x.type === key).value;
  return {
    d: [value("year"), value("month"), value("day")].join("-"),
    t: value("hour") + ":" + value("minute"),
  };
}
export function instant({ d, t }, zone) {
  const wall = Date.parse(d + "T" + t + "Z");
  if (!Number.isFinite(wall)) return NaN;
  let candidate = wall;
  for (let i = 0; i < 3; i++) {
    const local = display(candidate, zone);
    const delta = wall - Date.parse(local.d + "T" + local.t + "Z");
    if (!delta) return candidate;
    candidate += delta;
  }
  return NaN;
}
export function rezone(posts, from, to) {
  return posts.map((p) => {
    if (!["Scheduled", "Uncertain", "Published"].includes(p.st) || !p.t)
      return p;
    const at = p.publishedAt || p.scheduledAt ? Date.parse(p.publishedAt || p.scheduledAt) : instant(p, from);
    return Number.isFinite(at) ? { ...p, ...display(at, to) } : p;
  });
}

// Sampling either side of the requested day captures both offsets in a fold.
// Match the actual local calendar representation, including half-hour jumps.
export function slotChoices({ d, t }, zone) {
  const wall = Date.parse(d + "T" + t + "Z");
  if (!Number.isFinite(wall)) return [];
  const offsets = new Set();
  for (const delta of [-1, 0, 1]) {
    const probe = wall + delta * 86400000;
    const local = display(probe, zone);
    offsets.add((Date.parse(local.d + "T" + local.t + "Z") - probe) / 60000);
  }
  return [...offsets].sort((a, b) => b - a).flatMap((minutes) => {
    const candidate = wall - minutes * 60000;
    const local = display(candidate, zone);
    if (local.d !== d || local.t !== t) return [];
    const pad = (n) => String(n).padStart(2, "0");
    const offset = (minutes < 0 ? "-" : "+") +
      pad(Math.floor(Math.abs(minutes) / 60)) + ":" + pad(Math.abs(minutes) % 60);
    return [{offset, scheduledAt: d + "T" + t + ":00" + offset, instant: candidate}];
  });
}
