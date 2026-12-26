import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { ArrowLeft, Check, CheckCircle2, Mic } from "lucide-react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { StudioSetupFrame } from "./StudioShell";
import {
  DEFAULT_CONFIG,
  USE_CASE_LABEL_KEYS,
  useStudioConfig,
  type UseCase,
} from "./studioState";

const USE_CASES = [
  { id: "everyday", titleKey: strings.studio.setup.usecases.everyday.title, descKey: strings.studio.setup.usecases.everyday.desc },
  { id: "meetings", titleKey: strings.studio.setup.usecases.meetings.title, descKey: strings.studio.setup.usecases.meetings.desc },
  { id: "creating", titleKey: strings.studio.setup.usecases.creating.title, descKey: strings.studio.setup.usecases.creating.desc },
  { id: "everything", titleKey: strings.studio.setup.usecases.everything.title, descKey: strings.studio.setup.usecases.everything.desc },
] as const;

type MicState = "idle" | "checking" | "ok" | "warn";
type MicMessageKey =
  | typeof strings.studio.setup.micAlready
  | typeof strings.studio.setup.micIdle
  | typeof strings.studio.setup.micChecking
  | typeof strings.studio.setup.micOk
  | typeof strings.studio.setup.micWarn;

export function StudioSetup() {
  const { t } = useTranslation();
  const { config, update } = useStudioConfig();
  const [step, setStep] = useState(0);
  const [useCase, setUseCase] = useState<UseCase>(config.useCase);
  const [micState, setMicState] = useState<MicState>(config.micChecked ? "ok" : "idle");
  const [micMessageKey, setMicMessageKey] = useState<MicMessageKey>(
    config.micChecked ? strings.studio.setup.micAlready : strings.studio.setup.micIdle,
  );
  const startedAt = useRef<number>(typeof performance !== "undefined" ? performance.now() : 0);
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    headingRef.current?.focus({ preventScroll: true });
  }, [step]);

  const finish = (overrides?: { useCase?: UseCase; micChecked?: boolean }) => {
    const elapsed = typeof performance !== "undefined" ? Math.round(performance.now() - startedAt.current) : 0;
    update({
      completed: true,
      useCase: overrides?.useCase ?? useCase,
      micChecked: overrides?.micChecked ?? micState === "ok",
      completedAt: new Date().toISOString(),
      durationMs: elapsed,
    });
    setStep(2);
  };

  const useDefaultsNow = () => {
    setUseCase(DEFAULT_CONFIG.useCase);
    setMicState("idle");
    finish({ useCase: DEFAULT_CONFIG.useCase, micChecked: false });
  };

  const testMic = async () => {
    setMicState("checking");
    setMicMessageKey(strings.studio.setup.micChecking);
    try {
      if (typeof navigator.mediaDevices === "undefined" || typeof navigator.mediaDevices.getUserMedia !== "function") throw new Error("unsupported");
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      stream.getTracks().forEach((track) => track.stop());
      setMicState("ok");
      setMicMessageKey(strings.studio.setup.micOk);
    } catch {
      setMicState("warn");
      setMicMessageKey(strings.studio.setup.micWarn);
    }
  };

  const totalSteps = 2;
  const shownStep = Math.min(step + 1, totalSteps);
  const progress = step >= 2 ? 100 : Math.round(((step + 1) / (totalSteps + 1)) * 100);

  return (
    <StudioSetupFrame>
      {step < 2 ? (
        <div className="st-progress" data-testid="setup-progress">
          <span>{t(strings.studio.setup.stepProgress, { step: shownStep, total: totalSteps })}</span>
          <div
            className="st-progress-track"
            role="progressbar"
            aria-label={t(strings.studio.setup.progressAria)}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={progress}
          >
            <div className="st-progress-fill" style={{ width: `${progress}%` }} />
          </div>
        </div>
      ) : null}

      <div className="st-setup-card" data-testid={`setup-step-${step}`}>
        {step === 0 ? (
          <>
            <div>
              <p className="st-eyebrow">
                {config.completed ? t(strings.studio.setup.adjustEyebrow) : t(strings.studio.setup.quickEyebrow)}
              </p>
              <h1 ref={headingRef} tabIndex={-1} style={{ outline: "none" }}>{t(strings.studio.setup.headingUse)}</h1>
              <p>{t(strings.studio.setup.introUse)}</p>
            </div>
            <fieldset className="st-fieldset">
              <legend className="st-legend">{t(strings.studio.setup.legendUse)}</legend>
              {USE_CASES.map((option) => (
                <label
                  key={option.id}
                  htmlFor={`setup-usecase-${option.id}`}
                  aria-label={`${t(option.titleKey)}. ${t(option.descKey)}`}
                  className="st-option"
                  data-checked={useCase === option.id}
                  data-testid={`setup-usecase-${option.id}`}
                >
                  <input
                    id={`setup-usecase-${option.id}`}
                    type="radio"
                    name="use-case"
                    value={option.id}
                    checked={useCase === option.id}
                    onChange={() => setUseCase(option.id)}
                  />
                  <span className="st-option-body">
                    <span className="st-option-title">
                      {t(option.titleKey)}
                      {option.id === "everyday" ? <span className="st-badge">{t(strings.studio.setup.defaultBadge)}</span> : null}
                    </span>
                    <span className="st-option-desc">{t(option.descKey)}</span>
                  </span>
                </label>
              ))}
            </fieldset>
            <div className="st-setup-foot">
              <button type="button" className="st-btn st-btn--ghost" onClick={useDefaultsNow}>
                {t(strings.studio.setup.skipDefaults)}
              </button>
              <button type="button" className="st-btn" onClick={() => setStep(1)} data-testid="setup-next">
                {t(strings.studio.setup.continue)}
              </button>
            </div>
          </>
        ) : null}

        {step === 1 ? (
          <>
            <div>
              <p className="st-eyebrow">{t(strings.studio.setup.step3Eyebrow)}</p>
              <h1 ref={headingRef} tabIndex={-1} style={{ outline: "none" }}>{t(strings.studio.setup.headingMic)}</h1>
              <p>{t(strings.studio.setup.introMic)}</p>
            </div>
            <div
              className="st-mic-state"
              data-tone={micState === "ok" ? "ok" : micState === "warn" ? "warn" : micState === "checking" ? "check" : undefined}
              role="status"
              aria-live="polite"
              data-testid="setup-mic-state"
            >
              {micState === "ok" ? <CheckCircle2 size={18} aria-hidden="true" /> : <Mic size={18} aria-hidden="true" />}
              <span>{t(micMessageKey)}</span>
            </div>
            <div className="st-row">
              <button
                type="button"
                className="st-btn st-btn--secondary"
                onClick={() => void testMic()}
                disabled={micState === "checking"}
                data-testid="setup-test-mic"
              >
                <Mic size={16} aria-hidden="true" />
                {micState === "checking" ? t(strings.studio.setup.checking) : t(strings.studio.setup.testMic)}
              </button>
            </div>
            <div className="st-setup-foot">
              <button type="button" className="st-btn st-btn--ghost" onClick={() => setStep(0)}>
                <ArrowLeft size={16} aria-hidden="true" /> {t(strings.studio.setup.back)}
              </button>
              <button type="button" className="st-btn st-btn--lg" onClick={() => finish()} data-testid="setup-finish">
                {t(strings.studio.setup.finish)}
              </button>
            </div>
          </>
        ) : null}

        {step === 2 ? (
          <>
            <div className="st-done-mark"><Check size={30} aria-hidden="true" /></div>
            <div>
              <p className="st-eyebrow">{t(strings.studio.setup.doneEyebrow)}</p>
              <h1 ref={headingRef} tabIndex={-1} style={{ outline: "none" }}>{t(strings.studio.setup.doneHeading)}</h1>
              <p>{t(strings.studio.setup.doneBody)}</p>
            </div>
            <div className="st-summary-chips" data-testid="setup-summary">
              <span className="st-summary-chip">{t(USE_CASE_LABEL_KEYS[useCase])}</span>
              <span className="st-summary-chip">
                {micState === "ok" ? t(strings.studio.setup.micChecked) : t(strings.studio.setup.micLater)}
              </span>
            </div>
            <div className="st-row">
              <Link to="/" className="st-btn st-btn--lg" data-testid="setup-open-studio">
                {t(strings.studio.setup.openStudio)}
              </Link>
              <Link to="/studio/dictate" className="st-btn st-btn--secondary">
                {t(strings.studio.setup.tryDictation)}
              </Link>
            </div>
          </>
        ) : null}
      </div>
    </StudioSetupFrame>
  );
}
