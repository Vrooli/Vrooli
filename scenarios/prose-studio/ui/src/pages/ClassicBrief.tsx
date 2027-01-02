import {
  BookOpen,
  ChevronDown,
  Command,
  LoaderCircle,
  Settings2,
  Sparkles,
  WandSparkles,
} from "lucide-react";
import { strings } from "../consts/strings";
import { readerText } from "../features/inspection/client";
import { WritingMaterials } from "../features/material";
import { SavedMaterial } from "../features/material/SavedMaterial";
import { ResearchFields } from "../features/research";
import { BrowserSources } from "../features/research/BrowserSources";
import { VoiceLibrary } from "../features/voices";

import type { ClassicDesk } from "./useClassicDesk";
export function ClassicBrief({ desk }: { desk: ClassicDesk }) {
  const {
    application,
    t,
    activeRun,
    situation,
    message,
    setMessage,
    comparison,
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
    setPanel,
    busy,
    selectedSituation,
    currentText,
    addBrowserSource,
    generate,
  } = desk;
  return (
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
          selectedSituation?.examples[0] || t(strings.workspace.exampleEmail)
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
        <details
          open={contextOpen}
          onToggle={(e) => setContextOpen(e.currentTarget.open)}
        >
          <summary>
            {t(strings.workspace.backgroundAndSourceMaterial)}{" "}
            <span> · {context.trim() ? "added" : "optional"}</span>
          </summary>
          <p>
            {t(
              strings.classicDesk
                .giveTheWriterFactsSourceMaterialOrConstraintsPast,
            )}
          </p>
          <div
            className="context-prompts"
            aria-label={t(strings.classicDesk.optionalContextPrompts)}
          >
            {[
              ["Audience", "Who is this for?"],
              ["Key facts", "What facts should the writer use?"],
              ["Constraints", "What should the writer include or avoid?"],
              ["Examples", "What example or source should guide the writing?"],
            ].map(([label, hint]) => (
              <button
                type="button"
                key={label}
                title={hint}
                onClick={() => {
                  setContext(
                    (previous) =>
                      `${previous}${previous.trim() ? "\n\n" : ""}${label}: `,
                  );
                  document.getElementById("writing-context-material")?.focus();
                }}
              >
                + {label}
              </button>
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
              <input
                type="file"
                accept=".txt,.md,.markdown,.pdf,.doc,.docx,text/plain,text/markdown,application/pdf,application/msword,application/vnd.openxmlformats-officedocument.wordprocessingml.document"
                disabled={importingContext}
                onChange={(e) => {
                  const file = e.currentTarget.files?.[0];
                  e.currentTarget.value = "";
                  if (!file) return;
                  void (async () => {
                    const version = ++contextImportVersion.current;
                    setImportingContext(true);
                    setContextImportStatus("");
                    try {
                      const extension = file.name
                        .split(".")
                        .pop()
                        ?.toLowerCase();
                      let text: string;
                      if (
                        extension === "txt" ||
                        extension === "md" ||
                        extension === "markdown"
                      ) {
                        text = await new Promise<string>((resolve, reject) => {
                          const reader = new FileReader();
                          reader.onload = () =>
                            resolve(
                              typeof reader.result === "string"
                                ? reader.result
                                : "",
                            );
                          reader.onerror = () =>
                            reject(new Error("Could not read this file."));
                          reader.readAsText(file);
                        });
                      } else if (
                        extension === "pdf" ||
                        extension === "docx" ||
                        extension === "doc"
                      ) {
                        text = (await readerText(file)).text;
                      } else
                        throw new Error(
                          "Choose a .txt, .md, .pdf, .doc, or .docx file.",
                        );
                      if (!text.trim())
                        throw new Error("No text found in this file.");
                      if (version !== contextImportVersion.current) return;
                      setContext(
                        (previous) =>
                          `${previous}${previous.trim() ? "\n\n" : ""}${text}`,
                      );
                      setContextImportStatus(
                        `Added ${file.name}. Review the text above.`,
                      );
                    } catch (cause) {
                      if (version === contextImportVersion.current)
                        setContextImportStatus(
                          cause instanceof Error
                            ? cause.message
                            : "Could not read this file.",
                        );
                    } finally {
                      if (version === contextImportVersion.current)
                        setImportingContext(false);
                    }
                  })();
                }}
              />
            </label>
            <span>
              {t(
                strings.classicDesk
                  .tXTMarkdownPDFOrWordPDFAndWordAreReadByTheLocalSt,
              )}
            </span>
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
        <select
          value={freedom}
          disabled={busy}
          onChange={(e) => setFreedom(e.target.value)}
        >
          <option value="strict">{t(strings.workspace.strictFreedom)}</option>
          <option value="adaptive">
            {t(strings.workspace.adaptiveFreedom)}
          </option>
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
              {selectedSituation?.title ?? t(strings.workspace.autoSelect)}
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
            aria-label={t(strings.workspace.modelSettingsFormatsAndReviewTools)}
          >
            <Settings2 size={17} />
          </button>
        </div>
      </div>
      {(!situation || situation === "social-post") && (
        <p className="section-caption" role="note">
          {situation
            ? "Social posts get"
            : "If auto-select chooses a social post, it gets"}{" "}
          {t(
            strings.classicDesk
              .anAdditionalModelReviewAfterDraftingToHelpMakeEac,
          )}{" "}
          {localOnly &&
            " Local-only social posts also get a separate local cold-read model call: it sees only the drafts and flags possible gaps before the review. This adds another call and may take longer."}
        </p>
      )}
    </section>
  );
}
