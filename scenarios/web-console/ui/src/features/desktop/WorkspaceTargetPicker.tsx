import { useEffect, useId, useRef, useState, type RefObject } from "react";
import { ArrowLeft, Check, ChevronRight, Globe, Loader2, Monitor, Plus, Smartphone, TabletSmartphone, Tv } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ControlBase } from "@vrooli/react-component-library/ControlBase/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { OverlayActionBar, type OverlayActionList } from "@vrooli/react-component-library/OverlayActionBar/1";
import { statusBadge } from "../../components/machines/MachineList";
import { useFleet } from "../../hooks/useFleet";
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
  device_class?: "tv";
  attached_conversations?: WorkspaceTargetConversation[];
  session_profile_name?: string;
  source?: "active-run";
}

export interface EmulatorProfile { id: string; name: string }

const appearance = {
  browser: { Icon: Globe, label: "browser" },
  device: { Icon: Smartphone, label: "physicalDevice" },
  tv: { Icon: Tv, label: "tv" },
  emulator: { Icon: TabletSmartphone, label: "emulator" },
  machine: { Icon: Monitor, label: "machine" },
};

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

interface WorkspaceTargetPickerProps {
  open: boolean;
  returnFocusRef: RefObject<HTMLElement | null>;
  targets: WorkspaceTargetSummary[];
  selected?: Pick<WorkspaceTargetSummary, "id" | "kind" | "source">;
  busy: boolean;
  loading?: boolean;
  onRefresh?: () => void;
  error?: string;
  onClose: () => void;
  onSelect: (target: WorkspaceTargetSummary) => void;
  shareLabel?: string;
  onNewBrowser: () => void;
  onBrowseBrowserProfiles?: () => void;
  browserProfileSetup?: {
    profiles?: BrowserSessionProfile[];
    loading: boolean;
    back: () => void;
    reload: () => void;
    start: (profile: BrowserSessionProfile) => void;
  };
  onBrowseEmulators: () => void;
  onBrowsePhysical: () => void;
  onBrowseMachines?: () => void;
  machineSetup?: { back: () => void; connect: (machineId: string) => void };
  physicalSetup?: {
    discovery?: PhysicalDeviceDiscovery;
    connecting?: DeviceTarget;
    back: () => void;
    reload: () => void;
    connect: (target: DeviceTarget) => void;
  };
  emulatorSetup?: {
    profiles: EmulatorProfile[];
    loading?: boolean;
    starting?: EmulatorProfile;
    back: () => void;
    reload: () => void;
    start: (profile: EmulatorProfile) => void;
  };
}

export function WorkspaceTargetPicker({
  open, returnFocusRef, targets, selected, busy, loading, onRefresh, error, onClose, onSelect, shareLabel, onNewBrowser, onBrowseEmulators, onBrowsePhysical, emulatorSetup, physicalSetup,
  onBrowseMachines, machineSetup, onBrowseBrowserProfiles, browserProfileSetup,
}: WorkspaceTargetPickerProps) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string, options?: Record<string, unknown>) => string;
  const screen = useRef<HTMLDivElement>(null);
  const targetLabelId = useId();
  const [adding, setAdding] = useState(false);
  const page = browserProfileSetup ? "browser-profile" : machineSetup ? "machines" : physicalSetup ? "physical" : emulatorSetup ? "emulator" : adding ? "add" : "targets";
  const pageTitle = {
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
    else screen.current?.focus();
  }, [open, page]);

  const primaryAction: OverlayActionList[0] = {
    id: "add-target",
    label: t("workspaceTargetPicker.title.add"),
    onSelect: () => setAdding(true),
    disabled: busy,
    primary: true,
    icon: <Plus className="h-4 w-4" aria-hidden="true" />,
  };
  const footerActions: OverlayActionList = error && onRefresh
    ? [primaryAction, {
        id: "refresh-targets",
        label: t("workspaceTargetPicker.action.refresh"),
        onSelect: onRefresh,
        disabled: busy || loading,
        primary: false,
      }]
    : [primaryAction];
  const footer = page === "targets" ? (
    <OverlayActionBar actions={footerActions} />
  ) : page === "add" ? <BackButton onClick={() => setAdding(false)} disabled={busy}>{t("workspaceTargetPicker.action.backToTargets")}</BackButton> : undefined;

  return (
    <ResponsiveDialog open={open} onClose={onClose} initialFocusRef={screen} returnFocusRef={returnFocusRef}
      title={pageTitle} closeLabel={t("workspaceTargetPicker.action.closePicker")} size="md"
      contentPadding={page === "targets" || page === "add" ? "none" : "comfortable"} footer={footer}
      panelClassName="[&>header]:!items-center [&>header]:!px-4 [&>header]:!pb-2 [&>header]:!pt-3 md:[&>header]:!pt-2 [&>footer]:!px-4 [&>footer]:!pt-3 [&>footer>div]:!flex"
      testId="workspace-target-picker">
      {error && <p role="alert" className={`text-sm text-wc-text-primary ${page === "targets" || page === "add" ? "px-4 py-3" : "mb-3"}`}>{error}</p>}
      {browserProfileSetup ? (
        <div ref={screen} tabIndex={-1} className="space-y-3">
          <p className="text-sm text-wc-text-secondary">{t("workspaceTargetPicker.browserProfiles.intro")}</p>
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
        <div ref={screen} tabIndex={-1} className="space-y-3">
          <MachineChoices busy={busy} connect={machineSetup.connect} />
          <BackButton onClick={machineSetup.back} disabled={busy}>{t("workspaceTargetPicker.action.back")}</BackButton>
        </div>
      ) : physicalSetup ? (
        <div ref={screen} tabIndex={-1} className="space-y-3">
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
        <div ref={screen} tabIndex={-1}>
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
        <div ref={screen} tabIndex={-1}>
          <ul aria-label={t("workspaceTargetPicker.add.listLabel")} className="divide-y divide-wc-default">
            <li><AddOption kind="browser" name={t("workspaceTargetPicker.add.newBrowser")} description={t("workspaceTargetPicker.add.newBrowserDescription")} busy={busy} onClick={onNewBrowser} /></li>
            {onBrowseBrowserProfiles && <li><AddOption kind="browser" name={t("workspaceTargetPicker.add.savedProfile")} description={t("workspaceTargetPicker.add.savedProfileDescription")} busy={busy} onClick={onBrowseBrowserProfiles} /> </li>}
            <li><AddOption kind="device" name={t("workspaceTargetPicker.title.physical")} description={t("workspaceTargetPicker.add.physicalDescription")} busy={busy} onClick={onBrowsePhysical} /></li>
            <li><AddOption kind="emulator" name={t("workspaceTargetPicker.title.emulator")} description={t("workspaceTargetPicker.add.emulatorDescription")} busy={busy} onClick={onBrowseEmulators} /></li>
            {onBrowseMachines && <li><AddOption kind="machine" name={t("workspaceTargetPicker.title.machine")} description={t("workspaceTargetPicker.add.machineDescription")} busy={busy} onClick={onBrowseMachines} /> </li>}
          </ul>
        </div>
      ) : (
        <div ref={screen} tabIndex={-1}>
          <p className="border-b border-wc-default px-4 py-3 text-sm leading-5 text-wc-text-secondary">
            {shareLabel ? t("workspaceTargetPicker.browserShareGuide", { action: shareLabel }) : t("workspaceTargetPicker.targetGuide")}
          </p>
          {loading && <p role="status" className="flex items-center gap-2 px-4 py-3 text-sm text-wc-text-secondary">
            <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
            {targets.length ? t("workspaceTargetPicker.loading.more") : t("workspaceTargetPicker.loading.initial")}
          </p>}
          {!busy && !loading && !error && targets.length === 0 && <p className="px-4 py-5 text-sm text-wc-text-secondary">{t("workspaceTargetPicker.empty.targets")}</p>}
          <ul aria-label={t("workspaceTargetPicker.action.targetsLabel")} className="divide-y divide-wc-default">
            {targets.map((target, index) => {
              const nameId = `${targetLabelId}-name-${index}`;
              const kindId = `${targetLabelId}-kind-${index}`;
              const statusId = `${targetLabelId}-status-${index}`;
              const attachmentId = `${targetLabelId}-attachment-${index}`;
              const kind = target.device_class === "tv" ? "tv" : target.kind;
              const label = t(`workspaceTargetPicker.kind.${appearance[kind].label}`);
              const current = target.id === selected?.id && target.kind === selected.kind && target.source === selected.source;
              const attachments = target.attached_conversations?.map(({ label }) => label).join(", ");
              const status = targetStatus(target, t);
              const Indicator = current ? Check : ChevronRight;
              return (
                <li key={`${target.source ?? target.kind}:${target.id}`}>
                  <ControlBase type="button" variant="ghost" size="lg" disabled={busy} aria-current={current || undefined}
                    aria-labelledby={nameId} aria-describedby={[kindId, statusId, attachments && attachmentId].filter(Boolean).join(" ")}
                    className={`${pickerRow} hover:!bg-wc-accent/5 ${current ? "!bg-wc-surface-input" : ""}`} onClick={() => onSelect(target)}>
                    <span className={pickerRowLayout}>
                      <TargetGlyph kind={kind} />
                      <span className="min-w-0">
                        <span id={nameId} className="block font-semibold leading-5 text-wc-text-primary [overflow-wrap:anywhere]">{target.name}</span>
                        <span id={kindId} className="block text-xs font-normal leading-4 text-wc-text-secondary">{label}{target.session_profile_name && ` · ${target.session_profile_name}`}</span>
                        {attachments && <span id={attachmentId} className="mt-0.5 block text-xs font-normal leading-4 text-wc-text-secondary [overflow-wrap:anywhere]">
                          {`${t(target.source === "active-run" ? "workspaceTargetPicker.attachment.activeRun" : "workspaceTargetPicker.attachment.shared")} ${attachments}`}
                        </span>}
                      </span>
                      <span className="flex min-w-0 items-center gap-1.5 sm:gap-3">
                        <span className="flex max-w-[6.5rem] items-start gap-1.5 text-xs leading-4 sm:max-w-none"
                          style={{ color: `color-mix(in srgb, rgb(var(${status.color})) 58%, rgb(var(--wc-text-primary)))` }}>
                          <span aria-hidden="true" className="mt-[5px] size-1.5 shrink-0 rounded-full bg-current" />
                          <span id={statusId}>{status.label}</span>
                        </span>
                        <Indicator className="size-3.5 shrink-0 text-wc-text-muted" aria-hidden="true" />
                      </span>
                    </span>
                  </ControlBase>
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </ResponsiveDialog>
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
      className={`${pickerRow} hover:!bg-wc-accent/5`}>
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
