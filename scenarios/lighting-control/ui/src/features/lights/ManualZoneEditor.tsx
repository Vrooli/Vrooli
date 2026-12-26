import { useState } from "react";
import type { ZoneCapability, ZoneState } from "@vrooli/proto-types/lighting-control/v1/control/control_pb";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { lightingApi } from "./api";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";
import { Slider as RclSlider } from "@vrooli/react-component-library/Slider/1";

type Props = {
  controllerId: string;
  zone: ZoneCapability;
  desired?: ZoneState;
  maxBrightness?: number;
  disabled: boolean;
  detail?: boolean;
  act: (action: () => Promise<unknown>, success: string) => Promise<void>;
};

// A draft belongs to one zone. Refreshes keep unsaved edits; the backend remains
// authoritative for capabilities, ownership and the current maximum brightness.
export function ManualZoneEditor({ controllerId, zone, desired, maxBrightness, disabled, detail, act }: Props) {
  const { t } = useTranslation();
  const initial = desired?.desiredMode;
  const saved = initial?.case === "staticColor" || initial?.case === "effect" ? initial.value : undefined;
  const initialColor = saved?.color ? `#${[saved.color.red, saved.color.green, saved.color.blue].map((value) => value.toString(16).padStart(2, "0")).join("")}` : "#57be8a";
  const [ledCount, setLEDCount] = useState(zone.configuredLedCount || zone.ledCount || Math.max(1, zone.minLedCount));
  const [color, setColor] = useState(initialColor);
  const [brightness, setBrightness] = useState(saved?.brightnessPercent ?? 20);
  const initialMode = initial?.case === "effect" ? `effect:${initial.value.effectId}` : zone.supportsStaticColor ? "static" : zone.supportedEffects.length ? `effect:${zone.supportedEffects[0]}` : "static";
  const [mode, setMode] = useState(initialMode);
  const effects = [...new Set(zone.supportedEffects)];
  const effectId = mode.startsWith("effect:") ? mode.slice(7) : undefined;
  const supported = effectId !== undefined ? effects.includes(effectId) : zone.supportsStaticColor;
  const cap = Math.max(0, Math.min(100, maxBrightness ?? 0));
  const outputBrightness = Math.min(brightness, cap);
  const apply = () => {
    if (disabled || zone.setupNeeded || !supported || maxBrightness === undefined) return;
    const rgb = { red: parseInt(color.slice(1, 3), 16), green: parseInt(color.slice(3, 5), 16), blue: parseInt(color.slice(5, 7), 16) };
    void act(() => effectId !== undefined
      ? lightingApi.setEffect(controllerId, zone.zoneId, effectId, rgb, outputBrightness)
      : lightingApi.setStatic(controllerId, zone.zoneId, rgb, outputBrightness), t(strings.lightDesk.controllerUi.colorSaved));
  };
  return <div className="lightdesk-zone-controls">
    {zone.supportsLedCountConfiguration ? <div className="lightdesk-zone-configuration">
      <label>{t(strings.lightDesk.manualUi.ledCount)}<RclInput type="number" min={Math.max(1, zone.minLedCount)} max={zone.maxLedCount} step="1" value={ledCount} aria-label={`${t(strings.lightDesk.manualUi.ledCount)} ${zone.name}`} onChange={(event) => setLEDCount(Number(event.target.value))}/></label>
      <p className="lightdesk-meta">{t(strings.lightDesk.manualUi.lengthHelp, { min: Math.max(1, zone.minLedCount), max: zone.maxLedCount })}</p>
      {zone.setupNeeded ? <p className="lightdesk-warning" role="status">{t(strings.lightDesk.manualUi.setupNeeded)}</p> : null}
      <RclButton type="submit" className="lightdesk-button" disabled={disabled || !Number.isInteger(ledCount) || ledCount < Math.max(1, zone.minLedCount) || ledCount > zone.maxLedCount} onClick={() => { void act(() => lightingApi.configureZone(controllerId, zone.zoneId, ledCount), t(strings.lightDesk.manualUi.lengthSaved)); }}>{t(strings.lightDesk.manualUi.saveLength)}</RclButton>
    </div> : null}
    {detail ? <div className="lightdesk-preview-strip" aria-label={t(strings.lightDesk.controllerUi.illustrativePreview)}><i style={{ background: color }}/><i style={{ background: color }}/><i style={{ background: color }}/><i style={{ background: color }}/><span>{t(strings.lightDesk.controllerUi.previewOnly)}</span></div> : null}
    <label>{t(strings.lightDesk.manualUi.mode)}
      <RclSelect
        aria-label={`${t(strings.lightDesk.manualUi.mode)} ${zone.name}`}
        value={mode}
        onChange={(event) => setMode(event.target.value)}
        options={[
          ...(zone.supportsStaticColor ? [{ value: "static", label: t(strings.lightDesk.staticColor) }] : []),
          ...effects.map((effect) => ({ value: `effect:${effect}`, label: effect })),
          ...(!supported ? [{ value: mode, label: `${effectId ?? t(strings.lightDesk.staticColor)} · ${t(strings.lightDesk.unsupported)}` }] : []),
        ]}
      />
    </label>
    <label>{t(strings.lightDesk.color)}<RclInput type="color" aria-label={`${t(strings.lightDesk.color)} ${zone.name}`} value={color} onChange={(event) => setColor(event.target.value)}/></label>
    {detail ? <code>{color.toUpperCase()}</code> : null}
    <RclSlider label={<>{t(strings.lightDesk.brightness)} {outputBrightness}%</>} min={0} max={cap} value={outputBrightness} aria-label={`${t(strings.lightDesk.brightness)} ${zone.name}`} onChange={setBrightness}/>
    <p className="lightdesk-meta">{maxBrightness === undefined ? t(strings.lightDesk.policyUnavailable) : `${t(strings.lightDesk.presetsUi.maximumBrightness)} · ${cap}%`}</p>
    {!supported ? <p className="lightdesk-warning">{t(strings.lightDesk.manualUi.unsupported)}</p> : null}
    <p className="lightdesk-muted">{t(strings.lightDesk.manualUi.ownership)}</p>
    <RclButton type="submit" className="lightdesk-button lightdesk-button--primary" aria-label={detail ? `${t(strings.lightDesk.controllerUi.saveApply)} · ${zone.name}` : undefined} disabled={disabled || zone.setupNeeded || !supported || maxBrightness === undefined} onClick={apply}>{t(detail || effectId !== undefined ? strings.lightDesk.controllerUi.saveApply : strings.lightDesk.applyStatic)}</RclButton>
    {detail ? <RclButton type="submit" className="lightdesk-button" onClick={() => { setColor(initialColor); setBrightness(saved?.brightnessPercent ?? 20); setMode(initialMode); }}>{t(strings.lightDesk.presetsUi.cancelEdits)}</RclButton> : null}
  </div>;
}
