import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { DiffLine } from "../../components/DiffLine";
import { errorMessage, readAreaEvidence, readAreaPatch, type DeskRef, type EvidencePins } from "./api";
import { buttonClass, Card, ReadError } from "./parts";

export function AreaNetDiff({ deskRef, areaKey, pins }: { deskRef: DeskRef; areaKey: string; pins: EvidencePins }) {
  const [pages, setPages] = useState([""]);
  const [path, setPath] = useState("");
  const token = pages[pages.length - 1];
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    heading.current?.focus();
  }, [token]);
  const key = ["release-net-diff", deskRef.repositoryId, deskRef.deskId, areaKey, pins];
  const files = useQuery({
    queryKey: [...key, "files", token],
    queryFn: () => readAreaEvidence(deskRef, areaKey, "files", token, 25, pins),
    staleTime: Infinity,
  });
  const patch = useQuery({
    queryKey: [...key, "patch", path],
    queryFn: () => readAreaPatch(deskRef, areaKey, path, pins),
    enabled: Boolean(path),
    staleTime: Infinity,
  });
  const next = files.data?.nextPageToken;
  return (
    <Card>
      <h3 ref={heading} tabIndex={-1} className="mb-2 scroll-my-4 rounded text-sm font-semibold text-slate-200 focus-visible:outline-cyan-500">Net diff</h3>
      <p className="mb-2 font-mono text-xs text-app-muted-foreground">Merge base {pins.expectedMergeBase.slice(0, 8)} → {pins.expectedHead.slice(0, 8)}</p>
      {files.isLoading && <p role="status">Loading changed files…</p>}
      {files.error && <ReadError message={errorMessage(files.error)} label="Retry changed files" retry={() => void files.refetch()} />}
      {files.data && files.data.files.length === 0 && <p className="py-2 text-sm text-app-muted-foreground">No changed files in this area.</p>}
      {files.data && files.data.files.length > 0 && (
        <ul aria-label="Changed files" className="divide-y divide-slate-800">
          {files.data.files.map((f) => (
            <li key={f.path}>
              <button type="button" onClick={() => setPath(path === f.path ? "" : f.path)} aria-expanded={path === f.path} className="flex w-full items-baseline gap-2 py-2 text-left text-xs hover:bg-app-surface-muted/50">
                <span className="font-mono text-cyan-300">{f.status}</span>
                <span className="min-w-0 flex-1 break-all font-mono text-slate-200">{f.oldPath && f.oldPath !== f.path ? f.oldPath + " → " : ""}{f.path}</span>
                <span className="shrink-0 text-app-muted-foreground">{f.binary ? "Binary" : `+${f.linesAdded} −${f.linesRemoved}`}</span>
              </button>
              {path === f.path && <div tabIndex={0} role="region" aria-label={`Patch for ${f.path}`} className="max-h-96 overflow-auto rounded border border-slate-800 bg-app-background">
                {patch.isLoading && <p className="p-2 text-xs" role="status">Loading patch…</p>}
                {patch.error && <ReadError message={errorMessage(patch.error)} label="Retry patch" retry={() => void patch.refetch()} />}
                {patch.data === "" && <p className="p-2 text-xs">No patch text for this file.</p>}
                {patch.data && patch.data.replace(/\n$/, "").split("\n").map((line, i) => <DiffLine key={i} line={line} />)}
              </div>}
            </li>
          ))}
        </ul>
      )}
      {(files.data || pages.length > 1) && <div className="mt-2 flex items-center justify-between gap-2 text-xs text-app-muted-foreground">
        <span>{files.data && `${files.data.total} changed ${files.data.total === 1 ? "file" : "files"} · `}Page {pages.length}</span>
        <div className="flex gap-2">
          {pages.length > 1 && <button className={buttonClass.ghost} type="button" onClick={() => { setPath(""); setPages(pages.slice(0, -1)); }}>Previous</button>}
          {next && <button className={buttonClass.ghost} type="button" onClick={() => { setPath(""); setPages([...pages, next]); }}>Next</button>}
        </div>
      </div>}
    </Card>
  );
}
