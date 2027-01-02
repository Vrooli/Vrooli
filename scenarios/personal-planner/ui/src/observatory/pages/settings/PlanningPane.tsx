import { useEffect, useMemo, useRef, useState } from "react";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useEstimatePaddingSetting, useSetEstimatePadding, useUpdatePlanning, useWorkspaceProfile, type PlanningSettings } from "../../data/settings";
import { useDraftGuard } from "../../data/liveChanges";
import { reasonOf } from "../../data/rpcErrors";
import { formatNumber } from "../../../i18n/format";
import { dur } from "../../model/format";
import { clamp } from "../../model/time";
import { usePreferences, type PlanningPrefs } from "../../state/preferences";
import { useToast } from "../../state/toast";
import { Switch } from "../../ui/bits";
import { Morph } from "../../ui/Morph";
import { Slider, type SliderSpec } from "../../ui/Slider";
import { LoadError, PageLoading } from "../../ui/states";

const copy = strings.observatory.settings.planning;
const KIND_LABEL = strings.observatory.task.kinds;
const BUFFER = { min: 0, max: 120, step: 15, ticks: [0, 15, 30, 45, 60, 75, 90, 105, 120], labels: [0, 30, 60, 90, 120] } as const;
const FOCUS = { min: 15, max: 120, step: 5, ticks: [25, 50, 90], labels: [25, 50, 90] } as const;
const READOUT = { fontFamily: "var(--serif)", fontSize: 22, fontWeight: 400 } as const;
const TOGGLES = [
  ["focusCountsDown", copy.countDown, copy.countDownHint],
  ["askActualOnFinish", copy.askActual, copy.askActualHint],
] as const satisfies ReadonlyArray<readonly [keyof PlanningPrefs, string, string]>;

/** Every IANA zone the browser knows (the TypeScript lib predates `supportedValuesOf`). */
function timeZones(current: string): string[] {
  const list = (Intl as { supportedValuesOf?: (key: "timeZone") => string[] }).supportedValuesOf;
  const all = list ? list("timeZone") : [];
  return all.includes(current) || !current ? all : [current, ...all];
}

export function PlanningPane() {
  const profile = useWorkspaceProfile();
  if (profile.isPending) return <PageLoading />;
  if (profile.isError) return <LoadError error={profile.error} onRetry={() => void profile.refetch()} />;
  return <PlanningForm saved={profile.data} />;
}

function PlanningForm({ saved }: { saved: PlanningSettings }) {
  const { t } = useTranslation();
  const toast = useToast();
  const update = useUpdatePlanning();
  const { prefs, update: updatePrefs } = usePreferences();
  const savedBuffer = saved.bufferMinutes;
  const savedFocus = clamp(saved.focusMinutes, FOCUS.min, FOCUS.max);
  const [buffer, setBuffer] = useState(savedBuffer);
  const [focus, setFocus] = useState(savedFocus);
  const lastSaved = useRef({ buffer: savedBuffer, focus: savedFocus });
  const latest = useRef({ buffer, focus });
  latest.current = { buffer, focus };
  useDraftGuard(buffer !== savedBuffer || focus !== savedFocus);
  // Remote updates reach the form only where the owner has no unsaved value.
  useEffect(() => {
    const previous = lastSaved.current;
    if (latest.current.buffer === previous.buffer) setBuffer(savedBuffer);
    if (latest.current.focus === previous.focus) setFocus(savedFocus);
    lastSaved.current = { buffer: savedBuffer, focus: savedFocus };
  }, [savedBuffer, savedFocus]);
  const zones = useMemo(() => timeZones(saved.timezone), [saved.timezone]);

  const save = (patch: Partial<PlanningSettings>) => update.mutate(patch, { onError: (error) => toast(t(copy.saveFailed, { message: reasonOf(error) })) });
  const bufferSpec: SliderSpec = {
    ...BUFFER, label: t(copy.buffer),
    tickLabel: (v) => (v ? dur(v) : t(copy.none)),
    format: (v) => (v ? t(copy.bufferValue, { duration: dur(v) }) : t(copy.noBuffer)),
  };
  const focusSpec: SliderSpec = {
    ...FOCUS, label: t(copy.focusLength),
    tickLabel: (v) => t(strings.observatory.duration.minutes, { m: v }),
    format: (v) => t(strings.observatory.duration.minutes, { m: v }),
  };

  return (
    <>
      <div className="set-row" style={{ display: "block" }}>
        <div className="row"><div className="lab">{t(copy.buffer)}<small>{t(copy.bufferHint)}</small></div><Morph text={dur(buffer)} style={READOUT} /></div>
        <div style={{ marginTop: 8 }}><Slider spec={bufferSpec} value={buffer} onChange={setBuffer} onCommit={(v) => save({ bufferMinutes: v })} /></div>
      </div>
      <div className="set-row" style={{ display: "block" }}>
        <div className="row"><div className="lab">{t(copy.focus)}<small>{t(copy.focusHint)}</small></div><Morph text={dur(focus)} style={READOUT} /></div>
        <div style={{ marginTop: 8 }}><Slider spec={focusSpec} value={focus} onChange={setFocus} onCommit={(v) => save({ focusMinutes: v })} /></div>
      </div>
      {TOGGLES.map(([key, label, hint]) => (
        <div className="set-row" key={key}>
          <div className="lab">{t(label)}<small>{t(hint)}</small></div>
          <Switch on={prefs.planning[key]} label={t(label)} onChange={(on) => updatePrefs({ planning: { ...prefs.planning, [key]: on } })} />
        </div>
      ))}
      <PadEstimatesRow />
      <div className="set-row">
        <div className="lab">{t(copy.zoneWeek)}</div>
        <select className="field" aria-label={t(copy.timezone)} value={saved.timezone} onChange={(e) => save({ timezone: e.target.value })}>
          {zones.map((z) => <option key={z} value={z}>{z}</option>)}
        </select>
        <select className="field" aria-label={t(copy.weekStart)} value={saved.weekStart} onChange={(e) => save({ weekStart: e.target.value === "sunday" ? "sunday" : "monday" })}>
          <option value="monday">{t(copy.monday)}</option>
          <option value="sunday">{t(copy.sunday)}</option>
        </select>
      </div>
    </>
  );
}

/**
 * "Pad estimates using my history" is the server's estimate padding, the same
 * setting capture uses and Review offers per kind. The hint names the kinds
 * that are padded now, with their multipliers, as v4 does ("Deep work ×1.3").
 */
function PadEstimatesRow() {
  const { t } = useTranslation();
  const toast = useToast();
  const padding = useEstimatePaddingSetting();
  const set = useSetEstimatePadding();
  const p = padding.data;
  const active = p?.kinds.filter((k) => k.enabled && k.multiplier !== null) ?? [];
  const hint = active.length
    ? t(copy.padActive, { list: active.map((k) => t(copy.padKind, { kind: t(KIND_LABEL[k.kind]), x: formatNumber(k.multiplier ?? 1, { maximumFractionDigits: 1 }) })).join(" · ") })
    : t(copy.padHint);
  return (
    <div className="set-row">
      <div className="lab">{t(copy.pad)}<small>{hint}</small></div>
      <Switch on={Boolean(p?.on)} label={t(copy.pad)} disabled={!p || set.isPending}
        onChange={(on) => set.mutate(on, { onError: (error) => toast(t(copy.saveFailed, { message: reasonOf(error) })) })} />
    </div>
  );
}
