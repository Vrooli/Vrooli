import { useQuery } from "@tanstack/react-query";
import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";

const restBase = resolveApiBase({ appendSuffix: true });

export function useMealCalendarTarget(enabled: boolean) {
  return useQuery({
    queryKey: ["meal-calendar-target"],
    queryFn: async () => {
      const response = await fetch(buildApiUrl("/calendar-target", { baseUrl: restBase }), { cache: "no-store" });
      if (!response.ok) throw new Error("Calendar destination is unavailable.");
      const config = await response.json() as { url?: string };
      return config.url ?? "";
    },
    enabled,
    retry: false,
    staleTime: 60_000,
  });
}

type Props = {
  workspaceId: string;
  date: string;
  slot: string;
  kind: "prep" | "cook";
  title: string;
  revision: string | number | bigint;
  minutes?: number;
};

export function mealBlockURL(base: string, input: Props): string | undefined {
  let url: URL;
  try {
    url = new URL(base.endsWith("/") ? base : base + "/");
  } catch {
    return;
  }
  if (!["https:", "http:"].includes(url.protocol) || url.username || url.password || url.search || url.hash) return;
  url = new URL("plan/meal-block", url);
  const params = new URLSearchParams({
    workspace: input.workspaceId,
    date: input.date,
    slot: input.slot,
    kind: input.kind,
    title: input.kind === "cook" ? `Cook ${input.title}` : `Prep ${input.title}`,
    revision: String(input.revision),
  });
  if (input.minutes && Number.isFinite(input.minutes)) {
    params.set("minutes", String(Math.min(720, Math.ceil(input.minutes))));
  }
  url.hash = params.toString();
  return url.toString();
}

export function ScheduleMealLink({ calendarURL, ...props }: Props & { calendarURL?: string }) {
  const href = mealBlockURL(calendarURL ?? "", props);
  const label = props.kind === "cook" ? "cooking" : "prep";
  if (!href) return null;
  return <a href={href} target="_blank" rel="noreferrer">Schedule {label} in Personal Planner</a>;
}
