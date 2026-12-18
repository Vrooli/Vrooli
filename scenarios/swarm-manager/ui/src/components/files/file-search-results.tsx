/**
 * File search input, recent-files list, and inline search results.
 *
 * Shared by the entity file browser on both the backlog and goal detail
 * pages. Presentation only — all state lives in EntityFileBrowser.
 */

import { FileText, Search, X } from "lucide-react";
import { Input } from "@vrooli/react-component-library/Input/1";
import {
  InputGroup,
  InputGroupAction,
  InputGroupAdornment,
  InputGroupField,
} from "@vrooli/react-component-library/InputGroup/1";
import type { BacklogFile } from "../../types";

export interface FileSearchInputProps {
  fileSearch: string;
  onFileSearchChange: (value: string) => void;
}

/** Search box for the browser toolbar. */
export function FileSearchInput({ fileSearch, onFileSearchChange }: FileSearchInputProps) {
  const hasSearch = fileSearch.trim().length > 0;

  return (
    <InputGroup>
      <InputGroupAdornment side="leading"><Search aria-hidden className="h-4 w-4" /></InputGroupAdornment>
      <InputGroupField>
        <Input
          type="text"
          value={fileSearch}
          onChange={(event) => onFileSearchChange(event.target.value)}
          placeholder="Search files"
          aria-label="Search files"
        />
      </InputGroupField>
      {hasSearch && (
        <InputGroupAction>
          <button
            type="button"
            onClick={() => onFileSearchChange("")}
            className="rounded-full p-1 text-app-muted-foreground hover:bg-app-surface-muted hover:text-slate-200"
            aria-label="Clear search"
          >
            <X className="h-4 w-4" />
          </button>
        </InputGroupAction>
      )}
    </InputGroup>
  );
}

export interface RecentFilesListProps {
  recentFiles: BacklogFile[];
  onFileSelect: (file: BacklogFile) => void;
}

/** Recently opened files, shown above the tree when no search is active. */
export function RecentFilesList({ recentFiles, onFileSelect }: RecentFilesListProps) {
  if (recentFiles.length === 0) return null;

  return (
    <div className="space-y-1" data-testid="file-recent-list">
      <p className="text-xs uppercase tracking-wider text-slate-500">Recent files</p>
      {recentFiles.map((file) => (
        <button
          key={file.path}
          type="button"
          onClick={() => onFileSelect(file)}
          className="flex w-full items-center gap-2 rounded-lg border border-white/10 bg-app-surface-muted/40 px-3 py-2 text-left text-sm text-slate-200 hover:border-cyan-500/50 hover:bg-app-surface-muted/70"
        >
          <FileText className="h-4 w-4 shrink-0 text-app-muted-foreground" />
          <span className="truncate">{file.name}</span>
        </button>
      ))}
    </div>
  );
}

/** Inline search results when a query is active. */
export function FileSearchResultsList({
  searchResults,
  fileSearch,
  onFileSelect,
}: {
  searchResults: BacklogFile[];
  fileSearch: string;
  onFileSelect: (file: BacklogFile) => void;
}) {
  if (searchResults.length > 0) {
    return (
      <div className="space-y-1">
        {searchResults.map((file) => (
          <button
            key={file.path}
            type="button"
            onClick={() => onFileSelect(file)}
            className="flex w-full items-center gap-2 rounded-lg border border-white/10 bg-app-surface-muted/40 px-3 py-2 text-left text-sm text-slate-200 hover:border-cyan-500/50 hover:bg-app-surface-muted/70"
          >
            <FileText className="h-4 w-4 shrink-0 text-app-muted-foreground" />
            <div className="flex min-w-0 flex-1 flex-col">
              <span className="truncate">{file.name}</span>
              <span className="truncate text-xs text-slate-500">{file.path}</span>
            </div>
          </button>
        ))}
      </div>
    );
  }

  return (
    <div className="rounded-lg border border-white/10 bg-app-surface-muted/30 p-6 text-center text-sm text-slate-500">
      No files match &quot;{fileSearch.trim()}&quot;.
    </div>
  );
}
