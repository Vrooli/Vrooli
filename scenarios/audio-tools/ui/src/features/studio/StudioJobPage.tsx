import { structureDictation, shouldAutoRetryQuiet, encodeWavFromPcm16, tidyHesitation } from "@vrooli/audio-capture-browser";
import { useLastDictation } from "./useLastDictation";
import { QuietRetry } from "./QuietRetry";
import { quietReviewSamples } from "./quietAudio";
import { DictationSnippets } from "./DictationSnippets";
import { useSnippets } from "./useSnippets";
import { type RecordingMode, useDictationNotes } from "./useDictationNotes";
import { useDictationDictionary } from "../dictation-studio/useDictationDictionary";
import { DictionaryRecorder, type CapturedClip } from "../dictation-studio/components/DictationRecorder";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type DragEvent } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import {
  AlertCircle,
  ArrowLeft,
  CheckCircle2,
  Clipboard,
  Download,
  Fingerprint,
  FileAudio,
  Loader2,
  MessagesSquare,
  Mic,
  RefreshCw,
  ShieldCheck,
  SlidersHorizontal,
  Square,
  Upload,
  Volume2,
} from "lucide-react";
import { transcribe } from "../../services/diagnostics";
import { synthesize } from "../../services/tts";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { getConversationAvailability } from "../conversation/api";
import { deleteStudioFile, getStudioRecording, putStudioRecording, recordingSaved, type StudioRecording } from "./studioFileStore";
import {
  DIRECT_SCRIPT_KEY,
  SPEAK_TEXT_KEY,
  TRANSCRIBE_LAST_KEY,
  formatBytes,
  usePersistentText,
} from "./studioState";

const JOB_META = {
  dictate: { nameKey: strings.studio.jobMeta.dictate.name, descKey: strings.studio.jobMeta.dictate.desc, icon: Mic },
  transcribe: { nameKey: strings.studio.jobMeta.transcribe.name, descKey: strings.studio.jobMeta.transcribe.desc, icon: FileAudio },
  speak: { nameKey: strings.studio.jobMeta.speak.name, descKey: strings.studio.jobMeta.speak.desc, icon: Volume2 },
  direct: { nameKey: strings.studio.jobMeta.direct.name, descKey: strings.studio.jobMeta.direct.desc, icon: SlidersHorizontal },
  clone: { nameKey: strings.studio.jobMeta.clone.name, descKey: strings.studio.jobMeta.clone.desc, icon: Fingerprint },
  converse: { nameKey: strings.studio.jobMeta.converse.name, descKey: strings.studio.jobMeta.converse.desc, icon: MessagesSquare },
} as const;

type JobId = keyof typeof JOB_META;

const VOICES = [
  { id: "voice.feminine.warm", labelKey: strings.studio.speak.voices.feminineWarm },
  { id: "voice.feminine.neutral", labelKey: strings.studio.speak.voices.feminineNeutral },
  { id: "voice.masculine.warm", labelKey: strings.studio.speak.voices.masculineWarm },
  { id: "voice.masculine.neutral", labelKey: strings.studio.speak.voices.masculineNeutral },
  { id: "voice.neutral.default", labelKey: strings.studio.speak.voices.neutralDefault },
] as const;

function humanError(error: unknown, fallback: string): string {
  if (error && typeof error === "object" && "message" in error && typeof error.message === "string") {
    const message = error.message.trim();
    const generic = !message || /^unknown$/i.test(message) || /\[unknown\]/i.test(message) || /^unknown:/i.test(message);
    if (!generic) return message;
  }
  return fallback;
}

/* ---------------------------------- Dictate --------------------------------- */

function useTemporaryRecording(recording: StudioRecording | null) {
  const [failed, setFailed] = useState<StudioRecording | null>(null);
  useEffect(() => {
    let current = true;
    setFailed(null);
    if (recording) void recordingSaved(recording).then(saved => {
      if (current && !saved) setFailed(recording);
    });
    return () => { current = false; };
  }, [recording]);

  return failed !== null && failed === recording;
}

function DictateWorkspace() {
  const { t } = useTranslation();
  const dictionary = useDictationDictionary();
  const snippets = useSnippets();
  const [mode, setMode] = useState<RecordingMode>("plain");
  const nextMode = snippets.armed ? "plain" : mode;
  const [quiet, setQuiet] = useState<{ pcm: Int16Array; retryPcm?: Int16Array; initialPrompt?: string; automatic: boolean } | null>(null);
  const lastAudio = useLastDictation();
  const [status, setStatus] = useState("");
  const [tidy, setTidy] = useState(true);
  const recordingDictionary = {
    ...dictionary,
    prompt: () => nextMode === "literal" ? undefined : dictionary.prompt(tidy && nextMode === "plain" && !snippets.armed),
  };
  const [autoFormat, setAutoFormat] = useState(false);
  const draft = useDictationNotes(dictionary.activeTerms, tidy && autoFormat && !snippets.armed);
  const { notes } = draft;
  const { take, url: audioUrl, outcome } = lastAudio;
  const temporary = useTemporaryRecording(take?.recording ?? null);
  useLayoutEffect(() => {
    if (outcome) setQuiet(null);
  }, [outcome]);

  const consumeAutoStart = useCallback(() => {
    setQuiet(clip => clip && { ...clip, automatic: false });
  }, []);

  const retainAudio = ({ audio, sampleRateHz, manualNoSpeech, quietRetry, initialPrompt }: CapturedClip) => {
    const pcm = new Int16Array(audio.buffer, audio.byteOffset, audio.byteLength / 2);
    // Only a fresh manual no-speech completion may initiate local recovery.
    // Do not queue an automatic job behind an unrelated pending edit.
    const recover = manualNoSpeech && sampleRateHz === 16000 ? quietReviewSamples(pcm) : undefined;
    setQuiet(recover ? {
      pcm: recover, retryPcm: quietRetry, initialPrompt,
      automatic: !draft.reviewOpen && !draft.proposal && shouldAutoRetryQuiet(recover),
    } : null);
    const blob = encodeWavFromPcm16(pcm, sampleRateHz);
    lastAudio.save(new File([blob], "dictation.wav", { type: blob.type }));
    if (recover) return "recovering" as const;
  };

  const deliver = (text: string) => {
    setStatus("");
    draft.deliver(text, tidy, snippets.expand(text));
  };

  const nameEdit = draft.spelling.nameEdit;
  const saveName = nameEdit && dictionary.spellingSaver(nameEdit);
  const saveSpelling = draft.proposal?.rule === "recording" && draft.proposal.learned
    ? dictionary.spellingSaver(draft.proposal.edit) : null;
  const choices = draft.proposal?.rule === "recording" ? draft.proposal.choices : [];
  const suggestion = tidy && !draft.proposal ? draft.suggestCorrection() : null;
  const correction = suggestion && (
    <button type="button" className="st-btn st-btn--secondary" onClick={() => {
      if (draft.reviewOpen) draft.formatReview(suggestion);
      else draft.format(suggestion, dictionary.activeTerms());
      setStatus("");
    }}>
      {t(strings.studio.dictate.replaceText, { before: suggestion.before, after: suggestion.after })}
    </button>
  );
  const tidyText = () => {
    if (!notes.trim()) {
      setStatus(t(strings.studio.dictate.nothingToTidy));
      return;
    }
    if (!tidy) {
      setStatus(t(strings.studio.dictate.tidyOff));
      return;
    }
    const edit = tidyHesitation(notes);
    setStatus(t(edit && draft.format(edit) ? strings.studio.dictate.tidied : strings.studio.dictate.noHesitation));
  };

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(notes);
      setStatus(t(strings.studio.dictate.copied));
    } catch {
      setStatus(t(strings.studio.dictate.clipFail));
    }
  };

  return (
    <div className="st-workspace" data-testid="workspace-dictate">
      <div className="st-workspace-head">
        <h2 className="st-section-title">{t(strings.studio.dictate.heading)}</h2>
        <span className="st-trust-line"><ShieldCheck size={14} aria-hidden="true" /> {t(strings.studio.dictate.trust)}</span>
      </div>
      <DictionaryRecorder dictionary={recordingDictionary} onCaptured={retainAudio} onTranscript={deliver} onReview={(text, flags) => { snippets.cancel(); draft.review(text, flags); }}
        onTurnStart={wake => {
          setQuiet(null);
          snippets.begin(wake);
          draft.begin(wake, nextMode);
          setMode("plain");
        }}
        renderControl={({ recording, disabled, toggle }) => (
          <div className="st-record-wrap">
            <button type="button" className="st-record-btn" data-recording={recording}
              data-testid="dictate-record" onClick={toggle} disabled={disabled} aria-pressed={recording}
              aria-label={recording ? t(strings.studio.dictate.stopAria) : t(strings.studio.dictate.recordAria)}>
              {recording ? <Square size={22} aria-hidden="true" /> : <Mic size={24} aria-hidden="true" />}
              <span>{recording ? t(strings.studio.dictate.stop) : t(strings.studio.dictate.record)}</span>
            </button>
          </div>
        )}
      />
      {audioUrl ? (
        <>
          <audio className="st-audio" controls preload="none" src={audioUrl} aria-label={t(strings.studio.dictate.audioAria)}>
            <track kind="captions" srcLang="en" />
          </audio>
          <a href={audioUrl} download="dictation.wav">{t(take?.restored ? strings.studio.dictate.downloadPrevious : strings.studio.dictate.downloadAudio)}</a>
          {take?.removal === "confirm" ? (
            <div>
              <button type="button" className="st-btn st-btn--ghost" onClick={() => void lastAudio.remove()}>{t(strings.studio.dictate.confirmRemoveAudio)}</button>
              <button type="button" className="st-btn st-btn--ghost" onClick={lastAudio.cancel}>{t(strings.studio.dictate.keepAudio)}</button>
            </div>
          ) : (
            <button type="button" className="st-btn st-btn--ghost" disabled={take?.removal === "pending"} onClick={lastAudio.confirm}>
              {t(strings.studio.dictate.removeAudio)}
            </button>
          )}
          {take?.removal === "failed" && <p role="alert">{t(strings.studio.dictate.removeFailed)}</p>}
          {temporary && <p role="status">{t(strings.studio.dictate.temporaryAudio)}</p>}
        </>
      ) : null}
      {outcome === "temporary" && <p role="status">{t(strings.studio.dictate.removedTemporary)}</p>}
      {outcome === "changed" && <p role="status">{t(strings.studio.dictate.recordingChanged)}</p>}
      {quiet && !draft.reviewOpen && !draft.proposal && (
        <QuietRetry pcm={quiet.pcm} retryPcm={quiet.retryPcm} initialPrompt={quiet.initialPrompt}
          onAutoStart={quiet.automatic ? consumeAutoStart : undefined} onReview={(text, flags) => {
          setQuiet(null);
          snippets.cancel();
          draft.review(text, { ...flags, amplified: true });
        }} />
      )}
      {draft.temporary && <p role="status">{t(strings.studio.dictate.temporaryDraft)}</p>}
      <label className="st-label" htmlFor="dictate-notes">
        {t(strings.studio.dictate.yourWords)}
        <textarea
          {...draft.fieldProps}
          id="dictate-notes"
          className="st-textarea"
          data-testid="dictate-notes"
          value={notes}
          onChange={(event) => draft.replace(event.target.value)}
          placeholder={t(strings.studio.dictate.placeholder)}
        />
      </label>
      <label className="st-label">
        {t(strings.studio.dictate.nextTurn)}
        <select className="st-input" value={nextMode} disabled={snippets.armed}
          onChange={event => setMode(event.target.value as RecordingMode)}>
          <option value="plain">{t(strings.studio.dictate.plain)}</option>
          <option value="literal">{t(strings.studio.dictate.literal)}</option>
          <option value="layout">{t(strings.studio.dictate.layout)}</option>
          <option value="command">{t(strings.studio.dictate.command)}</option>
          <option value="email">{t(strings.studio.dictate.emailLayout)}</option>
        </select>
      </label>
      {nextMode !== "plain" && (
        <p className="st-hint">{t(strings.studio.dictate[`${nextMode}Help`])}</p>
      )}
      <Link className="st-link" to="/admin/speaker-verification" target="_blank" rel="noopener noreferrer">
        {t(strings.speakerAdmin.pageTitle)}
      </Link>
      <DictationSnippets library={snippets} insert={draft.insertSnippet} />
      {draft.proposal && (
        <div className="st-stack" data-testid="dictate-proposal">
          <p role="status">{t(draft.proposal.rule === "recording" ? strings.studio.dictate.proposedRecording : strings.studio.dictate.proposedEdit)}</p>
          <div dir="auto" style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>
            <del>{draft.proposal.before}</del>{!choices.length && <> → <ins>{draft.proposal.after}</ins></>}
          </div>
          <div className="st-row">
            {choices.length ? choices.map(choice => (
              <button key={choice} type="button" className="st-btn st-btn--secondary" dir="auto"
                style={{ whiteSpace: "normal", overflowWrap: "anywhere" }} onClick={() => draft.choosePath(choice)}>
                {choice}
              </button>
            )) : <button type="button" className="st-btn st-btn--secondary" onClick={draft.applyProposal}>
              {t(strings.studio.dictate.applyEdit)}
            </button>}
            {draft.proposal.rule === "recording" && (
              <button type="button" className="st-btn st-btn--secondary" onClick={draft.keepOriginal}>
                {t(strings.studio.dictate.keepOriginal)}
              </button>
            )}
            {saveSpelling && (
              <button type="button" className="st-btn st-btn--secondary" onClick={() => {
                setStatus(t(draft.saveSpelling(saveSpelling) ? strings.studio.dictate.spellingSaved : strings.dictationStudio.dictionaryStorage));
              }}>
                {t(strings.studio.dictate.saveSpelling)}
              </button>
            )}
            <button type="button" className="st-btn st-btn--secondary" onClick={draft.cancelProposal}>
              {t(strings.studio.dictate.cancelEdit)}
            </button>
          </div>
        </div>
      )}
      {draft.reviewOpen && (
        <div className="st-stack" data-testid="dictate-pending">
          <label className="st-label">
            <span role="status">{t(strings.studio.dictate.pending)}</span>
            {draft.cancellationReview && <span role="status">{t(strings.studio.dictate.cancellationReview)}</span>}
            {draft.flags.excluded && <span role="status">{t(strings.dictationStudio.speakerRejected)}</span>}
            {draft.flags.unverified && <span role="status">{t(strings.dictationStudio.unverifiedSpeech)}</span>}
            {draft.flags.amplified && <span role="status">{t(strings.studio.dictate.quietWarning)}</span>}
            <textarea
              className="st-textarea"
              rows={3}
              value={draft.pending}
              onChange={event => draft.editPending(event.target.value)}
            />
          </label>
          {draft.preview && (
            <div dir="auto" data-testid="dictate-preview" style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere", maxHeight: "10em", overflowY: "auto" }}>
              {draft.preview.left}{draft.preview.removed && <del>{draft.preview.removed}</del>}<ins>{draft.preview.inserted}</ins>{draft.preview.right}
            </div>
          )}
          <div className="st-row">
            {correction}
            {(["layout", "email"] as const).map(mode => {
              const edit = structureDictation(draft.pending, mode);
              return edit && (
                <button key={mode} type="button" className="st-btn st-btn--secondary"
                  onClick={() => draft.formatReview(edit)}>
                  {t(mode === "email" ? strings.studio.dictate.emailLayout : strings.studio.dictate.layout)}
                </button>
              );
            })}
            {draft.undoReviewFormat && (
              <button type="button" className="st-btn st-btn--secondary" onClick={draft.undoReviewFormat}>
                {t(strings.studio.dictate.undoFormat)}
              </button>
            )}
            <button type="button" className="st-btn st-btn--secondary" onClick={draft.recover} disabled={!draft.pending.trim()}>
              {t(strings.studio.dictate.insert)}
            </button>
            <button type="button" className="st-btn st-btn--secondary" onClick={draft.discard}>
              {t(strings.studio.dictate.discard)}
            </button>
          </div>
        </div>
      )}
      <div className="st-row">
        {draft.undoDiscard && (
          <button type="button" className="st-btn st-btn--secondary" onClick={draft.undoDiscard}>
            {t(strings.studio.dictate.undoDiscard)}
          </button>
        )}
        {!draft.reviewOpen && correction}
        {draft.undo && (
          <button type="button" className="st-btn st-btn--secondary" onClick={() => { draft.undo?.(); setStatus(""); }}>
            {t(draft.undoFormat ? strings.studio.dictate.undoFormat : strings.studio.dictate.undo)}
          </button>
        )}
        <button type="button" className="st-btn st-btn--secondary" onClick={() => void copy()} disabled={!notes.trim()}>
          <Clipboard size={16} aria-hidden="true" /> {t(strings.studio.dictate.copy)}
        </button>
        <button type="button" className="st-btn st-btn--secondary" onClick={tidyText} disabled={!notes.trim() || !tidy}>
          {t(strings.studio.dictate.tidy)}
        </button>
        <label className="st-row st-check-inline" style={{ gap: 8 }}>
          <input
            type="checkbox"
            checked={tidy}
            onChange={(event) => {
              if (!event.target.checked) draft.spelling.toggle(false);
              setTidy(event.target.checked);
            }}
            style={{ width: 18, height: 18, accentColor: "var(--st-accent)" }}
          />
          <span className="st-hint">{t(strings.studio.dictate.keepTidy)}</span>
        </label>
      </div>
      <p role="status" aria-live="polite" className="st-hint">{status}</p>
      {tidy && (
        <label className="st-row st-check-inline">
          <input type="checkbox" checked={autoFormat} disabled={snippets.armed}
            onChange={event => setAutoFormat(event.target.checked)} />
          <span className="st-hint">{t(strings.studio.dictate.autoFormat)}</span>
        </label>
      )}
      {tidy && (
        <div className="st-stack">
          <label className="st-row st-check-inline">
            <input type="checkbox" checked={Boolean(draft.spelling.memory)}
              onChange={event => draft.spelling.toggle(event.target.checked)} />
            <span className="st-hint">{t(strings.studio.dictate.sessionSpelling)}</span>
          </label>
          {draft.spelling.memory && <p className="st-legal">{t(strings.studio.dictate.sessionSpellingHelp)}</p>}
          {nameEdit && saveName && (
            <div className="st-row">
              <bdi>{nameEdit.before} → {nameEdit.after}</bdi>
              <button type="button" className="st-btn st-btn--secondary" onClick={() => {
                setStatus(t(draft.spelling.saveName(saveName) ? strings.studio.dictate.spellingSaved : strings.dictationStudio.dictionaryStorage));
              }}>
                {t(strings.studio.dictate.saveSpelling)}
              </button>
            </div>
          )}
          {draft.spelling.remember && (
            <button type="button" className="st-btn st-btn--secondary" onClick={draft.spelling.remember}>
              {t(strings.studio.dictate.rememberSpelling)}
            </button>
          )}
        </div>
      )}
      {tidy ? <p className="st-legal">{t(strings.studio.dictate.tidyNote)}</p> : null}
    </div>
  );
}

/* -------------------------------- Transcribe -------------------------------- */

const lastRecording = "transcribe-last";

function TranscribeWorkspace() {
  const [params, setParams] = useSearchParams();
  const itemId = params.get("item");
  const consume = () => {
    if (!itemId) return;
    const next = new URLSearchParams(params);
    next.delete("item");
    setParams(next, { replace: true });
  };
  return <RecordingEditor key={itemId} itemId={itemId} consume={consume} />;
}

function RecordingEditor({ itemId, consume }: { itemId: string | null; consume: () => void }) {
  const { t } = useTranslation();
  const [recording, setRecording] = useState<StudioRecording | null>(null);
  const temporary = useTemporaryRecording(recording);
  const [legacy, setLegacy] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [restored, setRestored] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const active = useRef<AbortController | null>(null);
  const file = recording?.file;
  const text = recording?.result?.text ?? legacy;
  const trace = recording?.result?.trace;

  function persist(next: StudioRecording | null) {
    setRecording(next);
    setLegacy(null);
    setRestored(false);
    if (next) void putStudioRecording(lastRecording, next);
    else void deleteStudioFile(lastRecording);
    // A batch handoff is a one-time selection. Reload must not replay it
    // after the user transcribes, replaces or clears this recording.
    consume();
    try { localStorage.removeItem(TRANSCRIBE_LAST_KEY); } catch { /* unavailable */ }
  }

  useLayoutEffect(() => {
    const restore = new AbortController();
    active.current = restore;
    void getStudioRecording(itemId || lastRecording).then(found => {
      if (restore.signal.aborted) return;
      if (itemId) {
        if (found) persist({ file: found.file });
        return;
      }
      // Older transcripts have no reliable link to a recording. Restore
      // them as standalone text, even when the filenames happen to match.
      if (!found?.result) {
        try {
          const saved = JSON.parse(localStorage.getItem(TRANSCRIBE_LAST_KEY) ?? "null");
          if (typeof saved?.text === "string") {
            setLegacy(saved.text);
            setRestored(true);
            return;
          }
        } catch { /* unreadable legacy text */ }
      }
      setRecording(found);
      setRestored(!!found?.result);
    });
    return () => active.current?.abort();
  }, [itemId]);

  const select = (next: File | null) => {
    active.current?.abort();
    setBusy(false);
    setError(null);
    persist(next ? { file: next } : null);
    if (inputRef.current) inputRef.current.value = "";
  };

  const choose = (next: File | undefined) => { if (next) select(next); };
  const clear = () => select(null);

  const run = async () => {
    if (!file || busy) return;
    active.current?.abort();
    const request = new AbortController();
    active.current = request;
    setBusy(true);
    setError(null);
    const result = await transcribe(file, request.signal);
    if (request.signal.aborted) return;
    setBusy(false);
    if (!result.ok) {
      setError(`${t(strings.studio.transcribe.failed)} ${humanError(result.error, "")}`.trim());
      return;
    }
    const { trace, text } = result.data;
    const route = `${trace.providerTier || "local"} · ${trace.providerId || "stt"} · ${Math.round(trace.latencyMs)} ms`;
    persist({ file, result: { text, trace: route } });
  };

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    setDragging(false);
    choose(event.dataTransfer.files[0]);
  };

  return (
    <div className="st-workspace" data-testid="workspace-transcribe">
      <div className="st-workspace-head">
        <h2 className="st-section-title">{t(strings.studio.transcribe.heading)}</h2>
        <span className="st-trust-line"><ShieldCheck size={14} aria-hidden="true" /> {t(strings.studio.transcribe.trust)}</span>
      </div>
      {/* Drag/drop is a pointer enhancement; the adjacent Choose file button is the keyboard path. */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
      <div
        className="st-drop"
        role="group"
        aria-labelledby="transcribe-drop-title"
        data-dragging={dragging}
        onDragEnter={(event) => { event.preventDefault(); setDragging(true); }}
        onDragOver={(event) => event.preventDefault()}
        onDragLeave={() => setDragging(false)}
        onDrop={onDrop}
      >
        <div className="st-drop-icon"><FileAudio size={22} aria-hidden="true" /></div>
        <div className="st-drop-copy">
          <h3 id="transcribe-drop-title" style={{ margin: "0 0 4px", fontFamily: "var(--st-display)", fontSize: 20 }}>
            {file ? file.name : t(strings.studio.transcribe.dropTitle)}
          </h3>
          <p>{file ? t(strings.studio.transcribe.selected, { size: formatBytes(file.size) }) : t(strings.studio.transcribe.dropFormats)}</p>
        </div>
        <div className="st-drop-actions">
          <input
            ref={inputRef}
            id="transcribe-file"
            type="file"
            accept="audio/*,video/*"
            className="st-sr"
            onChange={(event) => choose(event.currentTarget.files?.[0])}
            aria-label={t(strings.studio.transcribe.fileAria)}
          />
          <button type="button" className="st-btn st-btn--secondary" onClick={() => inputRef.current?.click()}>
            <Upload size={16} aria-hidden="true" /> {t(strings.studio.transcribe.choose)}
          </button>
        </div>
      </div>
      <div className="st-row">
        <button type="button" className="st-btn" onClick={() => void run()} disabled={!file || busy} data-testid="transcribe-run">
          {busy ? <Loader2 size={16} className="animate-spin" aria-hidden="true" /> : <FileAudio size={16} aria-hidden="true" />}
          {busy ? t(strings.studio.transcribe.busy) : t(strings.studio.transcribe.run)}
        </button>
        {file || text !== null ? (
          <button type="button" className="st-btn st-btn--ghost" onClick={clear}>
            {t(strings.studio.common.clear)}
          </button>
        ) : null}
      </div>
      {busy ? <p className="st-note" role="status">{t(strings.studio.transcribe.working)}</p> : null}
      {error ? (
        <div className="st-note st-note--danger" role="alert">
          <p style={{ margin: "0 0 8px" }}>{error}</p>
          <button type="button" className="st-btn st-btn--secondary st-btn--sm" onClick={() => void run()}>
            <RefreshCw size={14} aria-hidden="true" /> {t(strings.studio.common.tryAgain)}
          </button>
        </div>
      ) : null}
      {recording && temporary && <p role="status" className="st-hint">{t(strings.studio.transcribe.temporary)}</p>}
      {restored ? <p className="st-hint">{t(strings.studio.transcribe.restored)}</p> : null}
      {text !== null ? (
        <div className="st-result" data-testid="transcribe-result">
          <h3 className="st-result-title">{t(strings.studio.transcribe.resultTitle)}</h3>
          <p className="st-result-text">{text || t(strings.studio.transcribe.noSpeech)}</p>
          {trace ? <p className="st-hint">{trace}</p> : null}
        </div>
      ) : null}
    </div>
  );
}

/* ---------------------------------- Speak ----------------------------------- */

function useSynthesisPreview(fallbackKey: typeof strings.studio.speak.failed | typeof strings.studio.direct.failed) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [url, setUrl] = useState<string | null>(null);
  const [trace, setTrace] = useState<string | null>(null);
  const urlRef = useRef<string | null>(null);

  useEffect(() => () => {
    if (urlRef.current) URL.revokeObjectURL(urlRef.current);
  }, []);

  const run = useCallback(async (input: { text: string; voice: string; speed: number }) => {
    if (!input.text.trim() || busy) return;
    setBusy(true);
    setError(null);
    const result = await synthesize(input.text, input.voice, input.speed, "wav");
    setBusy(false);
    if (!result.ok) {
      setError(`${t(fallbackKey)} ${humanError(result.error, "")}`.trim());
      return;
    }
    const blob = new Blob([result.data.audio as Uint8Array<ArrayBuffer>], {
      type: result.data.contentType || "audio/wav",
    });
    if (urlRef.current) URL.revokeObjectURL(urlRef.current);
    const next = URL.createObjectURL(blob);
    urlRef.current = next;
    setUrl(next);
    setTrace(`${result.data.providerTier || "local"} · ${result.data.providerId || "tts"} · ${Math.round(result.data.latencyMs)} ms`);
  }, [busy, fallbackKey, t]);

  return { run, busy, error, url, trace };
}

function SpeakWorkspace() {
  const { t } = useTranslation();
  const [text, setText] = usePersistentText(SPEAK_TEXT_KEY);
  const [voice, setVoice] = useState("voice.feminine.warm");
  const [style, setStyle] = useState<"natural" | "warm" | "deep">("warm");
  const [speed, setSpeed] = useState(1);
  const preview = useSynthesisPreview(strings.studio.speak.failed);

  const applyStyle = (next: "natural" | "warm" | "deep") => {
    setStyle(next);
    if (next === "natural") { setVoice("voice.feminine.neutral"); setSpeed(1); }
    if (next === "warm") { setVoice("voice.feminine.warm"); setSpeed(0.95); }
    if (next === "deep") { setVoice("voice.masculine.warm"); setSpeed(0.95); }
  };

  return (
    <div className="st-workspace" data-testid="workspace-speak">
      <div className="st-workspace-head">
        <h2 className="st-section-title">{t(strings.studio.speak.heading)}</h2>
        <span className="st-trust-line"><ShieldCheck size={14} aria-hidden="true" /> {t(strings.studio.speak.trust)}</span>
      </div>
      <label className="st-label" htmlFor="speak-text">
        {t(strings.studio.speak.textLabel)}
        <textarea
          id="speak-text"
          className="st-textarea"
          data-testid="speak-text"
          value={text}
          onChange={(event) => setText(event.target.value)}
          placeholder={t(strings.studio.speak.placeholder)}
        />
      </label>
      <div className="st-stack-sm">
        <span className="st-legend">{t(strings.studio.speak.style)}</span>
        <div className="st-chips" role="group" aria-label={t(strings.studio.speak.style)}>
          {(["natural", "warm", "deep"] as const).map((id) => (
            <button
              key={id}
              type="button"
              className="st-chip-btn"
              aria-pressed={style === id}
              onClick={() => applyStyle(id)}
            >
              {t(strings.studio.speak.styles[id])}
            </button>
          ))}
        </div>
      </div>
      <div className="st-grid-2">
        <label className="st-label" htmlFor="speak-voice">
          {t(strings.studio.speak.voice)}
          <select id="speak-voice" className="st-select" value={voice} onChange={(event) => setVoice(event.target.value)}>
            {VOICES.map((item) => <option key={item.id} value={item.id}>{t(item.labelKey)}</option>)}
          </select>
        </label>
        <label className="st-label" htmlFor="speak-speed">
          {t(strings.studio.speak.speed)}
          <select id="speak-speed" className="st-select" value={speed} onChange={(event) => setSpeed(Number(event.target.value))}>
            <option value={0.9}>{t(strings.studio.speak.speeds.relaxed)}</option>
            <option value={1}>{t(strings.studio.speak.speeds.normal)}</option>
            <option value={1.15}>{t(strings.studio.speak.speeds.brisk)}</option>
          </select>
        </label>
      </div>
      <div className="st-row">
        <button
          type="button"
          className="st-btn st-btn--lg"
          onClick={() => void preview.run({ text, voice, speed })}
          disabled={!text.trim() || preview.busy}
          data-testid="speak-run"
        >
          {preview.busy ? <Loader2 size={16} className="animate-spin" aria-hidden="true" /> : <Volume2 size={16} aria-hidden="true" />}
          {preview.busy ? t(strings.studio.speak.busy) : t(strings.studio.speak.run)}
        </button>
        <span className="st-hint">{t(strings.studio.speak.hint)}</span>
      </div>
      {preview.error ? (
        <div className="st-note st-note--danger" role="alert">
          <p style={{ margin: "0 0 8px" }}>{preview.error}</p>
          <button type="button" className="st-btn st-btn--secondary st-btn--sm" onClick={() => void preview.run({ text, voice, speed })}>
            <RefreshCw size={14} aria-hidden="true" /> {t(strings.studio.common.tryAgain)}
          </button>
        </div>
      ) : null}
      {preview.url ? (
        <div className="st-result" data-testid="speak-result">
          <h3 className="st-result-title">{t(strings.studio.speak.resultTitle)}</h3>
          <audio className="st-audio" controls preload="none" src={preview.url} aria-label={t(strings.studio.speak.audioAria)}>
            <track kind="captions" srcLang="en" />
          </audio>
          <p className="st-hint">{t(strings.studio.speak.resultHint)}</p>
          {preview.trace ? <p className="st-hint">{preview.trace}</p> : null}
        </div>
      ) : null}
    </div>
  );
}

/* ---------------------------------- Direct ---------------------------------- */

const EMOTIONS = [
  { id: "neutral", labelKey: strings.studio.direct.emotions.neutral },
  { id: "warm", labelKey: strings.studio.direct.emotions.warm },
  { id: "excited", labelKey: strings.studio.direct.emotions.excited },
  { id: "calm", labelKey: strings.studio.direct.emotions.calm },
] as const;
type EmotionId = (typeof EMOTIONS)[number]["id"];
type PauseId = "natural" | "short" | "dramatic";
const PAUSE_SUMMARY_KEYS = {
  natural: strings.studio.direct.pauseSummary.natural,
  short: strings.studio.direct.pauseSummary.short,
  dramatic: strings.studio.direct.pauseSummary.dramatic,
} as const;
const EMOTION_SPEED_FACTOR: Record<EmotionId, number> = { neutral: 1, warm: 0.97, excited: 1.1, calm: 0.9 };

function applyPauseStyle(text: string, pauses: PauseId): string {
  const trimmed = text.trim();
  if (!trimmed || pauses === "natural") return trimmed;
  if (pauses === "short") {
    return trimmed
      .replace(/\s*[—–]\s*/g, " ")
      .replace(/([,;:])\s+/g, "$1 ")
      .replace(/\s{2,}/g, " ");
  }
  return trimmed
    .replace(/([.!?])\s*/g, "$1… ")
    .replace(/([,;:])\s*/g, "$1… ")
    .replace(/…\s*…/g, "…")
    .trim();
}

function DirectWorkspace() {
  const { t } = useTranslation();
  const [voice, setVoice] = useState("voice.feminine.warm");
  const [emotion, setEmotion] = useState<EmotionId>("warm");
  const [energy, setEnergy] = useState(50);
  const [pace, setPace] = useState(50);
  const [pauses, setPauses] = useState<PauseId>("natural");
  const [script, setScript] = usePersistentText(DIRECT_SCRIPT_KEY);
  const preview = useSynthesisPreview(strings.studio.direct.failed);

  const energyKey = energy < 34 ? strings.studio.direct.levels.gentle : energy < 67 ? strings.studio.direct.levels.balanced : strings.studio.direct.levels.high;
  const paceKey = pace < 34 ? strings.studio.direct.levels.slow : pace < 67 ? strings.studio.direct.levels.steady : strings.studio.direct.levels.quick;
  const speed = Math.min(
    2,
    Math.max(
      0.5,
      Number(((0.8 + (pace / 100) * 0.35) * (0.88 + (energy / 100) * 0.24) * EMOTION_SPEED_FACTOR[emotion]).toFixed(2)),
    ),
  );
  const directedScript = applyPauseStyle(script, pauses);
  const emotionLabelKey = EMOTIONS.find((item) => item.id === emotion)?.labelKey ?? strings.studio.direct.emotions.warm;

  return (
    <div className="st-workspace" data-testid="workspace-direct">
      <div className="st-workspace-head">
        <h2 className="st-section-title">{t(strings.studio.direct.heading)}</h2>
        <span className="st-trust-line">{t(strings.studio.direct.trust)}</span>
      </div>
      <label className="st-label" htmlFor="direct-script">
        {t(strings.studio.direct.script)}
        <textarea
          id="direct-script"
          className="st-textarea"
          value={script}
          onChange={(event) => setScript(event.target.value)}
          placeholder={t(strings.studio.direct.placeholder)}
        />
      </label>
      <div className="st-grid-2">
        <label className="st-label" htmlFor="direct-voice">
          {t(strings.studio.direct.voice)}
          <select id="direct-voice" className="st-select" value={voice} onChange={(event) => setVoice(event.target.value)}>
            {VOICES.map((item) => <option key={item.id} value={item.id}>{t(item.labelKey)}</option>)}
          </select>
        </label>
        <label className="st-label" htmlFor="direct-pauses">
          {t(strings.studio.direct.pauses)}
          <select id="direct-pauses" className="st-select" value={pauses} onChange={(event) => setPauses(event.target.value as PauseId)}>
            <option value="natural">{t(strings.studio.direct.pauseOptions.natural)}</option>
            <option value="short">{t(strings.studio.direct.pauseOptions.short)}</option>
            <option value="dramatic">{t(strings.studio.direct.pauseOptions.dramatic)}</option>
          </select>
        </label>
      </div>
      <fieldset className="st-fieldset">
        <legend className="st-legend">{t(strings.studio.direct.emotion)}</legend>
        <div className="st-chips" role="group" aria-label={t(strings.studio.direct.emotion)}>
          {EMOTIONS.map((item) => (
            <button
              key={item.id}
              type="button"
              className="st-chip-btn"
              aria-pressed={emotion === item.id}
              onClick={() => setEmotion(item.id)}
            >
              {t(item.labelKey)}
            </button>
          ))}
        </div>
      </fieldset>
      <div className="st-grid-2">
        <label className="st-label" htmlFor="direct-energy">
          {t(strings.studio.direct.energyLabel, { label: t(energyKey) })}
          <span className="st-slider-row">
            <input id="direct-energy" type="range" min={0} max={100} value={energy} onChange={(event) => setEnergy(Number(event.target.value))} />
            <span className="st-slider-value">{energy}</span>
          </span>
        </label>
        <label className="st-label" htmlFor="direct-pace">
          {t(strings.studio.direct.paceLabel, { label: t(paceKey) })}
          <span className="st-slider-row">
            <input id="direct-pace" type="range" min={0} max={100} value={pace} onChange={(event) => setPace(Number(event.target.value))} />
            <span className="st-slider-value">{pace}</span>
          </span>
        </label>
      </div>
      <p className="st-note">
        {t(strings.studio.direct.summary, {
          emotion: t(emotionLabelKey),
          energy: t(energyKey),
          pace: t(paceKey),
          pauses: t(PAUSE_SUMMARY_KEYS[pauses]),
        })}
      </p>
      <p className="st-legal">{t(strings.studio.direct.honestNote)}</p>
      <div className="st-row">
        <button
          type="button"
          className="st-btn"
          onClick={() => void preview.run({ text: directedScript, voice, speed })}
          disabled={!script.trim() || preview.busy}
          data-testid="direct-run"
        >
          {preview.busy ? <Loader2 size={16} className="animate-spin" aria-hidden="true" /> : <SlidersHorizontal size={16} aria-hidden="true" />}
          {preview.busy ? t(strings.studio.direct.busy) : t(strings.studio.direct.run)}
        </button>
      </div>
      {preview.error ? (
        <div className="st-note st-note--danger" role="alert">
          <p style={{ margin: "0 0 8px" }}>{preview.error}</p>
          <button type="button" className="st-btn st-btn--secondary st-btn--sm" onClick={() => void preview.run({ text: directedScript, voice, speed })}>
            <RefreshCw size={14} aria-hidden="true" /> {t(strings.studio.common.tryAgain)}
          </button>
        </div>
      ) : null}
      {preview.url ? (
        <div className="st-result" data-testid="direct-result">
          <h3 className="st-result-title">{t(strings.studio.direct.resultTitle)}</h3>
          <audio className="st-audio" controls preload="none" src={preview.url} aria-label={t(strings.studio.direct.audioAria)}>
            <track kind="captions" srcLang="en" />
          </audio>
          {preview.trace ? <p className="st-hint">{preview.trace}</p> : null}
        </div>
      ) : null}
    </div>
  );
}

/* ---------------------------------- Clone ----------------------------------- */

const CLONE_CONSENT_KEY = "audio-tools.studio.clone-consent.v1";

interface SavedConsent {
  saved: boolean;
  name: string;
  sampleName: string;
  sampleSize: number;
  savedAt: string;
}

function readCloneConsent(): SavedConsent {
  try {
    const raw = window.localStorage.getItem(CLONE_CONSENT_KEY);
    if (!raw) return { saved: false, name: "", sampleName: "", sampleSize: 0, savedAt: "" };
    const parsed = JSON.parse(raw) as Partial<SavedConsent>;
    return {
      saved: parsed.saved === true,
      name: typeof parsed.name === "string" ? parsed.name : "",
      sampleName: typeof parsed.sampleName === "string" ? parsed.sampleName : "",
      sampleSize: typeof parsed.sampleSize === "number" ? parsed.sampleSize : 0,
      savedAt: typeof parsed.savedAt === "string" ? parsed.savedAt : "",
    };
  } catch {
    return { saved: false, name: "", sampleName: "", sampleSize: 0, savedAt: "" };
  }
}

function CloneWorkspace() {
  const { t } = useTranslation();
  const initial = readCloneConsent();
  const [permission, setPermission] = useState(false);
  const [adult, setAdult] = useState(false);
  const [revocable, setRevocable] = useState(false);
  const [name, setName] = useState(initial.name);
  const [sample, setSample] = useState<File | null>(null);
  const [saved, setSaved] = useState(initial.saved);
  const [sampleName, setSampleName] = useState(initial.sampleName);
  const [sampleSize, setSampleSize] = useState(initial.sampleSize);
  const [savedAt, setSavedAt] = useState(initial.savedAt);
  const sampleRef = useRef<HTMLInputElement>(null);

  const ready = permission && adult && revocable && name.trim().length > 0 && sample !== null;

  const saveConsent = () => {
    const record: SavedConsent = {
      saved: true,
      name: name.trim(),
      sampleName: sample?.name ?? sampleName,
      sampleSize: sample?.size ?? sampleSize,
      savedAt: new Date().toISOString(),
    };
    try {
      window.localStorage.setItem(CLONE_CONSENT_KEY, JSON.stringify({
        ...record,
        permission: true,
        adult: true,
        revocable: true,
        disclosure: true,
      }));
    } catch {
      /* storage unavailable; consent still holds for this visit */
    }
    setSampleName(record.sampleName);
    setSampleSize(record.sampleSize);
    setSavedAt(record.savedAt);
    setSaved(true);
  };

  const deleteConsent = () => {
    try {
      window.localStorage.removeItem(CLONE_CONSENT_KEY);
    } catch {
      /* ignore */
    }
    setSaved(false);
    setPermission(false);
    setAdult(false);
    setRevocable(false);
    setName("");
    setSample(null);
    setSampleName("");
    setSampleSize(0);
    setSavedAt("");
  };

  const downloadConsent = () => {
    const record = {
      voiceName: name.trim(),
      referenceRecording: sampleName,
      referenceBytes: sampleSize,
      permission: true,
      adultOnly: true,
      revocable: true,
      disclosure: "AI-generated voice",
      savedAt,
    };
    const blob = new Blob([JSON.stringify(record, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = `consent-${name.trim().replace(/[^a-z0-9]+/gi, "-").toLowerCase() || "voice"}.json`;
    anchor.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="st-workspace" data-testid="workspace-clone">
      <div className="st-workspace-head">
        <h2 className="st-section-title">{t(strings.studio.clone.heading)}</h2>
        <span className="st-trust-line"><ShieldCheck size={14} aria-hidden="true" /> {t(strings.studio.clone.trust)}</span>
      </div>
      {!saved ? (
        <>
          <label className="st-label" htmlFor="clone-name">
            {t(strings.studio.clone.nameLabel)}
            <input
              id="clone-name"
              className="st-input"
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder={t(strings.studio.clone.namePlaceholder)}
            />
          </label>
          <div className="st-stack-sm">
            <span className="st-label">{t(strings.studio.clone.sampleLabel)}</span>
            <input
              ref={sampleRef}
              id="clone-sample"
              className="st-sr"
              type="file"
              accept="audio/*"
              aria-label={t(strings.studio.clone.sampleLabel)}
              onChange={(event) => setSample(event.currentTarget.files?.[0] ?? null)}
            />
            <div className="st-row">
              <button type="button" className="st-btn st-btn--secondary" onClick={() => sampleRef.current?.click()}>
                <Upload size={16} aria-hidden="true" /> {t(strings.studio.clone.chooseRecording)}
              </button>
              {sample ? (
                <span className="st-hint">{t(strings.studio.clone.sampleChosen, { name: sample.name, size: formatBytes(sample.size) })}</span>
              ) : null}
            </div>
          </div>
          <ul className="st-consent-list">
            <li>
              <label className="st-check">
                <input type="checkbox" checked={permission} onChange={(event) => setPermission(event.target.checked)} />
                <span>{t(strings.studio.clone.consentPermission)}</span>
              </label>
            </li>
            <li>
              <label className="st-check">
                <input type="checkbox" checked={adult} onChange={(event) => setAdult(event.target.checked)} />
                <span>{t(strings.studio.clone.consentAdult)}</span>
              </label>
            </li>
            <li>
              <label className="st-check">
                <input type="checkbox" checked={revocable} onChange={(event) => setRevocable(event.target.checked)} />
                <span>{t(strings.studio.clone.consentRevocable)}</span>
              </label>
            </li>
          </ul>
          <p className="st-legal">{t(strings.studio.clone.disclosure)}</p>
          <div className="st-row">
            <button
              type="button"
              className="st-btn"
              disabled={!ready}
              onClick={saveConsent}
              data-testid="clone-save-consent"
            >
              <ShieldCheck size={16} aria-hidden="true" /> {t(strings.studio.clone.save)}
            </button>
            <span className="st-hint">{ready ? t(strings.studio.clone.hint) : t(strings.studio.clone.needSample)}</span>
          </div>
        </>
      ) : (
        <>
          <div className="st-note st-note--success" role="status" data-testid="clone-consent-saved">
            <CheckCircle2 size={16} aria-hidden="true" style={{ verticalAlign: "middle", marginRight: 6 }} />
            {name.trim() ? t(strings.studio.clone.savedName, { name: name.trim() }) : t(strings.studio.clone.saved)}
          </div>
          {savedAt ? (
            <p className="st-hint">
              {t(strings.studio.clone.consentRecorded, { at: new Date(savedAt).toLocaleString() })}
              {sampleName ? ` · ${sampleName}${sampleSize ? ` (${formatBytes(sampleSize)})` : ""}` : ""}
            </p>
          ) : null}
          <p className="st-legal">{t(strings.studio.clone.disclosure)}</p>
          <p className="st-note">{t(strings.studio.clone.needProvider)}</p>
          <div className="st-row">
            <a href="/configuration" className="st-btn">{t(strings.studio.clone.openProvider)}</a>
            <button type="button" className="st-btn st-btn--secondary" onClick={downloadConsent}>
              <Download size={16} aria-hidden="true" /> {t(strings.studio.clone.downloadConsent)}
            </button>
            <button type="button" className="st-btn st-btn--ghost" onClick={deleteConsent}>
              {t(strings.studio.clone.deleteConsent)}
            </button>
          </div>
        </>
      )}
    </div>
  );
}

/* --------------------------------- Converse --------------------------------- */

type AvailabilityState =
  | { state: "checking" }
  | { state: "available"; provider: string; model: string }
  | { state: "unavailable" | "sign-in" | "unsupported-browser" }
  | { state: "error"; message: string };

function ConverseWorkspace() {
  const { t } = useTranslation();
  const [availability, setAvailability] = useState<AvailabilityState>({ state: "checking" });
  const [nonce, setNonce] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setAvailability({ state: "checking" });
    getConversationAvailability(controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        if (result.status === "available") {
          setAvailability({ state: "available", provider: result.provider, model: result.model });
        } else {
          setAvailability({ state: result.status });
        }
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return;
        setAvailability({ state: "error", message: humanError(error, t(strings.studio.common.unknownError)) });
      });
    return () => controller.abort();
  }, [nonce, t]);

  return (
    <div className="st-workspace" data-testid="workspace-converse">
      <div className="st-workspace-head">
        <h2 className="st-section-title">{t(strings.studio.converse.heading)}</h2>
        <span className="st-trust-line"><ShieldCheck size={14} aria-hidden="true" /> {t(strings.studio.converse.trust)}</span>
      </div>
      {availability.state === "checking" ? (
        <p className="st-note" role="status">
          <Loader2 size={16} className="animate-spin" aria-hidden="true" style={{ verticalAlign: "middle", marginRight: 6 }} />
          {t(strings.studio.converse.checking)}
        </p>
      ) : null}
      {availability.state === "available" ? (
        <>
          <div className="st-note st-note--success" role="status" data-testid="converse-status">
            <CheckCircle2 size={16} aria-hidden="true" style={{ verticalAlign: "middle", marginRight: 6 }} />
            {t(strings.studio.converse.ready, { provider: availability.provider, model: availability.model })}
          </div>
          <p className="st-hint">{t(strings.studio.converse.capHint)}</p>
          <div className="st-row">
            <Link to="/conversation" className="st-btn">{t(strings.studio.converse.start)}</Link>
          </div>
        </>
      ) : null}
      {availability.state === "unavailable" || availability.state === "sign-in" || availability.state === "unsupported-browser" ? (
        <>
          <div className="st-note st-note--warn" role="status" data-testid="converse-status">
            <AlertCircle size={16} aria-hidden="true" style={{ verticalAlign: "middle", marginRight: 6 }} />
            {availability.state === "unsupported-browser"
              ? t(strings.studio.converse.unsupported)
              : t(strings.studio.converse.unavailable)}
          </div>
          <p className="st-hint">{t(strings.studio.converse.fallbackHint)}</p>
        </>
      ) : null}
      {availability.state === "error" ? (
        <div className="st-note st-note--danger" role="alert">
          {t(strings.studio.converse.errorPrefix)} {availability.message}
        </div>
      ) : null}
      {availability.state !== "checking" && availability.state !== "available" ? (
        <div className="st-row">
          <button type="button" className="st-btn st-btn--secondary" onClick={() => setNonce((value) => value + 1)}>
            <RefreshCw size={16} aria-hidden="true" /> {t(strings.studio.converse.checkAgain)}
          </button>
          <Link to="/" className="st-btn st-btn--ghost">{t(strings.studio.converse.reviewRoute)}</Link>
        </div>
      ) : null}
    </div>
  );
}

/* ----------------------------------- Page ----------------------------------- */

export function StudioJobPage() {
  const { t } = useTranslation();
  const params = useParams<{ job: string }>();
  const job = params.job as JobId | undefined;

  if (!job || !(job in JOB_META)) {
    return (
      <div className="st-job-page">
        <div className="st-workspace">
          <h1 className="st-title">{t(strings.studio.jobMeta.notFoundHeading)}</h1>
          <p className="st-subtitle">{t(strings.studio.jobMeta.notFoundBody)}</p>
          <div><Link to="/" className="st-btn">{t(strings.studio.common.allJobs)}</Link></div>
        </div>
      </div>
    );
  }

  const meta = JOB_META[job];

  return (
    <div className="st-job-page">
      <div>
        <Link to="/" className="st-nav-link" style={{ paddingLeft: 0, marginLeft: -4 }}>
          <ArrowLeft size={16} aria-hidden="true" /> {t(strings.studio.common.allJobs)}
        </Link>
        <p className="st-eyebrow" style={{ marginTop: 12 }}>{t(strings.studio.jobMeta.eyebrow)}</p>
        <h1 className="st-title">{t(meta.nameKey)}</h1>
        <p className="st-subtitle">{t(meta.descKey)}</p>
      </div>
      {job === "dictate" ? <DictateWorkspace /> : null}
      {job === "transcribe" ? <TranscribeWorkspace /> : null}
      {job === "speak" ? <SpeakWorkspace /> : null}
      {job === "direct" ? <DirectWorkspace /> : null}
      {job === "clone" ? <CloneWorkspace /> : null}
      {job === "converse" ? <ConverseWorkspace /> : null}
      <div className="st-foot">
        <span>
          {t(strings.studio.jobMeta.advancedPrefix)}
          <a href="/diagnostics" className="st-link">{t(strings.studio.jobMeta.advancedLink)}</a>
          {t(strings.studio.jobMeta.advancedSuffix)}
        </span>
        <Link to="/" className="st-link">{t(strings.studio.common.allJobs)}</Link>
      </div>
    </div>
  );
}
