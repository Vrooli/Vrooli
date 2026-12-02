import { useEffect, useState } from "react";
import { Check, Copy, ExternalLink, FilePlus2, Loader2, Lock, ShieldAlert, ShieldCheck } from "lucide-react";
import type { DeskController } from "./useReleaseDesk";
import { useHandoff } from "./useReleaseDesk";
import { errorMessage, resolvePrivacyFinding, saveReleaseFile, setReleaseVersion } from "./api";
import { categoryLabel } from "./model";
import { buttonClass } from "./parts";
import { useQueryClient } from "@tanstack/react-query";

async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

function SideCard({ icon, title, children, dashed }: { icon: JSX.Element; title: string; children: React.ReactNode; dashed?: boolean }) {
  return (
    <div className={`rounded-lg border bg-slate-900/40 p-3 ${dashed ? "border-dashed border-slate-700" : "border-slate-800"}`}>
      <h3 className="flex items-center gap-1.5 text-sm font-semibold text-slate-200">{icon}{title}</h3>
      <div className="mt-1 space-y-2 text-xs leading-relaxed text-slate-400">{children}</div>
    </div>
  );
}

export function HandoffTab({ controller, repositoryName, compact }: { controller: DeskController; repositoryName?: string; compact?: boolean }) {
  const { desk, run, ref, busy } = controller;
  const client = useQueryClient();
  const handoff = useHandoff(ref, desk?.revision, Boolean(desk?.draft?.title));
  const [version, setVersion] = useState("");
  const [copied, setCopied] = useState<"title" | "body" | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [saving, setSaving] = useState(false);
  const [saveResult, setSaveResult] = useState<{ ok: boolean; message: string } | null>(null);
  const h = handoff.data;
  useEffect(() => { if (h?.version) setVersion(h.version); }, [h?.version]);
  if (!desk) return null;
  if (!desk.draft?.title) {
    return <p className="p-6 text-center text-sm text-slate-400">Write the draft first. The handoff shows the exact text, checks it for private details and offers copy-out.</p>;
  }
  if (handoff.isLoading || !h) return <p className="flex items-center gap-2 p-6 text-sm text-slate-400"><Loader2 className="h-4 w-4 animate-spin" />Checking the draft…</p>;

  const privacy = h.privacy;
  const open = privacy?.findings.filter((f) => !f.resolution) ?? [];
  const resolved = privacy?.findings.filter((f) => f.resolution) ?? [];
  const copy = async (what: "title" | "body") => {
    if (await copyText(what === "title" ? h.title : h.bodyMarkdown)) {
      setCopied(what);
      window.setTimeout(() => setCopied(null), 2000);
    }
  };
  const save = async () => {
    setSaving(true);
    setSaveResult(null);
    try {
      const result = await saveReleaseFile(ref, h.version, h.bodyDigest);
      setSaveResult({ ok: true, message: `Created ${result.path}. It is not staged; commit it from the Commit panel when you are ready.` });
      setConfirming(false);
      void client.invalidateQueries({ queryKey: ["release-handoff", ref.repositoryId, ref.deskId] });
    } catch (error) {
      setSaveResult({ ok: false, message: errorMessage(error) });
    } finally {
      setSaving(false);
    }
  };
  const versionChanged = version.trim() !== h.version;

  const bodyPreview = <pre className="max-h-72 overflow-auto whitespace-pre-wrap rounded-md border border-slate-700 bg-slate-950 p-3 font-mono text-xs leading-relaxed text-slate-300" data-testid="release-handoff-body">{h.bodyMarkdown}</pre>;

  const main = (
    <div className="min-w-0 flex-1 space-y-4 overflow-auto p-4" data-testid="release-handoff">
      <div>
        <div className="mb-1 flex justify-between text-xs"><span className="text-slate-300">Pull request title</span><span className="text-slate-500">{h.title.length} characters</span></div>
        <div className="flex items-center gap-2 rounded-md border border-slate-700 bg-slate-950 px-3 py-2">
          <span className="min-w-0 flex-1 break-words text-sm text-slate-100">{h.title}</span>
          <button type="button" className={buttonClass.ghost} onClick={() => void copy("title")} disabled={!h.copyUnlocked} title={h.copyUnlocked ? "Copy title" : h.copyLockedReason}>{copied === "title" ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}Copy</button>
        </div>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <div>
          <div className="mb-1 flex justify-between gap-2 text-xs"><label htmlFor="release-version" className="text-slate-300">Version</label>{h.alternativeVersion && <span className="truncate text-slate-500" title={h.alternativeReason}>{h.alternativeVersion} also fits: {h.alternativeReason}</span>}</div>
          <form className="flex items-center gap-2 rounded-md border border-slate-700 bg-slate-950 px-3 py-1.5" onSubmit={(e) => { e.preventDefault(); if (versionChanged) void run("version", (revision) => setReleaseVersion(ref, version.trim(), revision)); }}>
            <input id="release-version" className="min-w-0 flex-1 bg-transparent text-sm text-slate-100 focus:outline-none" value={version} onChange={(e) => setVersion(e.target.value)} />
            {versionChanged ? <button type="submit" className={buttonClass.primary} disabled={Boolean(busy)}>Use</button> : h.version === h.suggestedVersion && <span className="rounded border border-sky-600/60 bg-sky-500/10 px-1.5 py-0.5 text-[10px] text-sky-200" title={h.versionReason}>suggested</span>}
          </form>
        </div>
        <div>
          <div className="mb-1 text-xs text-slate-300">Destination</div>
          <div className="truncate rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-200">{h.destination || `${desk.head?.ref} → ${desk.base?.ref}`}{repositoryName || h.repositoryName ? ` · ${h.repositoryName || repositoryName}` : ""}</div>
        </div>
      </div>
      {compact ? (
        <details className="rounded-md border border-slate-700 bg-slate-950 p-2.5">
          <summary className="cursor-pointer text-xs text-slate-300">Review Markdown body · {h.wordCount.toLocaleString("en-US")} words</summary>
          {bodyPreview}
        </details>
      ) : (
        <div>
          <div className="mb-1 flex justify-between text-xs"><span className="text-slate-300">Body</span><span className="text-slate-500">Same text as the release notes · {h.wordCount.toLocaleString("en-US")} words</span></div>
          {bodyPreview}
        </div>
      )}
      <div>
        <div className="mb-1 flex justify-between text-xs"><span className="text-slate-300">Privacy check before anything leaves this machine</span><span className={open.length ? "text-amber-300" : "text-emerald-400"}>{open.length ? `${open.length} to resolve` : "passed"}</span></div>
        <ul className="space-y-2" data-testid="release-privacy">
          {open.map((f) => (
            <li key={f.id} className="flex flex-wrap items-start gap-2 rounded-md border border-slate-800 bg-slate-950/40 p-2.5">
              <span className="rounded border border-rose-500/40 bg-rose-500/10 px-1.5 py-0.5 text-[11px] text-rose-200">{categoryLabel(f.category)}</span>
              <span className="min-w-0 basis-full break-words text-sm text-slate-300 sm:flex-1"><code className="rounded bg-slate-800 px-1 font-mono text-xs text-slate-200">{f.excerpt}</code> in “{f.sectionHeading || "Title"}”. {f.message}</span>
              <span className="flex gap-1.5">
                <button type="button" className={buttonClass.secondary} disabled={Boolean(busy)} onClick={() => void run("privacy", (revision) => resolvePrivacyFinding(ref, f.id, "remove", revision))}>Remove</button>
                <button type="button" className={buttonClass.ghost} disabled={Boolean(busy)} onClick={() => void run("privacy", (revision) => resolvePrivacyFinding(ref, f.id, "keep", revision))}>Keep</button>
              </span>
            </li>
          ))}
          {open.length === 0 && <li className="flex items-center gap-2 rounded-md border border-emerald-900/60 bg-emerald-950/20 p-2.5 text-sm text-emerald-200"><ShieldCheck className="h-4 w-4" />No internal IDs, money, private plans, partner details or unsourced sentences remain.</li>}
          {resolved.map((f) => <li key={f.id} className="px-2.5 text-[11px] text-slate-500">{categoryLabel(f.category)} {f.resolution === "removed" ? "removed" : "kept after review"}: {f.excerpt}</li>)}
        </ul>
      </div>
    </div>
  );

  const copyButtons = (
    <div className="flex gap-2">
          <button type="button" className={buttonClass.secondary} disabled={!h.copyUnlocked} onClick={() => void copy("body")} data-testid="release-copy-body">{copied === "body" ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}Copy body</button>
          <button type="button" className={buttonClass.secondary} disabled={!h.copyUnlocked} onClick={() => void copy("title")}>Copy title</button>
        </div>
  );
  const side = (
    <aside className={`${compact ? "" : "w-80 shrink-0 border-l border-slate-800"} space-y-3 overflow-auto p-4`}>
      {!compact && <SideCard icon={<Copy className="h-3.5 w-3.5" />} title="Copy out">
        <p>The exact title and Markdown body.</p>
        {!h.copyUnlocked && <p className="flex items-center gap-1.5 text-amber-300"><ShieldAlert className="h-3.5 w-3.5" />{h.copyLockedReason}</p>}
        {copyButtons}
      </SideCard>}
      <SideCard icon={<ExternalLink className="h-3.5 w-3.5" />} title="Open GitHub compare page">
        <p>Opens {desk.base?.ref}…{desk.head?.ref} in your browser. You paste the body and create the pull request there. GCT sends nothing.</p>
        {h.compareUrl ? (
          <a className={buttonClass.secondary} href={h.compareUrl} target="_blank" rel="noreferrer noopener"><ExternalLink className="h-3.5 w-3.5" />Open compare page</a>
        ) : <p className="text-slate-500">This repository has no GitHub remote.</p>}
      </SideCard>
      <SideCard icon={<FilePlus2 className="h-3.5 w-3.5" />} title="Save to the repository">
        <p>Writes <code className="font-mono text-slate-300">{h.releasePath}</code>. Next time it is a style example.</p>
        {h.releaseFileExists ? (
          <p className="text-slate-500">That file already exists; the desk never overwrites it.</p>
        ) : confirming ? (
          <div className="rounded-md border border-cyan-900/60 bg-slate-950/60 p-2.5 text-slate-300" data-testid="release-save-confirm">
            <p>Creates <b className="text-slate-100">1 new file</b> in the working tree of <b className="text-slate-100">{h.repositoryName || repositoryName || "this repository"}</b>. It is not staged or committed. Commit it from the Commit panel.</p>
            <div className="mt-2 flex items-center gap-3">
              <button type="button" className={buttonClass.primary} disabled={saving || !h.copyUnlocked} onClick={() => void save()} data-testid="release-create-file">{saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <FilePlus2 className="h-3.5 w-3.5" />}Create file</button>
              <button type="button" className="text-slate-400 hover:text-slate-200" onClick={() => setConfirming(false)}>Cancel</button>
            </div>
          </div>
        ) : (
          <button type="button" className={buttonClass.secondary} disabled={!h.copyUnlocked} onClick={() => setConfirming(true)} title={h.copyUnlocked ? undefined : h.copyLockedReason} data-testid="release-save">Save {h.version}.md…</button>
        )}
        {saveResult && <p className={saveResult.ok ? "text-emerald-300" : "text-rose-300"} role="status">{saveResult.message}</p>}
      </SideCard>
      <SideCard icon={<Lock className="h-3.5 w-3.5" />} title="Create the pull request on GitHub" dashed>
        <p>{h.githubPublish?.reason || "Needs an active GitHub connection."} Merging stays on GitHub.</p>
        <button type="button" className={buttonClass.secondary} disabled><Lock className="h-3.5 w-3.5" />{h.githubPublish?.connectionState === "connected" ? "Locked" : "Connect GitHub first"}</button>
      </SideCard>
    </aside>
  );

  return compact ? <div className="flex h-full min-h-0 flex-col">
    <div className="min-h-0 flex-1 overflow-auto">{main}{side}</div>
    <div className="space-y-1 border-t border-slate-800 bg-slate-950 px-4 py-2">
      {!h.copyUnlocked && <p className="text-xs text-amber-300">{h.copyLockedReason}</p>}
      {copyButtons}
    </div>
  </div> : <div className="flex h-full min-h-0">{main}{side}</div>;
}
