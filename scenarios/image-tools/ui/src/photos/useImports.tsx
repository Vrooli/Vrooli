import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { IconButton, Problem, Sheet } from "../app/controls";
import { useWords } from "../app/words";
import { readLibrary } from "./data";
import { importFiles, type Entry, type Progress, type SourceRun } from "./imports";

const key = "tarazed.import";

export function useImports(ensure: () => Promise<string>, notify: (s: string) => void, libraryId: string) {
  const [batch, track] = useState<Progress>();
  const [run, setRun] = useState(() => sessionStorage.getItem(key));
  const [show, details] = useState(false);
  const client = useQueryClient();
  const cancel = useRef<AbortController>();
  const w = useWords();
  const refresh = () => client.invalidateQueries({ queryKey: ["library"] });
  const status = useQuery({
    queryKey: ["source", libraryId, run],
    queryFn: () => readLibrary<SourceRun>(libraryId, "/sources/" + encodeURIComponent(run || "")),
    enabled: !!run && !!libraryId,
    refetchInterval: 1500,
    retry: false,
  });
  const server = status.data;
  useEffect(() => {
    if (!server) return;
    void client.invalidateQueries({ queryKey: ["library"] });
    if (["done", "complete", "completed", "failed", "cancelled"].includes(server.status)) {
      sessionStorage.removeItem(key);
      setRun(null);
      notify(
        server.error ||
          [server.imported, w("added"), server.skipped, w("already here"), server.failed, w("missed")].join(" "),
      );
    }
  }, [server, client, notify, w]);
  useEffect(() => () => cancel.current?.abort(), []);
  const submit = async (files: File[], entry: Entry) => {
    if (cancel.current || run) return;
    const abort = new AbortController();
    cancel.current = abort;
    track({ done: 0, total: files.length, missed: [], skipped: 0 });
    let lastRefresh = 0;
    try {
      const result = await importFiles(
        await ensure(),
        files,
        entry,
        (p) => {
          track(p);
          if (Date.now() - lastRefresh > 1200) {
            lastRefresh = Date.now();
            void refresh();
          }
        },
        abort.signal,
      );
      if (abort.signal.aborted) {
        notify(w("Stopped. Photos already added are safe."));
        track(undefined);
      } else if (result.missed.length) track({ ...result });
      else {
        track(undefined);
        notify([result.done - result.skipped, w("added"), result.skipped, w("already here")].join(" "));
      }
    } catch (error) {
      track(undefined);
      notify(abort.signal.aborted ? w("Stopped. Photos already added are safe.") : String(error));
    } finally {
      cancel.current = undefined;
      void refresh();
    }
  };
  async function start(entry: Entry, source: string, keep: boolean) {
    const response = await readLibrary<SourceRun>(await ensure(), "/sources", "POST", {
      id: source,
      kind: entry,
      keep_copy: keep,
    });
    sessionStorage.setItem(key, response.id);
    setRun(response.id);
  }
  const busy = !!run || (!!batch && batch.done < batch.total);
  const progress = !!libraryId && (batch || run) && (
    <div className="tz-progress" role="status">
      {batch && (
        <>
          <progress max={batch.total} value={batch.done} />
          <span>
            {batch.done} / {batch.total}
          </span>
          {!!batch.missed.length && (
            <button className="line" onClick={() => details(true)}>
              {batch.missed.length} {w("to look at")}
            </button>
          )}
          <IconButton
            label={w(busy ? "Stop importing" : "Dismiss")}
            onClick={() => (busy ? cancel.current?.abort() : track(undefined))}
          >
            <X size={17} />
          </IconButton>
          {show && (
            <Sheet title={w("Could not bring these in")} onClose={() => details(false)}>
              {batch.missed.map((m, i) => (
                <p key={i}>{m}</p>
              ))}
            </Sheet>
          )}
        </>
      )}
      {server && (
        <span>
          {server.imported} {w("added")} · {server.failed} {w("missed")}
        </span>
      )}
      {status.error && (
        <>
          <Problem error={status.error} retry={() => void status.refetch()} />
          <button
            onClick={() => {
              sessionStorage.removeItem(key);
              setRun(null);
            }}
          >
            {w("Dismiss")}
          </button>
        </>
      )}
    </div>
  );
  return { submit, start, ensure, progress, busy };
}
