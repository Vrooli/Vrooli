import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "react";
import { Check, Copy, ExternalLink, FilePlus2, GitPullRequest, Loader2, ShieldAlert, ShieldCheck } from "lucide-react";
import type { DeskController } from "./useReleaseDesk";
import { deskKey, useHandoff } from "./useReleaseDesk";
import { errorMessage, resolvePrivacyFinding, saveReleaseFile, setReleaseVersion, type DeskRef, type ReleaseHandoff } from "./api";
import { categoryLabel } from "./model";
import { buttonClass, ReadError } from "./parts";
import { useQueryClient } from "@tanstack/react-query";

import { copyText } from "../../lib/clipboard";

function SideCard({ icon, title, children }: { icon: JSX.Element; title: string; children: React.ReactNode }) {
  return (
    <div className="rounded-lg border border-slate-800 bg-app-surface/40 p-3">
      <h3 className="flex items-center gap-1.5 text-sm font-semibold text-slate-200">{icon}{title}</h3>
      <div className="mt-1 space-y-2 text-xs leading-relaxed text-app-muted-foreground">{children}</div>
    </div>
  );
}

type FileSaveState =
  | { step: "idle" | "confirming" | "saving" }
  | { step: "failed"; message: string }
  | { step: "stale"; message: string }
  | { step: "created"; path: string };

function SaveReviewedFile({ deskRef, handoff, repositoryName, disabled }: {
  deskRef: DeskRef; handoff: ReleaseHandoff; repositoryName?: string; disabled: boolean;
}) {
  const client = useQueryClient();
  const [state, setState] = useState<FileSaveState>({ step: "idle" });
  const saving = state.step === "saving";
  async function save() {
    setState({ step: "saving" });
    try {
      const result = await saveReleaseFile(deskRef, handoff.version, handoff.bodyDigest);
      setState({ step: "created", path: result.path });
      void client.invalidateQueries({ queryKey: ["release-handoff", deskRef.repositoryId, deskRef.deskId] });
    } catch (error) {
      const code = ConnectError.from(error).code;
      const needsReview = code === Code.FailedPrecondition || code === Code.AlreadyExists;
      setState({ step: needsReview ? "stale" : "failed", message: errorMessage(error) });
    }
  }

  if (state.step === "created") return <p className="text-emerald-300" role="status">Created {state.path}. It is not staged; commit it from the Commit panel when you are ready.</p>;
  if (handoff.releaseFileExists) return <p>That file already exists in the working tree.</p>;
  if (state.step === "stale") return (
    <div className="space-y-2">
      <p role="alert" className="text-amber-300">{state.message}</p>
      <button
        type="button"
        className={buttonClass.secondary}
        disabled={disabled}
        onClick={() => {
          setState({ step: "idle" });
          void client.invalidateQueries({ queryKey: deskKey(deskRef) });
          void client.invalidateQueries({ queryKey: ["release-handoff", deskRef.repositoryId, deskRef.deskId] });
        }}
      >Review latest draft</button>
    </div>
  );
  if (state.step === "idle") return (
    <button type="button" className={buttonClass.secondary} disabled={disabled} onClick={() => setState({ step: "confirming" })} data-testid="release-save">Save {handoff.version}.md…</button>
  );
  return (
    <div className="space-y-2 rounded-md border border-cyan-900/60 bg-app-background/60 p-2.5 text-slate-300" data-testid="release-save-confirm">
      <p>Creates <b className="text-slate-100">1 new file</b> in the working tree of <b className="text-slate-100">{handoff.repositoryName || repositoryName || "this repository"}</b>. It is not staged or committed.</p>
      {state.step === "failed" && <p role="alert" className="text-rose-300">{state.message}</p>}
      <div className="flex items-center gap-3">
        <button type="button" className={buttonClass.primary} disabled={saving || disabled} onClick={() => void save()} data-testid="release-create-file">
          {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <FilePlus2 className="h-3.5 w-3.5" />}{saving ? "Creating file…" : "Create file"}
        </button>
        <button type="button" disabled={saving} className={buttonClass.ghost} onClick={() => setState({ step: "idle" })}>Cancel</button>
      </div>
    </div>
  );
}

export function HandoffTab({ controller, repositoryName, compact, onOpenSection }: { onOpenSection?: (sectionId: string) => void; controller: DeskController; repositoryName?: string; compact?: boolean }) {
  const { desk, run, ref, busy } = controller;
  const handoff = useHandoff(ref, desk?.revision, Boolean(desk?.draft?.title));
  const firstFinding = useRef<HTMLButtonElement>(null);
  const [versionEdit, setVersionEdit] = useState<string | null>(null);
  const [clipboardResult, setClipboardResult] = useState<{ review: string; what: "title" | "body"; ok: boolean } | null>(null);
  const clipboardRequest = useRef(0);
  const retained = useRef<{ repositoryId: string; deskId: string; handoff: ReleaseHandoff } | null>(null);
  useEffect(() => {
    if (handoff.data && !handoff.isPlaceholderData) {
      retained.current = { repositoryId: ref.repositoryId, deskId: ref.deskId, handoff: handoff.data };
    }
  }, [handoff.data, handoff.isPlaceholderData, ref.repositoryId, ref.deskId]);
  const previous = retained.current;
  const h = handoff.data ?? (previous?.repositoryId === ref.repositoryId && previous.deskId === ref.deskId
    ? previous.handoff : undefined);
  const readError = handoff.error && (
    <ReadError
      message={`Couldn’t check the draft. ${h ? "The last checked draft is still visible. " : ""}${errorMessage(handoff.error)}`}
      label="Retry check"
      retrying={handoff.isFetching}
      retry={() => void handoff.refetch()}
    />
  );
  useEffect(() => {
    if (!clipboardResult?.ok) return;
    const timer = window.setTimeout(() => setClipboardResult(null), 2000);
    return () => window.clearTimeout(timer);
  }, [clipboardResult]);
  if (!desk) return null;
  if (!desk.draft?.title) {
    return <p className="p-6 text-center text-sm text-app-muted-foreground">Write the draft first. The handoff shows the exact text, checks it for private details and offers copy-out.</p>;
  }
  if (!h && readError) return readError;
  if (!h) return <p className="flex items-center gap-2 p-6 text-sm text-app-muted-foreground"><Loader2 className="h-4 w-4 animate-spin" />Checking the draft…</p>;

  const checking = handoff.isFetching || handoff.isPlaceholderData;
  const unverified = checking || Boolean(handoff.error) || !handoff.data;
  const actionsDisabled = unverified || Boolean(busy);
  const privacy = h.privacy;
  const findings = privacy?.findings ?? [];
  const reviewed = (resolution: string) => resolution === "removed" || resolution === "kept";
  const open = findings.filter((f) => !reviewed(f.resolution));
  const resolved = findings.filter((f) => reviewed(f.resolution));
  const version = versionEdit ?? h.version;
  const versionValid = /^v\d{1,4}\.\d{1,4}\.\d{1,4}$/.test(version.trim());
  const versionChanged = version.trim() !== h.version;

  const review = JSON.stringify([ref.repositoryId, ref.deskId, String(desk.revision), h.version, h.bodyDigest]);
  const result = !unverified && clipboardResult?.review === review ? clipboardResult : null;
  const copied = result?.ok ? result.what : null;
  const copyFailed = result?.ok === false;
  const canCopy = !actionsDisabled && h.copyUnlocked && !versionChanged;
  const copy = async (what: "title" | "body") => {
    if (!canCopy) return;
    const request = ++clipboardRequest.current;
    const ok = await copyText(what === "title" ? h.title : h.bodyMarkdown);
    if (request === clipboardRequest.current) setClipboardResult({ review, what, ok });
  };

  const destination = h.destination || [h.repositoryName || repositoryName, `${desk.head?.ref} → ${desk.base?.ref}`].filter(Boolean).join(" · ");

  const branchMovement = Boolean(desk.movement?.moved || desk.movement?.detail);
  const staleSections = desk.draft.sections.filter((section) => section.stale);
  const firstStaleSection = staleSections[0];
  const showComparison = Boolean(h.compareUrl) && !unverified && !branchMovement && !firstStaleSection;

  const bodyPreview = <pre tabIndex={0} role="region" aria-label="Release Markdown body" className="max-h-72 overflow-auto whitespace-pre-wrap [overflow-wrap:anywhere] rounded-md border border-app-border bg-app-background p-3 font-mono text-xs leading-relaxed text-slate-300" data-testid="release-handoff-body">{h.bodyMarkdown}</pre>;

  const privacyReview = (
    <section aria-label="Privacy review">
        <div className="mb-1 flex justify-between text-xs"><span className="text-slate-300">Privacy review</span><span className={privacy?.passed ? "text-emerald-400" : "text-amber-300"}>{open.length ? `${open.length} to resolve` : privacy?.passed ? "passed" : "pending"}</span></div>
        <ul className="space-y-2" data-testid="release-privacy">
          {open.map((f, index) => (
            <li key={f.id} className="flex flex-wrap items-start gap-2 rounded-md border border-slate-800 bg-app-background/40 p-2.5">
              <span className="rounded border border-rose-500/40 bg-rose-500/10 px-1.5 py-0.5 text-[11px] text-rose-200">{categoryLabel(f.category)}</span>
              <span className="min-w-0 basis-full break-words text-sm text-slate-300 sm:flex-1"><code className="rounded bg-app-surface-muted px-1 font-mono text-xs text-slate-200">{f.excerpt}</code> in “{f.sectionHeading || "Title"}”. {f.message}</span>
              <span className="flex flex-wrap gap-1.5">
                {onOpenSection && (f.sectionId === "title" || desk.draft?.sections.some((section) => section.id === f.sectionId && section.kind !== "contributors")) && (
                  <button type="button" className={buttonClass.secondary} disabled={actionsDisabled} onClick={() => onOpenSection(f.sectionId)}>Edit in draft</button>
                )}
                <button type="button" ref={index === 0 ? firstFinding : undefined} className={buttonClass.secondary} disabled={actionsDisabled} onClick={() => void run("privacy", (revision) => resolvePrivacyFinding(ref, f.id, "remove", revision))}>Remove</button>
                <button type="button" className={buttonClass.ghost} disabled={actionsDisabled} onClick={() => void run("privacy", (revision) => resolvePrivacyFinding(ref, f.id, "keep", revision))}>Keep</button>
              </span>
            </li>
          ))}
          {privacy?.passed && <li className="flex items-center gap-2 rounded-md border border-emerald-900/60 bg-emerald-950/20 p-2.5 text-sm text-emerald-200"><ShieldCheck className="h-4 w-4" />No unresolved privacy findings.</li>}
        </ul>
        {resolved.length > 0 && <details className="mt-2 text-xs text-app-muted-foreground">
          <summary className="cursor-pointer py-1">Reviewed findings ({resolved.length})</summary>
          <ul className="space-y-1 py-2">{resolved.map((f) => <li key={f.id} className="px-2.5 text-[11px] text-app-muted-foreground">{categoryLabel(f.category)} {f.resolution === "removed" ? "removed" : "kept after review"}: {f.excerpt}</li>)}</ul>
        </details>}
    </section>
  );

  const main = (
    <div className={`min-w-0 flex-1 space-y-4 p-4 ${compact ? "" : "overflow-auto"}`} data-testid="release-handoff">
      {readError}
      {checking && <p role="status" className="text-xs text-app-muted-foreground">Checking the latest draft…</p>}
      {open.length > 0 && privacyReview}
      <div>
        <div className="mb-1 text-xs text-slate-300">Pull request title</div>
        <div className="flex items-center gap-2 rounded-md border border-app-border bg-app-background px-3 py-2">
          <span className="min-w-0 flex-1 break-words text-sm text-slate-100">{h.title}</span>
        </div>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <div>
          <div className="mb-1 flex min-w-0 justify-between gap-2 text-xs"><label htmlFor="release-version" className="text-slate-300">Version</label>{h.alternativeVersion && <span className="truncate text-app-muted-foreground" title={h.alternativeReason}>{h.alternativeVersion} also fits: {h.alternativeReason}</span>}</div>
          <form className="flex items-center gap-2 rounded-md border border-app-border bg-app-background px-3 py-1.5" onSubmit={(e) => { e.preventDefault(); if (versionChanged && versionValid && !actionsDisabled) void run("version", (revision) => setReleaseVersion(ref, version.trim(), revision)).then(result => { if (result) setVersionEdit(null); }); }}>
            <input id="release-version" className="min-w-0 flex-1 bg-transparent text-sm text-slate-100 focus:outline-none" value={version} disabled={busy === "version"} aria-invalid={versionChanged && !versionValid} aria-describedby={versionChanged && !versionValid ? "release-version-hint" : undefined} onChange={(e) => setVersionEdit(e.target.value === h.version ? null : e.target.value)} />
            {versionChanged ? <><button type="submit" className={buttonClass.primary} disabled={actionsDisabled || !versionValid}>Use</button><button type="button" className={buttonClass.ghost} disabled={Boolean(busy)} onClick={() => setVersionEdit(null)}>Cancel</button></> : h.version === h.suggestedVersion && <span className="rounded border border-sky-600/60 bg-sky-500/10 px-1.5 py-0.5 text-[10px] text-sky-200" title={h.versionReason}>suggested</span>}
          </form>
          {versionChanged && !versionValid && <p id="release-version-hint" className="mt-1 text-xs text-amber-300">Use a version such as v3.3.0, with up to four digits per number.</p>}
        </div>
        <div>
          <div className="mb-1 text-xs text-slate-300">Destination</div>
          <div className="break-words rounded-md border border-app-border bg-app-background px-3 py-2 text-sm text-slate-200">
            {destination}
            {desk.base?.commit && desk.head?.commit && (
              <p className="mt-1 font-mono text-xs text-app-muted-foreground">
                Pinned {desk.base.commit.slice(0, 12)} ← {desk.head.commit.slice(0, 12)}
              </p>
            )}
          </div>
        </div>
      </div>
      {compact ? (
        <details className="rounded-md border border-app-border bg-app-background p-2.5">
          <summary className="min-h-11 cursor-pointer py-3 text-sm text-slate-300">Review Markdown body · {h.wordCount.toLocaleString("en-US")} words</summary>
          {bodyPreview}
        </details>
      ) : (
        <div>
          <div className="mb-1 flex justify-between text-xs"><span className="text-slate-300">Body</span><span className="text-app-muted-foreground">Same text as the release notes · {h.wordCount.toLocaleString("en-US")} words</span></div>
          {bodyPreview}
        </div>
      )}
      {open.length === 0 && privacyReview}
    </div>
  );

  const copyButtons = (
    <div className="flex flex-wrap gap-2">
      <button type="button" className={`${buttonClass.primary} min-h-11`} disabled={!canCopy} onClick={() => void copy("body")} data-testid="release-copy-body">{copied === "body" ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}{copied === "body" ? "Body copied" : "Copy body"}</button>
      <button type="button" className={`${buttonClass.secondary} min-h-11`} disabled={!canCopy} onClick={() => void copy("title")}>{copied === "title" ? "Title copied" : "Copy title"}</button>
      {showComparison && (
        <a className={`${buttonClass.secondary} min-h-11`} href={h.compareUrl} target="_blank" rel="noreferrer noopener">
          <ExternalLink aria-hidden="true" className="h-3.5 w-3.5" />Open GitHub comparison
        </a>
      )}
      {copyFailed && <p role="alert" className="basis-full text-xs text-amber-300">Clipboard unavailable. Select the title or Markdown body and copy it manually.</p>}
    </div>
  );
  const copyLock = versionChanged ? <p className="text-xs text-amber-300">Apply or cancel the version edit before copying.</p> : !h.copyUnlocked && (open.length > 0 ? (
    <button type="button" className="inline-flex items-center gap-1.5 py-1 text-left text-xs text-amber-300 underline underline-offset-2" onClick={() => firstFinding.current?.focus()}>
      <ShieldAlert aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />Review {open.length} {open.length === 1 ? "finding" : "findings"} to unlock copying
    </button>
  ) : <p className="text-xs text-amber-300">{h.copyLockedReason}</p>);
  const missingComparison = !unverified && !showComparison && (
    <div data-testid="release-comparison-unavailable" className="space-y-1 text-xs text-app-muted-foreground">
      {branchMovement ? (
        <p>{desk.movement?.moved
          ? "The draft still uses the pinned commits. Update the areas to compare the latest branches."
          : "A GitHub comparison requires both pinned branches to be available locally."}</p>
      ) : firstStaleSection ? (
        <>
          <p>{staleSections.length === 1
            ? "One draft section has changed source evidence."
            : `${staleSections.length} draft sections have changed source evidence.`}</p>
          {onOpenSection && (
            <button type="button" className={`${buttonClass.secondary} min-h-11`} onClick={() => onOpenSection(firstStaleSection.id)}>
              Review changed section
            </button>
          )}
        </>
      ) : (
        <p>A GitHub comparison requires a supported remote, matching local branches, and current draft evidence.</p>
      )}
    </div>
  );
  const side = (
    <aside className={`${compact ? "" : "w-80 shrink-0 border-l border-slate-800"} space-y-3 overflow-auto p-4`}>
      {!compact && (
        <SideCard icon={<GitPullRequest className="h-3.5 w-3.5" />} title="Pull request handoff">
          {showComparison && <p>Finish creating and merging the pull request on GitHub. Check that the remote branches match the pinned commits.</p>}
          {missingComparison}
          {copyLock}
          {copyButtons}
        </SideCard>
      )}
      <SideCard icon={<FilePlus2 className="h-3.5 w-3.5" />} title="Save to the repository">
        <p>Save the reviewed Markdown to <code className="break-all font-mono text-slate-300">{h.releasePath}</code>.</p>
        <SaveReviewedFile key={JSON.stringify([h.version, h.bodyDigest, h.copyUnlocked, versionChanged])} deskRef={ref} handoff={h} repositoryName={repositoryName} disabled={actionsDisabled || !h.copyUnlocked || versionChanged} />
      </SideCard>
    </aside>
  );

  return compact ? <div className="flex h-full min-h-0 flex-col">
    <div className="min-h-0 flex-1 overflow-auto">{main}{side}</div>
    <div aria-label="Pull request actions" role="group" className="space-y-1 border-t border-slate-800 bg-app-background px-4 py-2">
      {missingComparison}
      {copyLock}
      {copyButtons}
    </div>
  </div> : <div className="flex h-full min-h-0">{main}{side}</div>;
}
