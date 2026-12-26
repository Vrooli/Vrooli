import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/1";
import { useState } from "react";
import {
  RefreshCw,
  Loader2,
  AlertCircle,
  Clock,
  Search,
  Filter,
  ChevronDown,
} from "lucide-react";
import { useHistory, useLogs, getTimeSince } from "../../../hooks/useLiveState";
import { Timeline } from "./Timeline";
import { LogViewer } from "./LogViewer";
import { cn } from "../../../lib/utils";

interface HistoryTabProps {
  deploymentId: string;
}

export function HistoryTab({ deploymentId }: HistoryTabProps) {
  const [activeSection, setActiveSection] = useState<"timeline" | "logs">("timeline");
  const [logSource, setLogSource] = useState("all");
  const [logLevel, setLogLevel] = useState("all");
  const [logSearch, setLogSearch] = useState("");
  const [logTail, setLogTail] = useState(200);

  const {
    data: history,
    isLoading: historyLoading,
    error: historyError,
    refetch: refetchHistory,
    isFetching: historyFetching,
  } = useHistory(deploymentId);

  const {
    data: logsData,
    isLoading: logsLoading,
    error: logsError,
    refetch: refetchLogs,
    isFetching: logsFetching,
  } = useLogs(deploymentId, {
    source: logSource !== "all" ? logSource : undefined,
    level: logLevel !== "all" ? logLevel : undefined,
    tail: logTail,
    search: logSearch || undefined,
  });

  const handleRefresh = () => {
    if (activeSection === "timeline") {
      refetchHistory();
    } else {
      refetchLogs();
    }
  };

  const isLoading = activeSection === "timeline" ? historyLoading : logsLoading;
  const error = activeSection === "timeline" ? historyError : logsError;
  const isFetching = activeSection === "timeline" ? historyFetching : logsFetching;

  if (isLoading) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="h-8 w-8 animate-spin text-[color:var(--color-primary-blue-400)]" />
      </div>
    );
  }

  if (error) {
    return (
      <div className="p-4 rounded-lg border border-[color:var(--color-danger-red-500)]/30 bg-[color:var(--color-danger-red-500)]/10 text-[color:var(--color-danger-red-400)]">
        <div className="flex items-center gap-2">
          <AlertCircle className="h-5 w-5" />
          <span>Failed to load {activeSection}: {error.message}</span>
        </div>
      </div>
    );
  }

  const sections = [
    { id: "timeline" as const, label: "Timeline", icon: Clock },
    { id: "logs" as const, label: "Logs", icon: Filter },
  ];

  return (
    <div className="space-y-4">
      {/* Header with refresh */}
      <div className="flex items-center justify-between">
        <div className="flex gap-1 border-b border-[color:var(--color-contrast-light)]/10 pb-px">
          {sections.map(({ id, label, icon: Icon }) => (
            <RclButton
              key={id}
              onClick={() => setActiveSection(id)}
              className={cn(
                "flex items-center gap-2 px-4 py-2 text-sm font-medium transition-colors rounded-t-lg",
                activeSection === id
                  ? "bg-[color:var(--color-neutral-slate-800)] text-[color:var(--color-contrast-light)] border-b-2 border-[color:var(--color-primary-blue-500)]"
                  : "text-[color:var(--color-neutral-slate-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-neutral-slate-800)]/50"
              )}
            >
              <Icon className="h-4 w-4" />
              {label}
            </RclButton>
          ))}
        </div>
        <RclButton
          onClick={handleRefresh}
          disabled={isFetching}
          className={cn(
            "flex items-center gap-2 px-3 py-1.5 rounded-lg border border-[color:var(--color-contrast-light)]/10",
            "hover:bg-[color:var(--color-contrast-light)]/5 transition-colors text-sm font-medium",
            isFetching && "opacity-50 cursor-not-allowed"
          )}
        >
          {isFetching ? (
            <Loader2 className="h-4 w-4 animate-spin" />
          ) : (
            <RefreshCw className="h-4 w-4" />
          )}
          Refresh
        </RclButton>
      </div>

      {/* Log filters (only shown for logs section) */}
      {activeSection === "logs" && (
        <div className="flex flex-wrap items-center gap-3 p-3 rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-900)]/50">
          {/* Source filter */}
          <div className="flex items-center gap-2">
            <label className="text-xs text-[color:var(--color-neutral-slate-400)]">Source:</label>
            <RclSelect
              value={logSource}
              onChange={(e) => setLogSource(e.target.value)}
              options={[
                { value: "all", label: "All Sources" },
                { value: "scenario", label: "Scenario" },
                { value: "caddy", label: "Caddy" },
                ...(logsData?.sources
                  ?.filter((source) => source !== "caddy" && source !== deploymentId.split("-")[0])
                  .map((source) => ({ value: source, label: source })) ?? []),
              ]}
              aria-label="Source"
              className="px-2 py-1 text-sm"
            />
          </div>

          {/* Level filter */}
          <div className="flex items-center gap-2">
            <label className="text-xs text-[color:var(--color-neutral-slate-400)]">Level:</label>
            <RclSelect
              value={logLevel}
              onChange={(e) => setLogLevel(e.target.value)}
              options={[
                { value: "all", label: "All Levels" },
                { value: "ERROR", label: "Error" },
                { value: "WARN", label: "Warning" },
                { value: "INFO", label: "Info" },
                { value: "DEBUG", label: "Debug" },
              ]}
              aria-label="Level"
              className="px-2 py-1 text-sm"
            />
          </div>

          {/* Tail count */}
          <div className="flex items-center gap-2">
            <label className="text-xs text-[color:var(--color-neutral-slate-400)]">Lines:</label>
            <RclSelect
              value={logTail}
              onChange={(e) => setLogTail(Number(e.target.value))}
              options={[50, 100, 200, 500, 1000].map((value) => ({
                value: String(value),
                label: String(value),
              }))}
              aria-label="Lines"
              className="px-2 py-1 text-sm"
            />
          </div>

          {/* Search */}
          <div className="flex-1 flex items-center gap-2 min-w-[200px]">
            <Search className="h-4 w-4 text-[color:var(--color-neutral-slate-400)]" />
            <RclInput
              type="text"
              value={logSearch}
              onChange={(e) => setLogSearch(e.target.value)}
              placeholder="Search logs..."
              className="flex-1 px-2 py-1 text-sm rounded bg-[color:var(--color-neutral-slate-800)] border border-[color:var(--color-contrast-light)]/10 text-[color:var(--color-contrast-light)] placeholder-[color:var(--color-neutral-slate-500)]"
            />
          </div>
        </div>
      )}

      {/* Content */}
      <div className="mt-4">
        {activeSection === "timeline" && history && (
          <Timeline events={history} />
        )}
        {activeSection === "logs" && logsData && (
          <LogViewer
            logs={logsData.logs}
            total={logsData.total}
            sources={logsData.sources}
          />
        )}
      </div>
    </div>
  );
}
