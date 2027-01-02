import { useMemo, useState } from "react";
import { DiffViewer, parseUnifiedPatch, type UnifiedPatch } from "@vrooli/react-component-library/DiffViewer/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { RunDiff } from "../../types";

interface RunDiffFilesProps {
  diff: RunDiff;
  selectable?: boolean;
  selectedFiles?: Set<string>;
  onFileSelectionChange?: (path: string, selected: boolean) => void;
}

export function RunDiffFiles({ diff, selectable, selectedFiles, onFileSelectionChange }: RunDiffFilesProps) {
  const files = useMemo(() => diff.files ?? [], [diff.files]);
  const renderedFiles = useMemo(
    () => files.map((file) => ({ file, patch: file.isBinary || !file.patch ? undefined : toPatch(file) })),
    [files],
  );
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());
  const totals = files.reduce(
    (sum, file) => ({ additions: sum.additions + file.additions, deletions: sum.deletions + file.deletions }),
    { additions: 0, deletions: 0 },
  );
  const setAllCollapsed = (next: boolean) => setCollapsed(next ? new Set(files.map((file) => file.path)) : new Set());

  return (
    <section className="space-y-3" aria-label="Changed files">
      <header className="flex items-center gap-3 rounded-lg border border-border bg-card/50 p-3 text-xs">
        <span className="text-success font-medium">+{totals.additions}</span>
        <span className="text-destructive font-medium">-{totals.deletions}</span>
        <span className="text-muted-foreground">{files.length} file{files.length === 1 ? "" : "s"}</span>
        <div className="flex-1" />
        <Button variant="ghost" size="sm" onClick={() => setAllCollapsed(true)}>Collapse</Button>
        <Button variant="ghost" size="sm" onClick={() => setAllCollapsed(false)}>Expand</Button>
      </header>

      {renderedFiles.map(({ file, patch }) => {
        const isCollapsed = collapsed.has(file.path);
        return (
          <article key={file.path} className="overflow-hidden rounded-lg border border-border bg-card/50">
            <div className="flex items-center gap-2 border-b border-border bg-muted/30 px-3 py-2 text-xs">
              <button
                type="button"
                aria-expanded={!isCollapsed}
                aria-label={`${isCollapsed ? "Expand" : "Collapse"} ${file.path}`}
                onClick={() => setCollapsed((current) => {
                  const next = new Set(current);
                  if (next.has(file.path)) next.delete(file.path);
                  else next.add(file.path);
                  return next;
                })}
              >{isCollapsed ? "▶" : "▼"}</button>
              {selectable && (
                <input
                  aria-label={`Select ${file.path}`}
                  type="checkbox"
                  checked={selectedFiles?.has(file.path) ?? false}
                  onChange={(event) => onFileSelectionChange?.(file.path, event.target.checked)}
                />
              )}
              <span className="rounded bg-muted px-1 text-[10px]">{file.changeType}</span>
              <span className="truncate font-mono">{file.path}</span>
              <span className="ml-auto shrink-0 text-success">+{file.additions}</span>
              <span className="shrink-0 text-destructive">-{file.deletions}</span>
            </div>
            {!isCollapsed && (
              file.isBinary ? (
                <p className="py-4 text-center text-xs text-muted-foreground">Binary file</p>
              ) : patch ? (
                <DiffViewer patch={patch} mode="unified" />
              ) : (
                <p className="py-4 text-center text-xs text-muted-foreground">No changes</p>
              )
            )}
          </article>
        );
      })}
    </section>
  );
}

function toPatch(file: RunDiff["files"][number]): UnifiedPatch {
  const hasDiffHeader = /^diff --git /m.test(file.patch);
  const hasOriginalPaths = /^(?:--- |\+\+\+ )/m.test(file.patch);
  const patchText = hasDiffHeader ? file.patch : `diff --git a/${file.path} b/${file.path}\n${file.patch}`;
  const parsed = parseUnifiedPatch(patchText);
  const added = file.changeType === "added";
  const deleted = file.changeType === "deleted";
  return {
    state: parsed.state,
    files: parsed.files.map((entry) => ({
      ...entry,
      oldPath: hasOriginalPaths ? entry.oldPath ?? (added ? null : file.path) : added ? null : file.path,
      newPath: hasOriginalPaths ? entry.newPath ?? (deleted ? null : file.path) : deleted ? null : file.path,
    })),
  };
}
