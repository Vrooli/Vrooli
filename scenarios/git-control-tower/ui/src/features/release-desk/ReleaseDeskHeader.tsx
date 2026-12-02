import { useState } from "react";
import { AlertTriangle, Check, GitCompareArrows, History, RefreshCw, X } from "lucide-react";
import type { ReleaseDesk } from "./api";
import { listMovedCommits, refreshDesk, type DeskRef } from "./api";
import { clockTime, formatCount, short } from "./model";
import { buttonClass } from "./parts";
import { useQuery } from "@tanstack/react-query";

interface HeaderProps {
  desk?: ReleaseDesk;
  baseRef: string;
  headRef: string;
  onExit: () => void;
  onChangeBranches?: () => void;
  compact?: boolean;
}

/** Blue counterpart of History mode's amber header: same slot, same exit. */
export function ReleaseDeskHeader({ desk, baseRef, headRef, onExit, onChangeBranches, compact }: HeaderProps) {
  const base = desk?.base;
  const head = desk?.head;
  const merges = desk?.mergeState === "fast_forward";
  if (compact) {
    return (
      <header className="gct-mobile-header relative z-40 flex items-center justify-between gap-2 border-b border-sky-800/50 px-3 py-2" data-testid="release-desk-header">
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <GitCompareArrows className="h-4 w-4 shrink-0 text-sky-400" aria-hidden="true" />
          <span className="shrink-0 rounded border border-sky-600/60 bg-sky-500/10 px-1.5 py-0.5 text-xs text-sky-200">Release</span>
          <button type="button" onClick={onChangeBranches} className="min-w-0 truncate font-mono text-xs text-slate-100" title="Compare other branches">
            {baseRef} ← {headRef}
          </button>
        </div>
        <button type="button" onClick={onExit} className={`${buttonClass.mode} px-2`} aria-label="Back to Working Directory">
          <X className="h-3.5 w-3.5" /> Exit
        </button>
      </header>
    );
  }
  return (
    <header className="relative z-30 flex items-center justify-between gap-4 border-b border-sky-800/50 bg-sky-950/30 px-4 py-2.5 backdrop-blur-sm" data-testid="release-desk-header">
      <div className="flex min-w-0 flex-1 items-center gap-3">
        <GitCompareArrows className="h-4 w-4 shrink-0 text-sky-400" aria-hidden="true" />
        <span className="shrink-0 rounded border border-sky-600/60 bg-sky-500/10 px-2 py-0.5 text-xs text-sky-200">Release Desk</span>
        <button type="button" onClick={onChangeBranches} className="flex min-w-0 items-center gap-2 rounded px-1 hover:bg-slate-800/60" title="Compare other branches">
          <span className="font-mono text-sm text-slate-100">{baseRef}</span>
          {base?.version && <span className="rounded border border-slate-700 bg-slate-800 px-1.5 py-0.5 font-mono text-[11px] text-slate-300">{base.version}</span>}
          <span className="text-slate-500" aria-label="receives">←</span>
          <span className="font-mono text-sm text-slate-100">{headRef}</span>
          {head?.commit && <span className="font-mono text-xs text-slate-500">· {short(head.commit)}</span>}
        </button>
        {desk?.totals && (
          <div className="hidden min-w-0 items-center gap-3 border-l border-slate-700 pl-3 text-xs text-slate-400 lg:flex">
            <span><b className="font-semibold text-slate-200">{formatCount(desk.totals.commits)}</b> commits</span>
            <span><b className="font-semibold text-slate-200">{formatCount(desk.totals.areas)}</b> areas</span>
            {merges ? (
              <span className="flex items-center gap-1 text-emerald-400"><Check className="h-3.5 w-3.5" />Merges cleanly</span>
            ) : desk.mergeState ? (
              <span className="flex items-center gap-1 text-amber-300" title={desk.mergeDetail}><AlertTriangle className="h-3.5 w-3.5" />{desk.totals.behindCommits ? `${desk.totals.behindCommits} commits only on ${baseRef}` : "Branches diverged"}</span>
            ) : null}
          </div>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-3">
        {desk?.pinnedAt && <span className="hidden text-xs text-slate-500 xl:inline">Pinned {clockTime(desk.pinnedAt)} · nothing fetched</span>}
        <button type="button" onClick={onExit} className={buttonClass.mode} data-testid="exit-release-desk">
          <X className="h-3.5 w-3.5" /> Back to Working Directory
        </button>
      </div>
    </header>
  );
}

interface BannerProps {
  desk: ReleaseDesk;
  deskRef: DeskRef;
  headRef: string;
  busy: string | null;
  run: (label: string, action: (revision: bigint) => Promise<ReleaseDesk>) => Promise<ReleaseDesk | undefined>;
  compact?: boolean;
}

/** Shown when a pinned branch moved locally. Updating keeps marks, themes and edits. */
export function MovedBanner({ desk, deskRef, headRef, busy, run, compact }: BannerProps) {
  const [dismissedPins, setDismissedPins] = useState<string | null>(null);
  const [showCommits, setShowCommits] = useState(false);
  const movement = desk.movement;
  const commits = useQuery({ queryKey: ["release-moved", deskRef.deskId, movement?.currentHead], queryFn: () => listMovedCommits(deskRef), enabled: showCommits && Boolean(movement?.newCommits) });
  if (!movement?.moved && !movement?.detail) return null;
  const pins = [deskRef.deskId, movement.pinnedBase, movement.pinnedHead, movement.currentBase, movement.currentHead].join("/");
  if (dismissedPins === pins) return null;
  const update = () => void run("refresh", (revision) => refreshDesk(deskRef, revision));
  const n = movement.newCommits;
  const baseRef = desk.base?.ref || "Base branch";
  const headMoved = movement.pinnedHead !== movement.currentHead;
  const missing = !movement.moved && Boolean(movement.detail);
  const changes = [];
  if (movement.baseMoved) changes.push(`${baseRef} moved`);
  if (headMoved) changes.push(movement.rewritten ? `${headRef} was rewritten` : `${headRef} has ${n} new ${n === 1 ? "commit" : "commits"}`);
  const heading = missing ? movement.detail : changes.join(". ");
  const areaCount = movement.affectedAreaKeys.length;
  if (compact) {
    return (
      <div className="flex items-center justify-between gap-2 border-b border-amber-800/50 bg-amber-950/40 px-3 py-2 text-xs text-amber-100" role="status" data-testid="release-moved-banner">
        <span className="flex min-w-0 items-center gap-1.5"><AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-400" />{heading}{!missing && (movement.detail ? `. ${movement.detail}` : ". Your edits are kept.")}</span>
        <button type="button" className={buttonClass.warn} onClick={update} disabled={missing || busy === "refresh"}><RefreshCw className={`h-3.5 w-3.5 ${busy === "refresh" ? "animate-spin" : ""}`} />Update</button>
      </div>
    );
  }
  return (
    <div className="border-b border-amber-800/50 bg-amber-950/40 px-4 py-2 text-xs text-amber-100" role="status" data-testid="release-moved-banner">
      <div className="flex items-center justify-between gap-4">
        <span className="flex min-w-0 items-start gap-2">
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" />
          <span>
            <b className="font-semibold">{heading}</b>{" "}
            {!missing && <>
              {movement.baseMoved && <span className="font-mono text-amber-300">{baseRef} {short(movement.pinnedBase)} → {short(movement.currentBase)}. </span>}
              {headMoved && <span className="font-mono text-amber-300">{headRef} {short(movement.pinnedHead)} → {short(movement.currentHead)}. </span>}
              Themes and your edits are kept. {areaCount ? `${areaCount} ${areaCount === 1 ? "area changed" : "areas changed"}.` : movement.detail || "Area content is unchanged."}
            </>}
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-2">
          {n > 0 && <button type="button" className={buttonClass.warn} onClick={() => setShowCommits((v) => !v)} aria-expanded={showCommits}><History className="h-3.5 w-3.5" />Review {n} {n === 1 ? "commit" : "commits"}</button>}
          <button type="button" className={buttonClass.warn} onClick={update} disabled={missing || busy === "refresh"} data-testid="release-update-areas"><RefreshCw className={`h-3.5 w-3.5 ${busy === "refresh" ? "animate-spin" : ""}`} />Update areas</button>
          <button type="button" className="text-amber-300 hover:text-amber-100" onClick={() => setDismissedPins(pins)}>Keep pinned</button>
        </span>
      </div>
      {showCommits && n > 0 && (
        <ul className="mt-2 max-h-40 space-y-0.5 overflow-auto pl-6 font-mono text-[11px] text-amber-200/90">
          {commits.isLoading && <li>Loading commits…</li>}
          {commits.data?.commits.map((c) => <li key={c.commit}><span className="text-amber-400">{short(c.commit)}</span> {c.title}</li>)}
          {commits.data?.truncated && <li>…more commits not shown</li>}
        </ul>
      )}
    </div>
  );
}
