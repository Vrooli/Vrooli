import type { Pending } from "./pendingMessages";
import { useQuery } from "@tanstack/react-query";
import { request } from "./shops";
export type Seller = {
  play_joined?: string;
  kind: "me" | "company" | "";
  name: string;
  email: string;
  address: string;
  phone: string;
};
export type Paper = {
  estimate_days?: number;
  requested?: string;
  follow_up?: string;
  due?: boolean;
  after?: string;
  blocked_by?: string;
  id: string;
  name: string;
  state: "missing" | "waiting" | "soon" | "ok" | "expired";
  ends: string;
  days: number;
  shops: string[];
};
export type Entry = {
  category?: string;
  source?: "shop" | "office" | "shopper";
  app?: string;
  shop?: string;
  profile?: string;
  version?: string;
  mine?: boolean;
  at: string;
  event: string;
  actor: string;
};
export interface OfficeData {
  play?: Record<string, unknown>;
  planning?: {
    business_days: number;
    play_cutoff: string;
    test_days: number;
    test_people: number;
  };
  revision: number;
  seller: Seller;
  papers: Paper[];
  rules: Record<string, string>;
  alerts: Record<string, string>;
  later: string[];
  diary: Entry[];
  reminders?: Entry[];
}
export function activityText(
  entry: Entry,
  names?: ReadonlyMap<string, string>,
) {
  if (!entry.app) return entry.event;
  const name = names?.get(entry.app) ?? entry.app;
  return `${name}${entry.version ? " " + entry.version : ""} · ${entry.event}`;
}
export function dueAlerts(
  data: OfficeData,
  now: Date,
  names?: ReadonlyMap<string, string>,
  pending: Pending[] = [],
) {
  const day = now.getHours() >= 8 && now.getHours() < 22;
  const allowed = (id: string) =>
    data.alerts[id] === "any" ||
    (day &&
      (data.alerts[id] === "day" ||
        (data.alerts[id] === "week" && now.getDay() === 1)));
  const notices = allowed("paper")
    ? data.papers
        .filter((p) => p.state === "soon" || p.state === "expired")
        .map(
          (p) =>
            p.name +
            " · " +
            (p.state === "soon" ? `Ends in ${p.days} days` : "Expired"),
        )
    : [];
  for (const item of pending) {
    const name = names?.get(item.app) ?? item.app;
    if (item.refunds && allowed("refund"))
      notices.push(
        name +
          " · " +
          String(item.refunds) +
          (item.refunds === 1 ? " refund request" : " refund requests"),
      );
    if (item.refusals && allowed("refusal"))
      notices.push(
        name +
          " · " +
          String(item.refusals) +
          (item.refusals === 1 ? " store refusal" : " store refusals"),
      );
  }
  for (const e of data.reminders ?? data.diary) {
    if (!e.category || !allowed(e.category)) continue;
    const age = now.getTime() - Date.parse(e.at);
    if (
      age >= 0 &&
      age < (data.alerts[e.category] === "week" ? 7 : 1) * 86400000
    )
      notices.push(
        (e.source === "shop" ? e.actor + " · " : "") + activityText(e, names),
      );
  }
  return [...new Set(notices)];
}
export function useOffice() {
  return useQuery({
    queryKey: ["office"],
    queryFn: () => request<OfficeData>("office"),
    refetchInterval: 60000,
  });
}
