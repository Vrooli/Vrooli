// DOC: docs/reference/api-endpoints.md#event-query
import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useLocation } from "react-router-dom";
import { GitBranch, Search } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ErrorAlert } from "../components/ErrorAlert";
import { EventLoadingIndicator } from "../components/EventLoadingIndicator";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Panel } from "../components/Panel";
import { fetchEvents, type EventEnvelope } from "../lib/api";
import { INPUT_CLASS } from "../lib/constants";
import { formatTimestamp } from "../lib/utils";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";

function TraceTimeline({ events }: { events: EventEnvelope[] }) {
  const sorted = [...events].sort((a, b) => {
    const ta = a.createdAt ? new Date(a.createdAt).getTime() : 0;
    const tb = b.createdAt ? new Date(b.createdAt).getTime() : 0;
    return ta - tb;
  });

  return (
    <div className="space-y-0" data-testid="trace-timeline">
      {sorted.map((evt, i) => {
        const isError = evt.eventType.includes("error") || evt.eventType.includes("fail");
        return (
          <div key={evt.eventId} className="flex gap-4" data-testid={`trace-node-${i}`}>
            <div className="flex flex-col items-center">
              <div
                className={`h-3 w-3 rounded-full border-2 ${
                  isError
                    ? "border-[var(--color-danger)] bg-[var(--color-danger)]"
                    : "border-[var(--color-primary)] bg-[var(--color-primary)]"
                }`}
              />
              {i < sorted.length - 1 && (
                <div className="w-0.5 flex-1 bg-[var(--color-border)]" />
              )}
            </div>
            <div className="pb-4">
              <div className="flex items-center gap-2">
                <span className="font-mono text-xs text-[var(--color-primary)]">{evt.sourceScenario}</span>
                {evt.targetScenario && (
                  <>
                    <span className="text-xs text-[var(--color-muted-foreground)]">&rarr;</span>
                    <span className="font-mono text-xs text-[var(--color-muted-foreground)]">{evt.targetScenario}</span>
                  </>
                )}
              </div>
              <p className="text-sm text-[var(--color-muted-foreground)]">{evt.eventType}</p>
              {evt.createdAt && (
                <p className="text-xs text-[var(--color-muted-foreground)]">
                  {formatTimestamp(evt.createdAt)}
                </p>
              )}
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function CorrelationTracePage() {
  const location = useLocation();
  const [correlationId, setCorrelationId] = useState("");
  const [activeSearch, setActiveSearch] = useState("");

  // Accept cross-navigation via ?cid= query param
  useEffect(() => {
    const params = new URLSearchParams(location.search);
    const cid = params.get("cid");
    if (cid && cid !== activeSearch) {
      setCorrelationId(cid);
      setActiveSearch(cid);
    }
  }, [activeSearch, location.search]);

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["trace", activeSearch],
    queryFn: () => fetchEvents({ correlationId: activeSearch, limit: 100 }),
    enabled: activeSearch.length > 0,
  });

  const handleSearch = () => {
    if (correlationId.trim()) {
      setActiveSearch(correlationId.trim());
    }
  };

  return (
    <div className="space-y-4" data-testid="correlation-trace-page">
      <PageHeader leading={<GitBranch className="h-5 w-5 text-[var(--color-primary)]" />} level={2} title="Correlation Traces" />

      <div className="flex gap-3">
        <div className="relative flex-1">
          <Search className="absolute left-3 top-2.5 h-4 w-4 text-[var(--color-muted-foreground)]" />
          <RclInput
            type="text"
            placeholder="Enter correlation ID to trace..."
            value={correlationId}
            onChange={(e) => setCorrelationId(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && handleSearch()}
            className={`w-full pl-9 pr-3 ${INPUT_CLASS}`}
            data-testid="trace-correlation-input"
          />
        </div>
        <Button size="sm" onClick={handleSearch} data-testid="trace-search-button" variant="primary" shape="pill">
          Trace
        </Button>
      </div>

      {isLoading && <EventLoadingIndicator label="Tracing events..." />}
      {error && <ErrorAlert error={error} onRetry={() => refetch()} compact />}

      {data && data.length > 0 && (
        <Panel>
          <div className="mb-3 flex items-center justify-between">
            <h3 className="text-sm font-medium text-[var(--color-muted-foreground)]">
              Trace: <span className="font-mono text-[var(--color-primary)]">{activeSearch}</span>
            </h3>
            <span className="text-xs text-[var(--color-muted-foreground)]">{data.length} events</span>
          </div>
          <TraceTimeline events={data} />
        </Panel>
      )}

      {data && data.length === 0 && activeSearch && (
        <p className="text-sm text-[var(--color-muted-foreground)]">
          No events found for correlation ID "{activeSearch}".
        </p>
      )}

      {!activeSearch && (
        <Panel>
          <div className="py-8 text-center text-sm text-[var(--color-muted-foreground)]">
            <GitBranch className="mx-auto mb-3 h-8 w-8 text-[var(--color-muted-foreground)]" />
            <p>Enter a correlation ID to visualize the event chain.</p>
            <p className="mt-1 text-xs text-[var(--color-muted-foreground)]">
              Correlation traces show all events sharing the same correlation ID as a timeline.
            </p>
          </div>
        </Panel>
      )}
    </div>
  );
}
