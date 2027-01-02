import { useState } from "react";
import { ChevronLeft, ChevronRight, FolderTree, History, MonitorSmartphone, PanelRightOpen, Plus, SquareTerminal, TerminalSquare, type LucideIcon } from "lucide-react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { cn } from "../lib/classnames";

interface PaneChooserSession {
  sessionId: string;
  name: string;
}

interface PaneChooserRecent {
  id: string;
  label: string;
  description?: string;
  icon: LucideIcon;
  onSelect: () => void;
  disabled?: boolean;
}

interface PaneChooserProps {
  canBrowseFiles: boolean;
  busy?: boolean;
  onSelectFiles: () => void;
  onSelectNew: () => void;
  onSelectTemp: () => void;
  onSelectBrowser: () => void;
  /** Sessions that can be opened directly in this pane. */
  sessions?: readonly PaneChooserSession[];
  onSelectSession?: (sessionId: string) => void;
  /** Pages this pane showed before. Rendered as a distinct, lighter list. */
  recent?: readonly PaneChooserRecent[];
  onClose: () => void;
}

interface PaneOption {
  id: "new" | "temp" | "files" | "browser" | "open-session";
  label: string;
  description: string;
  icon: LucideIcon;
  onSelect: () => void;
  disabled?: boolean;
  hint?: string;
}

/**
 * The secondary pane's empty state. It replaces a row of icon buttons with one
 * clear place to choose what belongs beside the active session, including a
 * direct way to open a session this pane already has and a lighter list of the
 * pages it showed before.
 */
export default function PaneChooser({
  canBrowseFiles,
  busy = false,
  onSelectFiles,
  onSelectNew,
  onSelectTemp,
  onSelectBrowser,
  sessions = [],
  onSelectSession,
  recent = [],
  onClose,
}: PaneChooserProps) {
  const [pickingSession, setPickingSession] = useState(false);
  const options: PaneOption[] = [
    {
      id: "new",
      label: "New session",
      description: "Choose an agent or terminal and keep the session in your sidebar.",
      icon: Plus,
      onSelect: onSelectNew,
      disabled: busy,
    },
    {
      id: "temp",
      label: "Temp session",
      description: "Run a temporary terminal beside the current session. Keep it as a session when you need it.",
      icon: SquareTerminal,
      onSelect: onSelectTemp,
      disabled: busy,
      hint: busy ? "A session is already starting." : undefined,
    },
    {
      id: "open-session",
      label: "Open session",
      description: "Open one of your existing sessions in this pane.",
      icon: TerminalSquare,
      onSelect: () => { setPickingSession(true); },
      disabled: sessions.length === 0,
      hint: sessions.length === 0 ? "You have no other sessions yet." : undefined,
    },
    {
      id: "files",
      label: "Browse files",
      description: "Open a file browser at this session's folder and navigate anywhere on its machine.",
      icon: FolderTree,
      onSelect: onSelectFiles,
      disabled: !canBrowseFiles,
      hint: canBrowseFiles ? undefined : "Start a session first to choose which machine to browse.",
    },
    {
      id: "browser",
      label: "Browser & devices",
      description: "View or control a shared browser, phone, emulator, or desktop.",
      icon: MonitorSmartphone,
      onSelect: onSelectBrowser,
    },
  ];

  return (
    <div data-testid="pane-chooser" className="flex min-h-0 flex-1 flex-col">
      <header className="wc-chrome-surface wc-chrome-fg flex h-11 shrink-0 items-center gap-2 border-b border-wc-default px-3">
        {pickingSession && (
          <IconButton
            data-testid="pane-chooser-sessions-back"
            size="xs"
            surface="ghost"
            shape="rounded"
            aria-label="Back to pane options"
            title="Back to pane options"
            onClick={() => { setPickingSession(false); }}
          >
            <ChevronLeft aria-hidden="true" />
          </IconButton>
        )}
        <h2 className="min-w-0 flex-1 truncate text-sm font-semibold text-wc-text-primary">
          {pickingSession ? "Open a session" : "Add a pane"}
        </h2>
        <IconButton
          data-testid="pane-chooser-close"
          size="xs"
          surface="ghost"
          shape="rounded"
          aria-label="Close pane chooser"
          title="Close pane chooser"
          onClick={onClose}
        >
          <PanelRightOpen aria-hidden="true" />
        </IconButton>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto p-3">
        {pickingSession ? (
          <ul className="m-0 flex list-none flex-col gap-1 p-0">
            {sessions.map((session) => (
              <li key={session.sessionId}>
                <button
                  type="button"
                  data-testid={`pane-session-${session.sessionId}`}
                  onClick={() => { onSelectSession?.(session.sessionId); }}
                  className="group flex min-h-11 w-full min-w-0 items-center gap-2 rounded-lg border border-wc-default bg-wc-surface-raised/35 px-2.5 py-1.5 text-start transition-colors hover:border-wc-border-hover hover:bg-wc-surface-raised focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-wc-accent/60"
                >
                  <TerminalSquare className="size-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />
                  <span className="min-w-0 flex-1 truncate text-sm text-wc-text-primary">{session.name}</span>
                  <ChevronRight className="size-4 shrink-0 text-wc-text-faint transition-colors group-hover:text-wc-text-secondary" aria-hidden="true" />
                </button>
              </li>
            ))}
            {sessions.length === 0 && <li className="px-2 py-3 text-xs text-wc-text-muted">You have no other sessions yet.</li>}
          </ul>
        ) : (
          <>
            <div className="flex flex-col gap-2">
              {options.map((option) => {
                const Icon = option.icon;
                return (
                  <button
                    key={option.id}
                    type="button"
                    data-testid={`pane-option-${option.id}`}
                    disabled={option.disabled}
                    className={cn(
                      option.id === "files" && "mt-4",
                      "group flex min-h-20 w-full items-start gap-3 rounded-xl border border-wc-default bg-wc-surface-raised/35 p-3 text-start transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-wc-accent/60",
                      option.disabled
                        ? "cursor-not-allowed opacity-55"
                        : "hover:border-wc-border-hover hover:bg-wc-surface-raised",
                    )}
                    onClick={option.onSelect}
                  >
                    <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-wc-surface-input text-wc-accent">
                      <Icon className="size-[18px]" aria-hidden="true" />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block text-sm font-medium text-wc-text-primary">{option.label}</span>
                      <span className="mt-0.5 block text-xs leading-relaxed text-wc-text-muted">{option.description}</span>
                      {option.hint && <span className="mt-1 block text-[11px] text-wc-text-faint">{option.hint}</span>}
                    </span>
                    {!option.disabled && (
                      <ChevronRight className="mt-1 size-4 shrink-0 text-wc-text-faint transition-colors group-hover:text-wc-text-secondary" aria-hidden="true" />
                    )}
                  </button>
                );
              })}
            </div>
            {recent.length > 0 && (
              <section className="mt-4" aria-label="Recent panes" data-testid="pane-chooser-recent">
                <p className="flex items-center gap-1.5 px-2 pb-1 text-[11px] font-semibold uppercase tracking-wide text-wc-text-faint">
                  <History className="size-3.5" aria-hidden="true" />Recent
                </p>
                <ul className="m-0 flex list-none flex-col gap-0.5 p-0">
                  {recent.map((item) => {
                    const Icon = item.icon;
                    return (
                      <li key={item.id}>
                        <button
                          type="button"
                          data-testid={`pane-recent-${item.id}`}
                          disabled={item.disabled}
                          onClick={item.onSelect}
                          className={cn(
                            "group flex min-h-9 w-full min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 text-start transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-wc-accent/60",
                            item.disabled ? "cursor-not-allowed opacity-55" : "hover:bg-wc-surface-raised",
                          )}
                        >
                          <Icon className="size-4 shrink-0 text-wc-text-faint" aria-hidden="true" />
                          <span className="min-w-0 flex-1">
                            <span className="block truncate text-sm text-wc-text-secondary">{item.label}</span>
                            {item.description && <span className="block truncate text-[11px] text-wc-text-faint">{item.description}</span>}
                          </span>
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </section>
            )}
          </>
        )}
      </div>
    </div>
  );
}
