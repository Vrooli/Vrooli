import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import type { Application } from "./application";

export function ApplicationLinks({
  id,
  draft,
  run,
}: {
  id: string;
  run?: boolean;
  draft?: Application["situation"];
}) {
  const { t } = useTranslation();
  const w = strings.workspace;
  const link = (situation: Application["situation"], label: string) => (
    <a
      className="inline-flex min-h-10 items-center font-medium underline underline-offset-4"
      target="_blank"
      rel="noopener noreferrer"
      href={`/write/${situation}/${run ? "run" : draft ? "draft" : "opening"}/${encodeURIComponent(id)}`}
    >
      {label}
    </a>
  );
  return (
    <div className="flex flex-wrap gap-x-4 text-sm text-app-primary">
      {run && <span className="basis-full">{t(w.pairDocuments)}</span>}
      {draft ? (
        link(draft, t(w.openCopy))
      ) : (
        <>
          {link("resume", t(w.startResume))}
          {link("cover-letter", t(w.startLetter))}
        </>
      )}
    </div>
  );
}
