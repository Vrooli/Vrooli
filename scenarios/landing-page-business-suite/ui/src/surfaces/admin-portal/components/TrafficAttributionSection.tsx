import { useEffect, useMemo, useState, type CSSProperties } from 'react';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '../../../shared/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../../../shared/ui/select';
import { Progress } from '@vrooli/react-component-library/Progress/1';
import '../presentation/admin-progress.css';
import {
  getTrafficBreakdown,
  getTrafficSeries,
  type TrafficBreakdown,
  type TrafficDimensionKey,
  type TrafficSeries,
} from '../../../shared/api';
import type { AnalyticsDateRange } from '../controllers/analyticsController';

const DIMENSIONS: Array<{ value: TrafficDimensionKey; label: string }> = [
  { value: 'country', label: 'Country' },
  { value: 'referrer_kind', label: 'Referrer kind' },
  { value: 'utm_source', label: 'Campaign source' },
  { value: 'utm_campaign', label: 'Campaign' },
  { value: 'device_class', label: 'Device' },
  { value: 'landing_path', label: 'Landing page' },
  { value: 'variant', label: 'Variant' },
];

interface Props { range: AnalyticsDateRange; }

export function TrafficAttributionSection({ range }: Props) {
  const [dimension, setDimension] = useState<TrafficDimensionKey>('country');
  const [breakdown, setBreakdown] = useState<TrafficBreakdown | null>(null);
  const [firstOnly, setFirstOnly] = useState(false);
  const [buyers, setBuyers] = useState<number | 'unavailable' | null>(null);
  const [seriesError, setSeriesError] = useState(false);
  const [series, setSeries] = useState<TrafficSeries | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    setError(null);
    setBreakdown(null);
    void getTrafficBreakdown(dimension, range.startDate, range.endDate, 10, firstOnly).then((result) => {
      if (!cancelled) setBreakdown(result);
    }).catch((cause: unknown) => {
      if (!cancelled) setError(cause instanceof Error ? cause.message : 'Traffic attribution is unavailable');
    });
    return () => { cancelled = true; };
  }, [dimension, firstOnly, range.startDate, range.endDate]);

  useEffect(() => {
    let cancelled = false;
    setSeries(null);
    setSeriesError(false);
    void getTrafficSeries(firstOnly ? 'first_visitors' : 'visitors', range.startDate, range.endDate)
      .then((result) => { if (!cancelled) setSeries(result); })
      .catch(() => { if (!cancelled) setSeriesError(true); });
    return () => { cancelled = true; };
  }, [firstOnly, range.startDate, range.endDate]);

  useEffect(() => {
    let cancelled = false;
    setBuyers(null);
    if (!firstOnly) return;
    void getTrafficSeries('first_paid_suite_accounts', range.startDate, range.endDate)
      .then(({ points }) => {
        if (!cancelled) setBuyers(points.length ? points.reduce((sum, point) => sum + point.value, 0) : 'unavailable');
      })
      .catch(() => { if (!cancelled) setBuyers('unavailable'); });
    return () => { cancelled = true; };
  }, [firstOnly, range.startDate, range.endDate]);

  const maxSeriesValue = useMemo(() => Math.max(...(series?.points.map((point) => point.value) ?? [0]), 1), [series]);
  const hasEnrichedData = Boolean(breakdown?.rows.length);

  return (
    <section className="mb-8 grid gap-6 xl:grid-cols-[1.15fr_0.85fr]" data-testid="traffic-attribution">
      <Card className="border-app-foreground/10 bg-app-foreground/5">
        <CardHeader className="flex flex-row items-start justify-between gap-4">
          <div>
            <CardTitle>Traffic over time</CardTitle>
            <CardDescription className="text-app-muted-foreground">
              {firstOnly
              ? 'Each visitor ID counts once on its earliest recorded human page view. Sessions without an ID are excluded.'
              : 'Visitors can appear on multiple days. Sessions count separately when a visitor ID is missing.'}
            </CardDescription>
          </div>
          <label className="flex shrink-0 items-center gap-2 text-sm">
            <input type="checkbox" checked={firstOnly} onChange={(event) => setFirstOnly(event.target.checked)} />
            First visits
          </label>
        </CardHeader>
        <CardContent>
          {firstOnly && buyers !== null && (
            <div className="mb-3 text-sm">
              {buyers === 'unavailable' ? <p>First payments unavailable.</p> : <>
                <p>{buyers.toLocaleString()} Business Suite accounts with a first paid checkout</p>
                <p className="text-app-muted-foreground">Each account counts once, when we first recorded a verified live subscription payment. Buyers may have visited earlier. Payments without an account ID are excluded.</p>
              </>}
            </div>
          )}
          {seriesError ? <p className="text-sm text-app-warning">Traffic observations are temporarily unavailable.</p> : series?.points.length ? (
            <>
              {firstOnly && <p className="text-sm">{series.points.reduce((sum, point) => sum + point.value, 0).toLocaleString()} first recorded visitors in this period</p>}
              <div className="flex h-44 items-end" data-testid="traffic-series">
                {series.points.map((point) => {
                  const height = { height: `${String((point.value / maxSeriesValue) * 100)}%` } as CSSProperties;
                  return <div key={point.bucket_start} className="group flex h-full flex-1 flex-col justify-end" title={`${new Date(point.bucket_start).toLocaleDateString(undefined, { timeZone: 'UTC' })}: ${point.value.toLocaleString()}`}>
                    <div className="rounded-t bg-app-info/80" style={height} />
                  </div>;
                })}
              </div>
            </>
          ) : (
            <div className="py-16 text-center text-sm text-app-muted-foreground" data-testid="traffic-series-empty">No enriched traffic data exists for this window.</div>
          )}
        </CardContent>
      </Card>

      <Card className="border-app-foreground/10 bg-app-foreground/5">
        <CardHeader className="flex flex-row items-start justify-between gap-4">
          <div>
            <CardTitle>Traffic attribution</CardTitle>
            <CardDescription className="text-app-muted-foreground">{firstOnly ? 'First recorded visits' : 'Visitors'} and subsequent activity. Conversion events can occur without payment. Amounts include only verified live USD payments before fees and refunds.{firstOnly && ' A first payment counts here only when the same visitor ID links a first visit and a first paid Suite checkout in this period. Unmatched buyers appear only in the overall count.'}</CardDescription>
          </div>
          <Select value={dimension} onValueChange={(value) => { setDimension(value as TrafficDimensionKey); }}>
            <SelectTrigger className="w-44" data-testid="traffic-dimension-select"><SelectValue /></SelectTrigger>
            <SelectContent>{DIMENSIONS.map((item) => <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>)}</SelectContent>
          </Select>
        </CardHeader>
        <CardContent>
          {error ? <p className="text-sm text-app-warning">Traffic observations are temporarily unavailable.</p> : !hasEnrichedData ? (
            <div className="py-12 text-center text-sm text-app-muted-foreground" data-testid="traffic-breakdown-empty">
              No enriched traffic data exists for this window. Older events may predate attribution enrichment.
            </div>
          ) : (
            <div className="space-y-4" data-testid="traffic-breakdown-rows">
              {breakdown?.rows.map((row) => (
                <div key={row.key}>
                  <div className="mb-1 flex items-center justify-between gap-3 text-sm">
                    <span className="truncate text-app-muted-foreground">{row.label}</span>
                    <span className="shrink-0 text-app-muted-foreground">{row.visitors.toLocaleString()} · {(row.share * 100).toFixed(1)}%</span>
                  </div>
                  {firstOnly && <p className="mb-1 text-sm">{row.first_paid_suite_accounts === undefined
                    ? 'First payment matches unavailable'
                    : `${row.first_paid_suite_accounts.toLocaleString()} new paid Suite ${row.first_paid_suite_accounts === 1 ? 'account' : 'accounts'} matched`}</p>}
                  <Progress className="admin-progress admin-progress--info" label={`${row.label} traffic share`} value={Math.min(row.share * 100, 100)} showValue={false} size="md" />
                  <div className="mt-1 text-xs text-app-muted-foreground">{row.conversions.toLocaleString()} visitors with a conversion · {breakdown.currency.toUpperCase()} {(row.revenue_minor / 100).toFixed(2)}</div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
      <p className="xl:col-span-2 text-xs text-app-muted-foreground" data-testid="traffic-count-semantics">{firstOnly
        ? 'Each visitor ID is attributed to its earliest recorded page view. Changing devices can count one person twice.'
        : 'Attribution includes returning visitors. Each visitor ID counts once per period, with sessions used when IDs are missing.'} ({breakdown?.total_visitors.toLocaleString() ?? '—'} total).</p>
    </section>
  );
}

export function RevenueByCampaign({ range }: Props) {
  const [breakdown, setBreakdown] = useState<TrafficBreakdown | null>(null);
  const [unavailable, setUnavailable] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setUnavailable(false);
    setBreakdown(null);
    void getTrafficBreakdown('utm_campaign', range.startDate, range.endDate, 10).then((result) => {
      if (!cancelled) setBreakdown(result);
    }).catch(() => {
      if (!cancelled) setUnavailable(true);
    });
    return () => { cancelled = true; };
  }, [range.startDate, range.endDate]);

  return (
    <Card className="border-app-foreground/10 bg-app-foreground/5" data-testid="revenue-by-campaign">
      <CardHeader>
        <CardTitle>Gross payments by campaign</CardTitle>
        <CardDescription className="text-app-muted-foreground">Verified live USD payments before fees and refunds, grouped by the first visit in this period. Test checkouts are excluded.</CardDescription>
      </CardHeader>
      <CardContent>
        {unavailable ? <p className="text-sm text-app-warning">Campaign revenue observations are temporarily unavailable.</p> : !breakdown?.rows.length ? (
          <p className="py-8 text-center text-sm text-app-muted-foreground">No enriched campaign revenue exists for this window.</p>
        ) : (
          <div className="space-y-3">
            {breakdown.rows.map((row) => <div key={row.key} className="flex items-center justify-between gap-4 border-b border-app-foreground/5 py-2 text-sm"><span className="truncate text-app-muted-foreground">{row.label}</span><span className="shrink-0 font-medium text-app-success">{breakdown.currency.toUpperCase()} {(row.revenue_minor / 100).toFixed(2)}</span></div>)}
          </div>
        )}
      </CardContent>
    </Card>
  );
}

export { DIMENSIONS };
