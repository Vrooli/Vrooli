import { Link } from "react-router-dom";
import {
  ArrowDownToLine,
  Clock3,
  FilePlus2,
  FlaskConical,
  History,
  Library,
  LoaderCircle,
  PenLine,
  Save,
  Settings2,
  Sparkles,
} from "lucide-react";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import type { Application } from "../features/material/application";
import { SituationDialog } from "../features/situations";

import { ClassicBrief } from "./ClassicBrief";
import { ClassicDraft } from "./ClassicDraft";
import { ClassicInspector } from "./ClassicInspector";
import { useClassicDesk } from "./useClassicDesk";
export function WritingStudioPage({
  application,
  onNewPage,
}: { application?: Application; onNewPage?: () => void } = {}) {
  const desk = useClassicDesk({ application, onNewPage });
  const {
    t,
    runs,
    message,
    comparison,
    setPanel,
    editingSituation,
    setEditingSituation,
    previewPending,
    busy,
    notice,
    error,
    setError,
    selectedSituation,
    currentText,
    generate,
    preview,
    saveDraft,
    saveSituation,
    resetPage,
  } = desk;
  return (
    <main
      className="studio"
      data-testid={selectors.pages.classic}
      aria-label={t(strings.workspace.proseStudioWritingWorkspace)}
    >
      <header className="studio-topbar">
        <Link
          className="studio-brand"
          to="/"
          data-testid={selectors.app.title}
          aria-label={t(strings.workspace.proseStudioHome)}
        >
          <span className="brand-glyph">
            <PenLine size={17} />
          </span>
          <span>
            {t(strings.workspace.prose)}
            <span className="brand-light">{t(strings.workspace.studio)}</span>
          </span>
        </Link>
        <div className="topbar-center">
          <span className="live-dot" /> {t(strings.workspace.workspace)}{" "}
          <span className="topbar-divider">/</span>{" "}
          {t(strings.workspace.newDraft)}{" "}
        </div>
        <div className="topbar-actions">
          <button
            className="icon-button topbar-history"
            onClick={() => setPanel("history")}
            aria-label={t(strings.workspace.openHistory)}
          >
            <History size={18} />
          </button>
          <button
            className="topbar-save"
            onClick={() => void saveDraft()}
            disabled={busy}
          >
            <Save size={15} /> {t(strings.workspace.saveDraft)}{" "}
          </button>
          <span
            className="avatar"
            aria-label={t(strings.workspace.yourWorkspace)}
          >
            {t(strings.workspace.w)}{" "}
          </span>
        </div>
      </header>
      <div className="studio-body">
        <aside
          className="studio-rail"
          aria-label={t(strings.workspace.workspaceTools)}
        >
          <button
            onClick={() => setPanel(null)}
            className="rail-button rail-active"
            aria-label={t(strings.workspace.writingWorkspace)}
          >
            <PenLine size={19} />
          </button>
          <button
            className="rail-button"
            onClick={() => setPanel("situations")}
            aria-label={t(strings.workspace.situationLibraryLabel)}
          >
            <Library size={19} />
          </button>
          <button
            className="rail-button"
            onClick={() => setPanel("history")}
            aria-label={t(strings.workspace.draftHistory)}
          >
            <Clock3 size={19} />
          </button>
          <div className="rail-spacer" />
          <button
            className="rail-button"
            onClick={() => setPanel("tools")}
            aria-label={t(strings.workspace.exportAndInspectionTools)}
          >
            <Settings2 size={19} />
          </button>
        </aside>
        <section className="workspace-main">
          <div className="workspace-heading">
            <div>
              <div className="eyebrow">
                <span className="eyebrow-mark" />{" "}
                {t(strings.workspace.yourWritingDesk)}{" "}
              </div>
              <h1>
                {selectedSituation?.title ?? t(strings.workspace.newDraft)}
              </h1>
              {comparison.opening && (
                <p className="break-words">
                  <strong>
                    {comparison.opening.title} · {comparison.opening.company}
                  </strong>
                </p>
              )}
              <p>
                {selectedSituation?.description ??
                  t(strings.workspace.startBrief)}
              </p>
            </div>
            <button className="text-action" disabled={busy} onClick={resetPage}>
              <FilePlus2 size={16} /> {t(strings.workspace.newPage)}{" "}
            </button>
          </div>

          <ClassicBrief desk={desk} />
          <ClassicDraft desk={desk} />

          {(error || notice) && (
            <div
              className={
                error
                  ? "inline-message error-message"
                  : "inline-message success-message"
              }
              role={error ? "alert" : "status"}
            >
              {error || notice}
              {error && (
                <button onClick={() => setError("")}>
                  {t(strings.workspace.dismiss)}
                </button>
              )}
            </div>
          )}

          <section className="lower-row">
            <div className="lower-copy">
              <span className="step-number">03</span>
              <div>
                <span className="section-kicker">
                  {t(strings.workspace.keepTheThread)}
                </span>
                <span className="section-caption">
                  {t(strings.workspace.shapeTheVoiceSeeWhatInformedIt)}{" "}
                </span>
              </div>
            </div>
            <div className="lower-actions">
              <button
                disabled={busy || previewPending || !message.trim()}
                onClick={() => void preview()}
              >
                <FlaskConical size={15} />{" "}
                {t(strings.workspace.previewGuidance)}{" "}
              </button>
              <button onClick={() => setPanel("history")}>
                <History size={15} /> {t(strings.workspace.recentWriting)}{" "}
                <span className="count-badge">{runs.length}</span>
              </button>
              <button onClick={() => setPanel("situations")}>
                <Library size={15} /> {t(strings.workspace.situations)}{" "}
              </button>
              <button onClick={() => setPanel("tools")}>
                <ArrowDownToLine size={15} />{" "}
                {t(strings.workspace.exportReview)}{" "}
              </button>
            </div>
          </section>
          <div className="legacy-links">
            <span>{t(strings.workspace.moreInProseStudio)}</span>
            <Link to="/overview">{t(strings.workspace.overview)}</Link>
            <Link to="/variation">{t(strings.workspace.variationBoard)}</Link>
            <Link to="/document">{t(strings.workspace.documents)}</Link>
            <Link to="/styles">{t(strings.workspace.styleLibrary)}</Link>
            <Link to="/declarations">{t(strings.workspace.declarations)}</Link>
            <Link to="/settings">{t(strings.workspace.settings)}</Link>
            <Link to="/jobs">{t(strings.workspace.jobReadiness)}</Link>
          </div>
        </section>

        <ClassicInspector desk={desk} />
      </div>
      {editingSituation && (
        <SituationDialog
          initial={editingSituation}
          onClose={() => setEditingSituation(undefined)}
          onSave={saveSituation}
        />
      )}
      <div className="mobile-actionbar">
        <button
          onClick={() => setPanel("situations")}
          aria-label={t(strings.workspace.situations)}
        >
          <Library size={18} />
        </button>
        <button
          onClick={() => setPanel("history")}
          aria-label={t(strings.workspace.history)}
        >
          <History size={18} />
        </button>
        <button
          className="mobile-generate"
          onClick={() => void generate()}
          disabled={busy || !message.trim()}
        >
          {busy ? (
            <LoaderCircle className="spin" size={18} />
          ) : (
            <Sparkles size={18} />
          )}{" "}
          {busy
            ? t(strings.workspace.writingProgress)
            : t(strings.workspace.write)}
        </button>
        <button
          onClick={() => void saveDraft()}
          disabled={busy || !currentText}
          aria-label={t(strings.workspace.saveDraft)}
        >
          <Save size={18} />
        </button>
        <button
          onClick={() => setPanel("tools")}
          aria-label={t(strings.workspace.reviewAndExport)}
        >
          <ArrowDownToLine size={18} />
        </button>
      </div>
    </main>
  );
}
