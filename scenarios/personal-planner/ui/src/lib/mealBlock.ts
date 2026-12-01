export type MealBlock = {
  key: string;
  date: string;
  title: string;
  revision: string;
  minutes: string;
};

export function validMealBlockDate(value: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(value + "T12:00:00Z");
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

export function readMealBlock(hash: string): MealBlock | undefined {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  const workspace = params.get("workspace") ?? "";
  const date = params.get("date") ?? "";
  const slot = params.get("slot") ?? "";
  const kind = params.get("kind");
  const revision = params.get("revision") ?? "";
  const minutes = Number(params.get("minutes"));
  if (!/^[\w.-]{1,100}$/.test(workspace) || !slot || slot.length > 80 || !validMealBlockDate(date) ||
    !/^\d{1,20}$/.test(revision) || (kind !== "prep" && kind !== "cook")) return;
  const title = (params.get("title") ?? "").trim().slice(0, 140);
  return {
    key: "nooch." + [workspace, date, slot.toLowerCase(), kind].map((value) => encodeURIComponent(value)).join("~"),
    date, title: title || (kind === "cook" ? "Cook meal" : "Meal prep"), revision,
    minutes: Number.isInteger(minutes) && minutes > 0 && minutes <= 720 ? String(minutes) : "",
  };
}

export function localParts(instant: Date, timeZone: string): { date: string; time: string } {
  const parts = new Intl.DateTimeFormat("en", {
    timeZone, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  }).formatToParts(instant);
  const part = (type: string) => parts.find((entry) => entry.type === type)?.value;
  return { date: `${part("year")}-${part("month")}-${part("day")}`, time: `${part("hour")}:${part("minute")}` };
}

export function matchingInstants(date: string, time: string, timeZone: string): Date[] {
  if (!validMealBlockDate(date) || !/^([01]\d|2[0-3]):[0-5]\d$/.test(time)) return [];
  const naive = Date.parse(`${date}T${time}:00Z`);
  // Probe offsets on either side of the local date so DST gaps/folds
  // resolve by matching the wall time, including half-hour transitions.
  const offsets = new Set<number>();
  for (const hours of [-36, -12, 0, 12, 36]) {
    const probe = naive + hours * 3_600_000;
    const local = localParts(new Date(probe), timeZone);
    offsets.add(Date.parse(`${local.date}T${local.time}:00Z`) - probe);
  }
  return [...offsets].map((offset) => new Date(naive - offset)).filter((instant) => {
    const local = localParts(instant, timeZone);
    return local.date === date && local.time === time;
  }).sort((left, right) => left.getTime() - right.getTime());
}
