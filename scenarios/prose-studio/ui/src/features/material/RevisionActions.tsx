import { useState } from "react";
import type { Run } from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

type Props = {
  run: Run;
  version: number;
  disabled: boolean;
  text: string;
  selection: string;
  submit: (instruction?: string, passage?: string) => void;
};

export function RevisionActions({
  run,
  version,
  disabled,
  submit,
  text,
  selection,
}: Props) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const [instruction, setInstruction] = useState("");
  const [phrase, setPhrase] = useState<string>();
  const focused = phrase !== undefined;
  const passage = phrase?.trim();
  const unique =
    !!passage &&
    text.includes(passage) &&
    text.indexOf(passage) === text.lastIndexOf(passage);
  const opening = run.material?.opening;
  return (
    <details className="claim-notes">
      <summary>{t(w.reuseRun)}</summary>
      <div className="grid gap-2 py-2 text-sm">
        <p>{t(w.revisionScope)}</p>
        <p className="break-words font-medium">
          {[
            run.situation?.title,
            opening && [opening.title, opening.company].join(" · "),
            run.request.voice,
            run.sources?.length
              ? String(run.sources.length) + " " + t(w.revisionSources)
              : null,
            run.material?.facts?.length
              ? String(run.material.facts.length) + " " + t(w.revisionFacts)
              : null,
          ]
            .filter(Boolean)
            .join(" · ")}
        </p>
        <label className="flex gap-2 items-center">
          <input
            type="checkbox"
            checked={focused}
            disabled={disabled}
            onChange={(e) =>
              setPhrase(e.target.checked ? selection.trim() : undefined)
            }
          />
          {t(w.focusEdit)}
        </label>
        {focused && (
          <>
            <label className="grid gap-1">
              {t(w.passage)}
              <input
                className="min-w-0 w-full rounded-lg border bg-app-background p-2 text-base"
                value={phrase}
                disabled={disabled}
                onChange={(e) => setPhrase(e.target.value)}
              />
            </label>
            <small>
              {passage && !unique ? t(w.passageMissing) : t(w.passageHelp)}
            </small>
          </>
        )}
        <label className="grid gap-1">
          {t(w.revisionInstruction)}
          <textarea
            className="w-full rounded-lg border bg-app-background p-2 text-base"
            placeholder={t(w.revisionExample)}
            disabled={disabled}
            rows={2}
            value={instruction}
            onChange={(event) => setInstruction(event.target.value)}
          />
        </label>
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            className="min-h-10 rounded-lg bg-app-primary px-3 text-app-primary-foreground disabled:opacity-50"
            disabled={disabled || !instruction.trim() || (focused && !unique)}
            onClick={() => submit(instruction.trim(), passage)}
          >
            {t(w.reviseLocally)}
          </button>
          <button
            type="button"
            className="min-h-10 rounded-lg border px-3"
            disabled={disabled}
            onClick={() => submit()}
          >
            {t(w.saveRevision)}
          </button>
        </div>
        <small>
          {t(w.revisionSource)} · {version} · {run.id.slice(0, 8)}
        </small>
      </div>
    </details>
  );
}
