import { StagedSafetyBadge } from "./PushSafetyIndicators";
import {
  memo,
  useContext,
} from "react";
import {
  Trash2,
  EyeOff,
  Binary,
  Loader2,
  MoreVertical,
  Square,
  CheckSquare,
  BarChart3,
} from "lucide-react";
import { useLongPress } from "../hooks";
import { MobileContext, type FileRowProps } from "./FileListTypes";
import { runHue } from "../lib/runAttribution";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { compactCount } from "../lib/utils";

export const FileRow = memo(function FileRow({
  file,
  displayPath,
  badge,
  isSelected,
  isStaged,
  canDiscard,
  isLoading,
  isDiscarding,
  isIgnoring,
  isBinary,
  lineStats,
  compactActions,
  runAttribution,
  onOpenRun,
  itemTestId,
  actionTestId,
  discardTestId,
  ignoreTestId,
  actionIcon,
  actionLabel,
  onSelectFile,
  onAction,
  onDiscard,
  onConfirmDiscard,
  onIgnore,
  onConfirmIgnore,
  confirmingDiscard,
  confirmingIgnore,
  resolvedGroups,
  onOpenMobileActions,
  onContextMenu,
  selectionMode = false,
  mobileSelectionMode,
  onLongPress,
  onMobileTap,
  onViewMetrics,
  category,
}: FileRowProps) {
  const isMobile = useContext(MobileContext);
  const isConfirmingIgnore = confirmingIgnore === file;
  const isConfirmingDiscard = confirmingDiscard === file;
  const showActionButtons = !(isConfirmingIgnore || isConfirmingDiscard) && !selectionMode;

  const longPressHandlers = useLongPress({
    onLongPress: () => {
      if (mobileSelectionMode) {
        onMobileTap?.(file, isStaged, "range");
      } else {
        onLongPress?.(file, isStaged);
      }
    },
    onTap: () => {
      if (mobileSelectionMode) {
        onMobileTap?.(file, isStaged, "toggle");
      }
      // When not in selection mode, tap is handled by onClick
    },
  });

  const path = displayPath ?? file;
  const split = path.lastIndexOf("/");
  const folder = path.length > 23 && split > 0 ? path.slice(0, split) : "";
  const name = path.slice(split + 1);
  const touchProps = isMobile && onLongPress ? longPressHandlers : {};

  return (
    <li
      className={`group w-full flex items-center gap-2 rounded cursor-pointer transition-colors min-w-0 overflow-hidden select-none ${
        isMobile ? "px-2 py-1.5" : "px-2 py-1"
      } ${
        selectionMode && isSelected
          ? "bg-blue-900/30 ring-1 ring-blue-500/30 text-slate-100"
          : isSelected
            ? "bg-slate-700/50 text-slate-100"
            : "hover:bg-app-surface-muted/50 active:bg-slate-700/50 text-slate-300"
      }`}
      data-testid={itemTestId}
      data-file-path={file}
      onClick={(event) => {
        // In mobile selection mode, taps are handled by useLongPress onTap
        if (isMobile && mobileSelectionMode) return;
        onSelectFile(file, isStaged, event);
      }}
      onContextMenu={onContextMenu ? (e) => {
        e.preventDefault();
        onContextMenu(file, e);
      } : undefined}
      {...touchProps}
    >
      {selectionMode && (mobileSelectionMode ? (
        <span className="flex-shrink-0 checkbox-appear" aria-hidden="true">
          {isSelected ? <CheckSquare className="h-5 w-5 text-blue-400" /> : <Square className="h-5 w-5 text-slate-500" />}
        </span>
      ) : (
        <button
          type="button"
          role="checkbox"
          aria-checked={isSelected}
          aria-label={`Select ${file}`}
          className="flex h-6 w-6 flex-shrink-0 items-center justify-center rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-app-primary"
          onClick={(event) => {
            event.stopPropagation();
            onSelectFile(file, isStaged, event as unknown as React.MouseEvent<HTMLLIElement>);
          }}
        >
          {isSelected ? <CheckSquare className="h-5 w-5 text-blue-400" /> : <Square className="h-5 w-5 text-slate-500" />}
        </button>
      ))}
      {runAttribution ? (
        <button
          type="button"
          className="h-full w-[3px] shrink-0 self-stretch cursor-pointer border-0 p-0"
          style={{ backgroundColor: runHue(runAttribution.runId) }}
          aria-label={`Show agent run ${runAttribution.runId}`}
          title={`Show agent run ${runAttribution.runId}`}
          onClick={(event) => {
            event.stopPropagation();
            onOpenRun?.(runAttribution.runId);
          }}
        />
      ) : (
        <span className="h-full w-[3px] shrink-0 self-stretch" aria-hidden="true" />
      )}
      {isStaged && <StagedSafetyBadge path={file} />}
      {badge && (isMobile ? (
        <span
          className={`flex-shrink-0 rounded-full h-2.5 w-2.5 ${
            badge.label === "D" ? "bg-app-danger" :
            badge.label === "M" ? "bg-amber-300" :
            badge.label === "A" ? "bg-emerald-300" :
            badge.label === "R" ? "bg-cyan-300" :
            badge.label === "U" ? "bg-red-300" :
            "bg-slate-400"
          }`}
          aria-label={`Status ${badge.label}`}
          title={`Status ${badge.label}`}
        />
      ) : (
        <span
          className={`flex items-center justify-center rounded border font-bold ${badge.style} h-5 w-5 text-[10px]`}
          aria-label={`Status ${badge.label}`}
          title={`Status ${badge.label}`}
        >
          {badge.label}
        </span>
      ))}
      <div className="min-w-0 flex-1 font-mono text-xs" title={file}>
        {folder ? (
          <>
            <span className="block break-words leading-4 text-app-foreground [text-wrap:balance]">{name}</span>
            <span className="block truncate text-left text-[11px] text-app-muted-foreground" dir="rtl"><bdi dir="ltr">{folder}</bdi></span>
          </>
        ) : (
          <span className="block break-all">{path}</span>
        )}
      </div>

      {!isMobile && lineStats && (lineStats.additions > 0 || lineStats.deletions > 0) && (
        <span
          className="flex shrink-0 items-center gap-1 font-mono text-[10px] tabular-nums"
          title={`${lineStats.additions} added, ${lineStats.deletions} removed`}
          data-testid="file-line-stats"
        >
          {lineStats.additions > 0 && <span className="text-emerald-400/90">+{compactCount(lineStats.additions)}</span>}
          {lineStats.deletions > 0 && <span className="text-rose-400/90">−{compactCount(lineStats.deletions)}</span>}
        </span>
      )}

      {isBinary && (
        <span
          className={`flex items-center gap-1 rounded border border-app-border/60 bg-app-surface/60 px-1.5 py-0.5 text-app-muted-foreground ${isMobile ? "text-xs" : "text-[10px]"}`}
          title="Binary file"
        >
          <Binary className="h-3 w-3" />
          bin
        </span>
      )}

      {runAttribution && (
        <button type="button" className={`shrink-0 rounded px-1.5 py-0.5 font-mono text-[10px] text-slate-100 ${isMobile ? "min-h-11 min-w-11" : ""}`} style={{ backgroundColor: runHue(runAttribution.runId) }} data-testid={`run-chip-${runAttribution.runId.slice(0, 8)}`} title={`From agent run ${runAttribution.runId}`} onClick={(event) => { event.stopPropagation(); onOpenRun?.(runAttribution.runId); }}>
          ◆ {runAttribution.runId.slice(0, 8)}
        </button>
      )}


      {isConfirmingIgnore && onConfirmIgnore && onIgnore && (() => {
        const group = resolvedGroups?.find((candidate) =>
          candidate.source !== "builtin" && candidate.files.includes(file),
        );
        return (
          <div className="flex items-center gap-1" onClick={(e) => e.stopPropagation()}>
            {group ? (
              <>
                <span className="text-xs text-amber-300 mr-1">Ignore in:</span>
                <button
                  className="px-1.5 py-0.5 text-xs bg-blue-600 hover:bg-blue-500 text-white rounded transition-colors"
                  onClick={() => { onIgnore(file, "project"); onConfirmIgnore(null); }}
                  disabled={isIgnoring}
                  data-testid="confirm-ignore-project"
                >
                  Project
                </button>
                <button
                  className="px-1.5 py-0.5 text-xs bg-app-warning hover:bg-amber-400 text-slate-900 rounded transition-colors"
                  onClick={() => { onIgnore(file, "group", group.root ?? ""); onConfirmIgnore(null); }}
                  disabled={isIgnoring}
                  data-testid="confirm-ignore-group"
                >
                  {group.label}
                </button>
                <button
                  className="px-1.5 py-0.5 text-xs bg-slate-600 hover:bg-slate-500 text-white rounded transition-colors"
                  onClick={() => onConfirmIgnore(null)}
                  data-testid="confirm-ignore-cancel"
                >
                  Cancel
                </button>
              </>
            ) : (
              <>
                <span className="text-xs text-amber-300 mr-1">Ignore?</span>
                <button
                  className="px-1.5 py-0.5 text-xs bg-app-warning hover:bg-amber-400 text-slate-900 rounded transition-colors"
                  onClick={() => { onIgnore(file); onConfirmIgnore(null); }}
                  disabled={isIgnoring}
                  data-testid="confirm-ignore-yes"
                >
                  Yes
                </button>
                <button
                  className="px-1.5 py-0.5 text-xs bg-slate-600 hover:bg-slate-500 text-white rounded transition-colors"
                  onClick={() => onConfirmIgnore(null)}
                  data-testid="confirm-ignore-no"
                >
                  No
                </button>
              </>
            )}
          </div>
        );
      })()}

      {isConfirmingDiscard && onConfirmDiscard && onDiscard && (
        <div
          className="flex items-center gap-1"
          onClick={(e) => e.stopPropagation()}
        >
          <span className="text-xs text-app-danger mr-1">Discard?</span>
          <button
            className="px-1.5 py-0.5 text-xs bg-red-600 hover:bg-red-500 text-white rounded transition-colors"
            onClick={() => {
              onDiscard(file);
              onConfirmDiscard(null);
            }}
            disabled={isDiscarding}
            data-testid="confirm-discard-yes"
          >
            Yes
          </button>
          <button
            className="px-1.5 py-0.5 text-xs bg-slate-600 hover:bg-slate-500 text-white rounded transition-colors"
            onClick={() => onConfirmDiscard(null)}
            data-testid="confirm-discard-no"
          >
            No
          </button>
        </div>
      )}

      {showActionButtons && (
        <>
          {/* Desktop: the stage/unstage action stays visible; the secondary
              actions appear when the row is hovered or focused. */}
          {!isMobile && (
            <div className="flex items-center gap-0.5">
              <IconButton
                size="xs"
                surface="ghost"
                denseTapTarget
                className="!h-7 !w-7 !min-h-0 !min-w-0 !border-0 !shadow-none !text-app-muted-foreground transition-colors hover:!text-emerald-300"
                onClick={(e) => {
                  e.stopPropagation();
                  onAction(file);
                }}
                disabled={isLoading || isIgnoring}
                title={actionLabel}
                data-testid={actionTestId}
                aria-label={actionLabel ?? "Perform file action"}
              >
                {isLoading ? (
                  <Loader2 className="h-3 w-3 animate-spin text-app-muted-foreground" />
                ) : (
                  actionIcon
                )}
              </IconButton>
              {compactActions && onContextMenu && (
                <IconButton
                  size="xs"
                  surface="ghost"
                  denseTapTarget
                  className="!h-7 !w-7 !min-h-0 !min-w-0 !border-0 !shadow-none"
                  onClick={(e) => {
                    e.stopPropagation();
                    onContextMenu(file, e);
                  }}
                  title="More file actions"
                  aria-label="More file actions"
                >
                  <MoreVertical className="h-3 w-3 text-app-muted-foreground" />
                </IconButton>
              )}
              {!compactActions && (
                <div className="flex items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100">
                  {onViewMetrics && (
                    <IconButton
                    size="xs"
                    surface="ghost"
                    denseTapTarget
                    className="!h-7 !w-7 !min-h-0 !min-w-0 !border-0 !shadow-none"
                    onClick={(e) => { e.stopPropagation(); if (category) onViewMetrics(file, category); }}
                    title="View file metrics"
                    aria-label="View file metrics"
                  >
                    <BarChart3 className="h-3 w-3 text-app-muted-foreground" />
                  </IconButton>
                )}
                {onConfirmIgnore && onIgnore && (
                  <IconButton
                    size="xs"
                    surface="ghost"
                    denseTapTarget
                    className="!h-7 !w-7 !min-h-0 !min-w-0 !border-0 !shadow-none"
                    onClick={(e) => {
                      e.stopPropagation();
                      onConfirmIgnore(file);
                    }}
                    disabled={isIgnoring}
                    title="Ignore file"
                    aria-label="Ignore file"
                    data-testid={ignoreTestId}
                  >
                    {isIgnoring ? (
                      <Loader2 className="h-3 w-3 animate-spin text-app-muted-foreground" />
                    ) : (
                      <EyeOff className="h-3 w-3 text-amber-300" />
                    )}
                  </IconButton>
                )}
                {canDiscard && onConfirmDiscard && (
                  <IconButton
                    size="xs"
                    surface="ghost"
                    denseTapTarget
                    className="!h-7 !w-7 !min-h-0 !min-w-0 !border-0 !shadow-none"
                    onClick={(e) => {
                      e.stopPropagation();
                      onConfirmDiscard(file);
                    }}
                    disabled={isDiscarding || isIgnoring}
                    title="Discard changes"
                    aria-label="Discard changes"
                    data-testid={discardTestId}
                  >
                    {isDiscarding ? (
                      <Loader2 className="h-3 w-3 animate-spin text-app-muted-foreground" />
                    ) : (
                      <Trash2 className="h-3 w-3 text-app-danger" />
                    )}
                  </IconButton>
                  )}
                </div>
              )}
            </div>
          )}

          {/* Mobile: show primary action always, menu for secondary actions */}
          {isMobile && (
            <div className="flex items-center gap-1">
              {/* Primary action (stage/unstage) - always visible */}
              <IconButton
                size="xs"
                surface="ghost"
                denseTapTarget
                className="!h-9 !w-9 !min-h-0 !min-w-0 !border-0 !shadow-none"
                onClick={(e) => {
                  e.stopPropagation();
                  onAction(file);
                }}
                disabled={isLoading || isIgnoring}
                title={actionLabel}
                data-testid={actionTestId}
                aria-label={actionLabel ?? "Perform file action"}
              >
                {isLoading ? (
                  <Loader2 className="h-5 w-5 animate-spin text-app-muted-foreground" />
                ) : (
                  <span className="[&>svg]:h-5 [&>svg]:w-5">{actionIcon}</span>
                )}
              </IconButton>

              {/* More actions button - opens bottom sheet */}
              {(onConfirmIgnore || canDiscard || onViewMetrics) && onOpenMobileActions && (
                <IconButton
                  size="xs"
                  surface="ghost"
                  denseTapTarget
                  className="!h-9 !w-9 !min-h-0 !min-w-0 !border-0 !shadow-none"
                  onClick={(e) => {
                    e.stopPropagation();
                    onOpenMobileActions(file);
                  }}
                  title="More actions"
                  aria-label="More actions"
                  data-testid={`${itemTestId}-more-actions`}
                >
                  <MoreVertical className="h-5 w-5 text-app-muted-foreground" />
                </IconButton>
              )}
            </div>
          )}
        </>
      )}
    </li>
  );
});
