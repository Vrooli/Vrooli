import { Review } from "./Review";
import { Agreements } from "./Agreements";
import { useGo } from "../app/navigation";
import { useState } from "react";
import { formatNumber } from "../i18n/format";
import { Lock, Plus, Unlock, X } from "lucide-react";
import { photoLibraryClient as library } from "../api/photoLibrary";
import { stepsApi } from "../api/steps";
import { IconButton, Problem } from "../app/controls";
import { useWords } from "../app/words";
import { useWorkspace } from "../app/workspace";
import { isVideo, type Photo, useChange, useLibraryData } from "./data";
import { useDecision } from "./export";

function fileSize(bytes: number) {
  const unit = bytes < 1000 ? "byte" : bytes < 1e6 ? "kilobyte" : "megabyte";
  return formatNumber(bytes / (unit === "byte" ? 1 : unit === "kilobyte" ? 1000 : 1e6), {
    style: "unit",
    unit,
    maximumFractionDigits: 2,
  });
}

export function Details({
  photo,
  reference,
  onPrivate,
}: {
  photo: Photo;
  reference: string;
  onPrivate: () => void;
}) {
  const { libraryId: id, expert } = useWorkspace();
  const w = useWords();
  const nav = useGo();
  const change = useChange();
  const [newTag, tag] = useState("");
  const asset = photo.id;
  const subjects = useLibraryData("subjects/" + asset, (k) => library.listAssetSubjects(k, asset));
  const tags = useLibraryData("tags/" + asset, (k) => library.listTags(k, asset));
  const people = useLibraryData("subjects", library.listSubjects);
  const edits = useLibraryData("edits/" + asset, () => stepsApi.list({ photo_id: asset, kind: "picture" }));
  const sale = useDecision({ ref: reference, sell: true }, !isVideo(photo));
  const origin = sale.data?.origin;
  const used = new Set(subjects.data?.subjects.map((p) => p.id));
  const labels = tags.data?.tags.filter((t) => !t.removed_at && t.review_state !== "rejected") || [];
  const other = people.data?.subjects.filter((p) => !used.has(p.id));
  const details = [subjects, tags, edits, sale, people];
  const failed = details.filter((item) => item.error);
  const add = async (label: string) => {
    if (label.trim() && (await change(() => library.addTag(id, asset, label.trim())))) tag("");
  };
  return (
    <div className="tz-detail">
      {details.some((item) => item.isLoading) && <p role="status">{w("Opening…")}</p>}
      <h3>{w("People and pets")}</h3>
      <div className="chips">
        {subjects.data?.subjects.map((p) => (
          <button key={p.id} className="chip" onClick={() => nav("/person/" + p.id)}>
            {p.label}
          </button>
        ))}
      </div>
      {other && other.length > 0 && (
        <select
          value=""
          aria-label={w("Add a name")}
          onChange={(e) => {
            const person = e.target.value;
            if (person) void change(() => library.assignSubject(id, asset, person));
          }}
        >
          <option value="">{w("Add a name")}</option>
          {other.map((p) => (
            <option key={p.id} value={p.id}>
              {p.label}
            </option>
          ))}
        </select>
      )}
      {subjects.data?.subjects.map((p) => (
        <Agreements key={p.id} asset={asset} person={p} />
      ))}
      <h3>{w("Things")}</h3>
      <div className="chips">
        {labels.map((t) => (
          <button
            className="chip"
            key={t.id}
            aria-label={w("Remove") + " " + t.label}
            onClick={() =>
              void change(
                () => library.removeTag(id, asset, t.id),
                w("Removed"),
                () => library.restoreTag(id, asset, t.id),
              )
            }
          >
            {t.label}
            <X size={14} />
          </button>
        ))}
        {photo.things
          ?.filter((label) => !labels.some((t) => t.label === label))
          .map((label) => (
            <button className="chip" key={label} onClick={() => nav("/?q=" + encodeURIComponent(label))}>
              {label}
            </button>
          ))}
      </div>
      <form
        className="find"
        onSubmit={(e) => {
          e.preventDefault();
          void add(newTag);
        }}
      >
        <input
          value={newTag}
          aria-label={w("Add a tag")}
          placeholder={w("Add a tag")}
          onChange={(e) => tag(e.target.value)}
        />
        <IconButton label={w("Add")} type="submit" disabled={!newTag.trim()}>
          <Plus size={17} />
        </IconButton>
      </form>
      {photo.words && (
        <>
          <h3>{w("Words in the photo")}</h3>
          <p>{photo.words}</p>
        </>
      )}
      <h3>{w("File")}</h3>
      <p>
        <bdi>{photo.relative_path}</bdi>
      </p>
      <p className="soft">
        <bdi dir="ltr">
          {photo.width} × {photo.height} · {photo.format.toUpperCase()} · {fileSize(photo.size_bytes)}
        </bdi>
      </p>
      <Review asset={asset} />
      <h3>{w("Changes")}</h3>
      {edits.data?.length === 0 && <p>{w("Original")}</p>}
      {edits.data?.map((edit) => (
        <button key={edit.id} className="line" onClick={() => nav("/studio/" + asset + "?picture=" + edit.id)}>
          {edit.title} · {edit.steps.length} {w("steps")}
        </button>
      ))}
      <h3>{w("Origin")}</h3>
      {origin ? (
        <>
          <p>{origin.steps?.join(" · ") || w(origin.made === "ai" ? "Made here" : "Original")}</p>
          {expert && origin.models?.length ? <p>{origin.models.join(" · ")}</p> : null}
          <p>
            {w(
              sale.data?.verdict === "allow"
                ? "May be sold"
                : sale.data?.verdict === "ask"
                  ? "Check before selling"
                  : "Cannot be sold",
            )}
          </p>
          {sale.data?.because
            ?.filter((r) => r.level > 0)
            .map((r) => (
              <p key={r.id} className="soft">
                {r.why}
              </p>
            ))}
        </>
      ) : (
        <p>{photo.origin || w("Unknown")}</p>
      )}
      {failed[0] && <Problem error={failed[0].error} retry={() => failed.forEach((item) => void item.refetch())} />}
      <button type="button" className="plain" onClick={onPrivate}>
        {photo.private ? <Unlock size={17} /> : <Lock size={17} />}
        {w(photo.private ? "Return to Photos" : "Move to Private")}
      </button>
    </div>
  );
}
