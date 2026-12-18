import type { ReactNode } from "react";
import { Plus, ChevronRight, FolderTree, MonitorSmartphone, PanelRightOpen, SquareTerminal } from "lucide-react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { cn } from "../lib/classnames";

interface PaneChooserProps {
  mobile: boolean;
  canBrowseFiles: boolean;
  busy?: boolean;
  onSelectFiles: () => void;
  onSelectNew: () => void;
  onSelectTemp: () => void;
  onSelectBrowser: () => void;
  onClose: () => void;
  paneActions?: ReactNode;
}

interface PaneOption {
  id: "new" | "files" | "temp" | "browser";
  label: string;
  description: string;
  icon: typeof FolderTree;
  onSelect: () => void;
  disabled?: boolean;
  hint?: string;
}

/**
 * The secondary pane's empty state. It replaces a row of icon buttons with one
 * clear place to choose what belongs beside the active session.
 */
export default function PaneChooser({
  mobile,
  canBrowseFiles,
  busy = false,
  onSelectFiles,
  onSelectNew,
  onSelectTemp,
  onSelectBrowser,
  onClose,
  paneActions,
}: PaneChooserProps) {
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
    <aside
      data-testid="pane-chooser"
      aria-label="Add a pane"
      className={cn(
        "flex min-h-0 flex-col border-wc-default bg-wc-surface-base",
        mobile ? "fixed inset-0 z-wc-chrome-raised" : "relative h-full w-[min(24rem,42vw)] min-w-[18rem] shrink-0 border-s",
      )}
    >
      <header className="flex h-11 shrink-0 items-center gap-2 border-b border-wc-default bg-wc-surface-raised px-3">
        <h2 className="min-w-0 flex-1 truncate text-sm font-semibold text-wc-text-primary">Add a pane</h2>
        {paneActions}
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
      </div>
    </aside>
  );
}
