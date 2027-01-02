import { useSurfaces } from "@/api/surfaces";
import { useTranslation } from "@/i18n";
import type { DeviceStep } from "./api";
import { holdFields, type Hold } from "./controller";
import { Numeric } from "./StepControls";

export function ControllerFields({ device, step, replace }: {
  device: string; step: DeviceStep; replace: (step: DeviceStep) => void;
}) {
  const {t} = useTranslation("workbench");
  const inventory = useSurfaces();
  const profile = inventory.data?.surfaces.find(s => s.device?.id === device)?.controller_profile;
  const {buttons = [], axes = [], duration_ms} = holdFields(step);
  const change = (override: Partial<Hold>) => replace({...step, arguments:{buttons, axes, duration_ms, ...override}});
  const supported = profile?.buttons?.map(b => b.name) ?? [];
  const known = [...new Set([...supported, ...buttons])];
  const names = [...new Set([...(profile?.axes?.map(a => a.name) ?? []), ...axes.map(a => a.name)])];
  const limit = profile?.simultaneous_buttons ? Math.min(profile.max_simultaneous_buttons || 16, 16) : 1;
  return <div className="stack tight">
    {!profile && <small>{t("controllerMissing")}</small>}
    {known.length > 0 && <div role="group" aria-label={t("controllerButtons")} className="row wrap">
      {known.map(button => {
        const selected = buttons.includes(button);
        return <button type="button" className="wb-control" key={button} aria-pressed={selected}
          disabled={!selected && (!supported.includes(button) || buttons.length >= limit)}
          onClick={() => change({buttons:selected ? buttons.filter(b => b !== button) : [...buttons, button]})}>{button}</button>;
      })}
    </div>}
    {names.length > 0 && <div role="group" aria-label={t("controllerAxes")} className="stack tight">
      {names.map(name => {
        const state = axes.find(a => a.name === name);
        const def = profile?.axes?.find(a => a.name === name);
        return <div key={name} className="row wrap">
          <label className="row"><input type="checkbox" checked={!!state} disabled={!state && (!def || axes.length >= 8)}
            onChange={() => change({axes:state ? axes.filter(a => a.name !== name) : [...axes, {name, value:0}]})}/>{name}</label>
          {state && <Numeric min={def?.minimum ?? -1} max={def?.maximum ?? 1} step={0.01}
            label={name} value={state.value} change={value => change({axes:axes.map(a => a === state ? {name, value} : a)})}/>}
        </div>;
      })}
    </div>}
    {profile && (buttons.some(b => !supported.includes(b)) || buttons.length > limit || axes.some(a =>
      !profile.axes?.some(p => p.name === a.name && a.value >= p.minimum && a.value <= p.maximum))) &&
      <small className="wb-hint">{t("controllerInvalid")}</small>}
    <Numeric label={t("controllerHold")} value={duration_ms} min={1} max={10_000} change={value => change({duration_ms:value})} />
    <small>{t("controllerRelease")}</small>
  </div>;
}
