import type { CSSProperties } from "react";
import { useMemo } from "react";

import type { Surface } from "../api/surfaces";
import { updatePreferences, usePreferences, type TvRemoteStyle } from "../app/preferences";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTranslation } from "../i18n";
import type { Control } from "./useControl";
import googleRaw from "./art/google-tv-remote.svg?raw";
import appleRaw from "./art/apple-tv-remote.svg?raw";

interface Hotspot {
  id: string;
  label: string;
  cx: number;
  cy: number;
  w: number;
  h: number;
  round?: boolean;
  key?: string;
  launch?: string;
}

const viewBox = { x: 0, y: 0, w: 240, h: 720 };

function boxStyle(box: Hotspot): CSSProperties {
  const pct = (value: number, start: number, size: number) => `${((value - start) / size) * 100}%`;
  return {
    left: pct(box.cx - box.w / 2, viewBox.x, viewBox.w),
    top: pct(box.cy - box.h / 2, viewBox.y, viewBox.h),
    width: pct(box.w, 0, viewBox.w),
    height: pct(box.h, 0, viewBox.h),
  };
}

function artMarkup(raw: string) {
  return raw
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/<svg\b[^>]*>/i, '<svg class="art-svg remote-art-svg" viewBox="0 0 240 720" preserveAspectRatio="xMidYMid meet" aria-hidden="true">');
}

function hotspotsFor(style: TvRemoteStyle, t: (key: string) => string): Hotspot[] {
  const label = (key: keyof typeof strings.remote) => t(strings.remote[key] as string);
  const dpad = (prefix: string): Hotspot[] => [
    { id: `${prefix}Up`, label: label("up"), cx: 120, cy: prefix === "g" ? 76 : 122, w: 56, h: 34, round: true, key: "DPAD_UP" },
    { id: `${prefix}Down`, label: label("down"), cx: 120, cy: prefix === "g" ? 174 : 224, w: 56, h: 34, round: true, key: "DPAD_DOWN" },
    { id: `${prefix}Left`, label: label("left"), cx: prefix === "g" ? 72 : 70, cy: prefix === "g" ? 125 : 173, w: 34, h: 56, round: true, key: "DPAD_LEFT" },
    { id: `${prefix}Right`, label: label("right"), cx: prefix === "g" ? 168 : 170, cy: prefix === "g" ? 125 : 173, w: 34, h: 56, round: true, key: "DPAD_RIGHT" },
    { id: `${prefix}Select`, label: label("select"), cx: 120, cy: prefix === "g" ? 125 : 173, w: prefix === "g" ? 54 : 70, h: prefix === "g" ? 54 : 70, round: true, key: "DPAD_CENTER" },
  ];
  if (style === "google") {
    return [
      ...dpad("g"),
      { id: "gBack", label: label("back"), cx: 78, cy: 255, w: 52, h: 52, round: true, key: "BACK" },
      { id: "gHome", label: label("home"), cx: 162, cy: 255, w: 52, h: 52, round: true, key: "HOME" },
      { id: "gAssistant", label: label("assistant"), cx: 78, cy: 335, w: 52, h: 52, round: true, key: "SEARCH" },
      { id: "gMute", label: label("mute"), cx: 78, cy: 415, w: 52, h: 52, round: true, key: "VOLUME_MUTE" },
      { id: "gYouTube", label: label("youtube"), cx: 78, cy: 495, w: 52, h: 52, round: true, launch: "youtube" },
      { id: "gNetflix", label: label("netflix"), cx: 162, cy: 495, w: 52, h: 52, round: true, launch: "netflix" },
      { id: "gVolumeUp", label: label("volumeUp"), cx: 162, cy: 342.5, w: 52, h: 66, round: true, key: "VOLUME_UP" },
      { id: "gVolumeDown", label: label("volumeDown"), cx: 162, cy: 407.5, w: 52, h: 66, round: true, key: "VOLUME_DOWN" },
      { id: "gPower", label: label("power"), cx: 78, cy: 580, w: 42, h: 42, round: true, key: "POWER" },
      { id: "gCustom", label: label("custom"), cx: 162, cy: 580, w: 42, h: 42, round: true, key: "MENU" },
    ];
  }
  return [
    { id: "aPower", label: label("power"), cx: 161, cy: 65, w: 36, h: 36, round: true, key: "POWER" },
    ...dpad("a"),
    { id: "aBack", label: label("back"), cx: 78, cy: 290, w: 54, h: 54, round: true, key: "BACK" },
    { id: "aTV", label: label("tvButton"), cx: 162, cy: 290, w: 54, h: 54, round: true, key: "HOME" },
    { id: "aPlayPause", label: label("playPause"), cx: 78, cy: 370, w: 54, h: 54, round: true, key: "MEDIA_PLAY_PAUSE" },
    { id: "aMute", label: label("mute"), cx: 78, cy: 450, w: 54, h: 54, round: true, key: "VOLUME_MUTE" },
    { id: "aVolumeUp", label: label("volumeUp"), cx: 162, cy: 378.5, w: 56, h: 68, round: true, key: "VOLUME_UP" },
    { id: "aVolumeDown", label: label("volumeDown"), cx: 162, cy: 445.5, w: 56, h: 68, round: true, key: "VOLUME_DOWN" },
    { id: "aSiri", label: label("siri"), cx: 210, cy: 267, w: 22, h: 84, round: true, key: "SEARCH" },
  ];
}

export function TvRemote({ surface: _surface, control }: { surface: Surface; control: Control }) {
  const { t } = useTranslation();
  const prefs = usePreferences();
  const style = prefs.tvRemoteStyle;
  const markup = useMemo(
    () => artMarkup(style === "google" ? googleRaw : appleRaw),
    [style],
  );
  const hotspots = useMemo(() => hotspotsFor(style, t as unknown as (key: string) => string), [style, t]);
  return (
    <div className="stack remote tv-remote-panel" data-testid={selectors.pages.deviceRemotePanel}>
      <label className="field tv-remote-style-field">
        <span>{t(strings.remote.remoteStyle)}</span>
        <select
          value={style}
          onChange={(event) => updatePreferences({ tvRemoteStyle: event.target.value as TvRemoteStyle })}
        >
          <option value="google">{t(strings.remote.googleRemote)}</option>
          <option value="apple">{t(strings.remote.appleRemote)}</option>
        </select>
      </label>
      <div className={`tv-remote tv-remote-${style}`} role="group" aria-label={t(strings.remote.tv)}>
        <div className="tv-remote-stage">
          <div className="tv-remote-art" dangerouslySetInnerHTML={{ __html: markup }} />
          <div className="tv-remote-hotspots">
            {hotspots.map((spot) => (
              <button
                type="button"
                key={spot.id}
                className={`tv-hotspot${spot.round ? " round" : ""}`}
                style={boxStyle(spot)}
                disabled={!control.enabled}
                aria-label={spot.label}
                title={spot.label}
                onClick={() => {
                  if (spot.launch) void control.launch(spot.launch);
                  else if (spot.key) control.send({ type: "key", key: "KEYCODE_" + spot.key });
                }}
              >
                <span className="tv-label" aria-hidden="true">
                  {spot.label}
                </span>
              </button>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}
