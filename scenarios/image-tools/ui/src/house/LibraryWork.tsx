import { useState } from "react";
import { useInfiniteQuery, useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { Folder, ScanText } from "lucide-react";
import { Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useWords } from "../app/words";
import { readLibrary } from "../photos/data";
import { makeApiError } from "../api/client";
import { photoLibraryClient as library, type PhotoImportRepairItem } from "../api/photoLibrary";
import { explainError } from "../app/problems";
import { InlineError } from "./fields";

interface Count {
  looker: string;
  version?: string;
  state: string;
  count: number;
  failure?: string;
}

interface Analysis {
  pending: number;
  running: number;
  failed: number;
  done: number;
  paused: boolean;
  breakdown?: Count[];
}

const tasks: Record<string, string> = {
  thumbnail: "Thumbnails",
  safety: "Safety checks",
  date: "Dates",
  similarity: "Similar photos",
  words: "Words in photos",
  faces: "Faces",
  things: "Things",
};

type Action = "retry" | "pause" | "resume";

async function checks(libraryId: string, action?: Action, signal?: AbortSignal) {
  const work = await readLibrary<Analysis | null>(
    libraryId,
    "/analysis",
    action ? "POST" : "GET",
    action ? { action } : undefined,
    signal,
  );
  const count = (n: number) => Number.isSafeInteger(n) && n >= 0;
  if (
    !work ||
    typeof work.paused !== "boolean" ||
    ![work.pending, work.done, work.running, work.failed].every(count) ||
    (work.breakdown != null &&
      (!Array.isArray(work.breakdown) ||
        work.breakdown.some(
          (item: Count | null) =>
            !item || typeof item.looker !== "string" || typeof item.state !== "string" || !count(item.count),
        )))
  )
    throw makeApiError("invalid_response", "Incomplete reply", 200);
  return work;
}

const outcomes: Record<NonNullable<PhotoImportRepairItem["outcome_code"]>, string> = {
  unsupported_media: "Unsupported file type",
  unsupported_format: "Unsupported file type",
  excluded_by_settings: "Excluded by your import settings",
  too_large: "File too large",
  image_dimensions_limit: "The image dimensions exceed the limit.",
  invalid_image: "The picture could not be read.",
  upload_failed: "Upload failed",
  duplicate_linked: "Already in the library",
};

function repairReason(item: PhotoImportRepairItem) {
  if (item.kind === "category") return "Category suggestions are unfinished.";
  if (item.source_folder_removed) return "The source folder was removed.";
  if (item.outcome_code) return outcomes[item.outcome_code];
  return item.error ? explainError(item.error).message : "Could not finish";
}

export function LibraryWork() {
  const w = useWords();
  const { libraryId, bringIn } = useWorkspace();
  const client = useQueryClient();
  const key = ["library", libraryId, "analysis"];
  const analysis = useQuery({
    queryKey: key,
    enabled: !!libraryId,
    queryFn: ({ signal }) => checks(libraryId, undefined, signal),
    refetchInterval: (q) => (q.state.data?.running || (q.state.data?.pending && !q.state.data.paused) ? 5_000 : 30_000),
    retry: false,
  });
  const work = analysis.data;
  const change = useMutation({
    mutationFn: ({ id, action }: { id: string; action: Action }) => checks(id, action),
    onMutate: ({ id }) => client.cancelQueries({ queryKey: ["library", id, "analysis"] }),
    onSuccess: (data, { id }) => {
      client.setQueryData(["library", id, "analysis"], data);
    },
    onError: (_error, { id }) => client.invalidateQueries({ queryKey: ["library", id, "analysis"] }),
  });
  const total = work ? work.pending + work.running + work.done + work.failed : 0;
  const failed = work?.breakdown?.filter((item) => item.state === "failed") ?? [];
  const status = !work
    ? ""
    : work.paused
      ? "Library checks paused"
      : work.running
        ? "Looking at your photos"
        : work.pending
          ? "Waiting for this computer"
          : work.failed
            ? "Some library checks failed"
            : "No checks waiting";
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
  const imports = useQuery({
    queryKey: ["library", libraryId, "import-runs", false],
    enabled: !!libraryId,
    retry: false,
    queryFn: () => library.listImportRuns(libraryId),
    refetchInterval: (q) =>
      q.state.data?.runs.some((r) => r.status === "running" || r.status === "preparing") ? 5_000 : 30_000,
  });
  const runs =
    imports.data?.runs.filter(
      (r) =>
        r.status === "running" ||
        r.status === "preparing" ||
        r.status === "interrupted" ||
        r.status === "failed" ||
        (r.status === "cancelled" && r.retryable_count > 0),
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
      <InlineError error={change.error} />
      {analysis.isLoading && (
        <p role="status" className="soft">
          {w("Checking the library…")}
        </p>
      )}
      {work && (
        <div className="ht-task">
          <ScanText size={20} />
          <span>
            {w(status)}
            {total > 0 && (
              <small>
                {work.done} {w("done")} · {work.pending} {w("waiting")} · {work.failed} {w("to look at")}
              </small>
            )}
            {work.running > 0 && (
              <small>
                {work.running} {w("in progress")}
              </small>
            )}
            {total > 0 && (work.running > 0 || work.pending > 0) && (
              <progress max={total} value={work.done + work.failed} aria-label={w("Library checks")} />
            )}
          </span>
          <div className="ht-actions">
            {work.failed > 0 && (
              <button
                type="button"
                className="line"
                disabled={change.isPending}
                onClick={() => change.mutate({ id: libraryId, action: "retry" })}
              >
                {w("Retry")}
              </button>
            )}
            <button
              type="button"
              className="line"
              disabled={change.isPending}
              onClick={() => change.mutate({ id: libraryId, action: work.paused ? "resume" : "pause" })}
            >
              {w(work.paused ? "Carry on" : "Pause")}
            </button>
          </div>
        </div>
      )}
      {failed.length > 0 && (
        <details className="work-older">
          <summary>{w("What needs attention")}</summary>
          {failed.map((item) => (
            <div className="ht-row" key={[item.looker, item.version, item.failure].join(".")}>
              <span>
                {w(tasks[item.looker] ?? item.looker)}
                <small>{w(item.failure === "unavailable" ? "Unavailable on this computer" : "Could not finish")}</small>
              </span>
              {item.count}
            </div>
          ))}
          {failed.some((item) => item.failure === "unavailable") && (
            <Link className="line" to="/toolkit?tab=models">
              {w("See the models")}
            </Link>
          )}
        </details>
      )}
      {runs.map((r) => (
        <div className="ht-task" key={r.id}>
          <Folder size={19} />
          <span>
            {r.source_folder_label}
            <small>
              {w(r.status)} ·{" "}
              <bdi dir="ltr">
                {r.imported_count} / {r.total_count}
              </bdi>{" "}
              {w("imported")}
            </small>
          </span>
          {(r.status === "interrupted" || r.status === "failed" || r.status === "cancelled") &&
            (r.pending_count > 0 || r.retryable_count > 0) &&
            !items.some((it) => it.run_id === r.id && it.source_folder_removed) && (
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
          <InlineError error={repairs.error} retry={() => void repairs.fetchNextPage()} />
          {items.map((it, i) => (
            <div key={i} className="ht-row">
              <span>
                <bdi dir="auto">{it.relative_path}</bdi>
                <small>{w(repairReason(it))}</small>
              </span>
              {it.kind === "category" && it.asset_id && (
                <Link className="line" to={"/photo/" + encodeURIComponent(it.asset_id)} state={{ from: "/activity" }}>
                  {w("Open photo")}
                </Link>
              )}
            </div>
          ))}
          {repairs.hasNextPage && (
            <button
              type="button"
              className="line"
              disabled={repairs.isFetchingNextPage}
              onClick={() => void repairs.fetchNextPage()}
            >
              {w("Show more")}
            </button>
          )}
          {items.some((it) => it.kind === "import" && it.can_retry && !it.source_folder_removed) && (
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
          )}
        </Sheet>
      )}
    </section>
  );
}
