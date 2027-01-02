import { useClassicRuns } from "./useClassicRuns";
import { useMemo, useRef, useState } from "react";
import {
  studioApi,
  type BrowserSource,
  type Run,
  type Situation,
  type WriteRequest,
  type WritingSelection,
} from "../api/studio";
import { strings } from "../consts/strings";
import { useJobComparison } from "../features/inspection/jobComparison";
import type { Application } from "../features/material/application";
import { useTranslation } from "../i18n";

const DEFAULT_MODEL = "write.default";

export function useClassicDesk({
  application,
  onNewPage,
}: { application?: Application; onNewPage?: () => void } = {}) {
  const { t } = useTranslation();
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
  const {
    situations,
    runs,
    activeRun,
    setActiveRun,
    drafts,
    setDrafts,
    activeDraft,
    setActiveDraft,
    panel,
    setPanel,
    guidanceRun,
    setGuidanceRun,
    previewPending,
    setPreviewPending,
    busy,
    setBusy,
    notice,
    setNotice,
    error,
    setError,
    refresh,
  } = useClassicRuns(application?.text, syncOpening);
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
  const [editingSituation, setEditingSituation] = useState<Situation>();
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
    research:
      research && !!(exactSources ? sourceURLs.trim() : researchQuery.trim()),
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
      if (run.status === "failed") {
        setBusy(false);
        setError(run.error || "Generation failed. Your draft is still here.");
      } else if (run.status === "done") {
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

  function resetPage() {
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
  }
  return {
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
    application,
    activeRun,
    situation,
    setMessage,
    selection,
    setSelection,
    voice,
    setVoice,
    voiceOpen,
    setVoiceOpen,
    context,
    setContext,
    contextOpen,
    setContextOpen,
    importingContext,
    setImportingContext,
    contextImportStatus,
    setContextImportStatus,
    contextImportVersion,
    model,
    mode,
    setMode,
    researchQuery,
    setResearchQuery,
    browserSources,
    setBrowserSources,
    sourceURLs,
    setSourceURLs,
    exactSources,
    setExactSources,
    research,
    setResearch,
    freedom,
    setFreedom,
    localOnly,
    setLocalOnly,
    setTool,
    addBrowserSource,
    activeDraft,
    setActiveDraft,
    setGuidanceRun,
    profile,
    pace,
    selectedPhrase,
    setSelectedPhrase,
    words,
    spokenSeconds,
    updateDraft,
    version,
    revise,
    DEFAULT_MODEL,
    situations,
    setSituation,
    setModel,
    tool,
    panel,
    guidanceRun,
    setNotice,
    openHistory,
    openByID,
  };
}
export type ClassicDesk = ReturnType<typeof useClassicDesk>;
