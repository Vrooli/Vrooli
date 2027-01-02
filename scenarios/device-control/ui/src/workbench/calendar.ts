import { i18n } from "@/i18n";

export interface Timing { cadence: "hourly" | "daily" | "weekdays" | "weekends" | "weekly" | "custom"; weekday: number; time: string; zone: string }
export const machineZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
export const weekdays = [1,2,3,4,5,6,0];
export function dayLabel(day: number, locale: string) {
  return new Date(2026, 0, 4 + day).toLocaleDateString(locale, { weekday: "long" });
}
export function initialTiming(cron = "", zone = machineZone()): Timing {
  const hourly=/^([0-9]|[1-5][0-9]) \* \* \* \*$/.exec(cron);
  if(hourly?.[1]) return {cadence:"hourly", time:"00:"+hourly[1].padStart(2,"0"),weekday:1,zone};
  const match = /^(?:0 )?(\d{1,2}) (\d{1,2}) \* \* (\*|1-5|0,6|[0-6])$/.exec(cron.trim());
  if (!match || Number(match[2]) > 23 || Number(match[1]) > 59) {
    return { cadence: cron ? "custom" : "weekdays", time: "09:00", weekday: 1, zone };
  }
  const [, minute, hour, days] = match;
  const cadence = days === "*" ? "daily" : days === "1-5" ? "weekdays" : days === "0,6" ? "weekends" : "weekly";
  return { cadence, time: [hour, minute].map(v => String(v).padStart(2, "0")).join(":"), weekday: cadence === "weekly" ? Number(days) : 1, zone };
}
export function cronFor(value: Timing, original = "") {
  if (value.cadence === "custom") return original;
  const [hour, minute] = value.time.split(":");
  if(value.cadence==="hourly") return String(Number(minute))+" * * * *";
  return [Number(minute), Number(hour), "*", "*", value.cadence === "daily" ? "*" : value.cadence === "weekdays" ? "1-5" : value.cadence === "weekends" ? "0,6" : value.weekday].join(" ");
}
export function dayStart(now: Date, offset = 0) {
  return new Date(now.getFullYear(), now.getMonth(), now.getDate() + offset);
}

// Preview only the calendar patterns offered by the form. Real runs
// and calendar events come from the Workbench agenda. Check both sides
// of a clock change so a skipped local time never appears in the preview.
export function preview(value: Timing, now = new Date()) {
  if (!value.time || value.cadence === "custom") return [];
  let zone: Intl.DateTimeFormat;
  try {
    zone = new Intl.DateTimeFormat("en-US", { timeZone: value.zone, hourCycle: "h23",
      day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" });
  } catch { return []; }
  function wall(ms: number) {
    const parts = Object.fromEntries(zone.formatToParts(ms).map(p => [p.type, Number(p.value)]));
    return Date.UTC(Number(parts.year), Number(parts.month) - 1, Number(parts.day), Number(parts.hour), Number(parts.minute));
  }
  const today = new Date(wall(now.getTime()));
  const [hour, minute] = value.time.split(":");
  if(value.cadence==="hourly"){
    // A wall hour can repeat or be shortened by a daylight-saving shift.
    const out:Date[]=[];
    const first=Math.floor(now.getTime()/60_000)+1;
    for(let tick=first;tick<first+240 && out.length<3;tick++){
      const ms=tick*60_000;
      if(new Date(wall(ms)).getUTCMinutes()===Number(minute))out.push(new Date(ms));
    }
    return out;
  }
  const start = today.setUTCHours(Number(hour), Number(minute), 0, 0);
  const out: Date[] = [];
  for (let day = 0; day < 35 && out.length < 3; day++) {
    const desired = start + day * 86_400_000;
    const dow = new Date(desired).getUTCDay();
    if (value.cadence === "weekdays" && (dow === 0 || dow === 6)) continue;
    if (value.cadence === "weekends" && dow !== 0 && dow !== 6) continue;
    if (value.cadence === "weekly" && dow !== value.weekday) continue;
    const probes = [desired - 86_400_000, desired, desired + 86_400_000];
    const candidates = [...new Set(probes.map(t => t + desired - wall(t)))].sort((a,b) => a-b);
    for (const instant of candidates) {
      if (instant > now.getTime() && wall(instant) === desired) out.push(new Date(instant));
    }
  }
  return out.slice(0, 3);
}

export function clockTime(value:Timing){
  return value.cadence==="hourly"?value.time.slice(-3):value.time;
}

export function recurrence(value: Timing, expression: string) {
  if (value.cadence === "custom") return expression;
  if (value.cadence === "weekly") return i18n.t("workbench:weekly", { day: dayLabel(value.weekday, i18n.language) });
  return i18n.t(value.cadence, { ns: "workbench" });
}
