import { useMemo, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { AlertTriangle, CheckCircle2, FileArchive, LoaderCircle, Search } from "lucide-react";
import type { Artifact, SourceClosure, SourceTarget, VerificationResponse } from "@vrooli/proto-types/scenario-to-repository/v1/source/source_pb";

import { analyzeSourceTarget, assembleSourceExport, listSourceTargets, verifySourceExport } from "../../api/source";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/1";

type TargetKind = "scenario" | "resource";
const layoutProfile = "vrooli_workspace_slice_v1";

export function SourceExportFlow() {
  const [kind, setKind] = useState<TargetKind>("scenario");
  const [query, setQuery] = useState("");
  const [selectedKey, setSelectedKey] = useState("");
  const [closure, setClosure] = useState<SourceClosure | null>(null);
  const [artifact, setArtifact] = useState<Artifact | null>(null);
  const [verification, setVerification] = useState<VerificationResponse | null>(null);
  const targetsQuery = useQuery({
    queryKey: ["source-targets", kind, query],
    queryFn: () => listSourceTargets(kind, query),
  });
  const targets = targetsQuery.data?.targets ?? [];
  const selected = useMemo(() => targets.find(target => targetKey(target) === selectedKey), [selectedKey, targets]);

  const resetReview = () => {
    setClosure(null);
    setArtifact(null);
    setVerification(null);
  };
  const analyze = useMutation({
    mutationFn: () => selected ? analyzeSourceTarget(kind, selected.id) : Promise.reject(new Error("Select a source target.")),
    onSuccess: result => {
      setClosure(result.closure ?? null);
      setArtifact(null);
      setVerification(null);
    },
  });
  const assemble = useMutation({
    mutationFn: () => {
      if (!selected || !closure?.sourceDigest) throw new Error("Analyze a source target before assembling an export.");
      return assembleSourceExport(kind, selected.id, closure.sourceDigest, layoutProfile);
    },
    onSuccess: result => {
      setArtifact(result.artifact ?? null);
      setVerification(null);
    },
  });
  const verify = useMutation({
    mutationFn: () => {
      if (!artifact?.artifactId || !artifact.archiveDigest) throw new Error("Assemble the export before verifying it.");
      return verifySourceExport(artifact.artifactId, artifact.archiveDigest);
    },
    onSuccess: setVerification,
  });

  const unresolved = closure?.unresolved ?? [];
  const verified = verification?.status === "passed";
  const currentError = analyze.error ?? assemble.error ?? verify.error;

  return <section aria-labelledby="source-export-heading" className="flex flex-col gap-space-md rounded-panel border border-app-border bg-app-surface p-space-md">
    <div className="flex flex-wrap items-start justify-between gap-space-sm">
      <div>
        <h2 id="source-export-heading" className="text-lg font-semibold text-app-foreground">Create a verified source export</h2>
        <p className="mt-1 max-w-3xl text-sm text-app-muted-foreground">Choose one scenario or resource. Source-ramp asks Scenario Dependency Analyzer for its dependency closure, then packages the admitted source as a deterministic tar.gz.</p>
        <p className="mt-2 max-w-3xl text-xs text-app-muted-foreground">Layout profile: <code>vrooli_workspace_slice_v1</code>. The archive preserves canonical Vrooli workspace paths, including shared dependency paths. GCT places the verified file set at the destination repository root; source files are not rewritten.</p>
      </div>
      {verified && <span className="inline-flex items-center gap-1 rounded-full bg-app-success/15 px-space-sm py-1 text-sm text-app-success"><CheckCircle2 className="h-4 w-4" aria-hidden="true" />Verified</span>}
    </div>

    <div className="grid gap-space-sm md:grid-cols-[minmax(11rem,0.7fr)_minmax(14rem,1.3fr)_minmax(16rem,2fr)_minmax(13rem,1fr)]">
      <label className="flex flex-col gap-1 text-sm font-medium">
        Target type
        <RclSelect options={[{ value: "scenario", label: "Scenario" }, { value: "resource", label: "Resource" }]} value={kind} onValueChange={selectedValue => { setKind(selectedValue as TargetKind); setSelectedKey(""); resetReview(); }} className="min-h-10 rounded-md border border-app-border bg-app-surface px-3 text-app-foreground"></RclSelect>
      </label>
      <label className="flex flex-col gap-1 text-sm font-medium">
        Find a target
        <span className="flex min-h-10 items-center gap-2 rounded-md border border-app-border bg-app-surface px-3">
          <Search className="h-4 w-4 text-app-muted-foreground" aria-hidden="true" />
          <RclInput value={query} onChange={event => { setQuery(event.target.value); setSelectedKey(""); resetReview(); }} placeholder={`Search ${kind}s`} className="min-w-0 flex-1 bg-transparent text-app-foreground outline-none" />
        </span>
      </label>
      <label className="flex flex-col gap-1 text-sm font-medium">
        Source target
        <RclSelect options={[{ value: "", label: "Select a" + String(kind) }, ...targets.map((target) => ({ value: String(targetKey(target)), label: String(target.label || target.id) }))]} value={selectedKey} onValueChange={selectedValue => { setSelectedKey(selectedValue); resetReview(); }} disabled={targetsQuery.isLoading || targets.length === 0} className="min-h-10 rounded-md border border-app-border bg-app-surface px-3 text-app-foreground disabled:opacity-60"></RclSelect>
      </label>
      <div className="flex flex-col gap-1 text-sm">
        <span className="font-medium">Export layout</span>
        <span className="min-h-10 rounded-md border border-app-border bg-app-surface px-3 py-2 text-app-foreground" aria-describedby="layout-profile-help">Vrooli workspace slice</span>
        <span id="layout-profile-help" className="text-xs text-app-muted-foreground">Preserves repository paths and dependency imports. Standalone language layouts require their own verified build profiles.</span>
      </div>
    </div>

    {targetsQuery.isLoading && <p role="status" className="text-sm text-app-muted-foreground">Loading canonical source targets…</p>}
    {targetsQuery.isError && <p role="alert" className="rounded-md border border-app-danger/40 bg-app-danger/10 p-3 text-sm">Could not load source targets. Check that the source-ramp API is running, then retry.</p>}
    {!targetsQuery.isLoading && !targetsQuery.isError && targets.length === 0 && <p className="text-sm text-app-muted-foreground">No matching {kind} targets were found in the active repository.</p>}
    {currentError && <p role="alert" className="rounded-md border border-app-danger/40 bg-app-danger/10 p-3 text-sm">{currentError instanceof Error ? currentError.message : "The source export step failed."}</p>}

    <div className="flex flex-wrap items-center gap-space-sm border-t border-app-border pt-space-md">
      <RclButton type="button" onClick={() => analyze.mutate()} disabled={!selected || analyze.isPending || assemble.isPending || verify.isPending} className="inline-flex min-h-10 items-center gap-2 rounded-md bg-app-primary px-4 text-sm font-semibold text-app-primary-foreground disabled:cursor-not-allowed disabled:opacity-50">
        {analyze.isPending ? <LoaderCircle className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}Analyze dependency closure
      </RclButton>
      {closure && <RclButton type="button" onClick={() => assemble.mutate()} disabled={!selected || unresolved.length > 0 || assemble.isPending || verify.isPending} className="inline-flex min-h-10 items-center gap-2 rounded-md border border-app-border px-4 text-sm font-semibold disabled:cursor-not-allowed disabled:opacity-50">
        {assemble.isPending ? <LoaderCircle className="h-4 w-4 animate-spin" aria-hidden="true" /> : <FileArchive className="h-4 w-4" aria-hidden="true" />}Assemble deterministic export
      </RclButton>}
      {artifact && <RclButton type="button" onClick={() => verify.mutate()} disabled={verify.isPending} className="inline-flex min-h-10 items-center gap-2 rounded-md border border-app-border px-4 text-sm font-semibold disabled:cursor-not-allowed disabled:opacity-50">
        {verify.isPending ? <LoaderCircle className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}Verify archive and manifest
      </RclButton>}
    </div>

    {closure && <section aria-label="Dependency closure review" className="grid gap-space-sm rounded-panel bg-app-surface-muted p-space-md">
      <div className="flex flex-wrap items-center justify-between gap-space-sm">
        <h3 className="font-semibold">Closure review · {closure.files.length} files · {closure.nodes.length} dependency nodes</h3>
        <span className="font-mono text-xs text-app-muted-foreground">{closure.sourceDigest || "source digest unavailable"}</span>
      </div>
      {unresolved.length > 0 && <div className="flex gap-2 rounded-md border border-app-warning/40 bg-app-warning/10 p-3 text-sm" role="alert"><AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" /><div><strong>Export is blocked until these obligations are resolved.</strong><ul className="mt-1 list-disc pl-5">{unresolved.map(item => <li key={item}>{item}</li>)}</ul></div></div>}
      {closure.files.length > 0 && <details>
        <summary className="cursor-pointer text-sm font-medium">Review included files</summary>
        <ul className="mt-2 max-h-64 overflow-auto rounded-md border border-app-border bg-app-surface p-3 font-mono text-xs">{closure.files.slice(0, 300).map(file => <li key={`${file.sourcePath}:${file.exportPath}`} className="break-all py-0.5">{file.sourcePath} <span className="text-app-muted-foreground">→ {file.exportPath}</span></li>)}</ul>
        {closure.files.length > 300 && <p className="mt-1 text-xs text-app-muted-foreground">Showing 300 of {closure.files.length} files.</p>}
      </details>}
    </section>}

    {artifact && <section aria-label="Export verification" className="rounded-panel border border-app-border p-space-md">
      <h3 className="font-semibold">Export artifact</h3>
      <dl className="mt-2 grid gap-2 text-xs sm:grid-cols-2">
        <Evidence label="Artifact" value={artifact.artifactId} />
        <Evidence label="Format" value="deterministic tar.gz" />
        <Evidence label="Layout profile" value={artifact.layoutProfile || "vrooli_workspace_slice_v1"} />
        <Evidence label="Source digest" value={artifact.sourceDigest} />
        <Evidence label="Closure digest" value={artifact.closureDigest} />
        <Evidence label="Manifest digest" value={artifact.manifestDigest} />
        <Evidence label="Archive digest" value={artifact.archiveDigest} />
      </dl>
      {verification && <p role="status" className={`mt-3 text-sm ${verified ? "text-app-success" : "text-app-warning"}`}>
        {verified ? "Archive and manifest verified. Open Git Control Tower → Source distributions to select this export, choose a destination repository and folder, review the file plan, then confirm the copy." : `Verification status: ${verification.status}. ${verification.failures.join(" ")}`}
      </p>}
    </section>}
  </section>;
}

function targetKey(target: SourceTarget) {
  return `${target.kind}:${target.id}`;
}

function Evidence({ label, value }: { label: string; value: string }) {
  return <div className="min-w-0 rounded-md bg-app-surface-muted p-2"><dt className="text-app-muted-foreground">{label}</dt><dd className="mt-1 break-all font-mono">{value || "not recorded"}</dd></div>;
}
