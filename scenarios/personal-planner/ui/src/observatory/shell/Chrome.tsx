import { useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { hm, minuteOfDay } from "../model/time";
import { useAppearance } from "../state/appearance";
import { useOverlays } from "../state/overlays";
import { usePreferences } from "../state/preferences";
import type { SkyMode } from "../sky/sun";
import { Icon, type IconName } from "../ui/Icon";
import { ISeg } from "../ui/ISeg";
import { PAGES, RAIL_AUTO_MINI_WIDTH, RAIL_PAGES, RAIL_ROW, TAB_PAGES, pageOfPath, type PageKey } from "./nav";

const BRAND_ICON = "public/icon-192.png";

function useNow(intervalMs = 30_000): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs]);
  return now;
}

export function useRailMini(): [boolean, () => void] {
  const { prefs, update } = usePreferences();
  const [narrow, setNarrow] = useState(() => (document.getElementById("app")?.clientWidth ?? window.innerWidth) < RAIL_AUTO_MINI_WIDTH);
  useEffect(() => {
    const onResize = () => setNarrow((document.getElementById("app")?.clientWidth ?? window.innerWidth) < RAIL_AUTO_MINI_WIDTH);
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);
  const mini = prefs.railMini ?? narrow;
  return [mini, () => update({ railMini: !mini })];
}

type Translate = (key: string) => string;

function navLabel(t: Translate, key: PageKey): string {
  return t(strings.observatory.nav[key]);
}

export function Rail({ inboxCount }: { inboxCount: number }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const current = pageOfPath(useLocation().pathname);
  const [mini, toggleMini] = useRailMini();
  const now = useNow();
  const index = RAIL_PAGES.indexOf(current);
  const tip = mini ? t(strings.observatory.rail.expand) : t(strings.observatory.rail.collapse);
  return (
    <nav className={`rail${mini ? " mini" : ""}`} id="rail" aria-label={t(strings.observatory.rail.label)}>
      <div className="brand">
        <img src={BRAND_ICON} alt="" />
        <span className="nl">{t(strings.observatory.brand)}</span>
        <button type="button" className={`iconbtn bare sm railtog tip${mini ? " tip-r" : ""}`} data-tip={`${tip} ( [ )`} aria-label={tip} aria-expanded={!mini} onClick={toggleMini}>
          <Icon name="chevl" />
        </button>
      </div>
      <div className="navwrap">
        <span className="navind" style={{ opacity: index < 0 ? 0 : 1, transform: index >= 0 ? `translateY(${index * RAIL_ROW}px)` : undefined }} />
        {RAIL_PAGES.map((key) => (
          <button
            type="button"
            key={key}
            className={`nav${mini ? " tip tip-r" : ""}${current === key ? " on" : ""}`}
            data-tip={mini ? navLabel(t as Translate, key) : undefined}
            aria-label={navLabel(t as Translate, key)}
            aria-current={current === key ? "page" : undefined}
            onClick={() => void navigate(PAGES[key].path)}
          >
            <Icon name={PAGES[key].icon} />
            <span className="nl">{navLabel(t as Translate, key)}</span>
            {key === "inbox" && inboxCount ? <span className="badge">{inboxCount}</span> : null}
          </button>
        ))}
      </div>
      <div className="grow" />
      <button
        type="button"
        className={`nav${mini ? " tip tip-r" : ""}${current === "settings" ? " on" : ""}`}
        data-tip={mini ? navLabel(t as Translate, "settings") : undefined}
        aria-label={navLabel(t as Translate, "settings")}
        style={current === "settings" ? { background: "var(--surface)" } : undefined}
        onClick={() => void navigate(PAGES.settings.path)}
      >
        <Icon name="settings" />
        <span className="nl">{navLabel(t as Translate, "settings")}</span>
      </button>
      <div className="foot"><span className="nl">{formatDate(now, { weekday: "short", day: "numeric", month: "short" })} · {hm(minuteOfDay(now))}</span></div>
    </nav>
  );
}

const SKY_OPTIONS: ReadonlyArray<readonly [SkyMode, IconName]> = [["auto", "sunmoon"], ["day", "sun"], ["night", "moon"]];

export function SkySegment() {
  const { t } = useTranslation();
  const { skyMode, setSkyMode, sky } = useAppearance();
  const next = sky.next ? t(strings.observatory.sky.nextChange, { theme: t(strings.observatory.sky[sky.next.to]).toLowerCase(), time: hm(sky.next.at) }) : "";
  const tips: Record<SkyMode, string> = {
    auto: `${t(strings.observatory.sky.autoTip)}${next}`,
    day: t(strings.observatory.sky.dayTip),
    night: t(strings.observatory.sky.nightTip),
  };
  return (
    <ISeg
      name="sky"
      className="sky"
      label={t(strings.observatory.sky.label)}
      value={skyMode}
      onChange={setSkyMode}
      options={SKY_OPTIONS.map(([mode, icon]) => ({ value: mode, content: <Icon name={icon} />, label: tips[mode], tip: tips[mode] }))}
    />
  );
}

export function Topbar() {
  const { t } = useTranslation();
  const { device } = useAppearance();
  const { openPalette, setSheet } = useOverlays();
  if (device === "phone") {
    return (
      <header className="topbar">
        <span className="brand" style={{ padding: 0, fontSize: 19 }}>
          <img src={BRAND_ICON} alt="" style={{ width: 28, height: 28 }} />{t(strings.observatory.brand)}
        </span>
        <span className="spacer" />
        <button type="button" className="iconbtn" aria-label={t(strings.observatory.topbar.search)} onClick={() => openPalette()}><Icon name="search" /></button>
        <button type="button" className="iconbtn" aria-label={t(strings.observatory.topbar.you)} onClick={() => setSheet("you")}><Icon name="user" /></button>
      </header>
    );
  }
  return (
    <header className="topbar">
      <button type="button" className="cap-bar" onClick={() => openPalette()} aria-label={t(strings.observatory.topbar.captureLabel)}>
        <span className="plusi"><Icon name="plus" /></span>
        <span className="ph">{t(strings.observatory.topbar.capturePlaceholder)}</span>
        <kbd>{t(strings.observatory.topbar.shortcut)}</kbd>
      </button>
      <span className="spacer" />
      <SkySegment />
    </header>
  );
}

export function Tabbar({ inboxCount }: { inboxCount: number }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const current = pageOfPath(useLocation().pathname);
  const { openPalette } = useOverlays();
  return (
    // The phone's main navigation; the rail (desktop) never renders beside it, so they share a name.
    <nav className="tabbar" aria-label={t(strings.observatory.rail.label)}>
      {TAB_PAGES.map((key) => key === "capture" ? (
        <button type="button" key={key} aria-label={t(strings.observatory.topbar.captureLabel)} onClick={() => openPalette()}>
          <span className="fab"><Icon name="plus" /></span>
        </button>
      ) : (
        <button type="button" key={key} className={current === key ? "on" : ""} aria-current={current === key ? "page" : undefined} onClick={() => void navigate(PAGES[key].path)}>
          <Icon name={PAGES[key].icon} />{navLabel(t as Translate, key)}
          {key === "inbox" && inboxCount ? <span className="bd">{inboxCount}</span> : null}
        </button>
      ))}
    </nav>
  );
}

export function YouSheet() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { setSheet } = useOverlays();
  const { skyMode, setSkyMode } = useAppearance();
  const go = (key: PageKey) => { setSheet(null); void navigate(PAGES[key].path); };
  const rows: ReadonlyArray<readonly [PageKey, string]> = [["review", t(strings.observatory.you.reviewHint)], ["settings", t(strings.observatory.you.settingsHint)]];
  return (
    <div className="scrim" style={{ alignItems: "flex-end", padding: 0 }} onClick={(e) => { if (e.target === e.currentTarget) setSheet(null); }} role="presentation">
      <div className="glass strong sheet" role="dialog" aria-modal="true" aria-label={t(strings.observatory.topbar.you)}>
        <div className="grab" />
        {rows.map(([key, hint]) => (
          <button type="button" key={key} className="set-row" style={{ width: "100%", background: "none", borderLeft: 0, borderRight: 0, borderBottom: 0, textAlign: "left" }} onClick={() => go(key)}>
            <span className="lab">{navLabel(t as Translate, key)}<small>{hint}</small></span><Icon name="chev" size={16} />
          </button>
        ))}
        <div className="row" style={{ marginTop: 12 }}>
          <span className="muted">{t(strings.observatory.sky.label)}</span><span className="spacer" />
          <span className="mini-seg">
            {(["auto", "day", "night"] as const).map((mode) => (
              <button type="button" key={mode} className={skyMode === mode ? "on" : ""} onClick={() => setSkyMode(mode)}>{t(strings.observatory.sky[mode])}</button>
            ))}
          </span>
        </div>
      </div>
    </div>
  );
}
