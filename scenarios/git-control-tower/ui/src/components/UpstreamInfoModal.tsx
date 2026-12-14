import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { GitBranch, Info } from "lucide-react";
import { useEffect, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { runUpstreamAction, type UpstreamActionRequest } from "../lib/api";
import { queryKeys } from "../lib/hooks";

interface UpstreamInfoModalProps {
  isOpen: boolean;
  localBranch?: string;
  upstreamRef?: string;
  ahead?: number;
  behind?: number;
  onClose: () => void;
  repoId?: string | null;
}

interface UpstreamActionOption {
  id: string;
  title: string;
  description: string;
  safety: string;
  command: string;
  request: UpstreamActionRequest;
  disabled?: boolean;
}

function getRemoteName(upstreamRef?: string) {
  if (!upstreamRef) return "origin";
  const parts = upstreamRef.split("/");
  return parts[0] || "origin";
}

export function UpstreamInfoModal({
  isOpen,
  localBranch,
  upstreamRef,
  ahead = 0,
  behind = 0,
  onClose,
  repoId
}: UpstreamInfoModalProps) {
  const queryClient = useQueryClient();
  const [selectedActionId, setSelectedActionId] = useState<string | null>(null);
  const [runState, setRunState] = useState<{
    status: "idle" | "running" | "success" | "error";
    message?: string;
  }>({ status: "idle" });
  const [showActionsOverride, setShowActionsOverride] = useState(false);
  useEffect(() => {
    if (isOpen) return;
    setSelectedActionId(null);
    setRunState({ status: "idle" });
    setShowActionsOverride(false);
  }, [isOpen]);
  if (!isOpen) return null;

  const remote = getRemoteName(upstreamRef);
  const hasLocal = Boolean(localBranch);
  const desiredUpstream = localBranch ? `${remote}/${localBranch}` : "";
  const canSuggestSetUpstream = Boolean(localBranch);
  const hasUpstream = Boolean(upstreamRef);
  const trackingMismatch =
    Boolean(localBranch && upstreamRef) && !upstreamRef?.endsWith(`/${localBranch}`);
  const hasIssue = !hasUpstream || trackingMismatch || behind > 0;
  const showActions = hasIssue || showActionsOverride;
  const copyCommand = (command: string) => {
    if (!navigator?.clipboard) return;
    void navigator.clipboard.writeText(command);
  };

  const summary = localBranch && upstreamRef
    ? `Local branch ${localBranch} tracks ${upstreamRef}.`
    : upstreamRef
      ? `Upstream set to ${upstreamRef}.`
      : "No upstream is configured yet.";

  const implication = upstreamRef
    ? "Push and pull will target that upstream ref. Ahead/behind counts are measured against it."
    : "Without an upstream, pushes need an explicit remote and branch.";

  const mismatchNote =
    localBranch && upstreamRef && !upstreamRef.endsWith(`/${localBranch}`)
      ? `This means pushes from ${localBranch} will update ${upstreamRef}, not ${remote}/${localBranch}.`
      : "";

  const fetchCommand = `git fetch ${remote}`;
  const pushCommand = hasLocal ? `git push -u ${remote} ${localBranch}` : `git push -u ${remote} <branch>`;
  const setUpstreamCommand = hasLocal
    ? `git branch --set-upstream-to=${desiredUpstream} ${localBranch}`
    : "git branch --set-upstream-to=<remote>/<branch> <branch>";

  const syncSummary = upstreamRef
    ? `Status vs ${upstreamRef}: ${ahead} ahead, ${behind} behind.`
    : "";

  const actions: UpstreamActionOption[] = [
    {
      id: "fetch",
      title: "Fetch remote updates",
      description: `Refresh ${remote} refs so ahead/behind is accurate.`,
      safety: "Safe: does not change your working tree or staged files.",
      command: fetchCommand,
      request: { action: "fetch", remote }
    },
    {
      id: "push",
      title: "Push and set upstream",
      description: hasLocal
        ? `Push ${localBranch} and track ${remote}/${localBranch} by default.`
        : `Push your branch and set its upstream on ${remote}.`,
      safety: "Safe: pushes commits only; does not touch local files.",
      command: pushCommand,
      request: hasLocal
        ? { action: "push_set_upstream", remote, branch: localBranch }
        : { action: "push_set_upstream", remote },
      disabled: !hasLocal
    },
    {
      id: "set-upstream",
      title: "Change tracking target",
      description: hasLocal
        ? `Set ${localBranch} to track ${desiredUpstream}.`
        : "Set your branch to track a different upstream ref.",
      safety: "Safe: changes tracking metadata only; no file changes.",
      command: setUpstreamCommand,
      disabled: !canSuggestSetUpstream,
      request: hasLocal
        ? { action: "set_upstream", branch: localBranch, upstream: desiredUpstream }
        : { action: "set_upstream" }
    }
  ];
  const selectedAction = actions.find((action) => action.id === selectedActionId);

  const handleCopy = () => {
    if (!selectedAction) return;
    copyCommand(selectedAction.command);
  };

  const handleRun = async () => {
    if (!selectedAction || selectedAction.disabled || !selectedAction.request) return;
    setRunState({ status: "running" });
    try {
      const result = await runUpstreamAction(selectedAction.request, repoId ?? undefined);
      if (!result.success) {
        setRunState({
          status: "error",
          message: result.error || "Action failed"
        });
        return;
      }
      setRunState({
        status: "success",
        message: "Action completed successfully."
      });
      queryClient.invalidateQueries({ queryKey: queryKeys.syncStatus(repoId) });
      queryClient.invalidateQueries({ queryKey: queryKeys.repoStatus(repoId) });
      queryClient.invalidateQueries({ queryKey: queryKeys.branches(repoId) });
    } catch (error) {
      setRunState({
        status: "error",
        message: error instanceof Error ? error.message : "Action failed"
      });
    }
  };

  const content = (
    <div className="space-y-4">
      <div className="space-y-2">
        <p className="text-xs text-slate-500">{summary}</p>
        <p className="text-xs text-slate-500">{implication}</p>
        {mismatchNote && <p className="text-xs text-amber-300">{mismatchNote}</p>}
        {syncSummary && <p className="text-xs text-slate-500">{syncSummary}</p>}
      </div>
      <div className="space-y-3">
        {showActions ? (
          <>
            <div className="flex items-center gap-2 text-xs text-slate-300">
              <Info className="h-3.5 w-3.5 text-app-muted-foreground" />
              Recommended actions
            </div>
            <div className="grid gap-3">
              {actions.map((action) => {
                const isSelected = action.id === selectedActionId;
                return (
                  <button
                    key={action.id}
                    type="button"
                    onClick={() => {
                      if (!action.disabled) {
                        setSelectedActionId(action.id);
                        setRunState({ status: "idle" });
                      }
                    }}
                    disabled={action.disabled}
                    className={`w-full rounded-xl border px-4 py-4 text-left transition ${
                      action.disabled
                        ? "border-slate-800/50 bg-app-surface/20 text-slate-600"
                        : isSelected
                          ? "border-blue-400/60 bg-blue-500/10 text-slate-200 ring-1 ring-blue-400/30"
                          : "border-slate-800 bg-app-surface/40 text-slate-200 hover:bg-app-surface-muted/60"
                    }`}
                  >
                    <div className="text-sm font-semibold">{action.title}</div>
                    <div className="mt-1 text-xs text-app-muted-foreground">{action.description}</div>
                    <div className="mt-2 text-[11px] text-emerald-300">{action.safety}</div>
                    <div className="mt-2 text-[11px] font-mono text-slate-500">
                      {action.command}
                    </div>
                    <div className="mt-3 text-xs text-slate-300">
                      {action.disabled ? "Unavailable" : "Click to select"}
                    </div>
                  </button>
                );
              })}
            </div>
            {runState.status !== "idle" && (
              <div
                className={`rounded-lg border px-3 py-2 text-xs ${
                  runState.status === "success"
                    ? "border-emerald-800/60 bg-emerald-950/40 text-emerald-300"
                    : runState.status === "error"
                      ? "border-red-800/60 bg-red-950/40 text-red-300"
                      : "border-slate-800/70 bg-app-surface/40 text-app-muted-foreground"
                }`}
              >
                {runState.status === "running" ? "Running action..." : runState.message}
              </div>
            )}
          </>
        ) : (
          <div className="rounded-lg border border-slate-800/70 bg-app-surface/40 px-3 py-3 text-xs text-app-muted-foreground">
            Tracking looks correct and the remote is not ahead. Actions are hidden by default.
            <div className="mt-2">
              <Button
                variant="secondary"
                size="sm"
                onClick={() => setShowActionsOverride(true)}
                className="h-7 px-2 text-xs !bg-transparent"
              >
                Show actions anyway
              </Button>
            </div>
          </div>
        )}
      </div>
    </div>
  );

  return (
    <ResponsiveDialog
      open={isOpen}
      onClose={onClose}
      title={<span className="flex items-center gap-2"><GitBranch className="h-4 w-4 text-app-muted-foreground" />Branch tracking</span>}
      ariaLabel="Branch tracking"
      closeLabel="Close branch tracking"
      size="lg"
      contentClassName="space-y-4 px-4 py-4"
      footer={<OverlayActionBar actions={[
        { id: "run", label: runState.status === "running" ? "Running..." : "Run now", onSelect: handleRun, disabled: !selectedAction || runState.status === "running", primary: true },
        { id: "copy", label: "Copy", onSelect: handleCopy, disabled: !selectedAction },
        { id: "close", label: "Close", onSelect: onClose },
      ]} />}
    >
      {content}
    </ResponsiveDialog>
  );
}
