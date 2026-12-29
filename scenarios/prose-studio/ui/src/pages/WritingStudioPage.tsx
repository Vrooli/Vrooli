/* eslint-disable no-restricted-syntax -- Context entry copy is scoped to this page; the shared string registry is outside this change. */
import { Showcase } from "./Showcase";
import { ApplicationLinks } from "../features/material/ApplicationLinks";
import { SavedMaterial } from "../features/material/SavedMaterial";
import { RunReceipt } from "../features/models/RunReceipt";
import { RevisionActions } from "../features/material/RevisionActions";
import type { Application } from "../features/material/application";
import { VoiceLibrary } from "../features/voices";
import { SituationDialog, SituationLibrary } from "../features/situations";
import { DraftEditor } from "../features/formats/DraftEditor";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowDownToLine,
  BookOpen,
  ChevronDown,
  Clock3,
  Command,
  FilePlus2,
  FlaskConical,
  History,
  Library,
  LoaderCircle,
  PenLine,
  Save,
  Settings2,
  Sparkles,
  WandSparkles,
  X,
} from "lucide-react";
import {
  studioApi,
  type Run,
  type BrowserSource,
  type Situation,
  type WriteRequest,
  type WritingSelection,
} from "../api/studio";
import { selectors } from "../consts/selectors";
import { Formats } from "../features/formats/index";
import { BrowserSources } from "../features/research/BrowserSources";
import { EvidencePanel, ResearchFields } from "../features/research";
import { ClaimSourceComparison } from "../features/research/ClaimSourceComparison";
import { WritingMaterials, ClaimNotes } from "../features/material";
import { Models } from "../features/models/index";
import {
  JobComparison,
  useJobComparison,
} from "../features/inspection/jobComparison";
import { Inspection } from "../features/inspection/index";
import { readerText } from "../features/inspection/client";

const DEFAULT_MODEL = "write.default";
type SidePanel = "showcase" | "situations" | "history" | "guidance" | "tools" | null;

export function WritingStudioPage({
  application,
  onNewPage,
}: { application?: Application; onNewPage?: () => void } = {}) {
  const { t } = useTranslation();
  const [situations, setSituations] = useState<Situation[]>([]);
  const [runs, setRuns] = useState<Run[]>([]);
  const [activeRun, setActiveRun] = useState<Run>();
  const [situation, setSituation] = useState<string>(
    application?.situation ?? "",
  );
  const [message, setMessage] = useState(() =>
    application
      ? t(
          application.text
            ? strings.workspace.reviseApplication
            : application.situation === "resume"
              ? strings.workspace.resumeBrief
              : strings.workspace.letterBrief,
        )
      : "",
  );
  const comparison = useJobComparison(application?.opening);
  const { syncOpening } = comparison;
  const [selection, setSelection] = useState<WritingSelection>(
    application?.snapshot
      ? { materialFrom: application.snapshot.id }
      : {
          openingId: application?.opening?.id,
          factIds: application?.factIds,
        },
  );
  const [voice, setVoice] = useState("");
  const [voiceOpen, setVoiceOpen] = useState(false);
  const [context, setContext] = useState("");
  const [contextOpen, setContextOpen] = useState(false);
  const [importingContext, setImportingContext] = useState(false);
  const [contextImportStatus, setContextImportStatus] = useState("");
  const contextImportVersion = useRef(0);
  const [drafts, setDrafts] = useState([application?.text ?? "", ""]);
  const [activeDraft, setActiveDraft] = useState(0);
  const [model, setModel] = useState<string>(DEFAULT_MODEL);
  const [mode, setMode] = useState<"completion" | "agent">("completion");
  const [researchQuery, setResearchQuery] = useState("");
  const [browserSources, setBrowserSources] = useState<BrowserSource[]>([]);
  const [sourceURLs, setSourceURLs] = useState("");
  const [exactSources, setExactSources] = useState(false);
  const [research, setResearch] = useState(!application);
  const [freedom, setFreedom] = useState("adaptive");
  const [localOnly, setLocalOnly] = useState(!!application);
  const [tool, setTool] = useState<"review" | "files" | "models">("review");
  const [panel, setPanel] = useState<SidePanel>(null);
  const [editingSituation, setEditingSituation] = useState<Situation>();
  const [guidanceRun, setGuidanceRun] = useState<Run>();
  const [previewPending, setPreviewPending] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const selectedSituation = situations.find((item) => item.id === situation);
  const resolved = selectedSituation ?? activeRun?.situation;
  const profile = resolved?.readerProfile || resolved?.id || "";
  const pace = resolved?.wordsPerMinute;
  const [selectedPhrase, setSelectedPhrase] = useState({
    source: "",
    value: "",
  });
  const currentText = drafts[activeDraft] ?? "";
  const words = useMemo(
    () => (currentText.trim() ? currentText.trim().split(/\s+/).length : 0),
    [currentText],
  );

  const spokenSeconds = pace
    ? Math.round(
        ((currentText
          .split("\n\nProduction note — sources consulted")[0]
          ?.match(/\S+/g)?.length ?? 0) *
          60) /
          pace,
      )
    : 0;
  const refresh = useCallback(async () => {
    try {
      const [nextSituations, nextRuns] = await Promise.all([
        studioApi.situations(),
        studioApi.runs(),
      ]);
      setSituations(nextSituations);
      setRuns(nextRuns);
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Could not load your studio library.",
      );
    }
  }, []);
  useEffect(() => {
    void refresh();
  }, [refresh]);

  useEffect(() => {
    if (!activeRun || !["queued", "running"].includes(activeRun.status)) return;
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const next = await studioApi.run(activeRun.id);
          setActiveRun(next);
          if (next.status === "done") {
            syncOpening(next.material?.opening);
            setDrafts([
              next.drafts?.[0] ?? "",
              next.drafts?.[1] ?? next.drafts?.[0] ?? "",
            ]);
            setActiveDraft(0);
            setBusy(false);
            setNotice(t(strings.workspace.draftsReady));
            void refresh();
          } else if (next.status === "failed") {
            setBusy(false);
            if (next.evidence?.recovery?.length) {
              setGuidanceRun(next);
              setPanel("guidance");
            }
            setError(
              next.error ||
                "Generation did not finish. Your previous draft is still here.",
            );
          }
        } catch (cause) {
          setBusy(false);
          setError(
            cause instanceof Error
              ? cause.message
              : "Could not check generation status.",
          );
        }
      })();
    }, 800);
    return () => window.clearTimeout(timer);
  }, [activeRun, refresh, syncOpening, t]);

  useEffect(() => {
    if (
      !previewPending ||
      !guidanceRun ||
      !["queued", "running"].includes(guidanceRun.status)
    )
      return;
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const next = await studioApi.run(guidanceRun.id);
          setGuidanceRun(next);
          if (next.status === "done") {
            setPreviewPending(false);
            setNotice(t(strings.workspace.previewReady));
          }
          if (next.status === "failed") {
            setPreviewPending(false);
            setError(
              next.error ||
                "Guidance preview failed. Your draft is still here.",
            );
          }
        } catch (cause) {
          setPreviewPending(false);
          setError(
            cause instanceof Error
              ? cause.message
              : "Could not check guidance preview status.",
          );
        }
      })();
    }, 800);
    return () => window.clearTimeout(timer);
  }, [guidanceRun, previewPending, t]);

  function addBrowserSource() {
    const url = "";
    setBrowserSources([
      ...browserSources,
      { url, retrievedAt: new Date().toISOString(), excerpt: "" },
    ]);
    requestAnimationFrame(() => {
      const fields = document.querySelectorAll<HTMLTextAreaElement>(
        "#browser-sources textarea",
      );
      fields[fields.length - 1]?.focus();
    });
  }
  const requestBody = (): WriteRequest => ({
    ...selection,
    ...(voice ? { voice } : {}),
    ...(browserSources.length ? { browserSources } : {}),
    message,
    ...(situation ? { situation } : {}),
    ...(currentText ? { draft: currentText } : {}),
    ...(context.trim() ? { context } : {}),
    model,
    localOnly,
    creativeFreedom: freedom,
    research: research && !!(exactSources ? sourceURLs.trim() : researchQuery.trim()),
    ...(research && exactSources
      ? {
          sourceUrls: sourceURLs
            .split("\n")
            .map((url) => url.trim())
            .filter(Boolean),
        }
      : {}),
    ...(research && !exactSources && researchQuery.trim()
      ? { researchQuery: researchQuery.trim() }
      : {}),
    count: 2,
    mode,
  });
  const updateDraft = (value: string) =>
    setDrafts((previous) =>
      previous.map((draft, index) => (index === activeDraft ? value : draft)),
    );
  const generate = async () => {
    if (research && !exactSources && !researchQuery.trim()) {
      setError(t(strings.workspace.queryHint));
      return;
    }
    if (research && exactSources && !sourceURLs.trim()) {
      setError(t(strings.workspace.addSource));
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const run = await studioApi.write(requestBody());
      setActiveRun(run);
      if (run.status === "done") {
        syncOpening(run.material?.opening);
        setDrafts([
          run.drafts?.[0] ?? "",
          run.drafts?.[1] ?? run.drafts?.[0] ?? "",
        ]);
        setBusy(false);
        setNotice(t(strings.workspace.draftsReady));
        void refresh();
      }
    } catch (cause) {
      setBusy(false);
      setError(
        cause instanceof Error
          ? cause.message
          : "Could not start generation. Your draft is safe.",
      );
    }
  };
  const preview = async () => {
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await studioApi.write({ ...requestBody(), preview: true });
      setGuidanceRun(result);
      setPreviewPending(["queued", "running"].includes(result.status));
      setPanel("guidance");
      if (result.status === "done")
        setNotice(t(strings.workspace.previewReady));
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Could not preview guidance.",
      );
    } finally {
      setBusy(false);
    }
  };
  const saveDraft = async () => {
    if (!currentText.trim()) {
      setError("Add some text before saving this draft.");
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const run = await studioApi.save({
        ...requestBody(),
        draft: currentText,
      });
      setActiveRun(run);
      syncOpening(run.material?.opening);
      setNotice(t(strings.workspace.draftSaved));
      await refresh();
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Could not save. Your draft is still here.",
      );
    } finally {
      setBusy(false);
    }
  };
  const saveSituation = async (item: Situation) => {
    setError("");
    try {
      const saved = await studioApi.saveSituation(item);
      await refresh();
      setSituation(saved.id ?? "");
      setEditingSituation(undefined);
      setNotice("Situation saved to your library.");
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Could not save this situation.",
      );
    }
  };
  const loadRun = (run: Run) => {
    if (run.request.preview) {
      setGuidanceRun(run);
      setPreviewPending(["queued", "running"].includes(run.status));
      setPanel("guidance");
      return;
    }
    setActiveDraft(0);
    setBusy(["queued", "running"].includes(run.status));
    setError(run.error ?? "");
    setActiveRun(run);
    setDrafts([
      run.drafts?.[0] ?? run.request.draft ?? "",
      run.drafts?.[1] ?? run.drafts?.[0] ?? "",
    ]);
    setMessage(run.request.message);
    setVoice(run.request.voice ?? "");
    setVoiceOpen(false);
    contextImportVersion.current++;
    setImportingContext(false);
    setContextImportStatus("");
    setContext(run.request.context ?? "");
    setContextOpen(!!run.request.context);
    comparison.choose(run.material?.opening);
    setSelection({
      materialFrom: run.request.materialFrom,
      openingId: run.request.openingId,
      factIds: run.request.factIds,
    });
    setSituation(run.request.situation ?? "");
    setModel(run.request.model ?? DEFAULT_MODEL);
    setMode(run.request.mode ?? "completion");
    setFreedom(run.request.creativeFreedom ?? "adaptive");
    setResearch(run.request.research ?? false);
    setResearchQuery(run.request.researchQuery ?? "");
    setBrowserSources(run.request.browserSources ?? []);
    setSourceURLs(run.request.sourceUrls?.join("\n") ?? "");
    setExactSources(!!run.request.sourceUrls?.length);
    setLocalOnly(run.request.localOnly ?? false);
    setPanel(null);
    setNotice(
      "Opened a saved run with its original options. Edit freely, then save a new history entry.",
    );
  };

  async function openHistory(entry: Run) {
    if (!entry.summary) {
      loadRun(entry);
      return;
    }
    return openByID(entry.id);
  }

  async function openByID(id: string) {
    setBusy(true);
    setError("");
    try {
      const full = await studioApi.run(id);
      if (full.summary || full.id !== id)
        throw new Error(t(strings.workspace.historyUnavailable));
      setBusy(false);
      loadRun(full);
    } catch (reason) {
      setBusy(false);
      setError(
        reason instanceof Error
          ? reason.message
          : t(strings.workspace.historyUnavailable),
      );
      setPanel(null);
    }
  }

  const version =
    activeRun?.drafts?.[activeDraft] !== undefined ? activeDraft + 1 : 1;
  async function revise(instruction?: string, passage?: string) {
    if (!activeRun || busy || !currentText.trim()) return;
    setBusy(true);
    setError("");
    setNotice("");
    const request = {
      revisionOf: activeRun.id,
      ...(passage ? { passage } : {}),
      version,
      draft: currentText,
      message: instruction ?? "",
    };
    try {
      const next = instruction
        ? await studioApi.write({ ...request, count: 2 })
        : await studioApi.save(request);
      loadRun(next);
      setNotice(
        instruction
          ? t(strings.workspace.revising)
          : t(strings.workspace.draftSaved),
      );
      if (next.status === "done") void refresh();
    } catch (reason) {
      setBusy(false);
      setError(
        reason instanceof Error
          ? reason.message
          : t(strings.workspace.revisionFailed),
      );
    }
  }

  return (
    <main
      className="studio"
      data-testid={selectors.pages.dashboard}
      aria-label={t(strings.workspace.proseStudioWritingWorkspace)}
    >
      <header className="studio-topbar">
        <a
          className="studio-brand"
          href="/"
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
        </a>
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
            <button
              className="text-action"
              disabled={busy}
              onClick={() => {
                if (onNewPage) return onNewPage();
                setMessage("");
                setResearch(!application);
                setLocalOnly(!!application);
                setFreedom("adaptive");
                setExactSources(false);
                setResearchQuery("");
                setSourceURLs("");
                setBrowserSources([]);
                contextImportVersion.current++;
                setImportingContext(false);
                setContextImportStatus("");
                setContextOpen(false);
                setContext("");
                setVoice("");
                setVoiceOpen(false);
                comparison.choose();
                setSelection({});
                setSituation("");
                setActiveDraft(0);
                setGuidanceRun(undefined);
                setError("");
                setPanel(null);
                setDrafts(["", ""]);
                setActiveRun(undefined);
                setNotice("Fresh page, ready when you are.");
              }}
            >
              <FilePlus2 size={16} /> {t(strings.workspace.newPage)}{" "}
            </button>
          </div>

          <section
            className="brief-strip"
            aria-label={t(strings.workspace.briefAndContext)}
          >
            <div className="brief-heading">
              <span className="step-number">01</span>
              <div>
                <span className="section-kicker">
                  {t(strings.workspace.theBrief)}
                </span>
                <span className="section-caption">
                  {t(strings.workspace.audienceGoalAndLength)}{" "}
                </span>
              </div>
            </div>
            <textarea
              className="brief-input"
              value={message}
              onKeyDown={(e) => {
                if (
                  (e.metaKey || e.ctrlKey) &&
                  e.key === "Enter" &&
                  !busy &&
                  !importingContext &&
                  message.trim()
                ) {
                  e.preventDefault();
                  void generate();
                }
              }}
              onChange={(e) => setMessage(e.target.value)}
              placeholder={
                selectedSituation?.examples[0] ||
                t(strings.workspace.exampleEmail)
              }
              rows={2}
              aria-label={t(strings.workspace.writingBrief)}
            />
            <div className="context-entry">
              <details
                open={voiceOpen}
                onToggle={(e) => setVoiceOpen(e.currentTarget.open)}
              >
                <summary>
                  {t(strings.workspace.voiceTitle)}
                  {voice && <strong> · {voice}</strong>}
                </summary>
                {voiceOpen && (
                  <VoiceLibrary
                    value={voice}
                    draft={currentText}
                    disabled={busy}
                    change={(key) => {
                      setVoice(key);
                      if (key) {
                        setResearch(false);
                        setLocalOnly(true);
                      }
                    }}
                  />
                )}
              </details>
            </div>
            {selection.materialFrom ? (
              <SavedMaterial
                source={selection.materialFrom}
                material={
                  activeRun?.request.materialFrom === selection.materialFrom
                    ? activeRun.material
                    : application?.snapshot?.material
                }
                disabled={busy}
                change={() => {
                  setSelection({});
                  comparison.choose();
                }}
              />
            ) : (
              <WritingMaterials
                selection={selection}
                disabled={busy}
                onOpening={comparison.choose}
                onChange={setSelection}
                localOnly={localOnly}
              />
            )}
            <div className="context-entry context-material">
              <details open={contextOpen} onToggle={(e) => setContextOpen(e.currentTarget.open)}>
                <summary>{t(strings.workspace.backgroundAndSourceMaterial)} <span> · {context.trim() ? "added" : "optional"}</span></summary>
                <p>Give the writer facts, source material, or constraints. Paste the relevant text from a link; a link alone is not source material. Use the prompts if they help, or write freely.</p>
                <div className="context-prompts" aria-label="Optional context prompts">
                  {[
                    ["Audience", "Who is this for?"],
                    ["Key facts", "What facts should the writer use?"],
                    ["Constraints", "What should the writer include or avoid?"],
                    ["Examples", "What example or source should guide the writing?"],
                  ].map(([label, hint]) => (
                    <button type="button" key={label} title={hint} onClick={() => {
                      setContext((previous) => `${previous}${previous.trim() ? "\n\n" : ""}${label}: `);
                      document.getElementById("writing-context-material")?.focus();
                    }}>+ {label}</button>
                  ))}
                </div>
                <textarea
                  id="writing-context-material"
                  aria-label={t(strings.workspace.backgroundAndSourceMaterial)}
                  placeholder={t(strings.workspace.factsLinksJobDescriptionOrASample)}
                  rows={4}
                  value={context}
                  onChange={(e) => setContext(e.target.value)}
                />
                <div className="context-import">
                  <label className="context-import-label">
                    {importingContext ? "Reading file…" : "Add a file"}
                    <input type="file" accept=".txt,.md,.pdf,.docx,text/plain,text/markdown,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document" disabled={importingContext} onChange={(e) => {
                      const file = e.currentTarget.files?.[0];
                      e.currentTarget.value = "";
                      if (!file) return;
                      void (async () => {
                      const version = ++contextImportVersion.current;
                      setImportingContext(true);
                      setContextImportStatus("");
                      try {
                        const extension = file.name.split(".").pop()?.toLowerCase();
                        let text: string;
                        if (extension === "txt" || extension === "md") {
                          text = await new Promise<string>((resolve, reject) => {
                            const reader = new FileReader();
                            reader.onload = () => resolve(typeof reader.result === "string" ? reader.result : "");
                            reader.onerror = () => reject(new Error("Could not read this file."));
                            reader.readAsText(file);
                          });
                        } else if (extension === "pdf" || extension === "docx") {
                          text = (await readerText(file)).text;
                        } else throw new Error("Choose a .txt, .md, .pdf, or .docx file.");
                        if (!text.trim()) throw new Error("No text found in this file.");
                        if (version !== contextImportVersion.current) return;
                        setContext((previous) => `${previous}${previous.trim() ? "\n\n" : ""}${text}`);
                        setContextImportStatus(`Added ${file.name}. Review the text above.`);
                      } catch (cause) {
                        if (version === contextImportVersion.current) setContextImportStatus(cause instanceof Error ? cause.message : "Could not read this file.");
                      } finally {
                        if (version === contextImportVersion.current) setImportingContext(false);
                      }
                      })();
                    }} />
                  </label>
                  <span>TXT, Markdown, PDF or Word. PDF and Word are read by the local studio.</span>
                </div>
                {contextImportStatus && <p role="status">{contextImportStatus}</p>}
              </details>
            </div>
            <BrowserSources
              sources={browserSources}
              change={setBrowserSources}
              add={() => addBrowserSource()}
              local={localOnly}
              disabled={busy}
            />
            <label className="context-entry">
              {t(strings.workspace.creativeFreedom)}
              <select value={freedom} disabled={busy} onChange={(e) => setFreedom(e.target.value)}>
                <option value="strict">{t(strings.workspace.strictFreedom)}</option>
                <option value="adaptive">{t(strings.workspace.adaptiveFreedom)}</option>
                <option value="open">{t(strings.workspace.openFreedom)}</option>
              </select>
            </label>
            {research && (
              <ResearchFields
                exact={exactSources}
                onExact={setExactSources}
                query={researchQuery}
                urls={sourceURLs}
                onQuery={setResearchQuery}
                onURLs={setSourceURLs}
                message={message}
              />
            )}
            <div className="brief-bottom">
              <div className="brief-selects">
                <button
                  className="situation-select"
                  onClick={() => setPanel("situations")}
                >
                  <BookOpen size={15} />
                  <span>
                    {selectedSituation?.title ??
                      t(strings.workspace.autoSelect)}
                  </span>
                  <ChevronDown size={14} />
                </button>
                <button
                  className="small-select"
                  onClick={() =>
                    setMode(mode === "completion" ? "agent" : "completion")
                  }
                >
                  <WandSparkles size={14} />
                  {mode === "completion"
                    ? t(strings.workspace.completion)
                    : t(strings.workspace.agentMode)}
                  <ChevronDown size={13} />
                </button>
              </div>
              <span className="brief-hint">
                <Command size={12} /> {t(strings.workspace.enterToWrite)}{" "}
              </span>
            </div>
            <div className="generation-bar">
              <button
                className="generate-button"
                onClick={() => void generate()}
                disabled={busy || importingContext || !message.trim()}
                title={
                  !message.trim()
                    ? "Write a brief to begin"
                    : "Generate two draft options"
                }
              >
                {busy ? (
                  <LoaderCircle className="spin" size={17} />
                ) : (
                  <Sparkles size={17} />
                )}
                <span>
                  {busy
                    ? t(strings.workspace.writingProgress)
                    : t(strings.workspace.writeTwo)}
                </span>
                <span aria-hidden="true" className="button-shortcut">
                  ↵
                </span>
              </button>
              <div className="generation-options">
                <span
                  className="active-model"
                  title={t(strings.workspace.writingRole)}
                >
                  {model}
                </span>
                <button
                  className="option-toggle"
                  disabled={localOnly}
                  title={t(strings.workspace.sendTheBriefToWebSearchFor)}
                  aria-pressed={research}
                  onClick={() => {
                    setResearch(!research);
                  }}
                >
                  <span className={research ? "toggle-on" : "toggle"} />
                  <span>{t(strings.workspace.research)}</span>
                </button>
                <button
                  className="option-toggle"
                  aria-pressed={localOnly}
                  disabled={!!voice || !!selection.materialFrom}
                  title={
                    research
                      ? "Research and local-only mode cannot be combined"
                      : "Keep all writing and routing on this machine"
                  }
                  onClick={() => {
                    if (!localOnly) setResearch(false);
                    setLocalOnly(!localOnly);
                  }}
                >
                  <span className={localOnly ? "toggle-on" : "toggle"} />
                  <span>{t(strings.workspace.localOnly)}</span>
                </button>
                <button
                  className="more-options"
                  onClick={() => {
                    setTool("models");
                    setPanel("tools");
                  }}
                  aria-label={t(
                    strings.workspace.modelSettingsFormatsAndReviewTools,
                  )}
                >
                  <Settings2 size={17} />
                </button>
              </div>
            </div>
            {(!situation || situation === "social-post") && (
              <p className="section-caption" role="note">
                {situation ? "Social posts get" : "If auto-select chooses a social post, it gets"} an additional model review after drafting to help make each post understandable on its own. This adds a model call and may take longer or cost more.
                {localOnly && " Local-only social posts also get a separate local cold-read model call: it sees only the drafts and flags possible gaps before the review. This adds another call and may take longer."}
              </p>
            )}
          </section>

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
                    {t(
                      strings.workspace.compareVersionsOrEditTheTextDirectly,
                    )}{" "}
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
            {activeRun?.status === "running" &&
              activeRun.timing?.plannedBeats && (
                <label className="beat-progress" role="status">
                  {t(strings.workspace.scriptBeats)}{" "}
                  {activeRun.timing.completedBeats}/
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
                    currentText === selectedPhrase.source
                      ? selectedPhrase.value
                      : ""
                  }
                  submit={(instruction, passage) =>
                    void revise(instruction, passage)
                  }
                />
              )}
              {activeRun?.status === "done" &&
                !!activeRun.drafts?.length &&
                activeRun.material?.opening && (
                  <ApplicationLinks id={activeRun.id} run />
                )}
              {activeRun && <RunReceipt run={activeRun} />}
              {activeRun?.status === "done" && !!activeRun.drafts?.length && (
                <ClaimSourceComparison draft={currentText} message={activeRun.request.message} context={activeRun.request.context} onViewSources={activeRun.evidence || activeRun.sources?.length ? () => { setGuidanceRun(activeRun); setPanel("guidance"); } : undefined} />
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
            <a href="/overview">{t(strings.workspace.overview)}</a>
            <a href="/variation">{t(strings.workspace.variationBoard)}</a>
            <a href="/document">{t(strings.workspace.documents)}</a>
            <a href="/styles">{t(strings.workspace.styleLibrary)}</a>
            <a href="/declarations">{t(strings.workspace.declarations)}</a>
            <a href="/settings">{t(strings.workspace.settings)}</a>
            <a href="/jobs">{t(strings.workspace.jobReadiness)}</a>
          </div>
        </section>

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
                  : panel === "showcase" ? t(strings.showcase.library) : panel === "history"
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
              <button className="showcase-action" onClick={() => setPanel("showcase")}>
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
                        {new Date(run.createdAt).toLocaleString()} ·{" "}
                        {run.status} · {run.request.model ?? DEFAULT_MODEL}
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
                  {guidanceRun.timing.targetWords}{" "}
                  {t(strings.workspace.wordsLabel)} ·{" "}
                  {guidanceRun.timing.wordsPerMinute}{" "}
                  {t(strings.workspace.paceLabel)} ·{" "}
                  {guidanceRun.timing.minWords}–{guidanceRun.timing.maxWords}{" "}
                  {t(strings.workspace.wordRange)}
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
                    {t(
                      strings.workspace.noSpecificGuidanceWasReturnedForThis,
                    )}{" "}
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
                {t(strings.workspace.downloadDraft)}{" "}
                <ArrowDownToLine size={15} />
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
                <Library size={16} />{" "}
                {t(strings.workspace.browseSituations)}{" "}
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
                  <small>
                    {t(strings.workspace.formatsInspectionAndDownload)}
                  </small>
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
