import {
  ArrowDownToLine,
  BookOpen,
  ChevronDown,
  FlaskConical,
  Library,
  X,
} from "lucide-react";
import { strings } from "../consts/strings";
import { Formats } from "../features/formats/index";
import { Inspection } from "../features/inspection/index";
import { JobComparison } from "../features/inspection/jobComparison";
import { RunReceipt } from "../features/models/RunReceipt";
import { Models } from "../features/models/index";
import { EvidencePanel } from "../features/research";
import { SituationLibrary } from "../features/situations";
import { Showcase } from "./Showcase";

import type { ClassicDesk } from "./useClassicDesk";
export function ClassicInspector({ desk }: { desk: ClassicDesk }) {
  const {
    DEFAULT_MODEL,
    t,
    situations,
    runs,
    activeRun,
    situation,
    setSituation,
    message,
    comparison,
    model,
    setModel,
    tool,
    setTool,
    panel,
    setPanel,
    setEditingSituation,
    guidanceRun,
    setGuidanceRun,
    previewPending,
    busy,
    setNotice,
    profile,
    currentText,
    updateDraft,
    preview,
    openHistory,
    openByID,
  } = desk;
  return (
    <aside
      className={`studio-inspector ${panel ? "inspector-open" : ""} ${panel === "tools" ? "tools-open" : panel === "showcase" ? "tools-open showcase-open" : ""}`}
      aria-label={t(strings.workspace.writingContext)}
    >
      <div className="inspector-heading">
        <div>
          <span className="eyebrow">{t(strings.workspace.atAGlance)}</span>
          <h2>
            {panel === "situations"
              ? t(strings.workspace.situations)
              : panel === "showcase"
                ? t(strings.showcase.library)
                : panel === "history"
                  ? t(strings.workspace.yourHistory)
                  : panel === "guidance"
                    ? t(strings.workspace.writingGuidance)
                    : panel === "tools"
                      ? t(strings.workspace.toolsHeading)
                      : t(strings.workspace.studioNotes)}
          </h2>
        </div>
        <button
          hidden={!panel}
          className="icon-button inspector-close"
          onClick={() => setPanel(null)}
          aria-label={t(strings.workspace.closePanel)}
        >
          <X size={17} />
        </button>
      </div>
      {panel === "situations" ? (
        <SituationLibrary
          situations={situations}
          situation={situation}
          edit={setEditingSituation}
          choose={(id) => {
            setSituation(id);
            setPanel(null);
          }}
        />
      ) : panel === "showcase" ? (
        <Showcase back={() => setPanel("history")} />
      ) : panel === "history" ? (
        <div className="inspector-content">
          <button
            className="showcase-action"
            onClick={() => setPanel("showcase")}
          >
            <BookOpen size={15} /> {t(strings.showcase.library)}
          </button>
          <p className="inspector-intro">
            {t(strings.workspace.savedDraftsAndWritingRunsNewestFirst)}{" "}
          </p>
          {runs.length ? (
            runs.map((run) => (
              <button
                key={run.id}
                className="history-row"
                disabled={busy}
                onClick={() => void openHistory(run)}
              >
                <span className={`history-status ${run.status}`} />
                <span>
                  <b>{run.request.message || "Manual draft"}</b>
                  <small>
                    {new Date(run.createdAt).toLocaleString()} · {run.status} ·{" "}
                    {run.request.model ?? DEFAULT_MODEL}
                  </small>
                  <small>
                    {run.request.mode ?? "completion"}
                    {run.request.research ? " · research" : ""}
                    {run.request.localOnly ? " · local only" : ""} ·{" "}
                    {run.request.count ?? 2} {t(strings.workspace.drafts)}{" "}
                    {run.request.materialFrom &&
                      " · " +
                        t(strings.workspace.materialSnapshot) +
                        " " +
                        run.request.materialFrom.slice(0, 8)}
                  </small>
                </span>
                <ChevronDown size={15} />
              </button>
            ))
          ) : (
            <div className="empty-note">
              {t(strings.workspace.nothingSavedYetYourNextDraftWill)}{" "}
            </div>
          )}
        </div>
      ) : panel === "guidance" ? (
        <div className="inspector-content guidance-content">
          {guidanceRun?.situation && <h3>{guidanceRun.situation.title}</h3>}
          {guidanceRun?.timing && (
            <p>
              {guidanceRun.timing.targetWords} {t(strings.workspace.wordsLabel)}{" "}
              · {guidanceRun.timing.wordsPerMinute}{" "}
              {t(strings.workspace.paceLabel)} · {guidanceRun.timing.minWords}–
              {guidanceRun.timing.maxWords} {t(strings.workspace.wordRange)}
            </p>
          )}
          {guidanceRun?.voiceVersions?.map((v) => (
            <p key={v.key}>
              {t(strings.workspace.voiceTitle)} · {v.key}
              {" · "}
              {v.version}
            </p>
          ))}
          {guidanceRun && <RunReceipt run={guidanceRun} />}
          {guidanceRun?.model && !guidanceRun.steps?.length && (
            <p>
              {t(strings.workspace.generatedWith)} {guidanceRun.model}
            </p>
          )}
          {guidanceRun?.error && <p role="alert">{guidanceRun.error}</p>}
          <p className="inspector-intro">
            {t(strings.workspace.aPreviewOfTheNotesShapingThis)}{" "}
          </p>
          {previewPending && (
            <p className="empty-note" role="status">
              {t(
                strings.workspace
                  .resolvingSituationGuidanceYourWritingCanvasStays,
              )}{" "}
            </p>
          )}
          {guidanceRun?.guidance?.length ? (
            <ul>
              {guidanceRun.guidance.map((line, index) => (
                <li key={index}>{line}</li>
              ))}
            </ul>
          ) : (
            !previewPending && (
              <div className="empty-note">
                {t(strings.workspace.noSpecificGuidanceWasReturnedForThis)}{" "}
              </div>
            )
          )}
          {guidanceRun && (
            <EvidencePanel
              run={guidanceRun}
              onResume={
                !busy &&
                guidanceRun.id === activeRun?.id &&
                guidanceRun.status === "failed" &&
                currentText === (guidanceRun.request.draft ?? "")
                  ? (id) => void openByID(id)
                  : undefined
              }
            />
          )}
          <button
            className="panel-action"
            onClick={() => setPanel("situations")}
          >
            {t(strings.workspace.editSituation)} <ChevronDown size={15} />
          </button>
        </div>
      ) : panel === "tools" ? (
        <div className="inspector-content tools-content">
          <div className="tool-tabs">
            {(["review", "files", "models"] as const).map((id) => (
              <button
                key={id}
                aria-pressed={tool === id}
                onClick={() => setTool(id)}
              >
                {
                  {
                    review: t(strings.workspace.readerView),
                    files: t(strings.workspace.pdfWord),
                    models: t(strings.workspace.modelsCorpora),
                  }[id]
                }
              </button>
            ))}
          </div>
          <JobComparison.Provider value={comparison}>
            {tool === "review" ? (
              <Inspection text={currentText} situation={profile} />
            ) : tool === "files" ? (
              <Formats
                situation={profile}
                text={currentText}
                onChange={updateDraft}
              />
            ) : (
              <Models model={model} onChange={setModel} />
            )}
          </JobComparison.Provider>
          <button
            className="panel-action"
            onClick={() => {
              const file = new Blob([currentText], {
                type: "text/plain;charset=utf-8",
              });
              const link = document.createElement("a");
              link.href = URL.createObjectURL(file);
              link.download = "prose-studio-draft.txt";
              link.click();
              URL.revokeObjectURL(link.href);
              setNotice("Draft exported as a text file.");
            }}
            disabled={!currentText}
          >
            {t(strings.workspace.downloadDraft)} <ArrowDownToLine size={15} />
          </button>
        </div>
      ) : (
        <div className="inspector-content">
          <p className="inspector-intro">
            {t(strings.workspace.chooseAReusableBriefOrLetThe)}{" "}
          </p>
          <button
            className="new-situation"
            onClick={() => setPanel("situations")}
          >
            <Library size={16} /> {t(strings.workspace.browseSituations)}{" "}
          </button>
          {situations
            .filter((v) => v.pinned)
            .map((item) => (
              <button
                className="history-row quick-situation"
                key={item.id}
                onClick={() => setSituation(item.id ?? "")}
              >
                <BookOpen size={15} />
                {item.title}
              </button>
            ))}
          {activeRun?.guidance && (
            <button
              className="history-row"
              onClick={() => {
                setGuidanceRun(activeRun);
                setPanel("guidance");
              }}
            >
              {t(strings.workspace.viewRunGuidanceAndSources)}{" "}
            </button>
          )}
          <button
            className="history-row"
            disabled={busy || previewPending || !message.trim()}
            onClick={() => void preview()}
          >
            <FlaskConical size={16} />
            <span>
              <b>{t(strings.workspace.previewTheGuidance)}</b>
              <small>
                {t(strings.workspace.seeTheInstructionsBeforeYouWrite)}
              </small>
            </span>
          </button>
          <button className="history-row" onClick={() => setPanel("tools")}>
            <ArrowDownToLine size={16} />
            <span>
              <b>{t(strings.workspace.reviewAndExport)}</b>
              <small>{t(strings.workspace.formatsInspectionAndDownload)}</small>
            </span>
          </button>
        </div>
      )}
      <div className="inspector-foot">
        <span className="live-dot" /> {situations.length}{" "}
        {t(strings.workspace.situationsLabel)} {runs.length}{" "}
        {t(strings.workspace.recentRuns)}{" "}
      </div>
    </aside>
  );
}
