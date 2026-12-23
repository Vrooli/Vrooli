import { ChevronDown, Copy, History, Send, TerminalSquare } from "lucide-react";
import { Menu as RclMenu, MenuContent, MenuItem, MenuLabel, MenuSeparator, MenuTrigger } from "@vrooli/react-component-library/Menu/2";
import { copyText } from "../lib/clipboard";

export interface SideSessionRecent {
  sessionId: string;
  label: string;
}

interface SideSessionMenuProps {
  name: string;
  sessionId: string;
  canHandoff: boolean;
  onHandoff?: () => void;
  recent: readonly SideSessionRecent[];
  onSelectSession: (sessionId: string) => void;
}

const compactItem = "!min-h-9 !grid-cols-[minmax(0,1fr)_auto] !gap-2 !px-2 !py-1.5";

/**
 * The side pane's session title, made pressable. It opens one menu with the
 * session's reference (copyable for handing to an agent), the handoff verb when
 * the session has a conversation, and the sessions this pane showed recently so
 * a person can switch back without hunting the sidebar.
 */
export default function SideSessionMenu({
  name,
  sessionId,
  canHandoff,
  onHandoff,
  recent,
  onSelectSession,
}: SideSessionMenuProps) {
  const others = recent.filter((item) => item.sessionId !== sessionId);
  return (
    <RclMenu>
      <MenuTrigger {...{ asChild: true }}>
        <button
          type="button"
          data-testid="side-session-title"
          aria-label={`${name} session details`}
          title={name}
          className="flex min-w-0 flex-1 items-center gap-1.5 rounded-md px-1.5 py-1 text-start text-sm font-medium outline-none transition hover:bg-wc-surface-raised focus-visible:ring-2 focus-visible:ring-wc-accent"
        >
          <span className="min-w-0 truncate">{name}</span>
          <ChevronDown className="size-3.5 shrink-0 text-wc-text-faint" aria-hidden="true" />
        </button>
      </MenuTrigger>
      <MenuContent data-testid="side-session-menu" aria-label="Session details" className="min-w-64">
        <div className="px-2.5 py-1.5">
          <p className="m-0 truncate text-sm font-semibold text-wc-text-primary">{name}</p>
          <button
            type="button"
            data-testid="side-session-copy-id"
            title="Copy session ID"
            onClick={() => { void copyText(sessionId); }}
            className="mt-0.5 block w-full truncate text-start font-mono text-[11px] text-wc-text-muted transition-colors hover:text-wc-text-secondary"
          >
            {sessionId}
          </button>
        </div>
        <MenuSeparator />
        <MenuItem onSelect={() => { void copyText(sessionId); }} className={compactItem}>
          <span data-testid="side-session-copy" className="flex items-center gap-2 text-sm">
            <Copy className="size-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />Copy session ID
          </span>
        </MenuItem>
        {canHandoff && onHandoff && (
          <MenuItem onSelect={onHandoff} className={compactItem}>
            <span data-testid="side-session-handoff" className="flex items-center gap-2 text-sm">
              <Send className="size-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />Hand off
            </span>
          </MenuItem>
        )}
        {others.length > 0 && <>
          <MenuSeparator />
          <MenuLabel><span className="flex items-center gap-1.5"><History className="size-3.5" aria-hidden="true" />Recent sessions</span></MenuLabel>
          {others.map((item) => (
            <MenuItem key={item.sessionId} onSelect={() => { onSelectSession(item.sessionId); }} className={compactItem}>
              <span data-testid={`side-session-recent-${item.sessionId}`} className="flex min-w-0 items-center gap-2 text-sm">
                <TerminalSquare className="size-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />
                <span className="min-w-0 flex-1 truncate">{item.label}</span>
              </span>
            </MenuItem>
          ))}
        </>}
      </MenuContent>
    </RclMenu>
  );
}
