import { useEffect, useId, useRef, useState, type RefObject } from "react";
import { ArrowLeft, Check, ChevronRight, Globe, Loader2, Monitor, Plus, Smartphone, TabletSmartphone, Tv } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ControlBase } from "@vrooli/react-component-library/ControlBase/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog";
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
  browser: { Icon: Globe, label: "Browser" },
  device: { Icon: Smartphone, label: "Physical device" },
  tv: { Icon: Tv, label: "TV" },
  emulator: { Icon: TabletSmartphone, label: "Emulator" },
  machine: { Icon: Monitor, label: "Machine" },
};

const pickerRow = "w-full !rounded-none !px-3 !py-3 text-start !whitespace-normal sm:!px-4 sm:!py-3.5 hover:!translate-y-0 hover:!shadow-none active:!scale-100 focus-visible:!outline focus-visible:!outline-2 focus-visible:!-outline-offset-2 focus-visible:!outline-wc-accent";
const pickerRowLayout = "grid w-full min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2.5 sm:gap-3";

function targetStatus(target: WorkspaceTargetSummary) {
  if (target.source === "active-run") return { label: "Active run", color: "--wc-accent" };
  if (target.availability === "offline") return { label: "Offline", color: "--wc-warning" };
  if (target.driver === "releasing") return { label: "Releasing control", color: "--wc-warning" };
  if (target.driver === "agent") return { label: "Agent driving", color: "--wc-accent" };
  if (target.driver === "human") return { label: "In use", color: "--wc-success" };
  if (target.screen_state === "off") return { label: target.device_class === "tv" ? "Standby" : "Screen off", color: "--wc-text-secondary" };
  return { label: target.kind === "browser" ? "Ready" : "Connected", color: "--wc-success" };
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
  open, returnFocusRef, targets, selected, busy, loading, onRefresh, error, onClose, onSelect, onNewBrowser, onBrowseEmulators, onBrowsePhysical, emulatorSetup, physicalSetup,
  onBrowseMachines, machineSetup, onBrowseBrowserProfiles, browserProfileSetup,
}: WorkspaceTargetPickerProps) {
  const screen = useRef<HTMLDivElement>(null);
  const targetLabelId = useId();
  const [adding, setAdding] = useState(false);
  const page = browserProfileSetup ? "browser-profile" : machineSetup ? "machines" : physicalSetup ? "physical" : emulatorSetup ? "emulator" : adding ? "add" : "targets";
  const pageTitle = {
    physical: "Connect a device",
    emulator: "Start an emulator",
    machines: "Connect to a machine",
    "browser-profile": "Saved browser profiles",
    add: "Add or connect",
    targets: selected ? "Switch target" : "Browser & devices",
  }[page];
  const starting = emulatorSetup?.starting;
  useEffect(() => {
    if (!open) setAdding(false);
    else screen.current?.focus();
  }, [open, page]);

  const footer = page === "targets" ? (
    <div className="flex w-full flex-wrap items-center justify-end gap-2">
      {error && onRefresh && <Button type="button" size="md" variant="secondary" disabled={busy || loading} onClick={onRefresh}>
        Refresh targets
      </Button>}
      <Button type="button" size="md" variant="primary" className="!px-3" icon={<Plus className="h-4 w-4" aria-hidden="true" />}
        onClick={() => setAdding(true)} disabled={busy}>
        Add or connect
      </Button>
    </div>
  ) : page === "add" ? <BackButton onClick={() => setAdding(false)} disabled={busy}>Back to targets</BackButton> : undefined;

  return (
    <ResponsiveDialog open={open} onClose={onClose} initialFocusRef={screen} returnFocusRef={returnFocusRef}
      title={pageTitle} closeLabel="Close target picker" size="md"
      contentPadding={page === "targets" || page === "add" ? "none" : "comfortable"} footer={footer}
      panelClassName="[&>header]:!items-center [&>header]:!px-4 [&>header]:!pb-2 [&>header]:!pt-3 md:[&>header]:!pt-2 [&>footer]:!px-4 [&>footer]:!pt-3 [&>footer>div]:!flex"
      testId="workspace-target-picker">
      {error && <p role="alert" className={`text-sm text-wc-text-primary ${page === "targets" || page === "add" ? "px-4 py-3" : "mb-3"}`}>{error}</p>}
      {browserProfileSetup ? (
        <div ref={screen} tabIndex={-1} className="space-y-3">
          <p className="text-sm text-wc-text-secondary">Start a separate browser with a copy of a profile saved by Browser Automation Studio for this workspace.</p>
          {browserProfileSetup.loading && <p role="status" className="flex items-center gap-2 text-sm text-wc-text-secondary">
            <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" />Loading profiles…
          </p>}
          {browserProfileSetup.profiles?.length === 0 && <p className="text-sm text-wc-text-secondary">Open a browser first to create a profile.</p>}
          <ul aria-label="Browser profiles" className="divide-y divide-wc-default overflow-hidden rounded-lg border-wc-default empty:hidden [&:not(:empty)]:border">
            {browserProfileSetup.profiles?.map((profile) => <li key={profile.id}>
              <AddOption kind="browser" name={profile.name} description="Open a copy of this profile" busy={busy} onClick={() => browserProfileSetup.start(profile)} />
            </li>)}
          </ul>
          <div className="flex flex-wrap gap-2">
            <BackButton onClick={browserProfileSetup.back} disabled={busy}>Back</BackButton>
            {error && !browserProfileSetup.profiles && <Button type="button" variant="secondary" size="md" disabled={busy || browserProfileSetup.loading} onClick={browserProfileSetup.reload}>Retry</Button>}
          </div>
        </div>
      ) : machineSetup ? (
        <div ref={screen} tabIndex={-1} className="space-y-3">
          <MachineChoices busy={busy} connect={machineSetup.connect} />
          <BackButton onClick={machineSetup.back} disabled={busy}>Back</BackButton>
        </div>
      ) : physicalSetup ? (
        <div ref={screen} tabIndex={-1} className="space-y-3">
          {busy && <p role="status" className="flex items-center gap-2 text-sm text-wc-text-secondary">
            <Loader2 className="h-4 w-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
            {physicalSetup.connecting ? `Connecting to ${physicalSetup.connecting.name}…` : "Checking Device Control for Android devices…"}
          </p>}
          {physicalSetup.discovery?.discovery_available === false && (
            <p role="alert" className="text-sm text-wc-text-primary">
              Device Control could not scan for new Android devices.{physicalSetup.discovery.targets.length > 0 && " You can still try a known device below."}
            </p>
          )}
          {physicalSetup.discovery?.targets.length === 0 && physicalSetup.discovery.discovery_available && !busy && (
            <p className="text-sm text-wc-text-secondary">No physical Android devices found.</p>
          )}
          <ul aria-label="Physical Android devices" className="space-y-2">
            {physicalSetup.discovery?.targets.map((device) => {
              const ready = device.availability === "ready";
              const authorize = device.connection_issue === "authorization_required";
              const state = physicalSetup.discovery?.discovery_available ? targetStatus(device).label : "Check connection";
              const Icon = device.device_class === "tv" ? Tv : Smartphone;
              return (
                <li key={device.id} className="flex min-w-0 flex-wrap items-center gap-2 rounded-md border border-wc-default px-3 py-2">
                  <Icon className="h-4 w-4 shrink-0" aria-hidden="true" />
                  <div className="min-w-0 flex-1">
                    <p className="break-words text-sm font-medium">{device.name}</p>
                    <p className="text-xs text-wc-text-secondary">{authorize ? "Debugging approval needed" : !ready ? "Offline" : state}</p>
                  </div>
                  <Button type="button" variant="secondary" size="md" disabled={busy}
                    aria-label={`${ready ? "Open" : authorize ? "Check" : "Reconnect"} ${device.name}`}
                    onClick={() => physicalSetup.connect(device)}>
                    {ready ? "Open" : authorize ? "Check again" : "Reconnect"}
                  </Button>
                </li>
              );
            })}
          </ul>
          {physicalSetup.discovery && <section aria-label="Set up a new Android device" className="rounded-md bg-wc-surface-input p-3">
            <h3 className="text-sm font-medium">Set up a new Android device</h3>
            <ol className="mt-2 list-decimal space-y-1 ps-5 text-sm text-wc-text-secondary">
              <li>Turn on USB debugging in Android Developer options.</li>
              <li>Plug the phone into the Device Control host with a data cable. Select File transfer if Android asks.</li>
              <li>Unlock the phone and approve the debugging prompt for that host, then check for devices.</li>
            </ol>
          </section>}
          <div className="flex flex-wrap gap-2 pt-1">
            <BackButton onClick={physicalSetup.back} disabled={busy}>Back</BackButton>
            <Button type="button" variant="primary" size="md" onClick={physicalSetup.reload} disabled={busy}>Check for devices</Button>
          </div>
        </div>
      ) : emulatorSetup ? (
        <div ref={screen} tabIndex={-1}>
          {(emulatorSetup.loading || starting) && <p role="status" className="flex items-center gap-2 py-3 text-sm text-wc-text-secondary">
            <Loader2 className="h-4 w-4 animate-spin motion-reduce:animate-none" aria-hidden="true" />
            {starting ? `Waiting for ${starting.name} to boot…` : "Loading emulator profiles…"}
          </p>}
          {!emulatorSetup.loading && !busy && !error && emulatorSetup.profiles.length === 0 && (
            <p className="py-3 text-sm text-wc-text-secondary">Device Control has no configured Android emulators.</p>
          )}
          <ul aria-label="Emulator profiles" className="space-y-1">
            {emulatorSetup.profiles.map((profile) => (
              <li key={profile.id} className="flex items-center gap-3 rounded-md border border-wc-default px-3 py-2">
                <TabletSmartphone className="h-4 w-4 shrink-0" aria-hidden="true" />
                <span className="min-w-0 flex-1 break-words">{profile.name}</span>
                <Button type="button" variant="secondary" size="md" aria-label={`Start ${profile.name}`} disabled={busy || Boolean(starting)}
                  onClick={() => emulatorSetup.start(profile)}>
                  Start
                </Button>
              </li>
            ))}
          </ul>
          <div className="mt-3 flex flex-wrap gap-2 pt-2">
            <BackButton onClick={emulatorSetup.back} disabled={busy}>Back</BackButton>
            {error && emulatorSetup.profiles.length === 0 && <Button type="button" variant="secondary" size="md" onClick={emulatorSetup.reload} disabled={busy}>Retry</Button>}
          </div>
        </div>
      ) : adding ? (
        <div ref={screen} tabIndex={-1}>
          <ul aria-label="Add a target" className="divide-y divide-wc-default">
            <li><AddOption kind="browser" name="New browser" description="Open a separate browser with a fresh profile." busy={busy} onClick={onNewBrowser} /></li>
            {onBrowseBrowserProfiles && <li><AddOption kind="browser" name="Use a saved browser profile" description="Start with a profile from this workspace." busy={busy} onClick={onBrowseBrowserProfiles} /></li>}
            <li><AddOption kind="device" name="Connect a device" description="Find or reconnect a physical Android device." busy={busy} onClick={onBrowsePhysical} /></li>
            <li><AddOption kind="emulator" name="Start an emulator" description="Choose a configured virtual Android device." busy={busy} onClick={onBrowseEmulators} /></li>
            {onBrowseMachines && <li><AddOption kind="machine" name="Connect to a machine" description="Open the desktop of a paired computer." busy={busy} onClick={onBrowseMachines} /></li>}
          </ul>
        </div>
      ) : (
        <div ref={screen} tabIndex={-1}>
          {loading && <p role="status" className="flex items-center gap-2 px-4 py-3 text-sm text-wc-text-secondary">
            <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
            {targets.length ? "Checking for more targets…" : "Finding your targets…"}
          </p>}
          {!busy && !loading && !error && targets.length === 0 && <p className="px-4 py-5 text-sm text-wc-text-secondary">No targets available.</p>}
          <ul aria-label="Targets" className="divide-y divide-wc-default">
            {targets.map((target, index) => {
              const nameId = `${targetLabelId}-name-${index}`;
              const kindId = `${targetLabelId}-kind-${index}`;
              const statusId = `${targetLabelId}-status-${index}`;
              const attachmentId = `${targetLabelId}-attachment-${index}`;
              const kind = target.device_class === "tv" ? "tv" : target.kind;
              const { label } = appearance[kind];
              const current = target.id === selected?.id && target.kind === selected.kind && target.source === selected.source;
              const attachments = target.attached_conversations?.map(({ label }) => label).join(", ");
              const status = targetStatus(target);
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
                          {target.source === "active-run" ? "Attached to " : "Shared with "}{attachments}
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
    {fleet.isLoading && <p role="status" className="text-sm text-wc-text-secondary">Loading paired machines…</p>}
    {unavailable && <div className="flex flex-wrap items-center gap-2">
      <p role="alert" className="text-sm text-wc-text-primary">Could not refresh paired machines.</p>
      <Button type="button" variant="secondary" size="md" disabled={busy || fleet.isFetching} onClick={() => { void fleet.refetch(); }}>Retry</Button>
    </div>}
    {fleet.isSuccess && !unavailable && machines.length === 0 && (
      <p className="text-sm text-wc-text-secondary">No paired machines with a linked desktop. Add a machine in Settings → Devices.</p>
    )}
    {machines.length > 0 && <ul aria-label="Paired machines" className="divide-y divide-wc-default rounded-lg border border-wc-default">
      {machines.map((machine) => (
        <li key={machine.target.id}>
          <AddOption kind="machine" name={machine.target.label}
            description={[machine.target.os, unavailable ? "Reachability unknown" : statusBadge(machine, translate).label].filter(Boolean).join(" · ")}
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
