import { EmulatorSessions, EmulatorSettings, emulatorPlatform, emulatorRepresentatives } from "./EmulatorSessions";
import { useEffect, useId, useRef, useState, type ReactNode, type RefObject } from "react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { ExternalLink, Settings2, ArrowLeft, Check, ChevronRight, Globe, Loader2, Monitor, Plus, Smartphone, TabletSmartphone, Tv } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ControlBase } from "@vrooli/react-component-library/ControlBase/1";


import { statusBadge } from "../../components/machines/MachineList";
import { useFleet } from "../../hooks/useFleet";
import type { StudioLaunch } from "./useStudioLaunch";
import type { BrowserSessionProfile, DeviceTarget, PhysicalDeviceDiscovery } from "./workspaceTargetAPI";

export interface WorkspaceTargetConversation {
  id: string;
  label: string;
}

export interface WorkspaceTargetSummary {
  id: string;
  name: string;
  kind: "browser" | "device" | "emulator";
  availability: "ready" | "offline";
  driver: "human" | "agent" | "idle" | "releasing";
  screen_state?: "on" | "off";
  platform?: string;
  device_class?: "tv";
  attached_conversations?: WorkspaceTargetConversation[];
  session_profile_name?: string;
  source?: "active-run";
}

export interface EmulatorProfile { id: string; name: string; platform?: string }

const appearance = {
  browser: { Icon: Globe, label: "browser" },
  device: { Icon: Smartphone, label: "physicalDevice" },
  tv: { Icon: Tv, label: "tv" },
  emulator: { Icon: TabletSmartphone, label: "emulator" },
  machine: { Icon: Monitor, label: "machine" },
};

const card = "overflow-hidden rounded-xl border border-wc-default bg-wc-surface-raised/40";
const pickerRow = "w-full !rounded-none !px-3 !py-3 text-start !whitespace-normal sm:!px-4 sm:!py-3.5 hover:!translate-y-0 hover:!shadow-none active:!scale-100 focus-visible:!outline focus-visible:!outline-2 focus-visible:!-outline-offset-2 focus-visible:!outline-wc-accent";
const pickerRowLayout = "grid w-full min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2.5 sm:gap-3";

function targetStatus(target: WorkspaceTargetSummary, t: (key: string) => string) {
  if (target.source === "active-run") return { label: t("workspaceTargetPicker.status.activeRun"), color: "--wc-accent" };
  if (target.availability === "offline") return { label: t("workspaceTargetPicker.status.offline"), color: "--wc-warning" };
  if (target.driver === "releasing") return { label: t("workspaceTargetPicker.status.releasing"), color: "--wc-warning" };
  if (target.driver === "agent") return { label: t("workspaceTargetPicker.status.agentDriving"), color: "--wc-accent" };
  if (target.driver === "human") return { label: t("workspaceTargetPicker.status.inUse"), color: "--wc-success" };
  if (target.screen_state === "off") return { label: t(target.device_class === "tv" ? "workspaceTargetPicker.status.standby" : "workspaceTargetPicker.status.screenOff"), color: "--wc-text-secondary" };
  return { label: t(target.kind === "browser" ? "workspaceTargetPicker.status.ready" : "workspaceTargetPicker.status.connected"), color: "--wc-success" };
}

export interface DependencyRecovery {
  message: string;
  actionLabel: string;
  pendingLabel: string;
  pending: boolean;
  onRun: () => void;
  outcome?: { success: boolean; text: string };
}

interface WorkspaceTargetPickerProps {
  open: boolean;
  returnFocusRef: RefObject<HTMLElement | null>;
  targets: WorkspaceTargetSummary[];
  selected?: Pick<WorkspaceTargetSummary, "id" | "kind" | "source">;
  busy: boolean;
  loading?: boolean;
  onRefresh?: () => void;
  error?: string;
  inventoryError?: string;
  // A recoverable dependency problem (for example Device Control being down),
  // with a heal action and its async state.
  recovery?: DependencyRecovery;
  onClose: () => void;
  onSelect: (target: WorkspaceTargetSummary) => void;
  browserDefault?: string;
  chromeConnection?: ReactNode;
  onBrowseChrome?: () => void;
  focusChrome?: boolean;
  studio?: StudioLaunch;
  onPersonal?: () => void;
  onFresh?: (usage: "once" | "default") => void;
  onAuto?: () => void;
  onFreshGoogle?: () => void;
  onNewBrowser: () => void;
  onBrowseBrowserProfiles?: () => void;
  browserProfileSetup?: {
    profiles?: BrowserSessionProfile[];
    loading: boolean;
    back: () => void;
    reload: () => void;
    start: (profile: BrowserSessionProfile) => void;
  };
  onBrowseEmulators: (platform?: string) => void;
  onBrowsePhysical: () => void;
  onBrowseMachines?: () => void;
  machineSetup?: { chromeMachine?: string; back: () => void; connect: (machineId: string) => void };
  physicalSetup?: {
    discovery?: PhysicalDeviceDiscovery;
    connecting?: DeviceTarget;
    back: () => void;
    reload: () => void;
    connect: (target: DeviceTarget) => void;
  };
  emulatorSetup?: {
    platform?: string;
    profiles: EmulatorProfile[];
    loading?: boolean;
    starting?: EmulatorProfile;
    back: () => void;
    reload: () => void;
    start: (profile: EmulatorProfile) => void;
  };
}

export function WorkspaceTargetPicker({
  open, returnFocusRef, targets, selected, busy, loading, onRefresh, error, inventoryError, recovery, onClose, onSelect, chromeConnection, onBrowseChrome, studio, browserDefault, onFresh, onPersonal, onAuto, onFreshGoogle, onNewBrowser, onBrowseEmulators, onBrowsePhysical, emulatorSetup, physicalSetup,
  onBrowseMachines, machineSetup, onBrowseBrowserProfiles, browserProfileSetup, focusChrome,
}: WorkspaceTargetPickerProps) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string, options?: Record<string, unknown>) => string;
  const screen = useRef<HTMLHeadingElement>(null);
  const [adding, setAdding] = useState(false);
  const page = focusChrome && chromeConnection ? "chrome" : browserProfileSetup ? "browser-profile" : machineSetup ? "machines" : physicalSetup ? "physical" : emulatorSetup ? "emulator" : adding ? "add" : "targets";
  const pageTitle = {
    chrome: t("workspaceTargetPicker.chrome"),
    physical: t("workspaceTargetPicker.title.physical"),
    emulator: t("workspaceTargetPicker.title.emulator"),
    machines: t("workspaceTargetPicker.title.machine"),
    "browser-profile": t("workspaceTargetPicker.title.browserProfiles"),
    add: t("workspaceTargetPicker.title.add"),
    targets: selected ? t("workspaceTargetPicker.title.switch") : t("workspaceTargetPicker.title.targets"),
  }[page];
  const starting = emulatorSetup?.starting;
  useEffect(() => {
    if (!open) setAdding(false);
    else if (screen.current) {
      screen.current.focus({ preventScroll: true });
      const pane = screen.current.closest("section");
      if (pane) pane.scrollTop = 0;
    }
  }, [open, page]);

  const actions = page === "targets" ? (
    <>
      {onFresh && <Button type="button" variant="primary" size="md" onClick={() => onFresh("once")} disabled={busy}
        title={t("workspaceTargetPicker.add.newBrowserDescription")}>
        <span className="inline-flex items-center gap-2"><Globe className="size-4" aria-hidden="true" />{t("workspaceTargetPicker.freshBrowser")}</span>
      </Button>}
      <Button type="button" variant={onFresh ? "secondary" : "primary"} size="md" onClick={() => setAdding(true)} disabled={busy}>
        <span className="inline-flex items-center gap-2"><Plus className="size-4" aria-hidden="true" />{t("workspaceTargetPicker.title.add")}</span>
      </Button>
      {studio && <Button type="button" variant="secondary" size="md" onClick={studio.open}
        title={t("workspaceTargetHeader.studioHint")} disabled={busy || studio.pending}>
        <span className="inline-flex items-center gap-2">
          {studio.pending
            ? <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" />
            : <ExternalLink className="size-4" aria-hidden="true" />}
          {t("workspaceTargetHeader.openStudio")}
        </span>
      </Button>}
      {onRefresh && <Button type="button" variant="secondary" size="md" onClick={onRefresh} disabled={busy || loading}>
        {t("workspaceTargetPicker.action.refresh")}
      </Button>}
    </>
  ) : page === "add" ? <BackButton onClick={() => setAdding(false)} disabled={busy}>{t("workspaceTargetPicker.action.backToTargets")}</BackButton> : undefined;

  useEffect(() => {
    if (open) return () => returnFocusRef.current?.focus();
  }, [open, returnFocusRef]);
  if (!open) return null;

  const isCurrent = (item: WorkspaceTargetSummary) =>
    item.id === selected?.id && item.kind === selected.kind && item.source === selected.source;
  const groups: Record<"inUseHere" | "availableGroup" | "offlineGroup", WorkspaceTargetSummary[]> = {
    inUseHere: [], availableGroup: [], offlineGroup: [],
  };
  const representatives = emulatorRepresentatives(targets, isCurrent);
  for (const item of targets) {
    if (item.kind === "emulator" && representatives.get(emulatorPlatform(item)) !== item) continue;
    const group = isCurrent(item) || item.source === "active-run" ? "inUseHere" :
      item.availability === "offline" ? "offlineGroup" : "availableGroup";
    groups[group].push(item);
  }
  const options = [
    { kind: "device", name: "title.physical", description: "physicalDescription", action: onBrowsePhysical },
    { kind: "emulator", name: "title.emulator", description: "emulatorDescription", action: () => onBrowseEmulators() },
    { kind: "machine", name: "title.machine", description: "machineDescription", action: onBrowseMachines },
  ] as const;
  const heading = "mb-2 flex items-center gap-2 text-sm font-semibold text-wc-text-primary";
  const cards = "grid gap-3 grid-cols-[repeat(auto-fit,minmax(min(100%,20rem),1fr))]";

  return (
    <section aria-label={pageTitle} data-testid="workspace-target-picker"
      className="min-h-0 min-w-0 flex-1 overflow-y-auto [container-type:inline-size] overscroll-contain [scrollbar-gutter:stable]"
      onKeyDown={event => {
        if (event.key === "Escape" && !event.defaultPrevented) {
          event.preventDefault();
          onClose();
        }
      }}>
      {page === "chrome" ? <div className="mx-auto grid max-w-xl gap-3 p-4">
        <h1 ref={screen} tabIndex={-1} className="sr-only">{pageTitle}</h1>
        <div>
          <BackButton onClick={onRefresh ?? onClose} disabled={busy}>{t("workspaceTargetPicker.action.backToTargets")}</BackButton>
        </div>
        {error && <p role="alert" className="text-sm text-wc-text-secondary">{error}</p>}
        {chromeConnection}
      </div> : <div className="mx-auto max-w-4xl px-[clamp(1rem,4cqw,2.5rem)] pb-12 pt-5">
        <header className="mb-5 flex items-center justify-between gap-4">
          <div className="min-w-0">
            <h1 ref={screen} tabIndex={-1} className="text-2xl font-semibold tracking-tight text-wc-text-primary sm:text-3xl">{pageTitle}</h1>
            {page === "targets" && <p className="mt-2 max-w-md text-sm leading-6 text-wc-text-secondary">
              {t("workspaceTargetPicker.targetGuide")}
            </p>}
          </div>
          <svg aria-hidden="true" viewBox="0 0 180 120" fill="none" stroke="currentColor" strokeWidth="2" strokeLinejoin="round"
            className="w-[min(23cqw,9rem)] shrink-0 text-wc-accent">
            <defs><pattern id="device-grid" width="9" height="9" patternUnits="userSpaceOnUse"><circle cx="2" cy="2" r=".9" stroke="none" fill="currentColor" /></pattern></defs>
            <path fill="url(#device-grid)" opacity=".35" stroke="none" d="M0 0h180v120H0z"/>
            <g transform="translate(17 23) skewY(-8)" className="fill-wc-surface-base">
              <rect width="119" height="71" rx="6"/><path d="M0 15h119M44 84h31M59 71v13M9 8h3m4 0h3m4 0h3"/>
              <path d="M17 27h84v32H17z" fill="currentColor" opacity=".14"/>
              <path d="m50 35 7 7-7 7m12 0h10"/>
            </g>
            <g transform="translate(116 39) skewY(10)" className="fill-wc-surface-base">
              <rect width="39" height="68" rx="6"/><path d="M13 6h13M15 62h9"/><circle cx="20" cy="34" r="5" fill="currentColor"/>
            </g>
          </svg>
        </header>
        {actions && <div className="mb-4 flex flex-wrap items-start gap-2">
          {actions}
        </div>}
        <div className={page === "targets" || page === "add" ? "" : card}>
      {error && page !== "targets" && <p role="alert" className={`text-sm text-wc-text-primary ${page === "add" ? "px-4 py-3" : "mb-3"}`}>{error}</p>}
      {browserProfileSetup ? (
        <div className="space-y-3 p-4">
          {onAuto && <AddOption kind="browser" name={t("workspaceTargetPicker.add.auto")} description={t("workspaceTargetPicker.add.autoHelp")} busy={busy} onClick={onAuto} />}
          {onPersonal ? <AddOption kind="browser" name={t("workspaceTargetPicker.add.personal")} description={t("workspaceTargetPicker.add.personalReady")} busy={busy} onClick={onPersonal} /> :
            chromeConnection ?? <p className="py-3 text-sm text-wc-text-secondary"><strong className="block text-wc-text-primary">{t("workspaceTargetPicker.add.personal")}</strong>{t("workspaceTargetPicker.add.personalHelp")}</p>}
          {onFresh && <AddOption kind="browser" name={t("workspaceTargetPicker.add.fresh")} description={t("workspaceTargetPicker.add.newBrowserDescription")} busy={busy} onClick={() => onFresh("default")} />}
          <p className="mt-4 text-sm text-wc-text-secondary">{t("workspaceTargetPicker.browserProfiles.intro")}</p>
          {browserProfileSetup.loading && <p role="status" className="flex items-center gap-2 text-sm text-wc-text-secondary">
            <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" />{t("workspaceTargetPicker.loading.browserProfiles")}
          </p>}
          {browserProfileSetup.profiles?.length === 0 && <p className="text-sm text-wc-text-secondary">{t("workspaceTargetPicker.browserProfiles.empty")}</p>}
          <ul aria-label={t("workspaceTargetPicker.browserProfiles.listLabel")} className="divide-y divide-wc-default overflow-hidden rounded-lg border-wc-default empty:hidden [&:not(:empty)]:border">
            {browserProfileSetup.profiles?.map((profile) => <li key={profile.id}>
              <AddOption kind="browser" name={profile.name} description={t("workspaceTargetPicker.browserProfiles.openCopy")} busy={busy} onClick={() => browserProfileSetup.start(profile)} />
            </li>)}
          </ul>
          <div className="flex flex-wrap gap-2">
            <BackButton onClick={browserProfileSetup.back} disabled={busy}>{t("workspaceTargetPicker.action.back")}</BackButton>
            {error && !browserProfileSetup.profiles && <Button type="button" variant="secondary" size="md" disabled={busy || browserProfileSetup.loading} onClick={browserProfileSetup.reload}>{t("workspaceTargetPicker.action.retry")}</Button>}
          </div>
        </div>
      ) : machineSetup ? (
        <div className="space-y-3 p-4">
          {machineSetup.chromeMachine !== undefined && <p className="text-sm text-wc-text-primary">
            {t("workspaceTargetPicker.machines.chromeGuide")}
            {machineSetup.chromeMachine && <strong className="block break-words">{machineSetup.chromeMachine}</strong>}
          </p>}
          <MachineChoices busy={busy} connect={machineSetup.connect} />
          <BackButton onClick={machineSetup.back} disabled={busy}>{t("workspaceTargetPicker.action.back")}</BackButton>
        </div>
      ) : physicalSetup ? (
        <div className="space-y-3 p-4">
          {busy && <p role="status" className="flex items-center gap-2 text-sm text-wc-text-secondary">
            <Loader2 className="h-4 w-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
            {physicalSetup.connecting ? t("workspaceTargetPicker.loading.connecting", { name: physicalSetup.connecting.name }) : t("workspaceTargetPicker.loading.checkingAndroid")}
          </p>}
          {physicalSetup.discovery?.discovery_available === false && (
            <p role="alert" className="text-sm text-wc-text-primary">
              {t("workspaceTargetPicker.physical.discoveryFailed")}{physicalSetup.discovery.targets.length > 0 && ` ${t("workspaceTargetPicker.physical.knownDevicesAvailable")}`}
            </p>
          )}
          {physicalSetup.discovery?.targets.length === 0 && physicalSetup.discovery.discovery_available && !busy && (
            <p className="text-sm text-wc-text-secondary">{t("workspaceTargetPicker.physical.empty")}</p>
          )}
          <ul aria-label={t("workspaceTargetPicker.physical.listLabel")} className="space-y-2">
            {physicalSetup.discovery?.targets.map((device) => {
              const ready = device.availability === "ready";
              const authorize = device.connection_issue === "authorization_required";
              const state = physicalSetup.discovery?.discovery_available ? targetStatus(device, t).label : t("workspaceTargetPicker.physical.checkConnection");
              const Icon = device.device_class === "tv" ? Tv : Smartphone;
              return (
                <li key={device.id} className="flex min-w-0 flex-wrap items-center gap-2 rounded-md border border-wc-default px-3 py-2">
                  <Icon className="h-4 w-4 shrink-0" aria-hidden="true" />
                  <div className="min-w-0 flex-1">
                    <p className="break-words text-sm font-medium">{device.name}</p>
                    <p className="text-xs text-wc-text-secondary">{authorize ? t("workspaceTargetPicker.physical.approvalNeeded") : !ready ? t("workspaceTargetPicker.status.offline") : state}</p>
                  </div>
                  <Button type="button" variant="secondary" size="md" disabled={busy}
                    aria-label={`${t(ready ? "workspaceTargetPicker.action.open" : authorize ? "workspaceTargetPicker.action.check" : "workspaceTargetPicker.action.reconnect")} ${device.name}`}
                    onClick={() => physicalSetup.connect(device)}>
                    {ready ? t("workspaceTargetPicker.action.open") : authorize ? t("workspaceTargetPicker.action.checkAgain") : t("workspaceTargetPicker.action.reconnect")}
                  </Button>
                </li>
              );
            })}
          </ul>
          {physicalSetup.discovery && <section aria-label={t("workspaceTargetPicker.physical.setupTitle")} className="rounded-md bg-wc-surface-input p-3">
            <h3 className="text-sm font-medium">{t("workspaceTargetPicker.physical.setupTitle")}</h3>
            <ol className="mt-2 list-decimal space-y-1 ps-5 text-sm text-wc-text-secondary">
              <li>{t("workspaceTargetPicker.physical.setupStep1")}</li>
              <li>{t("workspaceTargetPicker.physical.setupStep2")}</li>
              <li>{t("workspaceTargetPicker.physical.setupStep3")}</li>
            </ol>
          </section>}
          <div className="flex flex-wrap gap-2 pt-1">
            <BackButton onClick={physicalSetup.back} disabled={busy}>{t("workspaceTargetPicker.action.back")}</BackButton>
            <Button type="button" variant="primary" size="md" onClick={physicalSetup.reload} disabled={busy}>{t("workspaceTargetPicker.physical.checkForDevices")}</Button>
          </div>
        </div>
      ) : emulatorSetup ? (
        <div>
          <EmulatorSessions sessions={targets.filter(item => item.kind === "emulator" && emulatorPlatform(item) === (emulatorSetup.platform ?? "android"))}
            renderSession={(session, label) => <TargetCard key={session.id} target={session} name={label}
              current={isCurrent(session)} featured={false} busy={busy || Boolean(starting)}
              onSelect={() => { emulatorSetup.back(); onSelect(session); }} />} />
          {(emulatorSetup.loading || starting) && <p role="status" className="flex items-center gap-2 py-3 text-sm text-wc-text-secondary">
            <Loader2 className="h-4 w-4 animate-spin motion-reduce:animate-none" aria-hidden="true" />
            {starting ? t("workspaceTargetPicker.loading.waitingForEmulator", { name: starting.name }) : t("workspaceTargetPicker.loading.emulatorProfiles")}
          </p>}
          {!emulatorSetup.loading && !busy && !error && emulatorSetup.profiles.length === 0 && (
            <p className="py-3 text-sm text-wc-text-secondary">{t("workspaceTargetPicker.emulator.empty")}</p>
          )}
          <ul aria-label={t("workspaceTargetPicker.emulator.listLabel")} className="space-y-1">
            {emulatorSetup.profiles.map((profile) => (
              <li key={profile.id} className="flex items-center gap-3 rounded-md border border-wc-default px-3 py-2">
                <TabletSmartphone className="h-4 w-4 shrink-0" aria-hidden="true" />
                <span className="min-w-0 flex-1 break-words">{profile.name}</span>
                <Button type="button" variant="secondary" size="md" aria-label={`${t("workspaceTargetPicker.action.start")} ${profile.name}`} disabled={busy || Boolean(starting)}
                  onClick={() => emulatorSetup.start(profile)}>
                  {t("workspaceTargetPicker.action.start")}
                </Button>
              </li>
            ))}
          </ul>
          <div className="mt-3 flex flex-wrap gap-2 pt-2">
            <BackButton onClick={emulatorSetup.back} disabled={busy}>{t("workspaceTargetPicker.action.back")}</BackButton>
            {error && emulatorSetup.profiles.length === 0 && <Button type="button" variant="secondary" size="md" onClick={emulatorSetup.reload} disabled={busy}>{t("workspaceTargetPicker.action.retry")}</Button>}
          </div>
        </div>
      ) : adding ? (
        <div>
          <div className={card + " mb-6 flex items-center gap-2"}>
            <div className="min-w-0 flex-1"><AddOption kind="browser" name={t("workspaceTargetPicker.add.newBrowser")}
              description={browserDefault ?? t("workspaceTargetPicker.add.newBrowserDescription")} busy={busy} onClick={onNewBrowser} /></div>
            {onBrowseBrowserProfiles && <IconButton size="sm" surface="ghost" aria-label={t("workspaceTargetPicker.add.savedProfile")} title={t("workspaceTargetPicker.add.savedProfile")} disabled={busy} onClick={onBrowseBrowserProfiles}><Settings2 /></IconButton>}
          </div>
          {onFreshGoogle && <AddOption kind="browser" name={t("chromeConnection.freshGoogle")} description={t("workspaceTargetPicker.add.newBrowserDescription")} busy={busy} onClick={onFreshGoogle} />}
          <h2 className={heading}>{t("workspaceTargetPicker.profilesDevices")}</h2>
          <ul aria-label={t("workspaceTargetPicker.add.listLabel")} className={cards}>
            {onBrowseChrome && <ChromeTargetCard busy={busy} onBrowse={onBrowseChrome} />}
            {options.map(({ kind, name, description, action }) => action && (
              <li key={name} className={card}>
                <AddOption kind={kind} name={t("workspaceTargetPicker." + name)}
                  description={t("workspaceTargetPicker.add." + description)} busy={busy} onClick={action} />
              </li>
            ))}
          </ul>
        </div>
      ) : (
        <div>
          {(error || inventoryError) && <p role="alert" className="mb-4 text-sm leading-6 text-wc-text-secondary">{error || inventoryError}</p>}
          {recovery && <div className="mb-4 grid gap-2 rounded-xl border border-wc-default bg-wc-surface-raised px-3 py-2.5">
            <p className="m-0 text-sm leading-6 text-wc-text-secondary">{recovery.message}</p>
            {recovery.outcome && <p role="status" aria-live="polite"
              className={"m-0 text-sm leading-6 " + (recovery.outcome.success ? "text-wc-success" : "text-wc-danger")}>{recovery.outcome.text}</p>}
            <div>
              <Button type="button" variant="secondary" size="sm" disabled={recovery.pending} onClick={recovery.onRun}>
                <span className="inline-flex items-center gap-1.5">
                  {recovery.pending && <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />}
                  {recovery.pending ? recovery.pendingLabel : recovery.actionLabel}
                </span>
              </Button>
            </div>
          </div>}
          <ul aria-label={t("workspaceTargetPicker.action.targetsLabel")} className="space-y-6">
            {Object.entries(groups).map(([group, members]) => (members.length > 0 || (group === "availableGroup" && onBrowseChrome)) && (
              <li key={group}>
                <h2 className={heading}>
                  {t("workspaceTargetPicker." + group)}
                  <span className="rounded-full bg-wc-surface-raised px-2 text-xs tabular-nums text-wc-text-secondary">{members.length + (group === "availableGroup" && onBrowseChrome ? 1 : 0)}</span>
                </h2>
                <ul className={group === "inUseHere" ? "grid gap-3" : cards}>
                  {group === "availableGroup" && onBrowseChrome && <ChromeTargetCard busy={busy} onBrowse={onBrowseChrome} />}
                  {members.map((target) => {
                    const config = target.kind === "browser" && onBrowseBrowserProfiles ? (
                      <IconButton size="sm" surface="ghost" aria-label={t("workspaceTargetPicker.add.savedProfile") + " · " + target.name}
                        disabled={busy} onClick={onBrowseBrowserProfiles}><Settings2 /></IconButton>
                    ) : target.kind === "emulator" && <EmulatorSettings disabled={busy}
                      label={`${t("workspaceTargetPicker.emulator.listLabel")} · ${target.name}`}
                      open={() => onBrowseEmulators(emulatorPlatform(target))} />;
                    return <TargetCard config={config} key={`${target.source ?? target.kind}:${target.id}`} target={target}
                      current={isCurrent(target)} featured={group === "inUseHere"} busy={busy} onSelect={onSelect} />;
                  })}
                </ul>
              </li>
            ))}
          </ul>
          {loading && <p role="status" className="flex items-center gap-2 px-4 py-3 text-sm text-wc-text-secondary">
            <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
            {targets.length ? t("workspaceTargetPicker.loading.more") : t("workspaceTargetPicker.loading.initial")}
          </p>}
          {!busy && !loading && !error && !inventoryError && targets.length === 0 && <p className="px-4 py-5 text-sm text-wc-text-secondary">{t("workspaceTargetPicker.empty.targets")}</p>}
        </div>
      )}
        </div>
      </div>}
    </section>
  );
}

function MachineChoices({ busy, connect }: { busy: boolean; connect: (machineId: string) => void }) {
  const { t } = useTranslation();
  const translate = t as (key: string, options?: Record<string, unknown>) => string;
  const fleet = useFleet(true);
  const machines = fleet.data?.machines.filter(({ target }) => Boolean(target.node_id)) ?? [];
  const unavailable = fleet.isError || fleet.data?.status === "unreachable";

  return <>
    {fleet.isLoading && <p role="status" className="text-sm text-wc-text-secondary">{translate("workspaceTargetPicker.loading.machines")}</p>}
    {unavailable && <div className="flex flex-wrap items-center gap-2">
      <p role="alert" className="text-sm text-wc-text-primary">{translate("workspaceTargetPicker.machines.refreshFailed")}</p>
      <Button type="button" variant="secondary" size="md" disabled={busy || fleet.isFetching} onClick={() => { void fleet.refetch(); }}>{translate("workspaceTargetPicker.action.retry")}</Button>
    </div>}
    {fleet.isSuccess && !unavailable && machines.length === 0 && (
      <p className="text-sm text-wc-text-secondary">{translate("workspaceTargetPicker.machines.empty")}</p>
    )}
    {machines.length > 0 && <ul aria-label={translate("workspaceTargetPicker.machines.listLabel")} className="divide-y divide-wc-default rounded-lg border border-wc-default">
      {machines.map((machine) => (
        <li key={machine.target.id}>
          <AddOption kind="machine" name={machine.target.label}
            description={[machine.target.os, unavailable ? translate("workspaceTargetPicker.machines.reachabilityUnknown") : statusBadge(machine, translate).label].filter(Boolean).join(" · ")}
            busy={busy} onClick={() => connect(machine.target.id)} />
        </li>
      ))}
    </ul>}
  </>;
}

function BackButton({ children, onClick, disabled }: { children: string; onClick: () => void; disabled: boolean }) {
  return <Button type="button" variant="ghost" size="md" onClick={onClick} disabled={disabled}>
    <span className="inline-flex items-center gap-2">
      <ArrowLeft className="h-4 w-4" aria-hidden="true" /> {children}
    </span>
  </Button>;
}

function TargetGlyph({ kind }: { kind: keyof typeof appearance }) {
  const { Icon } = appearance[kind];
  const tint = kind === "emulator"
    ? "border-[color:color-mix(in_srgb,var(--color-info)_28%,transparent)] bg-[color:color-mix(in_srgb,var(--color-info)_12%,transparent)] text-[color:color-mix(in_srgb,var(--color-info)_66%,rgb(var(--wc-text-primary)))]"
    : "border-wc-accent bg-wc-accent/10 text-wc-accent";
  return <span className={`grid size-9 shrink-0 place-items-center rounded-lg border sm:size-10 ${tint}`}><Icon className="size-[17px]" aria-hidden="true" /></span>;
}

function AddOption({ kind, name, description, busy, onClick }: {
  kind: keyof typeof appearance; name: string; description: string; busy: boolean; onClick: () => void;
}) {
  const descriptionId = useId();
  return (
    <ControlBase type="button" variant="ghost" size="lg" aria-label={name} aria-describedby={descriptionId} disabled={busy} onClick={onClick}
      className={`${pickerRow} min-w-0 !h-full !min-h-20 hover:!bg-wc-accent/5`}>
      <span className={pickerRowLayout}>
        <TargetGlyph kind={kind} />
        <span className="min-w-0">
          <span className="block font-semibold leading-5 text-wc-text-primary [overflow-wrap:anywhere]">{name}</span>
          <span id={descriptionId} className="block text-xs font-normal leading-4 text-wc-text-secondary [overflow-wrap:anywhere]">{description}</span>
        </span>
        <ChevronRight className="size-3.5 shrink-0 text-wc-text-muted" aria-hidden="true" />
      </span>
    </ControlBase>
  );
}

function ChromeTargetCard({ busy, onBrowse }: { busy: boolean; onBrowse: () => void }) {
  const { t: translate } = useTranslation();
  const t = translate as (key: string) => string;
  const descriptionId = useId();
  return <li className={card}>
    <ControlBase type="button" variant="ghost" size="lg" aria-label={t("workspaceTargetPicker.chrome")}
      aria-describedby={descriptionId} disabled={busy} onClick={onBrowse}
      className={`${pickerRow} min-w-0 !h-full !min-h-20 hover:!bg-wc-accent/5`}>
      <span className={pickerRowLayout}>
        <span className="grid size-9 shrink-0 place-items-center rounded-lg border border-wc-accent bg-wc-accent/10 text-wc-accent sm:size-10">
          <Globe className="size-[17px]" aria-hidden="true" />
        </span>
        <span className="min-w-0">
          <span className="block font-semibold leading-5 text-wc-text-primary [overflow-wrap:anywhere]">{t("workspaceTargetPicker.chrome")}</span>
          <span id={descriptionId} className="block text-xs font-normal leading-4 text-wc-text-secondary [overflow-wrap:anywhere]">{t("workspaceTargetPicker.chromeDescription")}</span>
        </span>
        <ChevronRight className="size-3.5 shrink-0 text-wc-text-muted" aria-hidden="true" />
      </span>
    </ControlBase>
  </li>;
}

function TargetCard({ target, config, name, current, featured, busy, onSelect }: Pick<WorkspaceTargetPickerProps, "busy" | "onSelect"> & {
  target: WorkspaceTargetSummary;
  config?: ReactNode;
  name?: string;
  current: boolean;
  featured: boolean;
}) {
  const { t: translate } = useTranslation();
  const t = translate as (key: string) => string;
  const id = useId();
  const nameId = id + "-name";
  const kindId = id + "-kind";
  const statusId = id + "-status";
  const attachmentId = id + "-attachment";
  const kind = target.device_class === "tv" ? "tv" : target.kind;
  const label = t(`workspaceTargetPicker.kind.${appearance[kind].label}`);
  const attachments = target.attached_conversations?.map(({ label }) => label).join(", ");
  const status = targetStatus(target, t);
  const Indicator = current ? Check : ChevronRight;
  return (
    <li className={card + (featured ? " !border-wc-accent/50" : "") + (config ? " flex items-center gap-2 pe-2" : "")}>
      <ControlBase type="button" variant="ghost" size="lg" disabled={busy} aria-current={current || undefined}
        aria-labelledby={nameId} aria-describedby={[kindId, statusId, attachments && attachmentId].filter(Boolean).join(" ")}
        className={`${pickerRow} min-w-0 !h-full !min-h-20 hover:!bg-wc-accent/5 ${current ? "!bg-wc-surface-input" : ""}`} onClick={() => onSelect(target)}>
        <span className={pickerRowLayout}>
          <TargetGlyph kind={kind} />
          <span className="min-w-0">
            <span id={nameId} className="block font-semibold leading-5 text-wc-text-primary [overflow-wrap:anywhere]">{name ?? target.name}</span>
            <span id={kindId} className="block text-xs font-normal leading-4 text-wc-text-secondary">{label}{target.session_profile_name && ` · ${target.session_profile_name}`}</span>
            {attachments && <span id={attachmentId} className="mt-0.5 block text-xs font-normal leading-4 text-wc-text-secondary [overflow-wrap:anywhere]">
              {`${t(target.source === "active-run" ? "workspaceTargetPicker.attachment.activeRun" : "workspaceTargetPicker.attachment.shared")} ${attachments}`}
            </span>}
            <span className="mt-1 flex items-start gap-1.5 text-xs leading-4 [overflow-wrap:anywhere]"
              style={{ color: `color-mix(in srgb, rgb(var(${status.color})) 58%, rgb(var(--wc-text-primary)))` }}>
              <span aria-hidden="true" className="mt-[5px] size-1.5 shrink-0 rounded-full bg-current" />
              <span id={statusId}>{status.label}</span>
            </span>
          </span>
          <Indicator className="size-3.5 shrink-0 text-wc-text-muted" aria-hidden="true" />
        </span>
      </ControlBase>
      {config}
    </li>
  );
}
