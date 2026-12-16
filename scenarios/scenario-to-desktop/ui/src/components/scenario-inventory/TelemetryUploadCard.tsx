import { useMemo, useState, useCallback } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import {
  UploadCloud,
  Loader2,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Copy,
  Check,
} from "lucide-react";
import {
  uploadTelemetry,
  deleteTelemetry,
  fetchTelemetryInsights,
  fetchTelemetrySummary,
  fetchTelemetryTail,
  getTelemetryDownloadUrl,
} from "../../lib/api";
import { readFileAsText, writeToClipboard } from "../../lib/browser";
import {
  generateTelemetryPaths,
  processTelemetryContent,
  generateExampleEvent,
  formatEventPreview,
} from "../../domain/telemetry";
import { formatBytes } from "../../domain/download";
import type {
  TelemetryInsights,
  TelemetryTailEntry,
  TelemetryTailResponse,
  TelemetrySummary,
} from "../../domain/types";

interface TelemetryUploadCardProps {
  scenarioName: string;
  appDisplayName?: string;
}

export function TelemetryUploadCard({
  scenarioName,
  appDisplayName,
}: TelemetryUploadCardProps) {
  const [isExpanded, setIsExpanded] = useState(false);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [successPath, setSuccessPath] = useState<string | null>(null);
  const [deleteMessage, setDeleteMessage] = useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [showPaths, setShowPaths] = useState(false);
  const [copiedPath, setCopiedPath] = useState<string | null>(null);
  const [showTail, setShowTail] = useState(false);
  const [showErrorsOnly, setShowErrorsOnly] = useState(false);
  const [tailLimit] = useState(200);

  const telemetryPaths = useMemo(() => {
    const appName = appDisplayName || scenarioName;
    return generateTelemetryPaths(appName);
  }, [appDisplayName, scenarioName]);

  const {
    data: telemetryInsights,
    isFetching: insightsLoading,
    error: insightsError,
    refetch: refetchInsights,
  } = useQuery<TelemetryInsights>({
    queryKey: ["telemetry-insights", scenarioName],
    queryFn: () => fetchTelemetryInsights(scenarioName),
    enabled: isExpanded,
    refetchInterval: isExpanded ? 15000 : false,
    refetchIntervalInBackground: true,
  });

  const {
    data: telemetrySummary,
    isFetching: summaryLoading,
    error: summaryError,
    refetch: refetchSummary,
  } = useQuery<TelemetrySummary>({
    queryKey: ["telemetry-summary", scenarioName],
    queryFn: () => fetchTelemetrySummary(scenarioName),
    enabled: isExpanded,
    refetchInterval: isExpanded ? 15000 : false,
    refetchIntervalInBackground: true,
  });

  const {
    data: telemetryTail,
    isFetching: tailLoading,
    error: tailError,
    refetch: refetchTail,
  } = useQuery<TelemetryTailResponse>({
    queryKey: ["telemetry-tail", scenarioName, tailLimit],
    queryFn: () => fetchTelemetryTail(scenarioName, tailLimit),
    enabled: isExpanded && showTail && !!telemetrySummary?.exists,
  });

  const filteredEntries = useMemo(() => {
    const entries = telemetryTail?.entries ?? [];
    if (!showErrorsOnly) {
      return entries;
    }
    return entries.filter((entry) => isErrorEntry(entry));
  }, [telemetryTail?.entries, showErrorsOnly]);

  const uploadMutation = useMutation({
    mutationFn: async () => {
      if (!selectedFile) {
        throw new Error("Choose the telemetry file first");
      }

      const fileResult = await readFileAsText(selectedFile);
      if (!fileResult.success || !fileResult.content) {
        throw new Error(fileResult.error || "Failed to read file");
      }

      const result = processTelemetryContent(fileResult.content);
      if (!result.success || !result.events) {
        throw new Error(result.error || "Failed to process telemetry file");
      }

      return uploadTelemetry({
        scenario_name: scenarioName,
        events: result.events,
      });
    },
    onSuccess: (data) => {
      setError(null);
      setSuccessPath(data.output_path);
      setDeleteMessage(null);
      void refetchSummary();
    },
    onError: (err: Error) => {
      setSuccessPath(null);
      setError(err.message);
    },
  });

  const deleteMutation = useMutation({
    mutationFn: async () => {
      await deleteTelemetry(scenarioName);
    },
    onSuccess: () => {
      setError(null);
      setSuccessPath(null);
      setDeleteMessage("Telemetry deleted.");
      setShowTail(false);
      void refetchSummary();
      void refetchInsights();
    },
    onError: (err: Error) => {
      setDeleteMessage(null);
      setError(err.message);
    },
  });

  const handleFileChange = useCallback((fileList: FileList | null) => {
    const file = fileList?.[0] ?? null;
    setSelectedFile(file);
    setError(null);
    setSuccessPath(null);
  }, []);

  const handleCopyPath = useCallback(async (path: string) => {
    const result = await writeToClipboard(path);
    if (result.success) {
      setCopiedPath(path);
      setTimeout(() => {
        setCopiedPath(null);
      }, 2000);
    }
  }, []);

  // Collapsed state - single line trigger
  if (!isExpanded) {
    return (
      <button
        onClick={() => {
          setIsExpanded(true);
        }}
        className="flex items-center gap-2 w-full px-3 py-2 rounded-lg border border-app-border/60 bg-app-surface/20 text-sm text-app-muted-foreground hover:text-[color:var(--color-neutral-slate-300)] hover:border-[color:var(--color-neutral-slate-600)] transition-colors text-left"
      >
        <UploadCloud className="h-4 w-4 flex-shrink-0" />
        <span className="flex-1">
          After testing, help us improve by uploading telemetry
        </span>
        <ChevronDown className="h-4 w-4 flex-shrink-0" />
      </button>
    );
  }

  // Expanded state - full upload interface
  return (
    <div className="rounded-lg border border-app-border bg-app-surface/40 p-4 space-y-3">
      {/* Header with collapse button */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2 text-sm font-medium text-[color:var(--color-neutral-slate-200)]">
          <UploadCloud className="h-4 w-4" />
          Upload telemetry
        </div>
        <Button
          variant="outline"
          size="sm"
          className="h-7 px-2"
          aria-label="Collapse telemetry upload"
          onClick={() => {
            setIsExpanded(false);
          }}
         shape="square">
          <ChevronUp className="h-4 w-4" />
        </Button>
      </div>

      <p className="text-xs text-app-muted-foreground">
        The desktop app logs startup events and dependency failures to{" "}
        <code className="text-[color:var(--color-neutral-slate-300)]">deployment-telemetry.jsonl</code>.
        Upload this file so we can improve future builds.
      </p>

      {successPath && (
        <div className="flex items-center gap-2 rounded-lg border border-[color:var(--color-success-green-800)]/40 bg-[color:var(--color-success-green-950)]/20 px-3 py-2 text-xs text-[color:var(--color-success-green-300)]">
          <CheckCircle2 className="h-4 w-4 flex-shrink-0" />
          <span>Telemetry uploaded successfully</span>
        </div>
      )}
      {deleteMessage && (
        <div className="flex items-center gap-2 rounded-lg border border-app-border bg-app-surface/40 px-3 py-2 text-xs text-[color:var(--color-neutral-slate-200)]">
          <CheckCircle2 className="h-4 w-4 flex-shrink-0" />
          <span>{deleteMessage}</span>
        </div>
      )}

      <div className="rounded border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-contrast-dark)]/20 p-3 space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="text-xs font-semibold text-[color:var(--color-neutral-slate-200)]">
            Latest results
          </div>
          <Button
            variant="ghost"
            size="sm"
            className="h-6 px-2"
            onClick={() => {
              void refetchInsights();
            }}
           shape="square">
            Refresh
          </Button>
        </div>

        {insightsLoading && (
          <div className="flex items-center gap-2 text-xs text-app-muted-foreground">
            <Loader2 className="h-3 w-3 animate-spin" />
            Loading telemetry insights...
          </div>
        )}

        {insightsError && (
          <p className="text-xs text-app-danger">
            {insightsError instanceof Error
              ? insightsError.message
              : "Failed to load telemetry insights"}
          </p>
        )}

        {!insightsLoading && telemetryInsights && !telemetryInsights.exists && (
          <p className="text-xs text-app-muted-foreground">No telemetry insights yet.</p>
        )}

        {telemetryInsights?.exists && (
          <div className="grid gap-2 text-xs text-[color:var(--color-neutral-slate-300)]">
            <div className="flex items-center justify-between">
              <span>Last app session</span>
              <span className="text-[color:var(--color-neutral-slate-100)]">
                {telemetryInsights.last_session?.status
                  ? `${telemetryInsights.last_session.status} (${formatTimestamp(telemetryInsights.last_session.completed_at)})`
                  : "Unknown"}
              </span>
            </div>
            {telemetryInsights.last_session?.session_id && (
              <div className="text-[11px] text-[color:var(--color-neutral-slate-500)]">
                Session ID:{" "}
                <span className="font-mono text-[color:var(--color-neutral-slate-300)]">
                  {telemetryInsights.last_session.session_id}
                </span>
              </div>
            )}
            {telemetryInsights.last_smoke_test && (
              <div className="flex items-center justify-between">
                <span>Last smoke test</span>
                <span className="text-[color:var(--color-neutral-slate-100)]">
                  {telemetryInsights.last_smoke_test.status} (
                  {formatTimestamp(
                    telemetryInsights.last_smoke_test.completed_at ||
                      telemetryInsights.last_smoke_test.started_at,
                  )}
                  )
                </span>
              </div>
            )}
            {telemetryInsights.last_error && (
              <div className="rounded border border-[color:var(--color-warning-amber-900)]/40 bg-[color:var(--color-warning-amber-950)]/20 px-2 py-1 text-[11px] text-[color:var(--color-warning-amber-200)]">
                Last error: {telemetryInsights.last_error.event} -{" "}
                {telemetryInsights.last_error.message || "No message"} (
                {formatTimestamp(telemetryInsights.last_error.timestamp)})
              </div>
            )}
          </div>
        )}
      </div>

      <div className="rounded border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-contrast-dark)]/20 p-3 space-y-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="text-xs font-semibold text-[color:var(--color-neutral-slate-200)]">
            Uploaded telemetry
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="ghost"
              size="sm"
              className="h-6 px-2"
              onClick={() => {
                void refetchSummary();
              }}
             shape="square">
              Refresh
            </Button>
            {telemetrySummary?.exists && (
              <a
                className="text-xs text-[color:var(--color-primary-blue-300)] underline"
                href={getTelemetryDownloadUrl(scenarioName)}
                target="_blank"
                rel="noreferrer"
              >
                Download JSONL
              </a>
            )}
            {telemetrySummary?.exists && (
              <Button
                variant="outline"
                size="sm"
                className="h-6 px-2 text-[color:var(--color-warning-amber-200)] border-[color:var(--color-warning-amber-800)]/60 hover:bg-[color:var(--color-warning-amber-900)]/20"
                onClick={() => setConfirmDelete(true)}
                disabled={deleteMutation.isPending}
               shape="square">
                {deleteMutation.isPending ? "Deleting..." : "Delete telemetry"}
              </Button>
            )}
          </div>
        </div>

        {summaryLoading && (
          <div className="flex items-center gap-2 text-xs text-app-muted-foreground">
            <Loader2 className="h-3 w-3 animate-spin" />
            Loading telemetry summary...
          </div>
        )}

        {summaryError && (
          <p className="text-xs text-app-danger">
            {summaryError instanceof Error
              ? summaryError.message
              : "Failed to load telemetry summary"}
          </p>
        )}

        {!summaryLoading && telemetrySummary && !telemetrySummary.exists && (
          <p className="text-xs text-app-muted-foreground">No uploaded telemetry yet.</p>
        )}

        {telemetrySummary?.exists && (
          <div className="grid gap-2 text-xs text-[color:var(--color-neutral-slate-300)]">
            <div className="flex items-center justify-between">
              <span>Events</span>
              <span className="text-[color:var(--color-neutral-slate-100)]">
                {telemetrySummary.event_count ?? 0}
              </span>
            </div>
            <div className="flex items-center justify-between">
              <span>File size</span>
              <span className="text-[color:var(--color-neutral-slate-100)]">
                {formatBytes(telemetrySummary.file_size_bytes)}
              </span>
            </div>
            <div className="flex items-center justify-between">
              <span>Last upload</span>
              <span className="text-[color:var(--color-neutral-slate-100)]">
                {telemetrySummary.last_ingested_at
                  ? new Date(telemetrySummary.last_ingested_at).toLocaleString()
                  : "Unknown"}
              </span>
            </div>
            {telemetrySummary.file_path && (
              <div className="text-[11px] text-[color:var(--color-neutral-slate-500)]">
                Server file:{" "}
                <span className="font-mono text-[color:var(--color-neutral-slate-300)]">
                  {telemetrySummary.file_path}
                </span>
              </div>
            )}
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 px-2"
                onClick={() => {
                  setShowTail((prev) => !prev);
                }}
               shape="square">
                {showTail
                  ? "Hide telemetry"
                  : `View last ${String(tailLimit)} events`}
              </Button>
              {showTail && (
                <>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-7 px-2"
                    onClick={() => {
                      setShowErrorsOnly((prev) => !prev);
                    }}
                   shape="square">
                    {showErrorsOnly ? "Show all events" : "Show errors only"}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-7 px-2"
                    onClick={() => {
                      void refetchTail();
                    }}
                   shape="square">
                    Refresh events
                  </Button>
                </>
              )}
            </div>
          </div>
        )}

        {showTail && telemetrySummary?.exists && (
          <div className="mt-2 max-h-72 space-y-2 overflow-auto rounded border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/40 p-2">
            <div className="flex items-center justify-between text-[11px] text-app-muted-foreground">
              <span>
                Showing last {tailLimit} events
                {telemetryTail?.total_lines
                  ? ` (of ${String(telemetryTail.total_lines)})`
                  : ""}
              </span>
              {tailLoading && <Loader2 className="h-3 w-3 animate-spin" />}
            </div>
            {tailError && (
              <p className="text-xs text-app-danger">
                {tailError instanceof Error
                  ? tailError.message
                  : "Failed to load telemetry entries"}
              </p>
            )}
            {!tailLoading &&
              telemetryTail?.entries &&
              filteredEntries.length === 0 && (
                <p className="text-xs text-app-muted-foreground">
                  {showErrorsOnly
                    ? "No error events found."
                    : "No telemetry entries found."}
                </p>
              )}
            {filteredEntries.length > 0 && (
              <ul className="space-y-2">
                {filteredEntries.map((entry, index) => (
                  <li
                    key={`${String(index)}-${entry.raw.slice(0, 16)}`}
                    className="rounded border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-contrast-dark)]/30 p-2 text-xs text-[color:var(--color-neutral-slate-300)]"
                  >
                    <div>{formatTailEntry(entry)}</div>
                    {entry.error && (
                      <div className="mt-1 text-[11px] text-[color:var(--color-warning-amber-300)]">
                        Parse error: {entry.error}
                      </div>
                    )}
                    <details className="mt-1">
                      <summary className="cursor-pointer text-[11px] text-app-muted-foreground">
                        Raw
                      </summary>
                      <pre className="mt-1 overflow-x-auto rounded bg-[color:var(--color-contrast-dark)]/40 p-2 text-[10px] text-app-muted-foreground">
                        {entry.raw}
                      </pre>
                    </details>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>

      {/* Path guide - collapsible */}
      <div className="rounded border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-contrast-dark)]/20 p-2">
        <button
          onClick={() => {
            setShowPaths((prev) => !prev);
          }}
          className="flex items-center justify-between w-full text-xs text-app-muted-foreground hover:text-[color:var(--color-neutral-slate-300)]"
        >
          <span>Where is the file?</span>
          {showPaths ? (
            <ChevronUp className="h-3 w-3" />
          ) : (
            <ChevronDown className="h-3 w-3" />
          )}
        </button>
        {showPaths && (
          <ul className="mt-2 space-y-1.5">
            {telemetryPaths.map(({ os, path }) => (
              <li
                key={os}
                className="flex flex-wrap items-center gap-2 text-xs"
              >
                <span className="font-medium text-[color:var(--color-neutral-slate-300)] w-16">{os}:</span>
                <code className="flex-1 rounded bg-app-surface/60 px-1.5 py-0.5 text-[11px] text-app-muted-foreground truncate">
                  {path}
                </code>
                <Button
                  variant="outline"
                  size="sm"
                  className="h-5 px-1.5 gap-1"
                  aria-label={`Copy ${os} telemetry path`}
                  onClick={() => {
                    void handleCopyPath(path);
                  }}
                 shape="square">
                  {copiedPath === path ? (
                    <Check className="h-3 w-3 text-[color:var(--color-success-green-400)]" />
                  ) : (
                    <Copy className="h-3 w-3" />
                  )}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {/* File picker and upload */}
      <div className="flex flex-wrap items-center gap-2">
        <input
          type="file"
          accept=".jsonl,.json,.txt"
          className="flex-1 min-w-[200px] h-11 w-full rounded-lg border border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-contrast-light)]/5 px-4 py-2 text-base text-app-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[color:var(--color-contrast-light)]/50 disabled:cursor-not-allowed disabled:opacity-50 md:text-sm"
          aria-label="Telemetry file"
          onChange={(event) => {
            handleFileChange(event.target.files);
          }}
        />
        <Button
          size="sm"
          className="gap-1.5"
          disabled={!selectedFile || uploadMutation.isPending}
          onClick={() => {
            uploadMutation.mutate();
          }}
         shape="square">
          {uploadMutation.isPending ? (
            <>
              <Loader2 className="h-3 w-3 animate-spin" />
              Uploading...
            </>
          ) : (
            <>
              <UploadCloud className="h-3 w-3" />
              Upload
            </>
          )}
        </Button>
      </div>

      {selectedFile && (
        <p className="text-xs text-[color:var(--color-neutral-slate-500)]">Selected: {selectedFile.name}</p>
      )}

      {error && <p className="text-xs text-app-danger">{error}</p>}

      {/* Example format - very compact */}
      <details className="text-xs">
        <summary className="text-[color:var(--color-neutral-slate-500)] cursor-pointer hover:text-app-muted-foreground">
          Expected format
        </summary>
        <pre className="mt-1 overflow-x-auto rounded bg-[color:var(--color-contrast-dark)]/40 p-2 text-[10px] text-app-muted-foreground">
          {generateExampleEvent()}
        </pre>
      </details>
      <AlertDialog open={confirmDelete} title="Delete uploaded telemetry?" description="Delete uploaded telemetry? This cannot be undone." destructive busy={deleteMutation.isPending} onCancel={() => setConfirmDelete(false)} onConfirm={() => { deleteMutation.mutate(); setConfirmDelete(false); }} confirmLabel="Delete telemetry" />
    </div>
  );
}

function formatTailEntry(entry: TelemetryTailEntry): string {
  if (entry.event) {
    return formatEventPreview(entry.event);
  }
  return "Unparsed telemetry line";
}

const ERROR_EVENTS = new Set([
  "startup_error",
  "bundled_runtime_failed",
  "runtime_error",
  "dependency_unreachable",
  "smoke_test_failed",
  "migration_failed",
  "asset_missing",
  "asset_checksum_mismatch",
  "asset_size_exceeded",
  "secrets_missing",
  "runtime_secrets_missing",
  "service_not_ready",
]);

function isErrorEntry(entry: TelemetryTailEntry): boolean {
  const event = entry.event;
  if (!event) {
    return false;
  }
  if (event.level === "error") {
    return true;
  }
  if (typeof event.event === "string" && ERROR_EVENTS.has(event.event)) {
    return true;
  }
  return false;
}

function formatTimestamp(value?: string): string {
  if (!value) {
    return "Unknown";
  }
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) {
    return value;
  }
  return parsed.toLocaleString();
}
