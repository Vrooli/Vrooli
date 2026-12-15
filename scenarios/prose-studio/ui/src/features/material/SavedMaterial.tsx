import type { Run } from "../../api/studio";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";

export function SavedMaterial({
  source,
  material,
  disabled,
  change,
}: {
  source: string;
  material: Run["material"];
  disabled: boolean;
  change: () => void;
}) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const job = material?.opening;
  return (
    <div className="context-entry">
      <details>
        <summary>
          {t(w.materialSnapshot)} · {job && [job.title, job.company].join(" · ")} (
          {material?.facts?.length ?? 0})
        </summary>
        <div className="grid gap-2 py-2 text-sm break-words">
          <p>{t(w.pairScope)}</p>
          <small>
            {t(w.revisionSource)} {source}
          </small>
          {job?.description && (
            <p className="max-h-44 overflow-auto whitespace-pre-wrap">
              {job.description}
            </p>
          )}
          {material?.facts?.map((f) => (
            <p key={f.id}>
              <strong>{f.label}</strong> · {f.content}
            </p>
          ))}
          <button
            type="button"
            className="text-action"
            onClick={change}
            disabled={disabled}
          >
            {t(w.chooseMaterial)}
          </button>
        </div>
      </details>
    </div>
  );
}
