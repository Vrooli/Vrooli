// DOC: docs/reference/api-endpoints.md#event-query
import { useCallback, useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useLocation, useNavigate } from "react-router-dom";
import { Activity, Search, RefreshCw, X } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { EventTable } from "../components/EventTable";
import { EventDetail } from "../components/EventDetail";
import { ErrorAlert } from "../components/ErrorAlert";
import { EventLoadingIndicator } from "../components/EventLoadingIndicator";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { fetchEvents, type EventEnvelope } from "../lib/api";
import { HEALTH_POLL_INTERVAL_MS, INPUT_CLASS, QUERY_LIMIT_OPTIONS } from "../lib/constants";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

export function EventLogPage() {
  const location = useLocation();
  const navigate = useNavigate();
  const [typeFilter, setTypeFilter] = useState("");
  const [sourceFilter, setSourceFilter] = useState("");
  const [targetFilter, setTargetFilter] = useState("");
  const [correlationFilter, setCorrelationFilter] = useState("");
  const [limit, setLimit] = useState(50);
  const [selected, setSelected] = useState<EventEnvelope | null>(null);

  // Sync filters from URL query params on mount / navigation
  useEffect(() => {
    const params = new URLSearchParams(location.search);
    const type = params.get("type");
    const source = params.get("source");
    const target = params.get("target");
    const cid = params.get("cid");
    const lim = params.get("limit");
    if (type) setTypeFilter(type);
    if (source) setSourceFilter(source);
    if (target) setTargetFilter(target);
    if (cid) setCorrelationFilter(cid);
    if (lim) { const n = Number(lim); if (!Number.isNaN(n) && n > 0) setLimit(n); }
  }, [location.search]);

  // Persist filters to URL query params
  const syncFiltersToUrl = useCallback(
    (type: string, source: string, target: string, cid: string, lim: number) => {
      const params = new URLSearchParams();
      if (type) params.set("type", type);
      if (source) params.set("source", source);
      if (target) params.set("target", target);
      if (cid) params.set("cid", cid);
      if (lim !== 50) params.set("limit", String(lim));
      const search = params.toString();
      navigate({ search: search ? `?${search}` : "" }, { replace: true });
    },
    [navigate],
  );

  const updateTypeFilter = useCallback(
    (v: string) => { setTypeFilter(v); syncFiltersToUrl(v, sourceFilter, targetFilter, correlationFilter, limit); },
    [sourceFilter, targetFilter, correlationFilter, limit, syncFiltersToUrl],
  );
  const updateSourceFilter = useCallback(
    (v: string) => { setSourceFilter(v); syncFiltersToUrl(typeFilter, v, targetFilter, correlationFilter, limit); },
    [typeFilter, targetFilter, correlationFilter, limit, syncFiltersToUrl],
  );
  const updateTargetFilter = useCallback(
    (v: string) => { setTargetFilter(v); syncFiltersToUrl(typeFilter, sourceFilter, v, correlationFilter, limit); },
    [typeFilter, sourceFilter, correlationFilter, limit, syncFiltersToUrl],
  );
  const updateCorrelationFilter = useCallback(
    (v: string) => { setCorrelationFilter(v); syncFiltersToUrl(typeFilter, sourceFilter, targetFilter, v, limit); },
    [typeFilter, sourceFilter, targetFilter, limit, syncFiltersToUrl],
  );
  const updateLimit = useCallback(
    (v: number) => { setLimit(v); syncFiltersToUrl(typeFilter, sourceFilter, targetFilter, correlationFilter, v); },
    [typeFilter, sourceFilter, targetFilter, correlationFilter, syncFiltersToUrl],
  );

  const hasFilters = typeFilter !== "" || sourceFilter !== "" || targetFilter !== "" || correlationFilter !== "" || limit !== 50;
  const resetFilters = useCallback(() => {
    setTypeFilter("");
    setSourceFilter("");
    setTargetFilter("");
    setCorrelationFilter("");
    setLimit(50);
    navigate({ search: "" }, { replace: true });
  }, [navigate]);

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["events", typeFilter, sourceFilter, targetFilter, correlationFilter, limit],
    queryFn: () =>
      fetchEvents({
        type: typeFilter || undefined,
        source: sourceFilter || undefined,
        target: targetFilter || undefined,
        correlationId: correlationFilter || undefined,
        limit,
      }),
    refetchInterval: HEALTH_POLL_INTERVAL_MS,
  });

  return (
    <div className="space-y-4">
      <PageHeader
        leading={<Activity className="h-5 w-5 text-[var(--color-primary)]" />} level={2}
        title="Event History"
        actions={
          <Button size="sm" variant="outline" onClick={() => refetch()} shape="pill">
            <RefreshCw className="mr-1.5 h-3.5 w-3.5" />
            Refresh
          </Button>
        }
      />

      <div className="flex flex-wrap gap-3">
        <div className="relative flex-1">
          <Search className="absolute left-3 top-2.5 h-4 w-4 text-[var(--color-muted-foreground)]" />
          <RclInput
            type="text"
            placeholder="Type glob (e.g. scenario.*.action.*)"
            value={typeFilter}
            onChange={(e) => updateTypeFilter(e.target.value)}
            className={`w-full pl-9 pr-3 ${INPUT_CLASS}`}
          />
        </div>
        <RclInput
          type="text"
          placeholder="Source scenario"
          value={sourceFilter}
          onChange={(e) => updateSourceFilter(e.target.value)}
          className={`w-40 ${INPUT_CLASS}`}
        />
        <RclInput
          type="text"
          placeholder="Target scenario"
          value={targetFilter}
          onChange={(e) => updateTargetFilter(e.target.value)}
          className={`w-40 ${INPUT_CLASS}`}
        />
        <RclInput
          type="text"
          placeholder="Correlation ID"
          value={correlationFilter}
          onChange={(e) => updateCorrelationFilter(e.target.value)}
          className={`w-40 ${INPUT_CLASS}`}
        />
        <RclSelect options={[...QUERY_LIMIT_OPTIONS.map((n) => ({ value: String(n), label: String(n) }))]}
          value={limit}
          onValueChange={(selectedValue) => updateLimit(Number(selectedValue))}
          className={INPUT_CLASS}
        ></RclSelect>
        {hasFilters && (
          <Button size="sm" variant="outline" onClick={resetFilters} shape="pill">
            <X className="mr-1.5 h-3.5 w-3.5" />
            Reset
          </Button>
        )}
      </div>

      {isLoading && <EventLoadingIndicator label="Loading events…" />}
      {error && <ErrorAlert error={error} onRetry={() => refetch()} compact />}

      {selected && <EventDetail event={selected} onClose={() => setSelected(null)} />}

      {data && (
        <>
          <div className="text-xs text-[var(--color-muted-foreground)]">{data.length} events returned</div>
          <EventTable events={data} onSelect={setSelected} />
        </>
      )}
    </div>
  );
}
