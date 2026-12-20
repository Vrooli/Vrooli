import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { JobComparison, useJobComparison } from "./jobComparison";
import { useContext, useState, useMemo, useEffect, useRef } from "react";
import { recipientText } from "../formats/visual";
import { SocialOpeningReview } from "./socialOpeningReview";
import {
  inspectionApi,
  readerText,
  type InspectionResult,
  type ReaderDocument,
  type ResumeMatch,
  type ResumeParse,
} from "./client";

export function Inspection({
  text,
  situation,
}: {
  text: string;
  situation: string;
}) {
  const { t } = useTranslation();
  const visible = useMemo(() => recipientText(text), [text]);
  const [document, setDocument] = useState<{ name: string } & ReaderDocument>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  async function read(file: File) {
    setLoading(true);
    setError("");
    setDocument(undefined);
    try {
      setDocument({ name: file.name, ...(await readerText(file)) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Import failed");
    } finally {
      setLoading(false);
    }
  }
  return (
    <>
      <label className="block text-sm">
        {t(strings.workspace.inspectFile)}
        <input
          className="my-2 block w-full"
          type="file"
          accept=".pdf,.docx"
          disabled={loading}
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) void read(file);
            e.currentTarget.value = "";
          }}
        />
      </label>
      {error && <p role="alert">{error}</p>}
      {loading ? (
        <p role="status">{t(strings.workspace.readingFile)}</p>
      ) : (
        <>
          {document && (
            <div className="my-2 flex flex-wrap items-center gap-2 text-sm">
              <strong>{document.name}</strong>
              <button
                type="button"
                className="underline"
                onClick={() => setDocument(undefined)}
              >
                {t(strings.workspace.returnDraft)}
              </button>
            </div>
          )}
          <ReadingWarning document={document} />
          <TextReview
            key={document ? "file" : "draft"}
            text={document?.text ?? visible}
            source={document ? undefined : text}
            situation={situation}
          />
        </>
      )}
    </>
  );
}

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
    if (situation !== "resume" || !text.trim() || !jobDescription.trim()) return;
    setMatching(true);
    const timer = window.setTimeout(() => {
      if (version !== matchVersion.current) return;
      void inspectionApi.matchResume(text, jobDescription).then((value) => {
        if (version === matchVersion.current) setResumeMatch(value);
      }).catch((cause: unknown) => {
        if (version === matchVersion.current)
          setMatchError(cause instanceof Error ? cause.message : "Resume matching failed");
      }).finally(() => {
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
      const analysis = analysisVersion.current === 0 ? ++analysisVersion.current : 0;
      if (analysis) void inspectionApi.analyze(text, situation, []).then((value) => {
        if (active && analysis === analysisVersion.current) setResult(value);
      }).catch((cause: unknown) => {
        if (active && analysis === analysisVersion.current)
          setError(cause instanceof Error ? cause.message : "Inspection failed");
      }).finally(() => {
        if (active && analysis === analysisVersion.current) setChecking(false);
      });
      if (situation === "resume" && parseVersion.current === 0) {
        const parse = ++parseVersion.current;
        void inspectionApi.parseResume(text).then((value) => {
          if (active && parse === parseVersion.current) setResumeParse(value);
        }).catch((cause: unknown) => {
          if (active && parse === parseVersion.current)
            setError(cause instanceof Error ? cause.message : "Resume parsing failed");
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
      const value = await inspectionApi.analyze(text, situation, consentForThisScan);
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
      if (version === matchVersion.current) setMatchError(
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
      setResult((current) => current && {
        ...current,
        detectors: current.detectors.map((item) =>
          item.name === "pangram" && item.taskId === taskId
            ? { ...detector, taskId }
            : item,
        ),
      });
    } catch (cause) {
      setTaskErrors((errors) => ({
        ...errors,
        [taskId]: cause instanceof Error ? cause.message : "Could not check scan result",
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
        {text || "No text to inspect."}
      </div>
      <p className="text-xs text-muted-foreground">
        {t(strings.workspace.formattingAndPageLayoutMayDifferIn)}{" "}
      </p>
      <div className="space-y-2 rounded-lg border border-border bg-muted/30 p-4 text-sm">
        <h3 className="font-medium">{t(strings.workspace.inspectionAvailable)}</h3>
        <p>{t(strings.workspace.inspectionLocalDescription)}</p>
        <p>{t(strings.workspace.sendThisTextToConfiguredExternalDetectors)}</p>
        <p>{t(strings.workspace.inspectionResumeDescription)}</p>
      </div>
      {situation === "social-post" && text.trim() && <SocialOpeningReview text={text} />}
      {checking && <p role="status" className="text-sm">{t(strings.workspace.inspectingText)}</p>}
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
                    {f.evidence && (
                      <q className="ml-2 break-words">{f.evidence}</q>
                    )}{" "}
                    {f.detail}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-sm">
                {t(strings.workspace.noLocalReviewNotes)}
              </p>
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
                  {d.name === "pangram" && (d.status === "pending" || d.status === "error") && d.taskId && (
                    <button type="button" className="mt-2 underline" disabled={checkingTasks.includes(d.taskId)} onClick={() => { void checkTask(d.taskId as string); }}>
                      {checkingTasks.includes(d.taskId) ? t(strings.workspace.checkingScanResult) : t(strings.workspace.checkScanResult)}
                    </button>
                  )}
                  {d.taskId && taskErrors[d.taskId] && <p role="alert" className="text-destructive">{taskErrors[d.taskId]}</p>}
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
        {matching && <p role="status" className="text-sm">{t(strings.workspace.comparingResume)}</p>}
        {matchError && <p role="alert" className="text-sm text-destructive">{matchError}</p>}
        {resumeParse && (
          <div className="text-sm">
            <h3 className="font-medium">
              {t(strings.workspace.parsedResumeSignals)}
            </h3>
            <p>
              {resumeParse.name || "Name not found"}
              {resumeParse.phone ? ` · ${resumeParse.phone}` : ""}
              {resumeParse.email ? ` · ${resumeParse.email}` : ""}
            </p>
            <p>
              {t(strings.workspace.sections)}{" "}
              {resumeParse.sections.join(", ") || "none detected"}{" "}
              {t(strings.workspace.skills)}{" "}
              {resumeParse.skills.join(", ") || "none detected"}
            </p>
            {!!resumeParse.dates?.length && (
              <p>
                {t(strings.workspace.dateRanges)} ·{" "}
                {resumeParse.dates.join(" · ")}
              </p>
            )}
            {resumeParse.warnings?.map((item) => (
              <p
                key={item}
                className="my-2 rounded border border-amber-300 p-2"
              >
                {item}
              </p>
            ))}
            {resumeParse.limitations.map((item) => (
              <p key={item} className="text-muted-foreground">
                {item}
              </p>
            ))}
          </div>
        )}
        {resumeMatch && (
          <div className="text-sm">
            <h3 className="font-medium">
              {t(strings.workspace.recognizedJobSkillsMentioned)} {resumeMatch.matched.length + resumeMatch.missing.length > 0 ? `${resumeMatch.score}%` : "unknown"}
            </h3>
            {!resumeMatch.matched.length && !resumeMatch.missing.length && (
              <p>{t(strings.workspace.noRecognizedJobSkills)}</p>
            )}
            <p>
              {t(strings.workspace.matched)}{" "}
              {resumeMatch.matched.join(", ") || "none"}{" "}
              {t(strings.workspace.missing)}{" "}
              {resumeMatch.missing.join(", ") || "none"}
            </p>
            {!!resumeMatch.evidence?.length && (
              <details className="my-3">
                <summary>{t(strings.workspace.matchLines)}</summary>
                {resumeMatch.evidence.map((item) => (
                  <div className="my-2 border-l-2 pl-3" key={item.line}>
                    <strong>
                      {item.line} · {item.terms.join(", ")}
                    </strong>
                    <p>{item.text}</p>
                  </div>
                ))}
              </details>
            )}
            {resumeMatch.limitations.filter((item) => item !== "No recognized skills were found in the job description; the zero score does not indicate a lack of fit.").map((item) => (
              <p key={item} className="text-muted-foreground">
                {item}
              </p>
            ))}
          </div>
        )}
      </details>
    </section>
  );
}

export default Inspection;

export function ReadingWarning({ document }: { document?: ReaderDocument }) {
  const { t } = useTranslation();
  if (document?.header || document?.footer)
    return (
      <aside
        role="status"
        className="my-3 grid gap-2 rounded-lg border border-app-border bg-app-background p-3 text-sm"
      >
        <strong>{t(strings.workspace.wordMargins)}</strong>
        <p>{t(strings.workspace.marginWarning)}</p>
        <dl>
          {document.header && (
            <>
              <dt>{t(strings.workspace.wordHeader)}</dt>
              <dd className="whitespace-pre-wrap break-words">
                {document.header}
              </dd>
            </>
          )}
          {document.footer && (
            <>
              <dt>{t(strings.workspace.wordFooter)}</dt>
              <dd className="whitespace-pre-wrap break-words">
                {document.footer}
              </dd>
            </>
          )}
        </dl>
      </aside>
    );
  const difference = document?.readingDifference;
  if (!difference) return null;
  return (
    <aside
      className="my-3 grid gap-2 rounded-lg border border-app-border bg-app-background p-3 text-sm"
      role="status"
    >
      <strong>{t(strings.workspace.readingDifference)}</strong>
      <dl className="grid gap-3 sm:grid-cols-2">
        <div className="min-w-0">
          <dt className="text-xs font-medium">
            {t(strings.workspace.readerView)}
          </dt>
          <dd className="break-words">{difference.reader}</dd>
        </div>
        <div className="min-w-0">
          <dt className="text-xs font-medium">{t(strings.workspace.layout)}</dt>
          <dd className="break-words">{difference.layout}</dd>
        </div>
      </dl>
    </aside>
  );
}
