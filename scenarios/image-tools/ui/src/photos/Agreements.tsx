import { useState } from "react";
import { formatTimestamp } from "../i18n/format";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { PhotoSubject } from "../api/photoLibrary";
import { Problem } from "../app/controls";
import { useWords } from "../app/words";
import { useWorkspace } from "../app/workspace";
import { jsonRequest } from "./data";
import "./agreements.css";

type Scope = "likeness" | "sexual";
type Note = { subject_id: string; scope: Scope; recorded_at: string };
const path = "/safety/agreements";

export function Agreements({ asset, person }: { asset: string; person: PhotoSubject }) {
  const { guest } = useWorkspace();
  const w = useWords();
  const [open, setOpen] = useState(false);
  if (guest || person.kind !== "person") return null;
  return (
    <details className="tz-agreement" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        {w("Permission for")} {person.label}
      </summary>
      {open && <Notes key={asset + person.id} asset={asset} person={person} />}
    </details>
  );
}

function Notes({ asset, person }: { asset: string; person: PhotoSubject }) {
  const w = useWords();
  const cache = useQueryClient();
  const [adult, setAdult] = useState(false);
  const [self, setSelf] = useState(false);
  const queryKey = ["agreements", asset];
  const notes = useQuery({
    queryKey,
    retry: false,
    gcTime: 0,
    queryFn: ({ signal }) =>
      jsonRequest<{ agreements: Note[] }>(
        path + "?asset_id=" + encodeURIComponent(asset),
        "GET",
        undefined,
        signal,
      ),
  });
  const change = useMutation({
    mutationFn: ({ scope, revoke }: { scope: Scope; revoke: boolean }) =>
      jsonRequest<undefined>(path, revoke ? "DELETE" : "POST", {
        asset_id: asset,
        subject_id: person.id,
        scope,
        self: !revoke && self,
        adult: !revoke && scope === "sexual" && adult,
      }),
    onSuccess: async () => {
      setAdult(false);
      await Promise.all([cache.invalidateQueries({ queryKey }), cache.invalidateQueries({ queryKey: ["send"] })]);
    },
  });
  if (notes.error) return <Problem error={notes.error} retry={() => void notes.refetch()} />;
  if (!notes.data) return <p role="status">{w("Checking permissions…")}</p>;
  const find = (scope: Scope) => notes.data.agreements.find((n) => n.subject_id === person.id && n.scope === scope);
  const permission = (scope: Scope) => {
    const note = find(scope);
    const title = scope === "sexual" ? w("Intimate images") : w("Use of likeness");
    return (
      <div>
        {note && (
          <p className="soft">
            {title} · {formatTimestamp(note.recorded_at, { dateStyle: "medium" })}
          </p>
        )}
        <button
          type="button"
          className="line"
          disabled={change.isPending || (!note && scope === "sexual" && !adult)}
          onClick={() => change.mutate({ scope, revoke: !!note })}
        >
          {note
            ? w("Withdraw permission") + " · " + title
            : scope === "sexual"
              ? w("Record separate permission")
              : w("Record permission to use this likeness")}
        </button>
      </div>
    );
  };
  return (
    <>
      <p>{w("Record only what this person agreed to for this photo and its edits.")}</p>
      <label>
        <input type="checkbox" checked={self} onChange={(e) => setSelf(e.target.checked)} />
        {w("This is me")}
      </label>
      {permission("likeness")}
      <details>
        <summary>{w("Separate permission for intimate images")}</summary>
        {!find("sexual") && (
          <label>
            <input type="checkbox" checked={adult} onChange={(e) => setAdult(e.target.checked)} />
            {self
              ? w("I am an adult and agree to this use.")
              : w("This person is an adult and explicitly agreed to this use.")}
          </label>
        )}
        {permission("sexual")}
      </details>
      {change.error && <Problem error={change.error} />}
    </>
  );
}
