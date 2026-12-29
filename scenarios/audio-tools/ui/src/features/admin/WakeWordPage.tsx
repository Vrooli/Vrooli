import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loader2, Mic, Square } from "lucide-react";

import { MAX_ENROLLMENT_SAMPLES as MAX_SAMPLES, MIN_ENROLLMENT_SAMPLES as MIN_SAMPLES } from "@vrooli/audio-capture-browser";
import { Panel } from "../../components/ui/panel";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { useToastActions } from "@vrooli/react-component-library/ToastManager/1";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { ApiErrorState } from "../../components/composites/ApiErrorState";
import { LoadingRows } from "../../components/composites/LoadingRows";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import {
  deleteWakeWordTemplate,
  getWakeWordConfig,
  saveWakeWordTemplate,
  type WakeWordSample,
} from "../../services/wakeWord";
import { recordWakeWordSample, type RecordHandle } from "./wakeWordRecorder";
import { CHECK_SECONDS, useWakeWordCheck } from "./useWakeWordCheck";


const MIN_THRESHOLD = 0.1;
const MAX_THRESHOLD = 0.95;
const THRESHOLD_STEP = 0.05;
const DEFAULT_THRESHOLD = 0.6;
const templateKey = ["wakeWord", "config"] as const;

export function WakeWordPage() {
  const { t } = useTranslation();
  const { push } = useToastActions();
  const qc = useQueryClient();
  const config = useQuery({ queryKey: templateKey, queryFn: getWakeWordConfig });

  const [label, setLabel] = useState("");
  const [threshold, setThreshold] = useState(DEFAULT_THRESHOLD);
  const [samples, setSamples] = useState<WakeWordSample[]>([]);
  const [recordHandle, setRecordHandle] = useState<RecordHandle | null>(null);
  const [recordError, setRecordError] = useState<string | null>(null);
  const [requestingMic, setRequestingMic] = useState(false);
  const draft = samples.length > 0;
  const saved = config.data?.configured ? config.data.template : undefined;
  const check = useWakeWordCheck(draft ? samples : saved?.samples, draft ? threshold : saved?.threshold || DEFAULT_THRESHOLD);
  const attemptRef = useRef<AbortController | null>(null);
  const [hydrated, setHydrated] = useState(false);
  useEffect(() => () => {
    const attempt = attemptRef.current;
    attemptRef.current = null;
    attempt?.abort();
  }, []);

  // Restore the label and threshold on first load. Enrollment counts only
  // samples recorded for this replacement template.
  if (config.data && !hydrated) {
    setHydrated(true);
    const tpl = config.data.template;
    if (tpl) {
      setLabel(tpl.label);
      if (tpl.threshold > 0) setThreshold(tpl.threshold);
    }
  }

  const saveMut = useMutation({
    mutationFn: () => saveWakeWordTemplate({ label, threshold, samples }),
    onSuccess: (saved) => {
      qc.setQueryData(templateKey, saved);
      setSamples([]);
      push({ title: t(strings.wakeWordAdmin.saveSuccess) });
    },
  });

  const deleteMut = useMutation({
    mutationFn: deleteWakeWordTemplate,
    onSuccess: (cleared) => {
      qc.setQueryData(templateKey, cleared);
      setSamples([]);
      setLabel("");
      setThreshold(DEFAULT_THRESHOLD);
      push({ title: t(strings.wakeWordAdmin.deleteSuccess) });
    },
  });

  const startRecording = async () => {
    if (samples.length >= MAX_SAMPLES || attemptRef.current || check.active) return;
    const attempt = new AbortController();
    attemptRef.current = attempt;
    setRecordError(null);
    setRequestingMic(true);
    try {
      const handle = await recordWakeWordSample(attempt.signal);
      if (!attempt.signal.aborted) {
        setRequestingMic(false);
        setRecordHandle(handle);
      }
      const sample = await handle.done;
      if (attempt.signal.aborted) return;
      setSamples((prev) => (prev.length >= MAX_SAMPLES ? prev : [...prev, sample]));
    } catch (error) {
      if (!attempt.signal.aborted) {
        const permissionDenied = error instanceof DOMException && error.name === "NotAllowedError";
        setRecordError(error instanceof Error && !permissionDenied ? error.message : t(strings.wakeWordAdmin.micDenied));
      }
    } finally {
      if (attemptRef.current === attempt) {
        attemptRef.current = null;
        setRequestingMic(false);
        setRecordHandle(null);
      }
    }
  };

  const removeSample = (index: number) => {
    setSamples((prev) => prev.filter((_, i) => i !== index));
  };

  if (config.isPending) {
    return (
      <div className="flex flex-col gap-4">
        <PageHeader
          title={t(strings.wakeWordAdmin.pageTitle)}
          description={t(strings.wakeWordAdmin.pageDescription)}
        />
        <LoadingRows />
      </div>
    );
  }

  if (config.isError) {
    return (
      <div className="flex flex-col gap-4">
        <PageHeader
          title={t(strings.wakeWordAdmin.pageTitle)}
          description={t(strings.wakeWordAdmin.pageDescription)}
        />
        <ApiErrorState error={config.error} onRetry={() => void config.refetch()} />
      </div>
    );
  }

  const cfg = config.data;
  const canSave = samples.length >= MIN_SAMPLES && samples.length <= MAX_SAMPLES && label.trim() !== "";
  const atMax = samples.length >= MAX_SAMPLES;
  const recording = recordHandle !== null;
  const busy = requestingMic || recording || saveMut.isPending || deleteMut.isPending;
  const canTest = draft ? samples.length >= MIN_SAMPLES : !!saved?.samples.length;
  const labels = strings.wakeWordAdmin;
  const testingPhrase = check.active && check.mode === "phrase";
  const testingSimilar = check.active && check.mode === "similar";
  const message = {
    idle: labels.testHelp, starting: labels.testStarting,
    listening: testingSimilar ? labels.similarListening : labels.testListening,
    triggered: labels.similarTriggered, ignored: labels.similarIgnored, unheard: labels.similarUnheard,
    matched: labels.testMatched, missed: labels.testMissed, error: labels.testError,
  }[check.state];

  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t(strings.wakeWordAdmin.pageTitle)}
        description={t(strings.wakeWordAdmin.pageDescription)}
      />

      <Panel title={t(strings.wakeWordAdmin.statusTitle)}>
        <dl className="grid grid-cols-2 gap-2 px-4 py-3 text-xs">
          <dt className="text-app-muted-foreground">{t(strings.wakeWordAdmin.statusConfigured)}</dt>
          <dd>{String(cfg.configured)}</dd>
          <dt className="text-app-muted-foreground">{t(strings.wakeWordAdmin.statusSampleCount)}</dt>
          <dd>{cfg.template?.samples.length ?? 0}</dd>
        </dl>
        {!cfg.configured ? (
          <p className="px-4 pb-3 text-sm text-app-muted-foreground">
            {t(strings.wakeWordAdmin.noTemplate)}
          </p>
        ) : null}
      </Panel>

      <Panel title={t(strings.wakeWordAdmin.enrollTitle)}>
        <div className="flex flex-col gap-4 px-4 py-3">
          <label className="flex flex-col gap-1 text-sm">
            {t(strings.wakeWordAdmin.labelField)}
            <Input
              disabled={check.active}
              value={label}
              onChange={(e) => setLabel(e.target.value)}
              placeholder={t(strings.wakeWordAdmin.labelPlaceholder)}
              data-testid={selectors.wakeWord.label}
            />
          </label>

          <label className="flex flex-col gap-1 text-sm">
            <span className="flex items-center justify-between">
              {t(strings.wakeWordAdmin.thresholdField)}
              <span className="font-mono text-xs text-app-muted-foreground">{threshold.toFixed(2)}</span>
            </span>
            <input
              disabled={check.active}
              type="range"
              min={MIN_THRESHOLD}
              max={MAX_THRESHOLD}
              step={THRESHOLD_STEP}
              value={threshold}
              onChange={(e) => setThreshold(parseFloat(e.target.value))}
              data-testid={selectors.wakeWord.threshold}
            />
            <span className="text-xs text-app-muted-foreground">{t(strings.wakeWordAdmin.thresholdHelp)}</span>
          </label>

          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{t(strings.wakeWordAdmin.samplesTitle)}</span>
            <p className="text-xs text-app-muted-foreground">{t(strings.wakeWordAdmin.samplesHelp)}</p>
            <p
              className="text-xs text-app-muted-foreground"
              data-testid={selectors.wakeWord.sampleCount}
              data-count={samples.length}
              data-max={MAX_SAMPLES}
            >
              {t(strings.wakeWordAdmin.sampleCountStatus, { count: samples.length, max: MAX_SAMPLES })}
            </p>
            <ul className="flex flex-col gap-1">
              {samples.map((_, index) => (
                <li
                  key={index}
                  data-testid={selectors.wakeWord.sampleRow({ index: String(index) })}
                  className="flex items-center justify-between rounded-control border border-app-border px-3 py-1.5 text-sm"
                >
                  <span>{t(strings.wakeWordAdmin.sampleRow, { index: index + 1 })}</span>
                  <Button type="button" variant="ghost" size="sm" disabled={check.active || busy} onClick={() => removeSample(index)}>
                    {t(strings.wakeWordAdmin.removeSample)}
                  </Button>
                </li>
              ))}
            </ul>
            <div>
              <Button
                type="button"
                variant={recording ? "ghost" : "default"}
                disabled={!recording && (atMax || check.active || busy)}
                aria-pressed={recording}
                data-testid={selectors.wakeWord.record}
                onClick={() => (recordHandle ? recordHandle.stop() : void startRecording())}
              >
                {recording ? (
                  <>
                    <Square className="h-4 w-4" aria-hidden="true" />
                    {t(strings.wakeWordAdmin.recordingButton)}
                  </>
                ) : (
                  <>
                    <Mic className="h-4 w-4" aria-hidden="true" />
                    {t(strings.wakeWordAdmin.recordButton)}
                  </>
                )}
              </Button>
            </div>
            {atMax ? (
              <p className="text-xs text-app-warning">
                {t(strings.wakeWordAdmin.maxSamplesReached, { max: MAX_SAMPLES })}
              </p>
            ) : null}
            {samples.length < MIN_SAMPLES ? (
              <p className="text-xs text-app-muted-foreground">
                {t(strings.wakeWordAdmin.needMinSamples, { min: MIN_SAMPLES })}
              </p>
            ) : null}
            {recordError ? <p role="alert" className="text-xs text-app-danger">{recordError}</p> : null}
          </div>

          <div className="flex flex-wrap items-center gap-3 rounded-control border border-app-border p-3">
            <Button type="button" variant="ghost" data-testid={selectors.wakeWord.test}
              disabled={!canTest || busy || testingSimilar} onClick={() => void check.toggle("phrase")}>
              {t(testingPhrase ? labels.testStop : draft ? labels.testDraft : labels.testSaved)}
            </Button>
            <Button type="button" variant="ghost" data-testid={selectors.wakeWord.testSimilar}
              disabled={!canTest || busy || testingPhrase} onClick={() => void check.toggle("similar")}>
              {t(testingSimilar ? labels.testStop : labels.testSimilar)}
            </Button>
            <p role="status" data-testid={selectors.wakeWord.testStatus} data-state={check.state} data-mode={check.mode}
              className={`min-w-40 flex-1 text-sm ${check.state === "triggered" ? "text-app-warning" : "text-app-muted-foreground"}`}>
              {t(message, { seconds: CHECK_SECONDS })}
            </p>
          </div>

          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              disabled={!canSave || check.active || busy}
              data-testid={selectors.wakeWord.save}
              onClick={() => saveMut.mutate()}
            >
              {saveMut.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
              ) : null}
              {t(strings.wakeWordAdmin.saveButton)}
            </Button>
            <Button
              type="button"
              variant="ghost"
              disabled={!cfg.configured || check.active || busy}
              data-testid={selectors.wakeWord.delete}
              onClick={() => deleteMut.mutate()}
            >
              {t(strings.wakeWordAdmin.deleteButton)}
            </Button>
          </div>
        </div>
      </Panel>
    </div>
  );
}
