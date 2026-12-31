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
    const at = instant(p, from);
    return Number.isFinite(at) ? { ...p, ...display(at, to) } : p;
  });
}
