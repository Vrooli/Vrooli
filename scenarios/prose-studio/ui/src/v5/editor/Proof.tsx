import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useState, useMemo, useEffect, useRef } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { inspectionApi } from "../../features/inspection/client";
import type { Project } from "../desk";
import type { Workspace } from "./useDraft";
import { path, words } from "./data";
import { reading, readingTime } from "./reading";
import { sections, findings } from "./findings";
import { FindingCard } from "./FindingCard";
import { Handback } from "./Handback";
import { useVolume } from "./volume";
import { continuity } from "./comparison";
import { Sea } from "./Sea";
import { PlanAudit } from "./PlanAudit";
import { AuthorChecks } from "./AuthorChecks";
export default function Proof({
  w,
  project,
}: {
  w: Workspace;
  project: Project;
}) {
  const { t } = useTranslation();

  const p = w.piece;
  const persisted = w.saved;
  const currentChecks = persisted.currentChecks?.length
    ? [{ text: persisted.text, checks: persisted.currentChecks }]
    : undefined;
  const [params, setParams] = useSearchParams();
  const mode =
    sections.find(([key]) => key === params.get("mode"))?.[0] ?? "AI";
  const [size, setSize] = useState(false);
  const [show, setShow] = useState(false);
  const [limit, setLimit] = useState(28);
  const [threshold, setThreshold] = useState(3);
  const [sentence, setSentence] = useState<number>();
  const stats = useMemo(() => reading(p.text), [p.text]);
  const canCompare =
    !p.cut &&
    !project.unfiled &&
    project.pieces.some((item) => !item.cut && item.id !== p.id);
  const volume = useVolume(
    p,
    project,
    mode === "Continuity" && canCompare,
    "proof",
  );
  const pairs = useMemo(
    () =>
      mode === "Continuity" && canCompare ? continuity(p, volume.items, t) : [],
    [mode, canCompare, p, volume.items, t],
  );
  const analysis = useQuery({
    queryKey: ["inspection", p.id, p.generation, p.situation],
    queryFn: () =>
      inspectionApi.analyze(p.text, p.situation ?? "", [], p.source),
    enabled: mode !== "Continuity" && !!p.text.trim(),
    staleTime: 60000,
    retry: false,
  });
  const groups = useMemo(
    () => findings(p, stats, analysis.data, limit, threshold, t),
    [p, stats, analysis.data, limit, threshold, t],
  );
  const list = mode === "Continuity" ? pairs : groups[mode];
  const index = Math.max(
    0,
    list.findIndex((f) => f.id === params.get("finding")),
  );
  const stale =
    mode === "Continuity" &&
    params.has("finding") &&
    list[index]?.id !== params.get("finding");
  const current = stale ? undefined : list[index];
  const line = sentence === undefined ? undefined : stats.lines[sentence];
  const start = line?.start ?? current?.offset ?? -1;
  const length = line?.text.length ?? current?.quote.length ?? 0;
  const mark = useRef<HTMLElement>(null);
  useEffect(() => {
    const passage = mark.current;
    const page = passage?.closest<HTMLElement>("#pfReading");
    if (!passage || !page) return;
    const rect = passage.getBoundingClientRect();
    page.scrollTop += rect.top - page.getBoundingClientRect().top - Math.max(0, (page.clientHeight - rect.height) / 2);
  }, [start, show]);
  function step(delta: number) {
    const item = list[(index + delta + list.length) % list.length];
    if (item) {
      setSentence(undefined);
      setParams({ mode, finding: item.id });
    }
  }
  return (
    <main className={"edShell pfDesk" + (show ? " pfShow" : "")}>
      <div className="pfHead">
        <Link to={path(p.id)}>{t(strings.studioEditor.write)}</Link>
        <Link to={path(p.id, "reader")}>{t(strings.studioEditor.reader2)}</Link>
        <span className="pfProject">{project.title}</span>
        <span id="wc" className="push">
          {words(p.text)} {t(strings.studioEditor.words)}
        </span>
        <button
          className="edTypeButton"
          aria-label={t(strings.studioEditor.largerType)}
          aria-pressed={size}
          onClick={() => setSize(!size)}
        >
          {t(strings.studioEditor.aa)}
        </button>
        <Link to={path(p.id, "export")}>{t(strings.studioEditor.export)}</Link>
      </div>
      <div className="pfColumns">
        <section className="pfPage">
          <div id="pfMap">
            <Sea stats={stats} chosen={sentence} choose={setSentence} />
            <div className="pfAxis">
              <span>
                {line
                  ? t(strings.studioEditor.mapWordCount, { count: line.words })
                  : t(strings.studioEditor.mapSentenceCount, {
                      count: stats.lines.length,
                    })}
              </span>
              <Link
                to="?mode=Rhythm"
                onClick={() => setSentence(undefined)}
                className="link"
              >
                {t(strings.studioEditor.explore)}
              </Link>
            </div>
          </div>
          <div id="pfReading">
            <article className="chapter">
              <div className="tag">
                {p.format} / {project.title}
              </div>
              <h1>{p.title}</h1>
              <div
                dir="auto"
                className="prose"
                style={{ fontSize: size ? "25px" : "var(--manuscript-size)" }}
              >
                {start < 0 ? (
                  p.text
                ) : (
                  <>
                    {p.text.slice(0, start)}
                    <mark ref={mark}>
                      {p.text.slice(start, start + length)}
                    </mark>
                    {p.text.slice(start + length)}
                  </>
                )}
              </div>
              <hr />
            </article>
          </div>
        </section>
        <section className="pfTests">
          <nav id="pfNav">
            {sections.map(([key, label]) => (
              <Link
                key={key}
                to={"?mode=" + key}
                onClick={() => setSentence(undefined)}
                aria-current={mode === key ? "page" : undefined}
                className={mode === key ? "current" : ""}
              >
                {t(label)}
                {key === "Evidence" && <b>{groups.Evidence.length}</b>}
              </Link>
            ))}
          </nav>
          <div key={mode} id="edSummary">
            <AuthorChecks
              text={p.text}
              savedChecks={currentChecks}
              savedText={persisted.text}
              runId={p.runId}
            />
            {mode === "Continuity" ? (
              <>
                {volume.error ? (
                  <p role="alert">{volume.error.message}</p>
                ) : volume.loading ? (
                  <p role="status">{t(strings.studioEditor.checking)}</p>
                ) : current ? (
                  <FindingCard
                    key={current.id}
                    w={w}
                    finding={current}
                    index={index}
                    total={list.length}
                    step={step}
                    evidence={false}
                  />
                ) : (
                  <section className="pfProof">
                    <span className="tag">{p.title}</span>
                    <h2 role="status">
                      {t(
                        !canCompare
                          ? strings.studioEditor.continuityAlone
                          : stale
                            ? strings.studioEditor.continuityStale
                            : strings.studioEditor.noMatchingPassages,
                      )}
                    </h2>
                  </section>
                )}
                <p>{t(strings.studioEditor.continuityScope)}</p>
                {canCompare && (
                  <button
                    className="outline"
                    disabled={volume.loading}
                    onClick={() => {
                      setParams({ mode });
                      void volume.refresh();
                    }}
                  >
                    {t(strings.studioEditor.runLocalChecks)}
                  </button>
                )}
                <PlanAudit p={p} project={project} />
                <Link to="?mode=Return">
                  {t(strings.studioEditor.finalRead)}
                </Link>
              </>
            ) : mode === "Return" ? (
              <Handback
                w={w}
                suggestions={Object.values(groups).reduce(
                  (n, g) => n + g.length,
                  0,
                )}
              />
            ) : (
              <>
                {current ? (
                  <FindingCard
                    key={current.id}
                    w={w}
                    finding={current}
                    index={index}
                    total={list.length}
                    step={step}
                    evidence={mode === "Evidence"}
                  />
                ) : (
                  <section className="pfProof">
                    <span className="tag">{p.title}</span>
                    <h2>
                      {analysis.isFetching
                        ? t(strings.studioEditor.checking)
                        : (mode === "Language" || mode === "Evidence") &&
                            analysis.error
                          ? t(strings.studioEditor.inspectionUnavailable)
                          : t(strings.studioEditor.noMatchingPassages)}
                    </h2>
                    <p>
                      {t(
                        strings.studioEditor
                          .checkTheScopeAndLimitationsBelowBeforeYourFinalRe,
                      )}
                    </p>
                  </section>
                )}
                {mode === "Evidence" && (
                  <>
                    <Link className="link" to={path(p.id, "brief")}>
                      {t(strings.studioEditor.inspectOriginalEvidence)}
                    </Link>
                    <p>{t(strings.studioEditor.compareSourceScope)}</p>
                  </>
                )}
                {mode === "Rhythm" && (
                  <>
                    <label>
                      {t(strings.studioEditor.longSentenceThreshold)}
                      <input
                        type="number"
                        min={1}
                        max={300}
                        value={limit}
                        onChange={(e) =>
                          setLimit(
                            Math.max(1, Math.min(300, Number(e.target.value))),
                          )
                        }
                      />
                    </label>
                    <p>
                      {t(strings.studioEditor.estimatedGrade)} {stats.grade} ·{" "}
                      {readingTime(stats.seconds, t)}{" "}
                      {t(strings.studioEditor.toRead)}
                    </p>
                    <p className="edInfo">
                      {t(
                        strings.studioEditor
                          .fleschKincaidEstimateForEnglishUsingApproximateSy,
                      )}
                    </p>
                  </>
                )}
                {mode === "AI" && (
                  <section className="pfModel">
                    <label>
                      {t(strings.studioEditor.repeatedOpeningThreshold)}
                      <input
                        type="number"
                        min={2}
                        max={100}
                        value={threshold}
                        onChange={(e) =>
                          setThreshold(
                            Math.max(2, Math.min(100, Number(e.target.value))),
                          )
                        }
                      />
                    </label>
                    <h3>{t(strings.studioEditor.localDetection)}</h3>
                    <p>
                      {t(
                        strings.studioEditor
                          .theseSignalsCannotEstablishAuthorshipRepetitionIs,
                      )}
                    </p>
                    {analysis.data?.detectors.map((result) => (
                      <div className="edSource" key={result.name}>
                        <strong>
                          {result.name} · {result.status}
                        </strong>
                        <p>{result.summary}</p>
                        <p>{result.detail}</p>
                      </div>
                    ))}
                  </section>
                )}
                {analysis.error && <p role="alert">{analysis.error.message}</p>}
                <details className="pfRead">
                  <summary>{t(strings.studioEditor.scopeLimitations)}</summary>
                  <p>{analysis.data?.readability}</p>
                  {analysis.data?.findings
                    .filter((f) => f.severity === "info")
                    .map((f) => (
                      <p key={f.id}>{f.detail}</p>
                    ))}
                  {analysis.data?.limitations.map((item) => (
                    <p key={item}>{item}</p>
                  ))}
                </details>
                <button
                  className="outline"
                  disabled={analysis.isFetching || !p.text.trim()}
                  onClick={() => void analysis.refetch()}
                >
                  {t(strings.studioEditor.runLocalChecks)}
                </button>
                <Link to="?mode=Return">
                  {t(strings.studioEditor.finalRead)}
                </Link>
              </>
            )}
          </div>
        </section>
      </div>
      <div className="pfFoot">
        <button onClick={() => setShow(!show)}>
          {show
            ? t(strings.studioEditor.backToChecks)
            : t(strings.studioEditor.readPassage)}
        </button>
        {list.length > 1 && (
          <>
            <button
              aria-label={t(strings.studioEditor.previousPassage)}
              onClick={() => step(-1)}
            >
              ←
            </button>
            <button
              aria-label={t(strings.studioEditor.nextPassage)}
              onClick={() => step(1)}
            >
              →
            </button>
          </>
        )}
        <Link to={path(p.id)}>{t(strings.studioEditor.write2)}</Link>
      </div>
    </main>
  );
}
