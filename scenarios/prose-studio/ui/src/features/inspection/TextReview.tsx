import { ResumeReport } from "./ResumeReport";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { JobComparison, useJobComparison } from "./jobComparison";
import { useContext, useState, useEffect, useRef } from "react";
import { InspectionReport } from "./InspectionReport";
import { SocialOpeningReview } from "./socialOpeningReview";
import {
  inspectionApi,
  type InspectionResult,
  type ResumeMatch,
  type ResumeParse,
} from "./client";

export function TextReview({
  text,
  source,
  situation,
}: {
  text: string;
  source?: string;
  situation: string;
}) {
  const local = useJobComparison();
  const job = useContext(JobComparison) ?? local;
  return (
    <ReviewSnapshot
      key={JSON.stringify([
        source ?? text,
        situation,
        job.opening?.id,
        job.opening?.description,
      ])}
      text={text}
      situation={situation}
      job={job}
    />
  );
}

// An edited document gets a new review and consent scope. Keep the job
// description outside it so the writer can compare successive revisions.
function ReviewSnapshot({
  text,
  situation,
  job,
}: {
  text: string;
  situation: string;
  job: ReturnType<typeof useJobComparison>;
}) {
  const jobDescription = job.description;
  const { t } = useTranslation();
  const [selected, setSelected] = useState<string[]>([]);
  const [result, setResult] = useState<InspectionResult | null>(null);
  const [resumeParse, setResumeParse] = useState<ResumeParse | null>(null);
  const [resumeMatch, setResumeMatch] = useState<ResumeMatch | null>(null);

  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [checking, setChecking] = useState(false);
  const [checkingTasks, setCheckingTasks] = useState<string[]>([]);
  const [taskErrors, setTaskErrors] = useState<Record<string, string>>({});
  const analysisVersion = useRef(0);
  const parseVersion = useRef(0);
  const matchVersion = useRef(0);
  const [matching, setMatching] = useState(false);
  const [matchError, setMatchError] = useState("");

  useEffect(() => {
    const version = matchVersion.current + 1;
    matchVersion.current = version;
    setResumeMatch(null);
    setMatchError("");
    setMatching(false);
    if (situation !== "resume" || !text.trim() || !jobDescription.trim())
      return;
    setMatching(true);
    const timer = window.setTimeout(() => {
      if (version !== matchVersion.current) return;
      void inspectionApi
        .matchResume(text, jobDescription)
        .then((value) => {
          if (version === matchVersion.current) setResumeMatch(value);
        })
        .catch((cause: unknown) => {
          if (version === matchVersion.current)
            setMatchError(
              cause instanceof Error ? cause.message : "Resume matching failed",
            );
        })
        .finally(() => {
          if (version === matchVersion.current) setMatching(false);
        });
    }, 400);
    const cancel = () => {
      window.clearTimeout(timer);
      if (matchVersion.current === version) matchVersion.current = version + 1;
    };
    return cancel;
  }, [text, situation, jobDescription]);

  useEffect(() => {
    if (!text.trim()) return;
    let active = true;
    setChecking(true);
    const timer = window.setTimeout(() => {
      const analysis =
        analysisVersion.current === 0 ? ++analysisVersion.current : 0;
      if (analysis)
        void inspectionApi
          .analyze(text, situation, [])
          .then((value) => {
            if (active && analysis === analysisVersion.current)
              setResult(value);
          })
          .catch((cause: unknown) => {
            if (active && analysis === analysisVersion.current)
              setError(
                cause instanceof Error ? cause.message : "Inspection failed",
              );
          })
          .finally(() => {
            if (active && analysis === analysisVersion.current)
              setChecking(false);
          });
      if (situation === "resume" && parseVersion.current === 0) {
        const parse = ++parseVersion.current;
        void inspectionApi
          .parseResume(text)
          .then((value) => {
            if (active && parse === parseVersion.current) setResumeParse(value);
          })
          .catch((cause: unknown) => {
            if (active && parse === parseVersion.current)
              setError(
                cause instanceof Error
                  ? cause.message
                  : "Resume parsing failed",
              );
          });
      }
    }, 400);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [text, situation]);

  async function inspect() {
    const version = ++analysisVersion.current;
    setBusy(true);
    setChecking(false);
    setError("");
    const consentForThisScan = selected;
    setSelected([]);
    try {
      const value = await inspectionApi.analyze(
        text,
        situation,
        consentForThisScan,
      );
      if (version === analysisVersion.current) setResult(value);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Inspection failed");
    } finally {
      setBusy(false);
    }
  }
  async function parseResume() {
    const version = ++parseVersion.current;
    setError("");
    try {
      const value = await inspectionApi.parseResume(text);
      if (version === parseVersion.current) {
        setResumeParse(value);
      }
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Resume parsing failed",
      );
    }
  }
  async function matchResume() {
    const version = ++matchVersion.current;
    setBusy(true);
    setMatching(false);
    setResumeMatch(null);
    setError("");
    setMatchError("");
    try {
      const value = await inspectionApi.matchResume(text, jobDescription);
      if (version === matchVersion.current) setResumeMatch(value);
    } catch (cause) {
      if (version === matchVersion.current)
        setMatchError(
          cause instanceof Error ? cause.message : "Resume matching failed",
        );
    } finally {
      setBusy(false);
    }
  }

  async function checkTask(taskId: string) {
    setCheckingTasks((ids) => [...ids, taskId]);
    setTaskErrors((errors) => ({ ...errors, [taskId]: "" }));
    try {
      const detector = await inspectionApi.checkPangramTask(taskId);
      setResult(
        (current) =>
          current && {
            ...current,
            detectors: current.detectors.map((item) =>
              item.name === "pangram" && item.taskId === taskId
                ? { ...detector, taskId }
                : item,
            ),
          },
      );
    } catch (cause) {
      setTaskErrors((errors) => ({
        ...errors,
        [taskId]:
          cause instanceof Error
            ? cause.message
            : "Could not check scan result",
      }));
    } finally {
      setCheckingTasks((ids) => ids.filter((id) => id !== taskId));
    }
  }

  return (
    <section
      className="space-y-4 rounded-xl border border-border p-5"
      aria-label={t(strings.workspace.recipientInspection)}
    >
      <header>
        <h2 className="text-lg font-semibold">
          {t(strings.workspace.recipientView)}
        </h2>
        <p className="text-sm text-muted-foreground">
          {t(strings.workspace.reviewThePlainTextAndRunExplainable)}{" "}
        </p>
      </header>
      <div
        className="max-h-72 overflow-auto whitespace-pre-wrap rounded-lg bg-muted/40 p-4 text-sm"
        aria-label={t(strings.workspace.readerView)}
      >
        {text || t(strings.workspace.noTextToInspect)}
      </div>
      <p className="text-xs text-muted-foreground">
        {t(strings.workspace.formattingAndPageLayoutMayDifferIn)}{" "}
      </p>
      <div className="space-y-2 rounded-lg border border-border bg-muted/30 p-4 text-sm">
        <h3 className="font-medium">
          {t(strings.workspace.inspectionAvailable)}
        </h3>
        <p>{t(strings.workspace.inspectionLocalDescription)}</p>
        <p>{t(strings.workspace.sendThisTextToConfiguredExternalDetectors)}</p>
        <p>{t(strings.workspace.inspectionResumeDescription)}</p>
      </div>
      {situation === "social-post" && text.trim() && (
        <SocialOpeningReview text={text} />
      )}
      {checking && (
        <p role="status" className="text-sm">
          {t(strings.workspace.inspectingText)}
        </p>
      )}
      {result?.providers?.length ? (
        <fieldset
          className="grid gap-2 rounded-lg border border-app-border p-3 text-sm"
          disabled={busy}
        >
          <legend className="px-1 font-medium">
            {t(strings.workspace.externalChecks)}
          </legend>
          <p>
            {t(strings.workspace.sendThisTextToConfiguredExternalDetectors)}
          </p>
          {result.providers.map((provider) => (
            <label
              key={provider.name}
              className="flex min-h-9 items-center gap-2"
            >
              <input
                type="checkbox"
                disabled={!provider.available}
                checked={selected.includes(provider.name)}
                onChange={(e) =>
                  setSelected(
                    e.target.checked
                      ? [...selected, provider.name]
                      : selected.filter((name) => name !== provider.name),
                  )
                }
              />
              <strong>{provider.name}</strong>
              {!provider.available && (
                <span>
                  {t(strings.workspace.providerUnavailable)}
                  {provider.name === "pangram" && " (PANGRAM_API_KEY)"}
                  {provider.name === "gptzero" && " (GPTZERO_API_KEY)"}
                </span>
              )}
            </label>
          ))}
        </fieldset>
      ) : result ? (
        <p className="text-sm text-muted-foreground" role="status">
          {t(strings.workspace.inspectionNoProviders)}
        </p>
      ) : null}
      <button
        type="button"
        onClick={() => {
          void inspect();
        }}
        disabled={busy || !text.trim()}
        className="rounded-md bg-primary px-4 py-2 text-sm font-medium text-primary-foreground disabled:opacity-50"
      >
        {busy
          ? t(strings.workspace.inspectingText)
          : selected.length
            ? t(strings.workspace.sendToSelected)
            : t(strings.workspace.inspectRecipient)}
      </button>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      {result && (
        <InspectionReport
          result={result}
          checkingTasks={checkingTasks}
          taskErrors={taskErrors}
          checkTask={checkTask}
        />
      )}
      <details
        open={situation === "resume" ? true : undefined}
        className="space-y-3 border-t border-border pt-3"
      >
        <summary className="cursor-pointer font-medium">
          {t(strings.workspace.resumeParsingAndJobMatch)}{" "}
        </summary>
        <p className="text-sm text-muted-foreground">
          {t(strings.workspace.extractPlainTextFirstTheseChecksUse)}{" "}
        </p>
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            onClick={() => {
              void parseResume();
            }}
            disabled={busy || !text.trim()}
            className="rounded-md border px-3 py-2 text-sm"
          >
            {t(strings.workspace.parseResumeText)}{" "}
          </button>
          <button
            type="button"
            onClick={() => {
              void matchResume();
            }}
            disabled={busy || !text.trim() || !jobDescription.trim()}
            className="rounded-md border px-3 py-2 text-sm"
          >
            {t(strings.workspace.compareWithJob)}{" "}
          </button>
        </div>
        {job.opening && (
          <div className="grid gap-1 text-sm break-words">
            <strong>
              {job.opening.title} · {job.opening.company}
            </strong>
            <span>
              {t(
                job.edited
                  ? strings.workspace.reviewOverride
                  : job.opening.description?.trim()
                    ? strings.workspace.reviewOpening
                    : strings.workspace.noPosting,
              )}
            </span>
            {job.edited && job.opening.description?.trim() && (
              <button
                type="button"
                className="justify-self-start underline"
                disabled={busy}
                onClick={() => {
                  setResumeMatch(null);
                  job.edit(undefined);
                }}
              >
                {t(strings.workspace.restorePosting)}
              </button>
            )}
          </div>
        )}
        <label className="block text-sm">
          {t(strings.workspace.jobDescription)}{" "}
          <textarea
            className="mt-1 min-h-24 w-full rounded-md border bg-background p-2"
            value={jobDescription}
            disabled={busy}
            onChange={(e) => {
              setResumeMatch(null);
              job.edit(e.target.value);
            }}
          />
        </label>
        {matching && (
          <p role="status" className="text-sm">
            {t(strings.workspace.comparingResume)}
          </p>
        )}
        {matchError && (
          <p role="alert" className="text-sm text-destructive">
            {matchError}
          </p>
        )}
        <ResumeReport resumeParse={resumeParse} resumeMatch={resumeMatch} />
      </details>
    </section>
  );
}
