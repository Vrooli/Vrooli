import { Link } from "react-router-dom";
import { RefreshCw, Smartphone } from "lucide-react";
import { temporaryAndroid, useSurfaces } from "@/api/surfaces";
import { Failure, Loading } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { useLibrary, type GuestCheck, type Origin } from "./api";
import { deviceLabel } from "./model";
import { skipped } from "./runStatus";
import { Badge } from "./common";

export function GuestSelection({value, change}: {value: GuestCheck; change: (value: GuestCheck) => void}) {
  const { t } = useTranslation("workbench");
  const inventory = useSurfaces();
  const library = useLibrary();
  const programs = library.data?.programs.filter(p => p.kind === "device" && p.step_count > 0 && p.step_count <= 8) ?? [];
  const devices = inventory.data?.surfaces.filter(temporaryAndroid) ?? [];
  const selected = devices.find(d => d.id === value.device_id);
  const current = programs.find(p => p.id === value.program_id && p.version === value.version);
  return <div className="stack">
    <p className="muted">{t("afterBrowserHint")}</p>
    {(library.isLoading || inventory.isLoading) && <Loading />}
    <Failure error={library.error} retry={() => void library.refetch()}/>
    <Failure error={inventory.error} retry={() => void inventory.refetch()}/>
    <label className="field">{t("afterProgram")}
      <select value={value.program_id} onChange={e => {
        const program = programs.find(p => p.id === e.target.value);
        change({...value, program_id:program?.id ?? "", version:program?.version ?? 0});
      }}>
        <option value="">{t("chooseSaved")}</option>
        {!current && value.program_id && <option value={value.program_id} disabled>{t("guestChanged")}</option>}
        {programs.map(p => <option key={p.id} value={p.id}>{p.name} · {t("version", {value:p.version})}</option>)}
      </select>
    </label>
    {library.data && !programs.length && <small>{t("afterProgramEmpty")}</small>}
    <label className="field">{t("afterGuest")}
      <select value={value.device_id} onChange={e => change({...value, device_id:e.target.value})}>
        <option value="">{t("chooseDevice")}</option>
        {!selected && value.device_id && <option value={value.device_id} disabled>{deviceLabel(value.device_id)}</option>}
        {devices.map(d => <option key={d.id} value={d.id}>{d.name} · {d.id.slice(-8)}</option>)}
      </select>
    </label>
    {selected?.driver && selected.driver !== "idle" && <small className="wb-hint">{t("releaseDevice")}</small>}
    {inventory.data && !devices.length && <small>{t("afterGuestEmpty")}</small>}
    <div className="row wrap">
      {!devices.length && <Link className="button" to="/devices">{t("openDevices")}</Link>}
      <button className="ghost" type="button" disabled={inventory.isFetching} onClick={() => void inventory.refetch()}>
        <RefreshCw size={16}/>{t("refreshDevices")}
      </button>
    </div>
  </div>;
}

type After = NonNullable<Origin["after"]>;
export function GuestResult({after,browserStatus}: {after:After; browserStatus:string}) {
  const {t} = useTranslation("workbench");
  const reason = Object.prototype.hasOwnProperty.call(skipped,after.status) ? skipped[after.status as keyof typeof skipped] : undefined;
  return <section className="panel stack">
    <div className="row wrap">
      <strong className="grow">{t("browserRun")}</strong><Badge status={browserStatus}/>
    </div>
    <div className="row wrap">
      <Smartphone size={18} />
      <span className="grow">{deviceLabel(after.device_id)} · {t("version",{value:after.version})}</span>
      <Badge status={reason ? "skipped" : after.status}/>
    </div>
    {reason && <p className="wb-hint">{t(reason)}</p>}
    <div className="row wrap">
      {after.run_id && <Link className="button" to={"/runs?run="+after.run_id}>{t("afterReceipt")}</Link>}
      <Link className="button" to={"/library?program="+after.program_id+"&revision="+String(after.version)}>{t("afterBrowse")}</Link>
    </div>
  </section>;
}
