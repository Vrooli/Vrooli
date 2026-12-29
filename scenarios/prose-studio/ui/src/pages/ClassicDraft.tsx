import { X } from "lucide-react";
import { strings } from "../consts/strings";
import { DraftEditor } from "../features/formats/DraftEditor";
import { ClaimNotes } from "../features/material";
import { ApplicationLinks } from "../features/material/ApplicationLinks";
import { RevisionActions } from "../features/material/RevisionActions";
import { RunReceipt } from "../features/models/RunReceipt";
import { ClaimSourceComparison } from "../features/research/ClaimSourceComparison";

import type { ClassicDesk } from "./useClassicDesk";
export function ClassicDraft({ desk }: { desk: ClassicDesk }) {
  const {
    t,
    activeRun,
    selection,
    activeDraft,
    setActiveDraft,
    setPanel,
    setGuidanceRun,
    busy,
    profile,
    pace,
    selectedPhrase,
    setSelectedPhrase,
    currentText,
    words,
    spokenSeconds,
    updateDraft,
    version,
    revise,
  } = desk;
  return (
    <section
      className="draft-area"
      aria-label={t(strings.workspace.draftsLabel)}
    >
      <div className="draft-heading">
        <div className="draft-title">
          <span className="step-number">02</span>
          <div>
            <span className="section-kicker">
              {t(strings.workspace.draftsLabel)}
            </span>
            <span className="section-caption">
              {t(strings.workspace.compareVersionsOrEditTheTextDirectly)}{" "}
            </span>
          </div>
        </div>
        <div
          className="draft-tabs"
          role="tablist"
          aria-label={t(strings.workspace.draftVersions)}
        >
          {[0, 1].map((index) => (
            <button
              key={index}
              role="tab"
              aria-selected={activeDraft === index}
              className={
                activeDraft === index ? "draft-tab selected" : "draft-tab"
              }
              onClick={() => setActiveDraft(index)}
            >
              <span className={`draft-tab-dot dot-${index}`} />
              {index === 0
                ? t(strings.workspace.firstTake)
                : t(strings.workspace.alternate)}
            </button>
          ))}
        </div>
      </div>
      {activeRun?.status === "running" && activeRun.timing?.plannedBeats && (
        <label className="beat-progress" role="status">
          {t(strings.workspace.scriptBeats)} {activeRun.timing.completedBeats}/
          {activeRun.timing.plannedBeats}
          <progress
            value={activeRun.timing.completedBeats}
            max={activeRun.timing.plannedBeats}
          />
        </label>
      )}
      <div className="editor-frame">
        <div className="editor-toolbar">
          <div className="editor-meta">
            <span className="editor-status">
              <span className="status-dot" />
              {busy
                ? "Working on it"
                : currentText
                  ? "In progress"
                  : "Your page"}
            </span>
            <span className="meta-divider">·</span>
            <span>
              {words} {t(strings.workspace.wordsLabel)}
            </span>
            <span className="meta-divider">·</span>
            <span>
              {pace ? (
                <>
                  {Math.floor(spokenSeconds / 60)}:
                  {String(spokenSeconds % 60).padStart(2, "0")}{" "}
                  {t(strings.workspace.spokenTime)}
                </>
              ) : (
                <>
                  {Math.max(1, Math.ceil(words / 220))}{" "}
                  {t(strings.workspace.minRead)}
                </>
              )}
            </span>
          </div>
          <button
            className="quiet-button"
            onClick={() => updateDraft("")}
            disabled={!currentText}
            aria-label={t(strings.workspace.clearThisDraft)}
          >
            <X size={15} />
          </button>
        </div>
        <DraftEditor
          draft={activeDraft}
          text={currentText}
          disabled={busy}
          onChange={updateDraft}
          onSelection={(value) =>
            setSelectedPhrase({ source: currentText, value })
          }
          resume={profile === "resume"}
          label={
            activeDraft === 0
              ? t(strings.workspace.editFirstDraft)
              : t(strings.workspace.editSecondDraft)
          }
        />
        {activeRun?.status === "done" && !!activeRun.drafts?.length && (
          <RevisionActions
            key={activeRun.id + ":" + String(activeDraft)}
            run={activeRun}
            version={version}
            disabled={busy || !currentText.trim()}
            text={currentText}
            selection={
              currentText === selectedPhrase.source ? selectedPhrase.value : ""
            }
            submit={(instruction, passage) => void revise(instruction, passage)}
          />
        )}
        {activeRun?.status === "done" &&
          !!activeRun.drafts?.length &&
          activeRun.material?.opening && (
            <ApplicationLinks id={activeRun.id} run />
          )}
        {activeRun && <RunReceipt run={activeRun} />}
        {activeRun?.status === "done" && !!activeRun.drafts?.length && (
          <ClaimSourceComparison
            draft={currentText}
            message={activeRun.request.message}
            context={activeRun.request.context}
            onViewSources={
              activeRun.evidence || activeRun.sources?.length
                ? () => {
                    setGuidanceRun(activeRun);
                    setPanel("guidance");
                  }
                : undefined
            }
          />
        )}
        {activeRun?.material && (
          <ClaimNotes
            run={activeRun}
            index={activeDraft}
            text={currentText}
            selection={selection}
          />
        )}
        <div className="editor-footer">
          <span>{t(strings.workspace.changesStayHereUntilYouSave)}</span>
          <span className="autosave-indicator">
            <span /> {t(strings.workspace.localEdits)}{" "}
          </span>
        </div>
      </div>
    </section>
  );
}
