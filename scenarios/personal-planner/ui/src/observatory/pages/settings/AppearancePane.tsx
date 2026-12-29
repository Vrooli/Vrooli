import { useState } from "react";
import { strings } from "../../../consts/strings";
import { SUPPORTED_LOCALES, getCurrentLocale, getLocaleConfig, setLocale, useTranslation } from "../../../i18n";
import { hm } from "../../model/time";
import type { PageKey } from "../../shell/nav";
import { useAppearance } from "../../state/appearance";
import { usePreferences, type Preferences } from "../../state/preferences";
import { useToast } from "../../state/toast";
import type { SkyMode } from "../../sky/sun";
import { MiniSeg, Switch } from "../../ui/bits";
import { Icon } from "../../ui/Icon";
import { sceneUrl } from "../../world/scenes";

const copy = strings.observatory.settings.appearance;

/** The page scenes, in rail order, by plate. Calendar, Review and Settings use framed vignettes. */
const SCENES: ReadonlyArray<readonly [PageKey, (theme: "day" | "night") => string]> = [
  ["today", (th) => `${th}-wide`],
  ["inbox", (th) => `${th}-panorama`],
  ["calendar", (th) => `desk-${th}`],
  ["goals", (th) => `${th}-panorama`],
  ["review", (th) => `lake-${th}`],
  ["settings", () => "instrument-desktop"],
];

const SKY_CARDS: ReadonlyArray<readonly [SkyMode, string]> = [["auto", ""], ["day", "day-wide"], ["night", "night-wide"]];
const LOCATION_TIMEOUT_MS = 15_000;

export function AppearancePane() {
  const { t } = useTranslation();
  const { prefs, update } = usePreferences();
  const { skyMode, setSkyMode, theme, sky, place, calm, setCalm, clock, setClock } = useAppearance();
  const toast = useToast();
  const [locating, setLocating] = useState(false);
  const scenery: ReadonlyArray<readonly [Preferences["scenery"], string]> = [["full", t(copy.full)], ["reduced", t(copy.reduced)], ["off", t(copy.off)]];
  const skyLabel = { auto: t(copy.skyAuto), day: t(copy.skyDay), night: t(copy.skyNight) };

  const locate = () => {
    if (!("geolocation" in navigator)) { toast(t(copy.locationFailed)); return; }
    setLocating(true);
    navigator.geolocation.getCurrentPosition(
      ({ coords }) => {
        setLocating(false);
        update({ skyPlace: { name: "", lat: coords.latitude, lon: coords.longitude, source: "device" } });
        toast(t(copy.locationSet));
      },
      () => { setLocating(false); toast(t(copy.locationFailed)); },
      { timeout: LOCATION_TIMEOUT_MS, maximumAge: 3_600_000 },
    );
  };

  const placeName = place.source === "device" ? t(copy.yourLocation) : place.name || t(copy.nearTimeZone);
  const how = place.source === "device" ? t(copy.fromDevice) : t(copy.fromTimeZone);
  const locale = getCurrentLocale();

  return (
    <>
      <div className="label">{t(copy.sky)}</div>
      <div className="row" style={{ gap: 12, marginTop: 10, flexWrap: "wrap" }} role="radiogroup" aria-label={t(copy.sky)}>
        {SKY_CARDS.map(([mode, plate]) => (
          <div
            key={mode}
            className={`skyprev${mode === "auto" ? " auto" : ""}${skyMode === mode ? " on" : ""}`}
            style={plate ? { backgroundImage: `url(${sceneUrl(plate)})` } : undefined}
            role="radio"
            tabIndex={0}
            aria-checked={skyMode === mode}
            onClick={() => setSkyMode(mode)}
            onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); setSkyMode(mode); } }}
          >
            {mode === "auto" ? <><i style={{ backgroundImage: `url(${sceneUrl("day-wide")})` }} /><i style={{ backgroundImage: `url(${sceneUrl("night-wide")})` }} /></> : null}
            <span>{skyLabel[mode]}</span>
          </div>
        ))}
      </div>
      <div className="label" style={{ marginTop: 20 }}>{t(copy.scenes)}</div>
      <div className="scenes">
        {SCENES.map(([page, plate]) => (
          <div key={page} style={{ backgroundImage: `url(${sceneUrl(plate(theme))})` }}><span>{t(strings.observatory.nav[page])}</span></div>
        ))}
      </div>
      <div style={{ marginTop: 8 }}>
        <div className="set-row">
          <div className="lab">{t(copy.scenery)}<small>{t(copy.sceneryHint)}</small></div>
          <MiniSeg value={prefs.scenery} options={scenery} onChange={(v) => update({ scenery: v })} label={t(copy.scenery)} />
        </div>
        <div className="set-row">
          <div className="lab">{t(copy.ambient)}<small>{t(copy.ambientHint)}</small></div>
          <Switch on={prefs.ambient} label={t(copy.ambient)} onChange={(ambient) => update({ ambient })} />
        </div>
        <div className="set-row">
          <div className="lab">{t(copy.motion)}<small>{t(copy.motionHint)}</small></div>
          <MiniSeg value={calm ? "calm" : "full"} options={[["full", t(copy.full)], ["calm", t(copy.calm)]]} onChange={(v) => setCalm(v === "calm")} label={t(copy.motion)} />
        </div>
        <div className="set-row">
          <div className="lab">
            {t(copy.place)}
            <small>{t(copy.placeHint, { place: placeName, how, rise: sky.rise != null ? hm(sky.rise) : "—", set: sky.set != null ? hm(sky.set) : "—" })}</small>
          </div>
          <button type="button" className="btn sm" onClick={locate} disabled={locating} aria-busy={locating}>
            <Icon name="pin" size={14} />{t(locating ? copy.locating : copy.useLocation)}
          </button>
        </div>
        {/* Not in the approved design, which predates language choice; Planner ships in three languages. */}
        <div className="set-row">
          <div className="lab">{t(copy.language)}<small>{t(copy.languageHint)}</small></div>
          <MiniSeg
            value={locale}
            options={SUPPORTED_LOCALES.map((l) => [l, getLocaleConfig(l).nativeLabel] as const)}
            onChange={(l) => void setLocale(l)}
            label={t(copy.language)}
          />
        </div>
        <div className="set-row">
          <div className="lab">{t(copy.clock)}<small>{t(copy.clockHint)}</small></div>
          <MiniSeg
            value={clock}
            options={[["24", t(copy.clock24)], ["12", t(copy.clock12)]] as const}
            onChange={setClock}
            label={t(copy.clock)}
          />
        </div>
      </div>
    </>
  );
}
