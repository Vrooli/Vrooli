import { useState } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Folder, ScanText } from "lucide-react";
import { Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useWords } from "../app/words";
import { readLibrary, useChange, useLibraryData } from "../photos/data";
import { photoLibraryClient as library } from "../api/photoLibrary";
import { InlineError } from "./fields";

interface Analysis {
  pending: number;
  running: number;
  failed: number;
  done: number;
  paused: boolean;
}

export function LibraryWork() {
  const w = useWords();
  const { libraryId, bringIn } = useWorkspace();
  const change = useChange();
  const analysis = useQuery({
    queryKey: ["library", libraryId, "analysis"],
    enabled: !!libraryId,
    queryFn: () => readLibrary<Analysis>(libraryId, "/analysis"),
    refetchInterval: 10_000,
    retry: false,
  });
  const work = analysis.data;
  const controls = (action: string) => void change(() => readLibrary(libraryId, "/analysis", "POST", { action }));
  const repairs = useInfiniteQuery({
    queryKey: ["library", libraryId, "repairs"],
    initialPageParam: "",
    enabled: !!libraryId,
    queryFn: ({ pageParam }) => library.listImportRepairQueue(libraryId, pageParam),
    getNextPageParam: (p) => p.next_cursor || undefined,
    retry: false,
  });
  const [more, set] = useState(false);
  const items = repairs.data?.pages.flatMap((p) => p.items) ?? [];
  const imports = useLibraryData("import-runs", library.listImportRuns);
  const runs =
    imports.data?.runs.filter(
      (r) => r.status === "running" || r.status === "preparing" || r.status === "interrupted",
    ) ?? [];
  if (!libraryId) return null;
  return (
    <section>
      <h2>{w("In the library")}</h2>
      <InlineError
        error={analysis.error || repairs.error || imports.error}
        retry={() => {
          void analysis.refetch();
          void repairs.refetch();
          void imports.refetch();
        }}
      />
      {work && (
        <div className="ht-task">
          <ScanText size={20} />
          <span>
            {w("Looking at your photos")}
            <small>
              {work.done} {w("done")} · {work.pending} {w("waiting")} · {work.failed} {w("to look at")}
            </small>
          </span>
          <div className="ht-actions">
            {work.failed > 0 && (
              <button type="button" className="line" onClick={() => controls("retry")}>
                {w("Retry")}
              </button>
            )}
            <button type="button" className="line" onClick={() => controls(work.paused ? "resume" : "pause")}>
              {w(work.paused ? "Carry on" : "Pause")}
            </button>
          </div>
        </div>
      )}
      {runs.map((r) => (
        <div className="ht-task" key={r.id}>
          <Folder size={19} />
          <span>
            {r.source_folder_label}
            <small>
              {w(r.status)} · {r.imported_count} / {r.total_count}
            </small>
          </span>
          {r.status === "interrupted" && (
            <button className="line" type="button" onClick={bringIn}>
              {w("Choose folder again")}
            </button>
          )}
        </div>
      ))}
      {items.length > 0 && (
        <button type="button" className="line" onClick={() => set(true)}>
          {items.length}
          {repairs.hasNextPage ? "+" : ""} {w("to look at")}
        </button>
      )}
      {more && (
        <Sheet title={w("Check imports")} onClose={() => set(false)}>
          {items.map((it, i) => (
            <div key={i} className="ht-row">
              <span>
                {it.relative_path}
                <small>{it.error || it.outcome_code}</small>
              </span>
            </div>
          ))}
          {repairs.hasNextPage && (
            <button type="button" className="line" onClick={() => void repairs.fetchNextPage()}>
              {w("Show more")}
            </button>
          )}
          <button
            className="solid"
            type="button"
            onClick={() => {
              set(false);
              bringIn();
            }}
          >
            {w("Choose folder again")}
          </button>
        </Sheet>
      )}
    </section>
  );
}
