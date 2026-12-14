import type { ReactNode, RefObject } from "react";
import { ArrowLeft, ChevronDown, Ellipsis, Globe, Loader2, PanelLeftClose, PanelLeftOpen, Smartphone, Tv, X } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "@vrooli/react-component-library/Menu/2";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import "./WorkspaceTargetHeader.css";

export interface WorkspaceTargetCommand {
  label: string;
  invoke: () => void;
  disabled?: boolean;
}

export function WorkspaceTargetHeader({
  name, isDevice, isTV, status, driving, busy, onClose, onSwitch, shortcuts,
  commands, detail, menuTrigger, sidebarToggle, navigation, keyboard, activity,
}: {
  name?: string;
  isDevice: boolean;
  isTV?: boolean;
  status?: string;
  driving: "human" | "agent" | "idle";
  busy: boolean;
  onClose: () => void;
  onSwitch: () => void;
  shortcuts?: ReactNode;
  commands: WorkspaceTargetCommand[];
  detail?: { label: string; id: string };
  menuTrigger: RefObject<HTMLButtonElement>;
  sidebarToggle?: { open: boolean; onToggle: () => void };
  navigation?: ReactNode;
  keyboard?: ReactNode;
  activity?: ReactNode;
}) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const sidebarLabel = sidebarToggle?.open ? t(strings.workspaceTargetHeader.hideSidebar) : t(strings.workspaceTargetHeader.showSidebar);
  const chooseTarget = t(strings.workspaceTargetHeader.chooseTarget);
  return (
    <header className={`flex shrink-0 items-center border-b border-wc-default bg-wc-surface-raised ${navigation ? "wc-browser-toolbar gap-0.5 px-1 py-0.5" : "gap-0.5 px-1 sm:gap-2 sm:px-3"}`}>
      {sidebarToggle && <IconButton size="xs" surface="ghost" onClick={sidebarToggle.onToggle}
        title={sidebarLabel} aria-label={sidebarLabel} aria-expanded={sidebarToggle.open} aria-controls="workspace-sessions-sidebar">
        {sidebarToggle.open ? <PanelLeftClose aria-hidden="true" /> : <PanelLeftOpen aria-hidden="true" />}
      </IconButton>}
      <IconButton size="xs" surface="ghost" onClick={onClose} disabled={busy} title={t(strings.workspaceTargetHeader.back)} aria-label={t(strings.workspaceTargetHeader.back)}>
        {navigation ? <X aria-hidden="true" /> : <ArrowLeft aria-hidden="true" />}
      </IconButton>
      <Button type="button" variant="ghost" size="sm" className={`min-w-0 !px-1 sm:!px-2 ${navigation ? "shrink-0" : ""}`}
        onClick={onSwitch} disabled={busy} aria-haspopup="dialog" aria-label={name ?? chooseTarget} title={name ?? chooseTarget}>
        <span className="flex min-w-0 items-center gap-1.5">
          {isTV ? <Tv className="hidden size-4 shrink-0 text-wc-accent min-[375px]:block" aria-hidden="true" /> :
            isDevice ? <Smartphone className="hidden size-4 shrink-0 text-wc-accent min-[375px]:block" aria-hidden="true" /> :
            <Globe className={`size-4 shrink-0 text-wc-accent ${navigation ? "" : "hidden min-[375px]:block"}`} aria-hidden="true" />}
          <span className={navigation ? "wc-browser-toolbar-title max-w-24 truncate text-sm" : "truncate text-sm"}>{name ?? chooseTarget}</span>
          <ChevronDown className="size-3 shrink-0 text-wc-text-secondary" aria-hidden="true" />
        </span>
      </Button>
      {navigation}
      <div className="ms-auto flex shrink-0 items-center">
        {busy ? <Loader2 className="mx-1 size-4 animate-spin text-wc-accent motion-reduce:animate-none" aria-label={t(strings.workspaceTargetHeader.working)} /> :
          status && <span role="status" title={status} aria-label={status} className={`me-1 flex min-w-0 items-center gap-1.5 text-xs text-wc-text-secondary ${navigation ? "wc-browser-toolbar-status" : "sm:me-2"}`}>
            <span className={`size-1.5 shrink-0 rounded-full ${driving === "human" ? "bg-wc-success" : driving === "agent" ? "bg-wc-accent" : "bg-current opacity-60"}`} aria-hidden="true" />
            <span className={`truncate sm:max-w-[12rem] ${driving === "agent" ? "max-w-[5.5rem]" : "hidden sm:inline"}`}>{status}</span>
          </span>}
        {navigation ? <div className="wc-browser-toolbar-shortcuts items-center">{shortcuts}</div> : shortcuts}
        {keyboard}
        {activity}
        {(commands.length > 0 || detail) && <Menu>
          <MenuTrigger {...{ asChild: true }}>
            <IconButton ref={menuTrigger} size="sm" surface="ghost" aria-label={t(strings.workspaceTargetHeader.options)} title={t(strings.workspaceTargetHeader.options)}>
              <Ellipsis aria-hidden="true" />
            </IconButton>
          </MenuTrigger>
          <MenuContent>
            {detail && <div className="max-w-[65vw] px-2.5 py-1.5 text-xs text-wc-text-secondary">
              <p>{detail.label}</p>
              <code className="block select-all truncate" title={detail.id}>{detail.id}</code>
            </div>}
            {commands.map(({ label, disabled, invoke }) => <MenuItem key={label} disabled={disabled} onSelect={invoke}>
              <span className="max-w-[65vw] truncate">{label}</span>
            </MenuItem>)}
          </MenuContent>
        </Menu>}
      </div>
    </header>
  );
}
