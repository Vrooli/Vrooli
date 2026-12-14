import { useLayoutEffect, useRef } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { AlertTriangle, Clock3, FileCode2, GitBranch, ShieldCheck, Sparkles } from "lucide-react";
import type { MutationPreviewResponse } from "../lib/api";
export { readSkipPrecommitPreference, writeSkipPrecommitPreference } from "../lib/commitAuthorizationPreference";

export interface PendingCommitAuthorization {
  message: string;
  options: { conventional: boolean; amend: boolean; skipHooks?: boolean; authorName?: string; authorEmail?: string };
  preview: MutationPreviewResponse;
}

interface Props {
  pending: PendingCommitAuthorization;
  activeRepositoryId: string;
  isAuthorizing: boolean;
  skipPrecommit: boolean;
  dontAskAgain: boolean;
  showPrecommitOption: boolean;
  onSkipPrecommitChange: (skip: boolean) => void;
  onDontAskAgainChange: (dontAskAgain: boolean) => void;
  onConfirm: () => void;
  onClose: () => void;
  error?: string;
}

export function CommitAuthorizationDialog({
  pending,
  activeRepositoryId,
  isAuthorizing,
  skipPrecommit,
  dontAskAgain,
  showPrecommitOption,
  onSkipPrecommitChange,
  onDontAskAgainChange,
  onConfirm,
  onClose,
}: Props) {
  const repositoryMatches = pending.preview.repositoryId === activeRepositoryId;
  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      title={
        <span className="flex min-w-0 items-center gap-3">
          <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-blue-400/20 bg-blue-500/10 text-blue-300" aria-hidden="true">
            <ShieldCheck className="h-5 w-5" />
          </span>
          <span className="min-w-0">
            <span className="block text-[10px] font-semibold uppercase tracking-[0.18em] text-blue-300/80">Human approval</span>
            <span className="mt-1 block text-lg font-semibold tracking-tight text-app-foreground">Confirm exact repository mutation</span>
          </span>
        </span>
      }
      ariaLabel="Confirm exact repository mutation"
      closeLabel="Close commit confirmation"
      size="lg"
      contentPadding="none"
      avoidKeyboard
      testId="commit-authorization-dialog"
      footer={
        <OverlayActionBar
          actions={[
            { id: "cancel", label: "Cancel", onSelect: onClose, disabled: isAuthorizing },
            {
              id: "authorize",
              label: isAuthorizing ? "Authorizing…" : skipPrecommit ? "Authorize & commit" : "Authorize and commit",
              onSelect: onConfirm,
              disabled: isAuthorizing || !repositoryMatches,
              primary: true,
              testId: "confirm-commit-authorization",
            },
          ]}
        />
      }
    >
      <div className="space-y-4 p-5">
        {!repositoryMatches && <p className="rounded-lg border border-amber-700/60 bg-amber-950/30 px-3 py-2 text-xs text-amber-200" role="alert">The selected repository changed after this preview. Close this dialog and review the commit again.</p>}
        <p className="text-xs leading-relaxed text-slate-300/80">
          Review the snapshot below before authorizing this commit. The approval is single-use and expires shortly.
        </p>

        <div className="grid gap-2 sm:grid-cols-2">
          <div className="rounded-xl border border-slate-800 bg-app-background/40 p-3">
            <div className="flex items-center gap-2 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
              <FileCode2 className="h-3.5 w-3.5" /> Repository
            </div>
            <p className="mt-1 truncate text-xs font-medium text-slate-100" title={pending.preview.repositoryPath}>
              {pending.preview.repositoryPath}
            </p>
          </div>
          <div className="rounded-xl border border-slate-800 bg-app-background/40 p-3">
            <div className="flex items-center gap-2 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
              <GitBranch className="h-3.5 w-3.5" /> Branch
            </div>
            <p className="mt-1 truncate text-xs font-medium text-slate-100">
              {pending.preview.branch || "detached HEAD"}
            </p>
          </div>
        </div>

        <dl className="divide-y divide-slate-800/80 rounded-xl border border-slate-800 bg-app-background/25 text-xs">
          <div className="flex items-center justify-between gap-4 px-3 py-2.5">
            <dt className="flex shrink-0 items-center gap-2 text-slate-500"><Clock3 className="h-3.5 w-3.5" /> Revision</dt>
            <dd className="truncate text-right font-mono text-[11px] text-slate-300" title={pending.preview.expectedRevision}>{pending.preview.expectedRevision.slice(0, 12)}</dd>
          </div>
          <div className="flex items-start justify-between gap-4 px-3 py-2.5">
            <dt className="flex shrink-0 items-center gap-2 text-slate-500"><Sparkles className="h-3.5 w-3.5" /> Message</dt>
            <dd className="max-w-[68%] text-right font-medium text-slate-100">{pending.message || "(amend previous message)"}</dd>
          </div>
        </dl>

        <div className="rounded-xl border border-slate-800 bg-app-background/50 p-3">
          <div className="flex items-center justify-between gap-3">
            <p className="text-xs font-semibold text-slate-100">Change snapshot</p>
            <span className="rounded-full bg-blue-500/10 px-2 py-1 text-[10px] font-medium text-blue-300">
              {pending.preview.fileCount} staged file{pending.preview.fileCount === 1 ? "" : "s"}
            </span>
          </div>
          <ul className="mt-2 max-h-28 space-y-1 overflow-y-auto rounded-lg border border-slate-800/80 bg-app-background p-2 font-mono text-[11px] text-app-muted-foreground">
            {pending.preview.stagedFiles.map((file) => <li key={file} className="truncate">{file}</li>)}
          </ul>
          <p className="mt-2 truncate text-[10px] text-slate-600" title={pending.preview.subjectDigest}>Subject digest: {pending.preview.subjectDigest.slice(0, 16)}…</p>
        </div>

        <div className="space-y-2">
          {showPrecommitOption && (
            <label className="flex cursor-pointer items-start gap-3 rounded-xl border border-amber-800/50 bg-amber-950/20 p-3 transition hover:border-amber-700/70">
              <input
                type="checkbox"
                checked={skipPrecommit}
                onChange={(event) => onSkipPrecommitChange(event.target.checked)}
                disabled={isAuthorizing}
                className="mt-0.5 h-4 w-4 rounded border-amber-700 bg-app-surface text-app-warning focus:ring-app-warning focus:ring-offset-0"
                data-testid="skip-precommit-confirmation-checkbox"
              />
              <span>
                <span className="block text-xs font-medium text-amber-100">Skip pre-commit checks for this commit</span>
                <span className="mt-0.5 block text-[11px] leading-relaxed text-amber-200/65">Remembered on this device. Use only when you understand why the configured checks should be bypassed.</span>
              </span>
            </label>
          )}
          <label className="flex cursor-pointer items-start gap-3 rounded-xl border border-slate-800 bg-app-background/30 p-3 transition hover:border-app-border">
            <input
              type="checkbox"
              checked={dontAskAgain}
              onChange={(event) => onDontAskAgainChange(event.target.checked)}
              disabled={isAuthorizing}
              className="mt-0.5 h-4 w-4 rounded border-slate-600 bg-app-surface-muted text-blue-500 focus:ring-blue-500 focus:ring-offset-0"
              data-testid="dont-ask-commit-confirmation-checkbox"
            />
            <span>
              <span className="block text-xs font-medium text-slate-200">Don&apos;t ask again on this device</span>
              <span className="mt-0.5 block text-[11px] leading-relaxed text-slate-500">The server will still require a fresh, exact approval for every commit.</span>
            </span>
          </label>
        </div>

        <div className="flex items-start gap-2 rounded-lg border border-blue-900/60 bg-blue-950/20 px-3 py-2.5 text-[11px] leading-relaxed text-blue-200/75">
          <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-blue-300" />
          <span>If the staged files or repository revision changes, this approval will be rejected and you will be asked to review the new snapshot.</span>
        </div>
      </div>
    </ResponsiveDialog>
  );
}

export function InlineCommitReview({
  pending,
  activeRepositoryId,
  isAuthorizing,
  skipPrecommit,
  dontAskAgain,
  showPrecommitOption,
  onSkipPrecommitChange,
  onDontAskAgainChange,
  onClose,
  onConfirm,
  error,
}: Props) {
  const heading = useRef<HTMLHeadingElement>(null);
  useLayoutEffect(() => heading.current?.focus({ preventScroll: true }), []);
  const { preview } = pending;
  const repositoryMatches = preview.repositoryId === activeRepositoryId;

  return (
    <section aria-label="Review commit snapshot" className="max-h-[64dvh] shrink-0 overflow-y-auto border-t border-blue-400/40 bg-app-surface p-3 text-slate-100">
      <h2 ref={heading} tabIndex={-1} className="text-sm font-semibold">Confirm this commit</h2>
      <p className="mt-1 break-words text-sm">{pending.message.split("\n")[0] || "Amend previous message"}</p>
      <p className="mt-1 break-all text-xs text-slate-300">
        {preview.repositoryPath} · {preview.branch || "detached HEAD"} · {preview.expectedRevision.slice(0, 12)}
      </p>
      <details className="mt-2 text-xs">
        <summary className="flex min-h-11 cursor-pointer items-center gap-2 text-blue-200">
          <span aria-hidden="true">›</span> Review {preview.fileCount} staged {preview.fileCount === 1 ? "file" : "files"}
        </summary>
        <ul className="max-h-24 overflow-y-auto break-all font-mono">
          {preview.stagedFiles.map((file) => <li key={file}>{file}</li>)}
        </ul>
        <p className="mt-2 break-all">Revision {preview.expectedRevision} · Digest {preview.subjectDigest}</p>
        <p className="mt-1 whitespace-pre-wrap break-words">{pending.message}</p>
      </details>
      <details className="text-xs">
        <summary className="flex min-h-11 cursor-pointer items-center gap-2 text-slate-300">
          <span aria-hidden="true">›</span> Commit options
        </summary>
        {showPrecommitOption && (
          <label className="flex min-h-11 items-center gap-2">
            <input type="checkbox" checked={skipPrecommit} disabled={isAuthorizing}
              onChange={event => onSkipPrecommitChange(event.target.checked)} />
            <span>Skip pre-commit checks for this commit. This preference is remembered on this device.</span>
          </label>
        )}
        <label className="flex min-h-11 items-center gap-2">
          <input type="checkbox" checked={dontAskAgain} disabled={isAuthorizing}
            onChange={event => onDontAskAgainChange(event.target.checked)} />
          <span>Don’t ask again on this device. Each commit still requires fresh server approval.</span>
        </label>
      </details>
      {repositoryMatches ? (
        <p className="mb-2 text-xs text-app-muted-foreground">If the staged files or revision change, review a fresh snapshot.</p>
      ) : (
        <p role="alert" className="mb-2 text-xs text-amber-200">The selected repository changed. Cancel and review the commit again.</p>
      )}
      {error && <p role="alert" className="mb-2 break-words text-xs text-red-200">{error}</p>}
      <div className="flex justify-end gap-2">
        <Button size="lg" variant="secondary" onClick={onClose} disabled={isAuthorizing}>Cancel</Button>
        <Button size="lg" variant="primary" onClick={onConfirm} disabled={isAuthorizing || !repositoryMatches} data-testid="confirm-commit-authorization">{isAuthorizing ? "Authorizing…" : "Authorize and commit"}</Button>
      </div>
    </section>
  );
}
