/// <reference lib="es2022.intl" />
import { useMemo } from "react";
import { useTranslation } from "@/i18n";
import { machineZone } from "./calendar";

export function TimeZoneField({ zone, change, placeholder }: { zone: string; change: (value:string)=>void; placeholder?:string }) {
  const { t } = useTranslation("workbench");
  const options = useMemo(() => {
    const available = typeof Intl.supportedValuesOf === "function" ? Intl.supportedValuesOf("timeZone") : [];
    const zones = new Set([machineZone(),"UTC",...available]);
    if (zone) zones.add(zone);
    return [...zones].map(item => <option key={item}>{item}</option>);
  }, [zone]);
  return <label className="field">{t("timeZone")}
    <select value={zone} onChange={e => change(e.target.value)}>
      {placeholder && <option value="">{placeholder}</option>}
      {options}
    </select>
  </label>;
}
