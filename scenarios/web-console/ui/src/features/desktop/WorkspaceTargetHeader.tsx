import type { ReactNode, RefObject } from "react";
import { ArrowLeft, Check, Chrome, Plus, ChevronDown, Settings2, Globe, Loader2, Smartphone, Tv, X } from "lucide-react";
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
  icon?: "chrome" | "settings" | "add";
  current?: boolean;
}

export function WorkspaceTargetHeader({
  sidebarToggle, paneActions, picking, name, isDevice, isTV, status, driving, busy, onClose, onSwitch, shortcuts,
  sessions, sessionActions, onSessionsOpen, commands, detail, menuTrigger, navigation, keyboard, activity,
}: {
  sidebarToggle?: ReactNode;
  paneActions?: ReactNode;
  name?: string;
  isDevice: boolean;
  isTV?: boolean;
  status?: string;
  driving: "human" | "agent" | "idle";
  picking?: boolean;
  busy: boolean;
  onClose: () => void;
  onSwitch: () => void;
  shortcuts?: ReactNode;
  sessions?: WorkspaceTargetCommand[];
  sessionActions?: WorkspaceTargetCommand[];
  onSessionsOpen?: () => void;
  commands: WorkspaceTargetCommand[];
  detail?: { label: string; id: string };
  menuTrigger: RefObject<HTMLButtonElement>;
  navigation?: ReactNode;
  keyboard?: ReactNode;
  activity?: ReactNode;
}) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const chooseTarget = t(strings.workspaceTargetHeader.chooseTarget);
  const title = navigation ? (
    <button type="button" aria-label={name ?? chooseTarget} title={name ?? chooseTarget} disabled={busy}
      className="grid size-8 shrink-0 place-items-center rounded-full text-wc-accent hover:bg-wc-accent/10 focus-visible:outline-wc-accent data-[state=open]:bg-wc-accent/15">
      {sessions?.some(item => item.current && item.icon === "chrome") ? <Chrome className="size-[18px]" /> : <Globe className="size-[18px]" />}
    </button>
  ) : (
    <Button type="button" variant="ghost" size="sm" className="min-w-0 !px-1 sm:!px-2"
      onClick={sessions ? undefined : onSwitch} disabled={busy} aria-label={name ?? chooseTarget} title={name ?? chooseTarget}>
      {isTV ? <Tv /> : isDevice ? <Smartphone /> : <Globe className="text-wc-accent" />}
      <span className="truncate text-sm">{name ?? chooseTarget}</span>
      <ChevronDown className="size-3 shrink-0 text-wc-text-secondary" aria-hidden="true" />
    </Button>
  );
  const row = ({ label, disabled, invoke, current, icon }: WorkspaceTargetCommand, index: number) => {
    const Icon = icon === "chrome" ? Chrome : icon === "settings" ? Settings2 : icon === "add" ? Plus : Globe;
    return <MenuItem key={index} disabled={disabled} onSelect={invoke}>
      <span aria-current={current || undefined} className={`flex min-w-0 items-center gap-2.5 text-sm ${current ? "font-semibold text-wc-accent" : ""}`}>
        <Icon aria-hidden="true" className="size-4 shrink-0" />
        <span className="min-w-0 flex-1 truncate">{label}</span>
        {current && <Check aria-hidden="true" className="size-4 text-wc-accent" />}
      </span>
    </MenuItem>;
  };
  const selector = sessions ? <Menu onOpenChange={open => { if (open) onSessionsOpen?.(); }}>
    <MenuTrigger {...{ asChild: true }}>{title}</MenuTrigger>
    <MenuContent className="wc-browser-menu w-64 max-w-[90vw]">
      <div className="max-h-[45dvh] overflow-y-auto">{sessions.map(row)}</div>
      {sessionActions?.length ? <div className="mt-1 border-t border-wc-default pt-1">{sessionActions.map(row)}</div> : null}
    </MenuContent>
  </Menu> : title;
  return (
    <header className={`wc-chrome-surface wc-chrome-fg flex shrink-0 items-center border-b border-wc-default ${navigation ? "wc-browser-toolbar min-h-11 flex-wrap gap-x-0.5 px-1" : "h-11 gap-1 px-2"}`}>
      {sidebarToggle}
      {(picking || name) && <IconButton size="sm" surface="ghost" disabled={busy} onClick={onSwitch}
        aria-label={t(picking ? strings.workspaceTargetPicker.action.closePicker : strings.workspaceTargetPicker.title.switch)}
        title={t(picking ? strings.workspaceTargetPicker.action.closePicker : strings.workspaceTargetPicker.title.switch)}><ArrowLeft /></IconButton>}
      {picking && <span className="min-w-0 flex-1 truncate text-sm font-medium">{t(strings.workspaceTargetPicker.title.targets)}</span>}
      {!picking && (navigation ? (
        <div className="wc-address-pill flex h-9 min-w-0 flex-1 items-center rounded-full border border-wc-default bg-wc-surface-raised ps-0.5 transition-colors focus-within:border-wc-accent focus-within:ring-2 focus-within:ring-wc-accent/15">
          {selector}
          {navigation}
        </div>
      ) : selector)}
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
              <Settings2 aria-hidden="true" />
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
        {paneActions}
        <IconButton size="xs" surface="ghost" aria-label={t(strings.workspaceTargetHeader.back)} title={t(strings.workspaceTargetHeader.back)} disabled={busy} onClick={onClose}><X /></IconButton>
      </div>
    </header>
  );
}
