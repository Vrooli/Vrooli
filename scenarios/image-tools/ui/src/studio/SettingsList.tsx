import { Columns3 } from "lucide-react";
import type { ToolSetting } from "../api/tools.generated";
import type { Values } from "./model";
import { useWords } from "../app/words";
import "./settings.css";

type InputValue = string | number | boolean;
interface SettingsProps {
  settings: ToolSetting[];
  values: Values;
  onChange: (id: string, value: InputValue) => void;
  onTest?: (setting: ToolSetting) => void;
  expert?: boolean;
}
export function SettingsList({settings, values, onChange, onTest, expert}: SettingsProps) {
  const tr = useWords();
  const control = (s: ToolSetting) => {
    const raw = values[s.id] ?? s.default;
    const value = typeof raw === "string" || typeof raw === "number" ? raw : "";
    const change = (next: InputValue) => onChange(s.id, next);
    const label = tr(s.name);
    const range = { min: s.min, max: s.max, step: s.step ?? 1 };
    const options=s.type==="pos"?["top-left","top","top-right","left","center","right","bottom-left","bottom","bottom-right"]:s.options;
    const name = <span>{label}{expert && <> <small>{s.id}</small></>}</span>;
    if (s.type === "slider") return <div key={s.id} className="ts-range">
      <label>{name}<output dir="ltr">{value}{s.unit}</output>
        <input type="range" aria-label={label} {...range} value={value} onDoubleClick={() => change(s.default)} onChange={e => change(e.target.valueAsNumber)} />
      </label>
      {onTest && <button type="button" title={tr("Test strip")} aria-label={tr("Test strip")+" · "+label} onClick={() => onTest(s)}><Columns3 size={17}/></button>}
    </div>;
    return <label className="ts-control" key={s.id}>{name}
      {s.type === "switch" ? <input type="checkbox" checked={raw === true} onChange={e => change(e.target.checked)}/>
        : options?.length ? <select value={value} aria-label={label} onChange={e => change(e.target.value)}>
          {options.map(option => <option key={option} value={option}>{tr(option)}</option>)}</select>
        : s.type === "number" ? <span dir="ltr"><input aria-label={label} type="number" {...range} value={value} onChange={e => change(e.target.value === "" ? "" : e.target.valueAsNumber)} onBlur={() => { if (value === "") change(s.default); }} /> {s.unit}</span>
        : s.type === "colour" ? <input aria-label={label} type="color" value={/^#[a-f\d]{6}$/i.test(String(value)) ? value : "#000000"} onChange={e => change(e.target.value)}/>
        : <input aria-label={label} type="text" value={value} onChange={e => change(e.target.value)} />}
    </label>;
  };
  const hidden = settings.filter(s => s.more && !expert);
  return <div className="ts-controls">
    {settings.filter(s => !s.more || expert).map(control)}
    {!!hidden.length && <details><summary>{tr("More settings")} · {hidden.length}</summary>{hidden.map(control)}</details>}
  </div>;
}
