import { useQuery } from "@tanstack/react-query";
import { useWords } from "../app/words";
import { jsonRequest } from "../photos/data";
import { getCurrentLocale } from "../i18n";

type Summary = {
  recorded_usd: number; pending_usd: number; resets_at: string;
  daily_limit_usd: number; default_job_limit_usd: number;
};

async function readUsage(signal: AbortSignal): Promise<Summary> {
  const data = await jsonRequest<Summary | null>("/ai/spending", "GET", undefined, signal);
  if (typeof data?.resets_at !== "string" || !Number.isFinite(Date.parse(data.resets_at)) ||
      [data.recorded_usd, data.pending_usd, data.daily_limit_usd, data.default_job_limit_usd]
        .some(n => !Number.isFinite(n) || n < 0)) throw new Error("Could not verify online spending.");
  return data;
}

export function Usage({ limit }: { limit: number }) {
  const w = useWords();
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: ["spending"],
    queryFn: ({ signal }) => readUsage(signal),
    staleTime: 10_000,
    refetchInterval: 60_000,
    retry: false,
  });
  const locale = getCurrentLocale();
  if (error) return (
    <div className="tz-usage-failed" role="status">
      {w("Could not verify online spending.")}
      <button className="line" type="button" disabled={isFetching} onClick={() => void refetch()}>
        {w(isFetching ? "Checking…" : "Check again")}
      </button>
    </div>
  );
  if (!data) return <p className="soft" role="status">{w("Checking online spending…")}</p>;

  const money = new Intl.NumberFormat(locale, { style: "currency", currency: "USD", maximumFractionDigits: 5 });
  const total = data.recorded_usd + data.pending_usd;
  const remaining = Math.max(0, limit - total);
  const scale = Math.max(total, limit, 0.01);
  return (
    <div className="tz-usage">
      <div className="tz-balance">
        <span>{w("Online steps this month")}</span>
        <strong>{limit === 0 ? w("Paid work is off") :
          !remaining ? w("Monthly limit reached") :
          <><bdi>{money.format(remaining)}</bdi> {w("left")}</>}</strong>
      </div>
      <div className="tz-balance-line" aria-hidden="true">
        <i style={{ width: String((data.recorded_usd / scale) * 100) + "%" }} />
        <i style={{ width: String((data.pending_usd / scale) * 100) + "%" }} />
      </div>
      <div className="tz-charges">
        <span>{w("Recorded")} <bdi>{money.format(data.recorded_usd)}</bdi></span>
        <span>{w("Pending estimate")} <bdi>{money.format(data.pending_usd)}</bdi></span>
      </div>
      <details>
        <summary>{w("How these amounts work")}</summary>
        <p>{w("The service reports costs for completed attempts. Pending work uses estimates. Check your provider for the final bill.")}</p>
        <dl>
          <dt>{w("Month starts again")}</dt>
          <dd><time dateTime={data.resets_at}>{new Date(data.resets_at).toLocaleString(locale, {
            day: "numeric", month: "short", hour: "numeric", minute: "2-digit", timeZoneName: "short",
          })}</time></dd>
          <dt>{w("Service limit over 24 hours")}</dt><dd>{money.format(data.daily_limit_usd)}</dd>
          <dt>{w("Default limit per job")}</dt><dd>{money.format(data.default_job_limit_usd)}</dd>
        </dl>
        <button className="line" type="button" disabled={isFetching} onClick={() => void refetch()}>
          {w(isFetching ? "Checking…" : "Refresh spending")}
        </button>
      </details>
    </div>
  );
}
