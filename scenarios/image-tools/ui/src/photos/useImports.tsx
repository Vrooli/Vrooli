import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { IconButton, Problem } from "../app/controls";
import { ReviewImport } from "./ReviewImport";
import { useWords } from "../app/words";
import { readLibrary } from "./data";
import {
  prepareUpload,
  uploadFiles,
  type Entry,
  type Outcome,
  type Progress,
  type SourceRun,
  type Upload,
} from "./imports";
import "./transfers.css";

type Selection = { input: File[]; entry: Entry } | Upload;
type Batch =
  | { phase: "preparing" }
  | { phase: "sending"; counts: Progress }
  | { phase: "review"; result: Outcome }
  | { phase: "error"; error: unknown; selection: Selection };

const key = (id: string) => "tarazed.import." + id;

function summary(run: SourceRun, w: (text: string) => string) {
  const excluded = run.excluded ?? 0;
  return [
    run.imported,
    w("added"),
    run.skipped - excluded,
    w("already here"),
    run.failed,
    w("missed"),
    ...(excluded ? [excluded, w("excluded by folder rules")] : []),
  ].join(" ");
}

export function useImports(ensure: () => Promise<string>, notify: (s: string) => void, libraryId: string) {
  const [batch, track] = useState<Batch>();
  const [run, setRun] = useState<string | null>(null);
  const [show, details] = useState(false);
  const client = useQueryClient();
  const cancel = useRef<AbortController>();
  const w = useWords();
  useEffect(() => {
    setRun(libraryId ? sessionStorage.getItem(key(libraryId)) : null);
  }, [libraryId]);
  const status = useQuery({
    queryKey: ["source", libraryId, run],
    queryFn: async ({ signal }) => {
      const result = await readLibrary<SourceRun>(
        libraryId,
        "/sources/" + encodeURIComponent(run || ""),
        "GET",
        undefined,
        signal,
      );
      if (
        result.id !== run ||
        !["queued", "running", "done", "complete", "completed", "failed", "cancelled"].includes(result.status) ||
        ![result.imported, result.failed, result.skipped, result.pending ?? 0, result.excluded ?? 0].every(
          (n) => Number.isSafeInteger(n) && n >= 0,
        ) ||
        (result.excluded ?? 0) > result.skipped
      )
        throw new Error(w("The library could not confirm the import status."));
      return result;
    },
    enabled: !!run && !!libraryId,
    refetchInterval: ({ state }) => (state.error ? false : 1500),
    retry: false,
  });
  const server = status.data;
  useEffect(() => {
    if (!server) return;
    void client.invalidateQueries({ queryKey: ["library", libraryId] });
    if (server.status === "queued" || server.status === "running") return;
    sessionStorage.removeItem(key(libraryId));
    setRun(null);
    if (server.status === "failed") {
      notify(w("Couldn’t finish reading this folder. Reconnect the drive and choose the folder again."));
    } else if (server.status === "cancelled") {
      notify(w("Stopped. Photos already added are safe."));
    } else {
      notify(summary(server, w));
    }
  }, [server, libraryId, client, notify, w]);
  useEffect(() => () => cancel.current?.abort(), []);
  const sending = batch?.phase === "sending" || batch?.phase === "preparing";
  useEffect(() => {
    if (!sending) return;
    const leave = (event: BeforeUnloadEvent) => {
      event.preventDefault();
    };
    window.addEventListener("beforeunload", leave);
    return () => window.removeEventListener("beforeunload", leave);
  }, [sending]);
  const submitSelection = async (selection: Selection) => {
    if (cancel.current || run) return;
    const abort = new AbortController();
    cancel.current = abort;
    details(false);
    track({ phase: "preparing" });
    let lastRefresh = 0;
    try {
      const id = await ensure();
      const upload =
        "files" in selection ? selection : await prepareUpload(id, selection.input, selection.entry, abort.signal);
      const result = await uploadFiles(
        id,
        upload,
        (counts) => {
          track({ phase: "sending", counts });
          if (counts.done > 0 && Date.now() - lastRefresh > 1200) {
            lastRefresh = Date.now();
            void client.invalidateQueries({ queryKey: ["library", id, "photos"] }, { cancelRefetch: false });
          }
        },
        abort.signal,
      );
      if (result.remaining.files.length) {
        track({ phase: "review", result });
        if (abort.signal.aborted) notify(w("Stopped. Photos already added are safe."));
      } else {
        track(undefined);
        notify([result.done - result.skipped, w("added"), result.skipped, w("already here")].join(" "));
      }
      void client.invalidateQueries({ queryKey: ["library", id] });
    } catch (error) {
      if (abort.signal.aborted) {
        track(undefined);
        notify(w("Stopped. Photos already added are safe."));
      } else track({ phase: "error", error, selection });
    } finally {
      cancel.current = undefined;
    }
  };
  const submit = (input: File[], entry: Entry) => submitSelection({ input, entry });
  async function start(entry: Entry, source: string, keep: boolean) {
    const id = await ensure();
    const response = await readLibrary<SourceRun | null>(id, "/sources", "POST", {
      id: source,
      kind: entry,
      keep_copy: keep,
    });
    if (!response?.id) throw new Error(w("The library could not confirm the import status."));
    track(undefined);
    sessionStorage.setItem(key(id), response.id);
    setRun(response.id);
  }
  const busy = !!run || sending;
  const counts = batch?.phase === "sending" ? batch.counts : undefined;
  const examined = server && server.imported + server.skipped + server.failed;
  const total = (examined || 0) + (server?.pending || 0);
  const dismiss = () => {
    if (run) {
      sessionStorage.removeItem(key(libraryId));
      setRun(null);
    }
    details(false);
    track(undefined);
  };
  const progress = !!libraryId && (batch || run) && (
    <>
      <div className="tz-progress">
        {sending && (
          <>
            <span role="status">
              {w(counts ? "Importing" : "Preparing files…")}{" "}
              {counts && (
                <bdi>
                  {counts.done} / {counts.total}
                </bdi>
              )}
            </span>
            <progress aria-label={w("Importing")} max={counts?.total} value={counts?.done} />
          </>
        )}
        {batch?.phase === "error" && (
          <Problem error={batch.error} retry={() => void submitSelection(batch.selection)} />
        )}
        {batch?.phase === "review" && (
          <>
            <span role="status">
              {batch.result.done - batch.result.failed - batch.result.skipped} {w("added")}
            </span>
            <button className="line" onClick={() => details(true)}>
              {batch.result.remaining.files.length} {w("to look at")}
            </button>
          </>
        )}
        {run && !status.error && (
          <>
            <span role="status">
              {!server || server.status === "queued" ? (
                w("Looking for photos…")
              ) : (
                <>
                  {server.imported} {w("added")} · {server.pending || 0} {w("waiting")} · {server.failed}{" "}
                  {w("missed")}
                </>
              )}
            </span>
            <progress
              aria-label={w("Importing")}
              max={total || 1}
              value={server?.status === "running" ? examined : undefined}
            />
          </>
        )}
        {status.error && <Problem error={status.error} retry={() => void status.refetch()} />}
        {(!run || status.error) && (
          <IconButton
            label={w(sending ? "Stop importing" : "Dismiss")}
            onClick={() => (sending ? cancel.current?.abort() : dismiss())}
          >
            <X size={17} />
          </IconButton>
        )}
      </div>
      {show && batch?.phase === "review" && (
        <ReviewImport
          result={batch.result}
          close={() => details(false)}
          retry={() => void submitSelection(batch.result.remaining)}
        />
      )}
    </>
  );
  return { submit, start, ensure, progress, busy };
}
