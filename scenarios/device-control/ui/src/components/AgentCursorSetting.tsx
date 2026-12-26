import { useId, useLayoutEffect, useRef, useState } from "react";
import { CameraOff, Crosshair, EyeOff, MousePointer2, Play, Presentation as PresentationIcon, X } from "lucide-react";
import { createPresentation, type ActivityEvent } from "@vrooli/surface-presentation";
import { presentationModes, updatePreferences, usePreferences } from "../app/preferences";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { usePresentationOptions } from "./usePresentationOptions";
import "../live/presentation.css";

const sample: Array<[number, ActivityEvent]> = [
  [0, { kind: "focus", at: { x: 64, y: 78 } }],
  [600, { kind: "click", at: { x: 266, y: 42 } }],
  [1490, { kind: "typing" }],
  [2550, { kind: "swipe", at: { x: 266, y: 42 }, to: { x: 64, y: 78 } }],
];

function Preview() {
  const { t } = useTranslation();
  const canvas = useRef<HTMLCanvasElement>(null);
  const options = usePresentationOptions();
  useLayoutEffect(() => {
    const preview = canvas.current?.parentElement;
    if (preview && preview.getBoundingClientRect().bottom > window.innerHeight - 80) {
      preview.scrollIntoView({ block: "nearest" });
    }
  }, []);
  useLayoutEffect(() => {
    if (!canvas.current) return;
    const presentation = createPresentation(canvas.current, {
      ...options,
      viewport: () => ({ width: 330, height: 120 }),
      retain: true,
    });
    const timers = sample.map(([ms, event]) => window.setTimeout(() => presentation.show(event), ms));
    return () => {
      timers.forEach(id => window.clearTimeout(id));
      presentation.destroy();
    };
  }, [options]);
  return (
    <div className="motion-preview" role="img" aria-label={t(strings.presentation.canvas)}>
      <svg viewBox="0 0 330 120" preserveAspectRatio="none" aria-hidden>
        <path d="M64 78 C98 74 124 26 168 54 S228 70 266 42" />
        <circle cx="64" cy="78" r="14" />
        <circle cx="266" cy="42" r="14" />
      </svg>
      <canvas aria-hidden className="agent-presentation" ref={canvas} />
    </div>
  );
}

export function AgentCursorSetting({ className }: { className: string }) {
  const { t } = useTranslation();
  const { presentation } = strings;
  const { agentMotion } = usePreferences();
  const [open, setOpen] = useState(false);
  const hint = useId();
  const Icon = open ? X : Play;
  return (
    <>
      <label className={className}>
        {t(presentation.setting)}
        <select
          value={agentMotion}
          aria-describedby={hint}
          onChange={(e) => {
            const mode = presentationModes.find(mode => mode === e.currentTarget.value);
            if (!mode) return;
            updatePreferences({ agentMotion: mode });
            if (mode === "off") setOpen(false);
          }}
        >
          {presentationModes.map(mode => <option key={mode} value={mode}>{t(presentation[mode])}</option>)}
        </select>
      </label>
      <div className="stack tight motion-options">
        <small id={hint}>{t(presentation.hint)}</small>
        {agentMotion !== "off" && (
          <>
            {agentMotion !== "instant" && <small className="system-still">{t(presentation.still)}</small>}
            <button type="button" className="ghost" onClick={() => setOpen(value => !value)} aria-expanded={open}>
              <Icon size={15} aria-hidden />
              {t(open ? presentation.dismiss : presentation.preview)}
            </button>
            {open && <Preview />}
          </>
        )}
      </div>
    </>
  );
}

const icons = { natural: MousePointer2, demonstration: PresentationIcon, instant: Crosshair, off: EyeOff };

export function ObserverControls({ id }: { id: string }) {
  const { t } = useTranslation();
  const { presentation } = strings;
  const prefs = usePreferences();
  const name = useId();
  if (prefs.privateCovers || prefs.devices[id]?.cover === "private") {
    return <p className="row"><CameraOff size={20} aria-hidden />{t(presentation.private)}</p>;
  }
  return (
    <div className="motion-options stack tight">
      <fieldset className="observer-cursor">
        <legend className="section-label">{t(presentation.setting)}</legend>
        {presentationModes.map(mode => {
          const Icon = icons[mode];
          return (
            <label key={mode}>
              <Icon size={20} aria-hidden />
              <span>
                <strong>{t(presentation[mode])}</strong>
                <small>{t(presentation.details[mode])}</small>
              </span>
              <input
                type="radio"
                name={name}
                value={mode}
                checked={prefs.agentMotion === mode}
                onChange={() => updatePreferences({ agentMotion: mode })}
              />
            </label>
          );
        })}
      </fieldset>
      <small>{t(presentation.observer)}</small>
      {prefs.agentMotion !== "instant" && prefs.agentMotion !== "off" && (
        <small className="system-still">{t(presentation.still)}</small>
      )}
    </div>
  );
}
