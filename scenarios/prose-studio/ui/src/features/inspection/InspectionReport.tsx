import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import type { InspectionResult } from "./client";

export function InspectionReport({
  result,
  checkingTasks,
  taskErrors,
  checkTask,
}: {
  result: InspectionResult;
  checkingTasks: string[];
  taskErrors: Record<string, string>;
  checkTask: (id: string) => Promise<void>;
}) {
  const { t } = useTranslation();
  return (
    <div className="space-y-4" aria-live="polite">
      <p className="text-sm">
        {result.wordCount} {t(strings.workspace.words)} {result.readability}
      </p>
      <div>
        <h3 className="font-medium">{t(strings.workspace.reviewNotes)}</h3>
        {result.findings.length ? (
          <ul className="list-disc space-y-1 pl-5 text-sm">
            {result.findings.map((f) => (
              <li key={f.id}>
                <strong>{f.label}</strong>
                {f.line && (
                  <span className="ml-2 text-xs">
                    {t(strings.workspace.reviewLine)} {f.line}
                  </span>
                )}
                {f.evidence && <q className="ml-2 break-words">{f.evidence}</q>}{" "}
                {f.detail}
              </li>
            ))}
          </ul>
        ) : (
          <p className="text-sm">{t(strings.workspace.noLocalReviewNotes)}</p>
        )}
      </div>
      <div>
        <h3 className="font-medium">{t(strings.workspace.detectors)}</h3>
        <ul className="mt-2 grid gap-2 text-sm sm:grid-cols-2">
          {result.detectors.map((d) => (
            <li
              key={d.name}
              className="rounded-lg border border-app-border p-3 break-words"
            >
              <strong>{d.name}</strong> · {d.status}
              {d.summary && <p className="mt-1 font-medium">{d.summary}</p>}
              {d.detail && <p>{d.detail}</p>}
              {d.taskId && <p>{d.taskId}</p>}
              {d.name === "pangram" &&
                (d.status === "pending" || d.status === "error") &&
                d.taskId && (
                  <button
                    type="button"
                    className="mt-2 underline"
                    disabled={checkingTasks.includes(d.taskId)}
                    onClick={() => {
                      void checkTask(d.taskId as string);
                    }}
                  >
                    {checkingTasks.includes(d.taskId)
                      ? t(strings.workspace.checkingScanResult)
                      : t(strings.workspace.checkScanResult)}
                  </button>
                )}
              {d.taskId && taskErrors[d.taskId] && (
                <p role="alert" className="text-destructive">
                  {taskErrors[d.taskId]}
                </p>
              )}
            </li>
          ))}
        </ul>
      </div>
      <div>
        <h3 className="font-medium">{t(strings.workspace.limitations)}</h3>
        <ul className="list-disc space-y-1 pl-5 text-sm">
          {result.limitations.map((item) => (
            <li key={item}>{item}</li>
          ))}
        </ul>
      </div>
    </div>
  );
}
