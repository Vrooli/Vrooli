import { MarkdownActions } from "@vrooli/file-viewer";
import { Play } from "lucide-react";
import { useMemo, type ReactNode } from "react";
import { commandFromMarkdown } from "../lib/terminalCommandBlocks";

export function CommandActions({ children, sessionId, onRun }: {
  children: ReactNode;
  sessionId: string;
  onRun?: (sessionId: string, command: string) => void;
}) {
  const action = useMemo(() => onRun ? (text: string, language: string, kind: string) => {
    const command = commandFromMarkdown(text, language, kind);
    if (!command) return null;
    return <button type="button" title="Review in a new terminal" aria-label="Run command…"
      className="ms-1 inline-flex min-h-8 items-center gap-1 rounded-md border border-wc-default bg-wc-surface-raised px-2 align-middle text-xs font-medium not-italic text-wc-primary hover:bg-wc-surface-input focus-visible:ring-2 focus-visible:ring-wc-accent pointer-coarse:min-h-11"
      onClick={(event) => { event.stopPropagation(); onRun(sessionId, command); }}>
      <Play aria-hidden className="h-3.5 w-3.5 text-wc-accent" />Run…
    </button>;
  } : null, [sessionId, onRun]);
  return <MarkdownActions.Provider value={action}>{children}</MarkdownActions.Provider>;
}
