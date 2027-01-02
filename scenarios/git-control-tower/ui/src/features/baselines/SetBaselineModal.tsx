import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
// SetBaselineModal (Plan B §4.2) — the capture flow.
//
// Every capture is one comprehensive baseline-profile Test Genie run. The
// current branch is auto-detected and a dirty tree remains explicit.

import { useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, Anchor, Loader2 } from "lucide-react";
import { MutationErrorBanner } from "../../components/ScenarioReviewPanelShared";
import { useRepoStatus } from "../../lib/hooks-core";
import { useSnapshotBaseline } from "../../lib/hooks-baselines";
import { dirtyStateFromStatus } from "./model";

interface SetBaselineModalProps {
  isOpen: boolean;
  scenario: string;
  repoId?: string | null;
  onClose: () => void;
  onCreated: (name: string) => void;
}

export function SetBaselineModal({
  isOpen,
  scenario,
  repoId,
  onClose,
  onCreated,
}: SetBaselineModalProps) {
  const repoStatus = useRepoStatus(repoId);
  const create = useSnapshotBaseline(repoId);

  const branch = repoStatus.data?.branch?.head ?? "";
  const dirty = useMemo(() => dirtyStateFromStatus(repoStatus.data), [repoStatus.data]);

  const [name, setName] = useState("");
  const nameInputRef = useRef<HTMLInputElement>(null);

  // Reset form each time the modal opens.
  useEffect(() => {
    if (isOpen) {
      setName("");
      create.reset();
    }
    // create is stable from useMutation.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isOpen]);

  if (!isOpen) return null;

  const canSubmit = name.trim().length > 0 && !create.isPending;

  const handleCapture = () => {
    if (!canSubmit) return;
    create.mutate(
      {
        scenario,
        name: name.trim(),
        branch,
      },
      {
        onSuccess: () => {
          onCreated(name.trim());
          onClose();
        },
      },
    );
  };

  const body = (
    <div className="space-y-4">
      <div className="space-y-1">
        <label htmlFor="baseline-name" className="text-xs font-medium text-app-muted-foreground">
          Name
        </label>
        <input
          ref={nameInputRef}
          id="baseline-name"
          type="text"
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="pre-launch-1.3"
          autoFocus
          className="w-full rounded-lg border border-app-border bg-app-surface px-3 py-2 text-sm text-slate-100 placeholder:text-slate-600 focus:border-blue-500 focus:outline-none"
        />
      </div>

      <div className="text-xs text-app-muted-foreground">
        Branch:{" "}
        <span className="font-mono text-slate-200">
          {branch || (repoStatus.isLoading ? "detecting…" : "unknown")}
        </span>{" "}
        (auto-detected)
      </div>

      {dirty.dirty && (
        <div className="flex items-start gap-2 rounded-lg border border-amber-800 bg-amber-950/40 p-3">
          <AlertTriangle className="h-4 w-4 text-amber-400 mt-0.5 shrink-0" />
          <p className="text-xs text-amber-300">
            Working tree is dirty ({dirty.modified} changed). This run will reflect
            uncommitted changes, not the committed state.
          </p>
        </div>
      )}

      <div className="rounded-lg border border-slate-800 bg-app-surface/50 p-3 text-xs text-app-muted-foreground">
        Captures one comprehensive run with full descriptor and typed evidence catalogs.
      </div>

      {create.isPending && (
        <div className="flex items-center gap-2 text-xs text-blue-300">
          <Loader2 className="h-3.5 w-3.5 animate-spin" />
          Capturing comprehensive run — this can take a few minutes.
        </div>
      )}
      <MutationErrorBanner error={create.error} onDismiss={() => create.reset()} />
    </div>
  );

  return (
    <ResponsiveDialog
      open={isOpen}
      onClose={() => { if (!create.isPending) onClose(); }}
      title={`Set baseline for ${scenario}`}
      ariaLabel="Set baseline"
      closeLabel="Close baseline dialog"
      initialFocusRef={nameInputRef}
      size="md"
      contentPadding="comfortable"
      footer={
        <OverlayActionBar actions={[
          {
            id: "capture",
            label: "Capture",
            onSelect: handleCapture,
            primary: true,
            disabled: !canSubmit,
            pending: create.isPending,
            pendingLabel: "Capturing…",
            icon: create.isPending ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Anchor className="h-3.5 w-3.5" />,
          },
          { id: "cancel", label: "Cancel", onSelect: onClose, disabled: create.isPending },
        ]} />
      }
    >
      {body}
    </ResponsiveDialog>
  );
}
