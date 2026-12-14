import { X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";

export interface HistoryScopeOption {
  id: string;
  label: string;
  count: number;
  display: string;
}

interface HistoryFiltersModalProps {
  isOpen: boolean;
  searchQuery: string;
  onSearchQueryChange: (value: string) => void;
  scopeFilter: string | null;
  onScopeFilterChange: (value: string | null) => void;
  scopeOptions: HistoryScopeOption[];
  workingSetOnly: boolean;
  onWorkingSetOnlyChange: (value: boolean) => void;
  onClearFilters: () => void;
  onClose: () => void;
}

export function HistoryFiltersModal({
  isOpen,
  searchQuery,
  onSearchQueryChange,
  scopeFilter,
  onScopeFilterChange,
  scopeOptions,
  workingSetOnly,
  onWorkingSetOnlyChange,
  onClearFilters,
  onClose
}: HistoryFiltersModalProps) {
  const [scopeInput, setScopeInput] = useState("");
  const scopeLabelById = useMemo(() => {
    const map = new Map<string, string>();
    scopeOptions.forEach((scope) => {
      map.set(scope.id, scope.label);
    });
    return map;
  }, [scopeOptions]);
  const scopeIdByValue = useMemo(() => {
    const map = new Map<string, string>();
    scopeOptions.forEach((scope) => {
      map.set(scope.label.toLowerCase(), scope.id);
      map.set(scope.display.toLowerCase(), scope.id);
    });
    return map;
  }, [scopeOptions]);

  useEffect(() => {
    if (!scopeFilter) {
      setScopeInput("");
      return;
    }
    const label = scopeLabelById.get(scopeFilter);
    setScopeInput(label ?? "");
  }, [scopeFilter, scopeLabelById]);

  if (!isOpen) return null;

  // Shared form content
  const formContent = (
    <>
      <div className="space-y-3">
        <label className="text-xs uppercase tracking-wide text-slate-500">
          Search
        </label>
        <input
          className="w-full rounded-lg border border-slate-800/80 bg-app-background/60 px-4 py-3 text-sm text-slate-200 placeholder:text-slate-600 focus:outline-none focus:ring-1 focus:ring-slate-500/60 touch-target"
          placeholder="Commit message or author"
          value={searchQuery}
          onChange={(event) => onSearchQueryChange(event.target.value)}
          type="search"
        />
      </div>

      <div className="space-y-3">
        <label className="text-xs uppercase tracking-wide text-slate-500">
          Scope
        </label>
        {scopeOptions.length === 0 ? (
          <div className="rounded-lg border border-slate-800/70 bg-app-surface/40 px-4 py-4 text-sm text-slate-500">
            No scopes available yet. Add changes or enable grouping to see scopes.
          </div>
        ) : (
          <div className="relative">
            <input
              className="w-full rounded-lg border border-slate-800/80 bg-app-background/60 px-4 py-3 pr-10 text-sm text-slate-200 placeholder:text-slate-600 focus:outline-none focus:ring-1 focus:ring-slate-500/60 touch-target"
              placeholder="Filter by scope"
              value={scopeInput}
              onChange={(event) => {
                const next = event.target.value;
                setScopeInput(next);
                const match = scopeIdByValue.get(next.trim().toLowerCase());
                onScopeFilterChange(match ?? null);
              }}
              list="history-scope-options"
              type="search"
            />
            {scopeInput && (
              <button
                className="absolute right-3 top-1/2 -translate-y-1/2 rounded p-1 text-slate-500 hover:text-slate-200 touch-target"
                onClick={() => {
                  setScopeInput("");
                  onScopeFilterChange(null);
                }}
                type="button"
                aria-label="Clear scope filter"
              >
              <X className="h-4 w-4" />
              </button>
            )}
            <datalist id="history-scope-options">
              {scopeOptions.map((scope) => (
                <option key={scope.id} value={scope.display} />
              ))}
            </datalist>
          </div>
        )}
      </div>

      <div className="flex items-center justify-between gap-2 rounded-xl border border-slate-800/70 bg-app-surface/40 px-4 py-4">
        <div>
          <div className="text-sm font-semibold text-slate-200">
            Working set only
          </div>
          <div className="mt-1 text-xs text-slate-500">
            Show commits that touch staged or unstaged files.
          </div>
        </div>
        <button
          type="button"
          onClick={() => onWorkingSetOnlyChange(!workingSetOnly)}
          className={`h-10 rounded-full border px-5 text-sm touch-target ${
            workingSetOnly
              ? "border-emerald-400/40 text-emerald-200 bg-emerald-900/20"
              : "border-app-border text-slate-300 hover:bg-app-surface-muted/50"
          }`}
        >
          {workingSetOnly ? "On" : "Off"}
        </button>
      </div>
    </>
  );

  return (
    <ResponsiveDialog
      open={isOpen}
      onClose={onClose}
      title="History filters"
      ariaLabel="History filters"
      closeLabel="Close filters"
      size="md"
      subheader={<p className="text-xs text-slate-500">Narrow commits by search, scope, or working set.</p>}
      contentClassName="space-y-4 px-4 py-4"
      footer={
        <OverlayActionBar
          actions={[
            { id: "done", label: "Done", onSelect: onClose, primary: true },
            { id: "clear", label: "Clear filters", onSelect: onClearFilters },
          ]}
        />
      }
    >
      {formContent}
    </ResponsiveDialog>
  );
}
