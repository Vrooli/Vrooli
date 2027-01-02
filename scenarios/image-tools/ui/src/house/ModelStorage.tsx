import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type Model, type ModelStorageReport, type ModelStorageCandidate, modelsClient } from "../api/models";
import { useWords } from "../app/words";
import { useWorkspace } from "../app/workspace";
import { Sheet } from "../app/controls";
import { formatTimestamp } from "../i18n/format";
import { bytes, refreshModels } from "./data";
import { InlineError } from "./fields";

export function LastUse({ row }: { row: ModelStorageCandidate }) {
  const w = useWords();
  const time = Date.parse(row.lastSuccessfulUse || row.installedAt);
  const wait = row.reacquireSeconds;
  return (
    <>
      {Number.isFinite(time) && w(row.lastSuccessfulUse ? "Last used" : "Installed") + " " + formatTimestamp(time)}
      {!!wait && !row.protected.includes("not_auto_reacquirable") && (
        <>
          {Number.isFinite(time) && " · "}
          {w("Get it again")}{" "}
          <bdi dir="ltr">
            ≈ {wait > 90 ? Math.ceil(wait / 60) : Math.ceil(wait)} {w(wait > 90 ? "min" : "s")}
          </bdi>
        </>
      )}
    </>
  );
}

export function FreeSpace({
  storage,
  models,
  close,
}: {
  storage: ModelStorageReport;
  models: Model[];
  close: () => void;
}) {
  const w = useWords();
  const { notify } = useWorkspace();
  const client = useQueryClient();
  const eligible = storage.candidates.filter((c) => !c.protected.length && c.bytes > 0n);
  const [chosen, set] = useState<string[]>([]);
  const [confirmed, review] = useState(false);
  const items = eligible.filter((c) => chosen.includes(c.modelId));
  const amount = items.reduce((sum, c) => sum + Number(c.bytes), 0);
  const name = (id: string) => models.find((m) => m.id === id)?.name || id;
  const remove = useMutation({
    mutationFn: async (ids: string[]) => {
      // An empty server-side list means *all* eligible candidates.
      if (!ids.length) throw new Error("Choose a model first.");
      const result = await modelsClient.offloadModels({ modelIds: ids, apply: true });
      return ids.filter((id) => !result.receipts.some((r) => r.modelId === id && r.outcome === "removed"));
    },
    onSettled: () => refreshModels(client),
    onSuccess: (remaining) => {
      if (remaining.length) {
        set(remaining);
        review(false);
      } else {
        notify(w("Downloads removed"));
        close();
      }
    },
  });
  return (
    <Sheet title={w("Free up space")} onClose={close}>
      <div className="ht-preparation">
        <p>{w("Only downloads that can be fetched again appear here. Your photos and results stay here.")}</p>
        <div className="ht-suggestions">
          {(confirmed ? items : eligible).map((row) => (
            <label key={row.modelId} className="ht-row">
              {!confirmed && (
                <input
                  type="checkbox"
                  checked={chosen.includes(row.modelId)}
                  onChange={(e) =>
                    set(e.target.checked ? [...chosen, row.modelId] : chosen.filter((id) => id !== row.modelId))
                  }
                />
              )}
              <span>
                {name(row.modelId)}
                <small>
                  <LastUse row={row} />
                </small>
              </span>
              <bdi dir="ltr">{bytes(Number(row.bytes))}</bdi>
            </label>
          ))}
        </div>
        {!eligible.length && <p role="status">{w("No downloads are eligible for cleanup right now.")}</p>}
        {!!remove.data?.length && (
          <p role="alert">
            {w("Some files stayed on this computer. Check whether a job is using them.")}{" "}
            {remove.data.map(name).join(", ")}
          </p>
        )}
        <InlineError error={remove.error} />
        <div className="ht-actions">
          {confirmed && (
            <button type="button" className="line" disabled={remove.isPending} onClick={() => review(false)}>
              {w("Back")}
            </button>
          )}
          <button
            type="button"
            className="solid"
            disabled={!items.length || remove.isPending}
            onClick={() => (confirmed ? remove.mutate(items.map((c) => c.modelId)) : review(true))}
          >
            {w(remove.isPending ? "Removing…" : confirmed ? "Remove downloads" : "Review")} ·{" "}
            <bdi dir="ltr">{bytes(amount)}</bdi>
          </button>
        </div>
      </div>
    </Sheet>
  );
}
