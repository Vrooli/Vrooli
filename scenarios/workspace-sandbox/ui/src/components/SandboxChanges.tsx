import { Profiler, memo, useState, useMemo, useRef, useEffect } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  FileDiff,
  FilePlus,
  FileX,
  FileCode,
  Plus,
  Minus,
  Loader2,
  ChevronDown,
  ChevronRight,
  Check,
  X,
} from "lucide-react";
import { Card, CardHeader, CardTitle, CardContent } from "@vrooli/react-component-library/Card/1";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { ScrollArea } from "./ui/scroll-area";
import { ViewModeSelector } from "./ViewModeSelector";
import type { DiffResult, ViewMode, AnnotatedLine } from "../lib/api";
import { splitPath } from "../lib/utils";
import { SELECTORS } from "../consts/selectors";
import {
  highlightCode,
  getLanguageFromPath,
  type HighlightToken,
  type HighlightedLine,
} from "../lib/highlighter";
import { onProfilerRender } from "../lib/profiler";

import { DiffViewer } from "@vrooli/react-component-library/DiffViewer/1";
import { sandboxPatch, type SandboxFile, type HunkSelection } from "../lib/sandboxPatch";

interface SandboxChangesProps {
  diff?: DiffResult;
  isLoading: boolean;
  error?: Error | null;
  onApproveFile?: (fileId: string) => void;
  onRejectFile?: (fileId: string) => void;
  showFileActions?: boolean;
  showHunkSelection?: boolean;
  selectedHunks?: HunkSelection[];
  onHunkSelectionChange?: (hunks: HunkSelection[]) => void;
  // View mode props
  viewMode?: ViewMode;
  onViewModeChange?: (mode: ViewMode) => void;
  /** Callback for empty-state CTA (e.g. navigate to sandbox list on mobile) */
  onEmptyAction?: () => void;
  /** Label for the empty-state CTA button */
  emptyActionLabel?: string;
}

// Hook for async syntax highlighting
function useHighlighting(content: string | undefined, filePath: string | undefined) {
  const [highlightedLines, setHighlightedLines] = useState<HighlightedLine[] | null>(null);
  useEffect(() => {
    setHighlightedLines(null);
    if (!content || !filePath) return;
    let cancelled = false;
    highlightCode(content, getLanguageFromPath(filePath))
      .then(lines => { if (!cancelled) setHighlightedLines(lines); })
      .catch(() => { /* Plain source is already visible. */ });
    return () => { cancelled = true; };
  }, [content, filePath]);

  return highlightedLines;
}

// Renders syntax-highlighted tokens
function HighlightedTokens({ tokens }: { tokens: HighlightToken[] }) {
  return (
    <>
      {tokens.map((token, i) => (
        <span
          key={i}
          style={{ color: token.color }}
          className={token.fontStyle === "italic" ? "italic" : token.fontStyle === "bold" ? "font-bold" : ""}
        >
          {token.content}
        </span>
      ))}
    </>
  );
}

// Renders a single line with syntax highlighting and optional change marker
interface HighlightedCodeLineProps {
  lineNumber: number;
  tokens?: HighlightToken[];
  content: string;
  change?: "" | "added" | "deleted";
  showChangeMarker?: boolean;
}

function HighlightedCodeLine({
  lineNumber,
  tokens,
  content,
  change,
  showChangeMarker = false,
}: HighlightedCodeLineProps) {
  let bgColor = "";
  let markerColor = "text-slate-600";

  if (change === "added") {
    bgColor = "bg-emerald-950/30";
    markerColor = "text-emerald-400";
  } else if (change === "deleted") {
    bgColor = "bg-red-950/30";
    markerColor = "text-red-400";
  }

  return (
    <div className={`flex font-mono text-xs ${bgColor}`} data-testid={SELECTORS.diffLine}>
      {showChangeMarker && (
        <span className={`w-6 flex-shrink-0 text-center select-none ${markerColor}`}>
          {change === "added" ? "+" : change === "deleted" ? "-" : " "}
        </span>
      )}
      <span className="w-10 flex-shrink-0 text-right pr-2 text-slate-600 select-none">
        {lineNumber > 0 ? lineNumber : ""}
      </span>
      <pre className="flex-1 px-2 py-0.5 whitespace-pre overflow-x-auto text-slate-300">
        {tokens ? <HighlightedTokens tokens={tokens} /> : content || " "}
      </pre>
    </div>
  );
}

function FileSource({ content, annotations, highlightedLines }: {
  content: string;
  annotations?: AnnotatedLine[];
  highlightedLines: HighlightedLine[] | null;
}) {
  const lines = useMemo(() => annotations ?? content.split("\n").map((content, i): AnnotatedLine =>
    ({ number: i + 1, content })), [content, annotations]);
  const tokens = useMemo(() => new Map(highlightedLines?.map(line => [line.lineNumber, line.tokens])), [highlightedLines]);
  return (
    <VirtualizedLineList
      testId={annotations ? "full-file-content" : "source-content"}
      count={lines.length}
      renderLine={index => {
        const line = lines[index];
        return <HighlightedCodeLine lineNumber={line.number} tokens={tokens.get(line.number)}
          content={line.content} change={line.change} showChangeMarker={!!annotations} />;
      }}
    />
  );
}

// Virtualizes a sequence of HighlightedCodeLine rows. The container is the
// scroll parent (height: 100%); the inner spacer div is sized to the total
// virtualized height so the scrollbar reflects full content extent. Only the
// rows in the visible window mount — large markdown / source files no longer
// emit thousands of DOM nodes. See F7.
const VIRTUAL_ROW_HEIGHT = 20; // 16px code line plus 2px of padding per side
const VIRTUAL_OVERSCAN = 12;   // ~half a viewport of pre-rendered rows

interface VirtualizedLineListProps {
  testId: string;
  count: number;
  renderLine: (index: number) => React.ReactNode;
}

function VirtualizedLineList({ testId, count, renderLine }: VirtualizedLineListProps) {
  const parentRef = useRef<HTMLDivElement | null>(null);
  const virtualizer = useVirtualizer({
    count,
    getScrollElement: () => parentRef.current,
    estimateSize: () => VIRTUAL_ROW_HEIGHT,
    overscan: VIRTUAL_OVERSCAN,
  });

  return (
    <div
      ref={parentRef}
      data-testid={testId}
      className="max-h-96 overflow-auto"
    >
      <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
        {virtualizer.getVirtualItems().map((vRow) => (
          <div
            key={vRow.key}
            className="absolute inset-x-0 top-0"
            style={{ transform: `translateY(${vRow.start}px)` }}
          >
            {renderLine(vRow.index)}
          </div>
        ))}
      </div>
    </div>
  );
}

interface FileDiffSectionProps {
  file: SandboxFile;
  onApprove?: () => void;
  onReject?: () => void;
  showActions?: boolean;
  selected: HunkSelection[];
  onSelect?: (ranges: HunkSelection[]) => void;
  // View mode props
  viewMode?: ViewMode;
  fullContent?: string;
  annotatedLines?: AnnotatedLine[];
}

function FileDiffSection({
  file,
  onApprove,
  onReject,
  showActions,
  selected,
  onSelect,
  viewMode = "diff",
  fullContent,
  annotatedLines,
}: FileDiffSectionProps) {
  const [expanded, setExpanded] = useState(true);
  const { change: fileChange, ranges, patch } = file;
  const { hunks, status } = patch.files[0];
  const selectable = onSelect && ranges.length > 0;
  const allSelected = selected.length === ranges.length;

  // Get syntax highlighting for full_diff and source modes
  const highlightedLines = useHighlighting(
    viewMode !== "diff" ? fullContent : undefined,
    viewMode !== "diff" ? file.path : undefined
  );

  const changeIcon = {
    added: <FilePlus className="h-4 w-4 text-emerald-400" />,
    modified: <FileCode className="h-4 w-4 text-blue-400" />,
    deleted: <FileX className="h-4 w-4 text-red-400" />,
  };

  const changeBadge = {
    added: "success" as const,
    modified: "info" as const,
    deleted: "danger" as const,
  };

  const acceptanceBadge = (() => {
    const status = fileChange?.acceptance?.status;
    if (!status) return null;
    switch (status) {
      case "accepted":
        return { label: "accepted", tone: "success" as const };
      case "ignored":
        return { label: "ignored", tone: "warning" as const };
      case "denied":
        return { label: "denied", tone: "danger" as const };
      case "binary_ignored":
        return { label: "binary", tone: "warning" as const };
      default:
        return null;
    }
  })();

  return (
    <div
      className="border border-slate-800 rounded-lg mb-3 overflow-hidden"
      data-testid={SELECTORS.diffFileItem}
      data-file-path={file.path}
    >
      {/* File header */}
      <div
        className="flex items-center gap-2 px-3 py-2 bg-slate-800/30 cursor-pointer hover:bg-slate-800/50 transition-colors"
        onClick={() => setExpanded(!expanded)}
      >
        {/* File-level selection checkbox */}
        {selectable && (
          <label
            className="flex items-center cursor-pointer"
            onClick={(e) => e.stopPropagation()}
            data-testid={`file-checkbox-${fileChange?.id || file.path}`}
          >
            <input
              aria-label={`Select file ${file.path}`}
              ref={node => { if (node) node.indeterminate = selected.length > 0 && !allSelected; }}
              type="checkbox"
              checked={allSelected}
              onChange={() => onSelect(allSelected ? [] : ranges)}
              className="w-4 h-4 rounded border-slate-600 bg-slate-800 text-emerald-500 focus:ring-emerald-500 focus:ring-offset-0 cursor-pointer"
            />
          </label>
        )}
        {expanded ? (
          <ChevronDown className="h-4 w-4 text-slate-500" />
        ) : (
          <ChevronRight className="h-4 w-4 text-slate-500" />
        )}
        {changeIcon[file.changeType]}
        <div className="flex flex-col min-w-0 flex-1">
          <span className="font-mono text-xs text-slate-200 truncate" data-testid="diff-file-name">
            {splitPath(file.path).file}
          </span>
          <span className="font-mono text-[10px] text-slate-500 truncate" data-testid="diff-file-dir">
            {splitPath(file.path).dir}
          </span>
        </div>

        {/* Show hunk selection count when in selection mode */}
        {selectable && (
          <span className="text-xs text-slate-500">
            {selected.length}/{ranges.length} hunks
          </span>
        )}

        <Badge tone={changeBadge[file.changeType]} className="text-[10px]">
          {file.changeType}
        </Badge>
        {acceptanceBadge && (
          <Badge tone={acceptanceBadge.tone} className="text-[10px]">
            {acceptanceBadge.label}
          </Badge>
        )}

        {/* File-level approval status */}
        {fileChange?.approvalStatus === "approved" && (
          <Check className="h-4 w-4 text-emerald-400" />
        )}
        {fileChange?.approvalStatus === "rejected" && (
          <X className="h-4 w-4 text-red-400" />
        )}

        {/* File actions */}
        {showActions && fileChange?.approvalStatus === "pending" && (
          <div className="flex gap-1" onClick={(e) => e.stopPropagation()}>
            {onApprove && (
              <button
                className="p-1 rounded hover:bg-emerald-900/50 transition-colors"
                onClick={onApprove}
                title="Approve file"
              >
                <Check className="h-3.5 w-3.5 text-emerald-400" />
              </button>
            )}
            {onReject && (
              <button
                className="p-1 rounded hover:bg-red-900/50 transition-colors"
                onClick={onReject}
                title="Reject file"
              >
                <X className="h-3.5 w-3.5 text-red-400" />
              </button>
            )}
          </div>
        )}
      </div>

      {/* File content */}
      {expanded && (
        <div data-testid={SELECTORS.diffContent}>
          {viewMode === "diff" && (
            <>
              {selectable && ranges.map(range => {
                const checked = selected.some(h => h.hunkIndex === range.hunkIndex);
                return (
                  <div key={range.hunkIndex} data-testid={SELECTORS.diffHunk(range.hunkIndex)}>
                    <label className="flex items-center gap-2 px-3 py-1 font-mono text-xs" data-testid={`hunk-checkbox-${range.hunkIndex}`}>
                      <input type="checkbox" checked={checked} onChange={() => onSelect(checked
                        ? selected.filter(h => h.hunkIndex !== range.hunkIndex)
                        : [...selected, range])} />
                      {hunks[range.hunkIndex].header}
                    </label>
                  </div>
                );
              })}
              <DiffViewer mode="unified" patch={patch} />
              {!hunks.length && status !== "binary" && (
                <p className="px-3 py-4 text-xs text-center">
                  {file.changeType === "added" ? "New empty file" : file.changeType === "deleted" ? "File deleted" : "No changes in this file"}
                </p>
              )}
            </>
          )}
          {viewMode !== "diff" && (annotatedLines || fullContent != null) && (
            <FileSource content={fullContent ?? ""} annotations={viewMode === "full_diff" ? annotatedLines : undefined}
              highlightedLines={highlightedLines} />
          )}

          {/* No content available for non-diff modes */}
          {viewMode !== "diff" && fullContent == null && !annotatedLines && (
            <div className="px-3 py-4 text-xs text-slate-500 text-center">
              {file.changeType === "deleted"
                ? "File was deleted"
                : "Content not available (binary file?)"}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

export function SandboxChanges(props: SandboxChangesProps) {
  return (
    <Profiler id="SandboxChanges" onRender={onProfilerRender}>
      <SandboxChangesImpl {...props} />
    </Profiler>
  );
}

const SandboxChangesImpl = memo(SandboxChangesImplInner);

function SandboxChangesImplInner({
  diff,
  isLoading,
  error: loadError,
  onApproveFile,
  onRejectFile,
  showFileActions = false,
  showHunkSelection = false,
  selectedHunks = [],
  onHunkSelectionChange,
  viewMode: requestedMode = "diff",
  onViewModeChange,
  onEmptyAction,
  emptyActionLabel,
}: SandboxChangesProps) {
  const viewMode = showHunkSelection ? "diff" : requestedMode;
  const { files: parsedFiles, error: parseError } = useMemo(() => sandboxPatch(diff), [diff]);
  const error = loadError ?? parseError;
  const allRanges = useMemo(() => parsedFiles.flatMap(file => file.ranges), [parsedFiles]);
  const allSelected = allRanges.length > 0 && selectedHunks.length === allRanges.length;
  const hasChanges = parsedFiles.length > 0 || (diff?.files && diff.files.length > 0);

  return (
    <Card className="h-full flex flex-col" data-testid={SELECTORS.diffViewer}>
      <CardHeader className="flex-row items-center justify-between space-y-0 py-3">
        <CardTitle className="flex items-center gap-2">
          <FileDiff className="h-4 w-4 text-slate-500" />
          Changes
        </CardTitle>

        <div className="flex items-center gap-3">
          {/* View mode selector */}
          {onViewModeChange && diff && hasChanges && (
            <ViewModeSelector
              mode={viewMode}
              onChange={onViewModeChange}
              disabled={showHunkSelection}
              compact={true}
            />
          )}

        {diff && hasChanges && (
          <div className="flex flex-wrap items-center gap-2 sm:gap-3" data-testid={SELECTORS.diffStats}>
            {/* Bulk select controls */}
            {showHunkSelection && onHunkSelectionChange && allRanges.length > 0 && (
              <>
                <button
                  className="text-xs px-2 py-1 rounded hover:bg-slate-800"
                  onClick={() => onHunkSelectionChange(allSelected ? [] : allRanges)}
                  data-testid="select-all-button"
                >
                  {allSelected ? "Deselect All" : "Select All"}
                </button>
                {selectedHunks.length > 0 && (
                  <span className="text-xs text-emerald-500">
                    {selectedHunks.length} hunks selected
                  </span>
                )}
                <span className="text-slate-700">|</span>
              </>
            )}
            {/* R5: Compact stats that don't clip on narrow screens */}
            <span className="flex items-center gap-1 text-xs text-emerald-500 whitespace-nowrap">
              <Plus className="h-3 w-3" />
              {diff.stats.linesAdded}
            </span>
            <span className="flex items-center gap-1 text-xs text-red-500 whitespace-nowrap">
              <Minus className="h-3 w-3" />
              {diff.stats.linesRemoved}
            </span>
            <span className="text-xs text-slate-500 whitespace-nowrap">
              {diff.files?.length || parsedFiles.length} files
            </span>
          </div>
        )}
        </div>
      </CardHeader>

      <CardContent className="flex-1 p-0 overflow-hidden">
        <ScrollArea className="h-full px-3 py-3">
          {/* Loading State */}
          {isLoading && (
            <div className="flex items-center justify-center py-12" data-testid={SELECTORS.diffLoading}>
              <Loader2 className="h-6 w-6 animate-spin text-slate-500" />
            </div>
          )}

          {/* Error State */}
          {error && !isLoading && (
            <div className="flex flex-col items-center justify-center py-12 text-center px-4" data-testid={SELECTORS.diffError}>
              <p className="text-sm text-red-400">{error.message}</p>
            </div>
          )}

          {/* Empty State - No changes */}
          {!isLoading && !error && diff && !hasChanges && (
            <div className="flex flex-col items-center justify-center py-12 text-center" data-testid={SELECTORS.diffEmpty}>
              <FileDiff className="h-10 w-10 text-slate-700 mb-4" />
              <p className="text-sm text-slate-400">No changes detected</p>
              <p className="text-xs text-slate-500 mt-1">
                The sandbox has no file modifications
              </p>
            </div>
          )}

          {/* Empty State - No diff loaded */}
          {!isLoading && !error && !diff && (
            <div className="flex flex-col items-center justify-center py-12 text-center" data-testid={SELECTORS.diffEmpty}>
              <FileDiff className="h-10 w-10 text-slate-700 mb-4" />
              <p className="text-sm text-slate-400">Select a sandbox to view changes</p>
              <p className="text-xs text-slate-500 mt-1">
                Click on a sandbox from the list
              </p>
              {onEmptyAction && (
                <button
                  type="button"
                  onClick={onEmptyAction}
                  className="mt-4 text-xs text-emerald-400 hover:text-emerald-300 transition-colors"
                  data-testid="diff-empty-action"
                >
                  {emptyActionLabel ?? "Go to Sandboxes"}
                </button>
              )}
            </div>
          )}

          {/* Diff content */}
          {!isLoading && !error && diff && hasChanges && (
            <div data-testid={SELECTORS.diffFileList}>
              {parsedFiles.map((file) => {
                const { change, path } = file;
                const fileViewData = diff.fileContents?.[path];
                return (
                  <FileDiffSection
                    key={path}
                    file={file}
                    showActions={showFileActions}
                    onApprove={change && onApproveFile ? () => onApproveFile(change.id) : undefined}
                    onReject={change && onRejectFile ? () => onRejectFile(change.id) : undefined}
                    selected={selectedHunks.filter(h => h.fileId === change?.id)}
                    onSelect={showHunkSelection && onHunkSelectionChange ? ranges =>
                      onHunkSelectionChange([...selectedHunks.filter(h => h.fileId !== change?.id), ...ranges]) : undefined}
                    // View mode props
                    viewMode={viewMode}
                    fullContent={fileViewData?.fullContent}
                    annotatedLines={fileViewData?.annotatedLines}
                  />
                );
              })}
            </div>
          )}
        </ScrollArea>
      </CardContent>
    </Card>
  );
}
