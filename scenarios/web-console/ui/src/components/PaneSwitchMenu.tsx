import { forwardRef } from "react";
import { Ellipsis, History, Send, type LucideIcon } from "lucide-react";
import { Menu as RclMenu, MenuContent, MenuItem, MenuLabel, MenuSeparator, MenuTrigger } from "@vrooli/react-component-library/Menu/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { cn } from "../lib/classnames";

export interface PaneSwitchOption {
  id: string;
  label: string;
  icon: LucideIcon;
  onSelect: () => void;
  disabled?: boolean;
  hint?: string;
}

export interface PaneHistoryOption {
  id: string;
  label: string;
  description?: string;
  icon: LucideIcon;
  onSelect: () => void;
  disabled?: boolean;
}

export interface PaneHandoffOption {
  label?: string;
  onSelect: () => void;
  icon?: LucideIcon;
}

interface PaneSwitchMenuProps {
  pane: "main" | "side";
  options: readonly PaneSwitchOption[];
  history?: readonly PaneHistoryOption[];
  handoff?: PaneHandoffOption | null;
  testId: string;
  triggerTestId?: string;
  ariaLabel?: string;
  attached?: boolean;
  onOpenChange?: (open: boolean) => void;
  /** Extra quiet actions after the page choices, before history. */
  secondaryActions?: readonly PaneSwitchOption[];
}

const compactItem = "!min-h-9 !grid-cols-[minmax(0,1fr)_auto] !gap-2 !px-2 !py-1.5";

function ItemContent({ icon: Icon, label, description, muted, testId }: {
  icon?: LucideIcon;
  label: string;
  description?: string;
  muted?: boolean;
  testId?: string;
}) {
  return (
    <span data-testid={testId} className="flex min-w-0 items-center gap-2">
      {Icon && <Icon className={cn("size-4 shrink-0", muted ? "text-wc-text-faint" : "text-wc-text-secondary")} aria-hidden="true" />}
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm">{label}</span>
        {description && <span className="block truncate text-[11px] text-wc-text-faint">{description}</span>}
      </span>
    </span>
  );
}

/**
 * The per-pane switcher. Each pane owns one of these: it replaces what that
 * pane shows, offers pages this pane showed before, and closes with the
 * pane's own handoff verb when the current page can be handed off.
 */
export const PaneSwitchMenu = forwardRef<HTMLButtonElement, PaneSwitchMenuProps>(function PaneSwitchMenu({
  pane,
  options,
  history = [],
  handoff,
  testId,
  triggerTestId,
  ariaLabel,
  attached = false,
  onOpenChange,
  secondaryActions = [],
}, ref) {
  const label = ariaLabel ?? (pane === "main" ? "Switch pane" : "Switch side pane");
  const recent = history.slice(0, 6);
  const HandoffIcon = handoff?.icon ?? Send;
  return (
    <span className="relative inline-flex" data-testid={testId}>
      <RclMenu onOpenChange={onOpenChange}>
        <MenuTrigger {...{ asChild: true }}>
          <IconButton
            ref={ref}
            data-testid={triggerTestId ?? (pane === "main" ? "workspace-switch-pane-button" : "workspace-switch-side-pane-button")}
            aria-label={label}
            title={label}
            surface="ghost"
            size="xs"
            shape="rounded"
          >
            <Ellipsis aria-hidden="true" />
          </IconButton>
        </MenuTrigger>
        <MenuContent data-testid={`pane-switch-menu-${pane}`} aria-label={`${label} options`} className="min-w-56">
          {options.map(({ id, label: itemLabel, icon, onSelect, disabled, hint }) => (
            <MenuItem
              key={id}
              disabled={disabled}
              onSelect={onSelect}
              className={compactItem}
            >
              <ItemContent testId={`pane-switch-option-${pane}-${id}`} icon={icon} label={itemLabel} description={hint} muted={disabled} />
            </MenuItem>
          ))}
          {secondaryActions.length > 0 && <>
            <MenuSeparator />
            {secondaryActions.map(({ id, label: itemLabel, icon, onSelect, disabled, hint }) => (
              <MenuItem key={id} disabled={disabled} onSelect={onSelect} className={compactItem}>
                <ItemContent testId={`pane-switch-option-${pane}-${id}`} icon={icon} label={itemLabel} description={hint} muted={disabled} />
              </MenuItem>
            ))}
          </>}
          {recent.length > 0 && <>
            <MenuSeparator />
            <MenuLabel><span className="flex items-center gap-1.5"><History className="size-3.5" aria-hidden="true" />Recent pages</span></MenuLabel>
            {recent.map(({ id, label: itemLabel, description, icon, onSelect, disabled }) => (
              <MenuItem key={id} disabled={disabled} onSelect={onSelect} className={compactItem}>
                <ItemContent testId={`pane-switch-history-${pane}-${id}`} icon={icon} label={itemLabel} description={description} muted={disabled} />
              </MenuItem>
            ))}
          </>}
          {handoff && <>
            <MenuSeparator />
            <MenuItem onSelect={handoff.onSelect} className={compactItem}>
              <ItemContent testId={`pane-switch-handoff-${pane}`} icon={HandoffIcon} label={handoff.label ?? "Hand off"} />
            </MenuItem>
          </>}
        </MenuContent>
      </RclMenu>
      {attached && <span data-testid="conversation-target-dot" className="pointer-events-none absolute end-0 top-0 size-2 rounded-full bg-wc-accent ring-2 ring-wc-surface-base" />}
    </span>
  );
});

export default PaneSwitchMenu;
