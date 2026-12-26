import { useCallback, useEffect, useMemo, useState } from "react";
import type { InstallOutcome } from "../../api/capabilities";
import { useTranslation } from "react-i18next";
import { DesktopMachineTab } from "../../features/desktop/DesktopMachineTab";
import { ArrowLeft, CircleAlert, Plus, Radio, RefreshCw } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { strings } from "../../consts/strings";
import { useFleet, useFleetMutations } from "../../hooks/useFleet";
import type { IssuedCode, JoinRequest, Machine } from "../../api/machines";
import MachineCard, { JoinRequestCard } from "./MachineCard";
import AddMachine from "../machines/AddMachine";
import ReviewRequest from "../machines/ReviewRequest";
import PermissionsTab from "../machines/PermissionsTab";
import { useDevices, useDeviceMutations } from "../../hooks/useDevices";
import DeviceCard from "./DeviceCard";
import FleetRail from "./FleetRail";
import MachineDetail, { type MachineTab } from "./MachineDetail";
import type { SessionInfo } from "../../api/sessions";
import { sessionsOnMachine } from "../../lib/machineSessions";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import { errorReference, toQueryErrorInfo } from "../../lib/errors";

/**
 * The machines surface body — the content of the fleet view without any
 * surrounding chrome. It renders standalone inside a settings tab (Devices)
 * and wrapped in a drawer by {@link FleetDrawer} for the launcher's
 * "manage machines" entry. Keeping the body here means the two entrances
 * share one implementation of linking, approving, and configuring a machine
 * rather than drifting into two.
 *
 * The view reads on two axes, and each carries a different meaning: down
 * through categories, across within one. Machines come first because
 * "start a session on that box" is the errand that brings anyone here, and
 * ordering shelves by errand frequency also means the surface opens on the
 * shelf that has a primary action in it.
 *
 * `grant-existing` and `configuration` used to be two peer views reached by two
 * peer buttons on the same card. They are now two tabs of one `machine` view;
 * see `MachineDetail` for why that split cost the card its third action slot.
 */

type View =
  | { kind: "list" }
  | { kind: "add" }
  | { kind: "review"; request: JoinRequest }
  | { kind: "grant-new"; request: JoinRequest }
  | { kind: "machine"; machineId: string; tab: MachineTab };

interface FleetPanelProps {
  /** True while the surface is on screen; gates the fleet/device queries. */
  open: boolean;
  link?: boolean;
  initialDesktopMachineId?: string;
  desktopFirst?: boolean;
  sessions?: SessionInfo[];
  onStartSession?: (machine: Machine) => void;
  onInstallCapability?: (capabilityID: string, target: Machine["target"]) => Promise<InstallOutcome>;
}

export default function FleetPanel({ open, link, initialDesktopMachineId, desktopFirst, sessions = [], onStartSession, onInstallCapability }: FleetPanelProps) {
  const { t } = useTranslation();
  const [view, setView] = useState<View>(() => initialDesktopMachineId
    ? { kind: "machine", machineId: initialDesktopMachineId, tab: "desktop" }
    : { kind: link ? "add" : "list" });
  const [renameDevice, setRenameDevice] = useState<{ label: string } | null>(null);
  const [code, setCode] = useState<IssuedCode | null>(null);
  const [failure, setFailure] = useState("");

  const fleetQuery = useFleet(open);
  const devicesQuery = useDevices(open);
  const { disconnect, giveControl, rename } = useDeviceMutations();
  const { issueCode, decide, setGrant } = useFleetMutations();
  const fleet = fleetQuery.data;
  const workspacePanes = useWorkspaceStore((state) => state.panes);
  const detailMachine = view.kind === "machine" ? fleet?.machines.find(({ target }) => target.id === view.machineId) : undefined;

  // Reopening should start at the list. A surface that resumes mid-approval
  // would ask the operator to confirm words they are no longer looking at.
  useEffect(() => {
    if (!open) {
      setView({ kind: "list" });
      setCode(null);
      setFailure("");
    }
  }, [open]);

  const goList = useCallback(() => { setView({ kind: "list" }); setFailure(""); }, []);

  const reportFailure = useCallback((error: unknown) => {
    const info = toQueryErrorInfo(error);
    const reference = errorReference(info);
    setFailure(reference ? `${info.message} (${reference})` : info.message);
  }, []);

  const handleOnboardingFinished = useCallback(async (nodeID: string, desktop: boolean) => {
    let refreshed;
    try {
      refreshed = await fleetQuery.refetch();
    } catch (error) {
      reportFailure(error);
      return;
    }
    if (refreshed.error) {
      reportFailure(refreshed.error);
      return;
    }
    const machine = refreshed.data?.machines.find((item) => item.target.node_id === nodeID || item.target.id === nodeID);
    if (machine) {
      setView({ kind: "machine", machineId: machine.target.id, tab: desktop ? "desktop" : "configuration" });
      return;
    }
    setFailure("Onboarding finished, but the paired machine is not yet visible. Refresh the machines list to continue configuration.");
  }, [fleetQuery, reportFailure]);

  const handleIssueCode = useCallback(() => {
    setFailure("");
    issueCode.mutate("", { onSuccess: setCode, onError: reportFailure });
  }, [issueCode, reportFailure]);

  const handleDeny = useCallback((request: JoinRequest) => {
    setFailure("");
    decide.mutate(
      { requestId: request.id, approve: false, confirmationWords: [], preset: "" },
      { onSuccess: goList, onError: reportFailure },
    );
  }, [decide, goList, reportFailure]);

  const handleLink = useCallback((request: JoinRequest, preset: string) => {
    setFailure("");
    decide.mutate(
      { requestId: request.id, approve: true, confirmationWords: request.confirmationWords, preset },
      { onSuccess: goList, onError: reportFailure },
    );
  }, [decide, goList, reportFailure]);

  const handleSaveGrant = useCallback((machine: Machine, preset: string) => {
    setFailure("");
    setGrant.mutate(
      { machineId: machine.target.id, preset },
      { onSuccess: goList, onError: reportFailure },
    );
  }, [goList, reportFailure, setGrant]);

  // A request the operator is reviewing can be answered elsewhere, or expire.
  // Following the live list back to the machines view is more honest than
  // leaving a stale approval on screen.
  useEffect(() => {
    if (!fleet) return;
    const pendingID = view.kind === "review" ? view.request.id : view.kind === "grant-new" ? view.request.id : "";
    if (pendingID && !fleet.joinRequests.some((request) => request.id === pendingID)) {
      setView({ kind: "list" });
    }
  }, [fleet, view]);

  const controlPlaneLine = useMemo(() => {
    if (!fleet) return "";
    return fleet.controlPlane.reachable
      ? t(strings.machines.controlPlaneHealthy, { endpoint: fleet.controlPlane.endpoint })
      : t(strings.machines.controlPlaneUnreachable);
  }, [fleet, t]);

  const presets = fleet?.presets ?? [];
  const remoteMachines = fleet?.machines.filter((machine) => machine.target.kind !== "local") ?? [];
  const reachableMachines = remoteMachines.filter((machine) => machine.target.available).length;

  if (desktopFirst && view.kind === "machine" && view.tab === "desktop" && detailMachine?.target.node_id) {
    const { id, label, node_id } = detailMachine.target;
    return (
      <section className="desktop-focus">
        <div className="desktop-focus-inner">
          <nav aria-label="Desktop navigation">
            <button type="button" onClick={goList}><ArrowLeft size={16} aria-hidden /> Computers</button>
            <button type="button" onClick={() => { setView({ kind: "machine", machineId: id, tab: "overview" }); }}>
              Computer settings
            </button>
          </nav>
          <DesktopMachineTab key={id} nodeId={node_id} targetName={label} os={detailMachine.target.os} />
        </div>
      </section>
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      {view.kind === "list" && (
        <div className="min-h-0 flex-1 overflow-y-auto py-5">
          <p className="px-5 pb-5 text-sm text-wc-text-muted">{t(strings.fleet.subtitle)}</p>
          <FleetRail
            testId="fleet-rail-machines"
            eyebrow={t(strings.fleet.machines)}
            description={t(strings.machines.countSummary, { linked: remoteMachines.length, reachable: reachableMachines })}
            count={(fleet?.machines.length ?? 0) + (fleet?.joinRequests.length ?? 0)}
            actions={
              <>
                <Button size="sm" data-testid="machines-add" onClick={() => { setView({ kind: "add" }); }}><Plus className="me-1.5 h-4 w-4" aria-hidden />{t(strings.machines.addMachine)}</Button>
                <Button variant="secondary" size="sm" data-testid="machines-refresh" onClick={() => { void fleetQuery.refetch(); }} disabled={fleetQuery.isFetching}><RefreshCw className={fleetQuery.isFetching ? "h-4 w-4 animate-spin" : "h-4 w-4"} aria-hidden /><span className="sr-only">{t(strings.machines.refresh)}</span></Button>
              </>
            }
          >
            {/* The count summary reads as the shelf's description, so it is
                addressable where it is rendered rather than duplicated. */}
            <span className="sr-only" data-testid="machines-count-summary">
              {t(strings.machines.countSummary, { linked: remoteMachines.length, reachable: reachableMachines })}
            </span>
            {fleetQuery.isLoading ? (
              <div data-testid="machines-loading" className="w-[268px] shrink-0 rounded-xl border border-wc-default bg-wc-surface-input/50 p-4 text-sm text-wc-text-muted">{t(strings.machines.loading)}</div>
            ) : (
              <>
                {(fleet?.joinRequests ?? []).map((request) => (
                  <JoinRequestCard key={request.id} request={request} onReview={() => { setView({ kind: "review", request }); }} />
                ))}
                {(fleet?.machines ?? []).map((machine) => (
                  <MachineCard
                    key={machine.target.id}
                    machine={machine}
                    onStartSession={onStartSession}
                    onDesktop={desktopFirst && machine.target.node_id
                      ? () => { setView({ kind: "machine", machineId: machine.target.id, tab: "desktop" }); }
                      : undefined}
                    onOpen={(item, tab = "overview") => { setView({ kind: "machine", machineId: item.target.id, tab }); }}
                  />
                ))}
                {remoteMachines.length === 0 && (
                  <div data-testid="machines-empty" className="w-[268px] shrink-0 rounded-xl border border-dashed border-wc-default bg-wc-surface-base/40 p-5 text-center">
                    <p className="text-sm font-medium text-wc-text-primary">{fleet?.status === "unenrolled" ? t(strings.machines.unenrolledTitle) : t(strings.machines.emptyTitle)}</p>
                    <p className="mt-1 text-xs leading-5 text-wc-text-faint">{fleet?.message || t(strings.machines.emptyBody)}</p>
                    {fleet?.recoveryAction && <p className="mt-2 text-xs text-amber-200/80">{fleet.recoveryAction}</p>}
                  </div>
                )}
              </>
            )}
          </FleetRail>
          <div className="mt-8">
            <FleetRail testId="fleet-rail-screens" eyebrow={t(strings.fleet.screens)} description={t(strings.fleet.screensDescription)} count={devicesQuery.data?.length ?? 0}>
              {(devicesQuery.data ?? []).map((device) => (
                <DeviceCard
                  key={`${device.deviceId}-${device.firstSeenAt}`}
                  device={device}
                  onGiveControl={(item) => {
                    const session = item.sessions.find((attachment) => !attachment.holdsLease);
                    if (session) giveControl.mutate({ deviceId: item.deviceId, sessionId: session.sessionId }, { onError: reportFailure });
                  }}
                  onDropOld={(item) => { disconnect.mutate({ deviceId: item.deviceId }, { onError: reportFailure }); }}
                  onRename={(item) => {
                    if (!item.isSelf) return;
                    setRenameDevice({ label: item.deviceLabel });
                  }}
                />
              ))}
            </FleetRail>
          </div>
        </div>
      )}

      {view.kind === "add" && (
        <AddMachine
          requests={fleet?.joinRequests ?? []}
          code={code}
          issuing={issueCode.isPending}
          onIssueCode={handleIssueCode}
          onReview={(request) => { setView({ kind: "review", request }); }}
          onBack={goList}
          controlPlaneConsoleUrl={fleet?.controlPlane.consoleUrl ?? ""}
          onOnboardingFinished={(nodeID, desktop) => { void handleOnboardingFinished(nodeID, desktop); }}
        />
      )}

      {view.kind === "review" && (
        <ReviewRequest
          request={view.request}
          denying={decide.isPending}
          onBack={() => { setView({ kind: "add" }); }}
          onDeny={() => { handleDeny(view.request); }}
          onContinue={() => { setView({ kind: "grant-new", request: view.request }); }}
        />
      )}

      {view.kind === "grant-new" && (
        <div className="min-h-0 flex-1 overflow-y-auto">
          <div className="mx-auto w-full max-w-3xl px-5 py-5">
            <PermissionsTab
              name={view.request.name}
              presets={presets}
              mode="link"
              busy={decide.isPending}
              onCancel={() => { setView({ kind: "review", request: view.request }); }}
              onConfirm={(preset) => { handleLink(view.request, preset); }}
            />
          </div>
        </div>
      )}

      {view.kind === "machine" && (detailMachine ? (
        <MachineDetail
          key={detailMachine.target.id}
          machine={detailMachine}
          attentionSessions={sessionsOnMachine(sessions, detailMachine.target).map((session) => ({
            sessionId: session.id,
            manuallyUnread: workspacePanes.find((pane) => pane.sessionId === session.id)?.manuallyUnread ?? false,
          }))}
          presets={presets}
          initialTab={view.tab}
          savingGrant={setGrant.isPending}
          onSaveGrant={handleSaveGrant}
          onBack={goList}
          onInstallCapability={onInstallCapability}
        />
      ) : (
        <div className="space-y-3 p-5">
          {fleetQuery.isFetching ? <p role="status">{t(strings.machines.loading)}</p> : <>
            <p role="alert">This machine is unavailable in Devices.</p>
            <Button variant="secondary" onClick={goList}>{t(strings.machines.back)}</Button>
          </>}
        </div>
      ))}

      {failure && (
        <div
          data-testid="machines-failure"
          role="alert"
          className="mx-auto mb-3 flex w-full max-w-4xl gap-3 rounded-xl border border-rose-400/25 bg-rose-400/10 p-3 text-sm text-rose-100"
        >
          <CircleAlert className="mt-0.5 h-4 w-4 shrink-0 text-rose-300" aria-hidden />
          <div className="min-w-0">
            <div className="font-medium">{t(strings.machines.actionFailed)}</div>
            <div className="mt-0.5 break-words text-xs text-rose-200/80">{failure}</div>
          </div>
        </div>
      )}

      {/* The footer is the architectural argument in one sentence: a machine
          is linked once, for the whole installation. */}
      {view.kind !== "machine" && <footer className="shrink-0 border-t border-wc-default bg-wc-surface-raised/95 px-5 py-3 text-xs text-wc-text-faint">
        <div className="mx-auto flex w-full max-w-4xl flex-wrap items-center justify-between gap-2">
        <span data-testid="machines-footer">{t(strings.machines.footer)}</span>
        {controlPlaneLine && (
          <span
            data-testid="machines-control-plane"
            className={`inline-flex items-center gap-1.5 ${fleet?.controlPlane.reachable ? "" : "text-amber-200/80"}`}
          >
            <Radio className="h-3 w-3" aria-hidden />
            {controlPlaneLine}
          </span>
        )}
        </div>
      </footer>}
      <AlertDialog open={renameDevice !== null} title={t(strings.fleet.rename)} description="Choose a name for this device." onCancel={() => { setRenameDevice(null); }} onConfirm={() => { const label = renameDevice?.label.trim(); if (!label) return; rename.mutate(label, { onError: reportFailure }); setRenameDevice(null); }} confirmLabel="Save name">
        <Input id="fleet-device-name" autoFocus aria-label={t(strings.fleet.rename)} value={renameDevice?.label ?? ""} onChange={(event) => { setRenameDevice({ label: event.target.value }); }} />
      </AlertDialog>
    </div>
  );
}
