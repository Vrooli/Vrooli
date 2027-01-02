import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { DataTable, type DataTableColumn } from "@vrooli/react-component-library/DataTable/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useRef, useEffect, useState } from "react";
import {
  Terminal,
  Copy,
  Check,
  ArrowDown,
  FileText,
} from "lucide-react";
import { getLogLevelInfo } from "../../../hooks/useLiveState";
import { cn } from "../../../lib/utils";
import type { LogEntry } from "../../../lib/api";

interface LogViewerProps {
  logs: LogEntry[];
  total: number;
  sources: string[];
}

const columns: DataTableColumn<LogEntry>[] = [
  {
    id: "timestamp",
    header: "Timestamp",
    accessor: log => <span className="whitespace-nowrap text-[color:var(--color-neutral-slate-500)]">{formatLogTimestamp(log.timestamp)}</span>,
    className: "font-mono",
    mobileHidden: true,
  },
  {
    id: "level",
    header: "Level",
    accessor: log => {
      const levelInfo = getLogLevelInfo(log.level);
      return <span className={cn("inline-block rounded px-1.5 py-0.5 text-[10px] font-medium uppercase", levelInfo.color, levelInfo.bg)}>{log.level}</span>;
    },
  },
  { id: "source", header: "Source", accessor: log => <span className="whitespace-nowrap text-[color:var(--color-accent-purple-400)]">{log.source}</span> },
  { id: "message", header: "Message", accessor: log => <LogMessage message={log.message} />, className: "break-all" },
];

export function LogViewer({ logs, total, sources }: LogViewerProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [autoScroll, setAutoScroll] = useState(true);
  const [copied, setCopied] = useState(false);

  // Auto-scroll to bottom when new logs arrive
  useEffect(() => {
    if (autoScroll && containerRef.current) {
      containerRef.current.scrollTop = containerRef.current.scrollHeight;
    }
  }, [logs, autoScroll]);

  const handleScroll = () => {
    if (containerRef.current) {
      const { scrollTop, scrollHeight, clientHeight } = containerRef.current;
      const isAtBottom = scrollHeight - scrollTop - clientHeight < 50;
      setAutoScroll(isAtBottom);
    }
  };

  const handleCopyLogs = async () => {
    const text = logs.map(l => `[${l.timestamp}] [${l.level}] [${l.source}] ${l.message}`).join("\n");
    await navigator.clipboard.writeText(text);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  const scrollToBottom = () => {
    if (containerRef.current) {
      containerRef.current.scrollTop = containerRef.current.scrollHeight;
      setAutoScroll(true);
    }
  };

  if (logs.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center py-12 text-[color:var(--color-neutral-slate-400)]">
        <Terminal className="h-12 w-12 mb-4 opacity-50" />
        <p className="text-sm">No logs available</p>
        <p className="text-xs text-[color:var(--color-neutral-slate-500)] mt-1">
          Logs will appear once the deployment is running
        </p>
      </div>
    );
  }

  return (
    <div className="space-y-3">
      {/* Log stats header */}
      <div className="flex items-center justify-between px-3 py-2 rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-900)]/50">
        <div className="flex items-center gap-4 text-xs text-[color:var(--color-neutral-slate-400)]">
          <span className="flex items-center gap-1">
            <FileText className="h-3 w-3" />
            {total} lines
          </span>
          <span className="text-[color:var(--color-neutral-slate-600)]">|</span>
          <span>
            Sources: {sources.length > 0 ? sources.join(", ") : "none"}
          </span>
        </div>

        <div className="flex items-center gap-2">
          {/* Copy button */}
          <RclButton
            onClick={handleCopyLogs}
            className={cn(
              "flex items-center gap-1.5 px-2 py-1 rounded text-xs transition-colors",
              "border border-[color:var(--color-contrast-light)]/10 hover:bg-[color:var(--color-contrast-light)]/5",
              copied && "text-[color:var(--color-success-emerald-400)] border-[color:var(--color-success-emerald-500)]/30"
            )}
          >
            {copied ? (
              <>
                <Check className="h-3 w-3" />
                Copied
              </>
            ) : (
              <>
                <Copy className="h-3 w-3" />
                Copy
              </>
            )}
          </RclButton>

          {/* Scroll to bottom button (only show when not at bottom) */}
          {!autoScroll && (
            <RclButton
              onClick={scrollToBottom}
              className="flex items-center gap-1.5 px-2 py-1 rounded text-xs transition-colors border border-[color:var(--color-primary-blue-500)]/30 bg-[color:var(--color-primary-blue-500)]/10 text-[color:var(--color-primary-blue-400)] hover:bg-[color:var(--color-primary-blue-500)]/20"
            >
              <ArrowDown className="h-3 w-3" />
              Latest
            </RclButton>
          )}
        </div>
      </div>

      {/* Log container */}
      <div
        ref={containerRef}
        onScroll={handleScroll}
        className="h-[500px] overflow-y-auto rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-950)] font-mono text-xs"
      >
        <DataTable
          rows={logs}
          columns={columns}
          getRowKey={(_, index) => String(index)}
          caption="Deployment logs"
          hideQueryControls
          hideDensityControl
          defaultDensity="compact"
          className="font-mono text-xs"
        />
      </div>

      {/* Auto-scroll indicator */}
      <div className="flex items-center justify-end gap-2 text-xs text-[color:var(--color-neutral-slate-500)]">
        <label className="flex items-center gap-2 cursor-pointer">
          <RclCheckbox
            checked={autoScroll}
            onChange={(e) => setAutoScroll(e.target.checked)}
            className="rounded border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-800)] text-[color:var(--color-primary-blue-500)]"
          />
          Auto-scroll to latest
        </label>
      </div>
    </div>
  );
}

// Format log timestamp for display
function formatLogTimestamp(timestamp: string): string {
  try {
    const date = new Date(timestamp);
    if (isNaN(date.getTime())) {
      return timestamp; // Return as-is if not a valid date
    }
    return date.toISOString().slice(11, 23); // HH:mm:ss.SSS
  } catch {
    return timestamp;
  }
}

// Log message with syntax highlighting for common patterns
function LogMessage({ message }: { message: string }) {
  // Highlight HTTP methods
  const parts = message.split(/(\b(?:GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)\b)/g);

  // Highlight numbers
  const highlightNumbers = (text: string) => {
    return text.split(/(\d+(?:\.\d+)?(?:ms|s|m|h|MB|GB|KB|B)?)/g).map((part, i) => {
      if (/^\d+(?:\.\d+)?(?:ms|s|m|h|MB|GB|KB|B)?$/.test(part)) {
        return (
          <span key={i} className="text-[color:var(--color-warning-amber-400)]">
            {part}
          </span>
        );
      }
      return part;
    });
  };

  // Highlight URLs and paths
  const highlightPaths = (text: string) => {
    return text.split(/((?:\/[\w\-\.]+)+|https?:\/\/[^\s]+)/g).map((part, i) => {
      if (part.startsWith("/") || part.startsWith("http")) {
        return (
          <span key={i} className="text-[color:var(--color-info-cyan-400)]">
            {part}
          </span>
        );
      }
      return highlightNumbers(part);
    });
  };

  return (
    <>
      {parts.map((part, i) => {
        if (/^(?:GET|POST|PUT|DELETE|PATCH|HEAD|OPTIONS)$/.test(part)) {
          return (
            <span key={i} className="text-[color:var(--color-success-emerald-400)] font-medium">
              {part}
            </span>
          );
        }
        return <span key={i}>{highlightPaths(part)}</span>;
      })}
    </>
  );
}
