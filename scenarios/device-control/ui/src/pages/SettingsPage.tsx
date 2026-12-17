import { useState } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import {
  Activity,
  CircleUserRound,
  Cloud,
  Gamepad2,
  Globe,
  HardDrive,
  Layers,
  Monitor,
  Paintbrush,
  Plus,
  Radio,
  ShieldCheck,
} from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";

import { getAuthProfile, listAuthProfiles } from "../api/authentication";
import { listStrategies } from "../api/deviceControl";
import { detailPath, useSurfaces } from "../api/surfaces";
import { usePreferences, updatePreferences } from "../app/preferences";
import { clearPreviews, usePreviewCount } from "../app/previews";
import { useTheme } from "../theme/useTheme";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { LocaleSelect } from "../components/LocaleSelect";
import { AuthenticationProfilesCard } from "../features/auth/AuthenticationProfilesCard";
import { HealthCard } from "../features/health/HealthCard";
import { Failure, Loading } from "../components/Feedback";
import { CursorSetting } from "../components/CursorSetting";
import { BrowserInstructions } from "../components/AgentInstructions";
import ActivityLog from "../devices/ActivityLog";
import { Connect } from "../devices/Connect";
import { availability, browserUnavailable, nameOf, kinds, surfaceInfo, typeOf } from "../devices/identity";
import Account from "./Account";
import { BrowserbaseSettings } from "./BrowserbaseSettings";
import "./settings.css";

function Toggle({
  label,
  checked,
  change,
}: {
  label: string;
  checked: boolean;
  change: (value: boolean) => void;
}) {
  return (
    <label className="setting-row">
      <span>{label}</span>
      <input
        type="checkbox"
        role="switch"
        checked={checked}
        onChange={(event) => change(event.target.checked)}
      />
    </label>
  );
}

function Appearance() {
  const { t } = useTranslation();
  const { choice, setTheme } = useTheme();
  const prefs = usePreferences();
  return (
    <div className="panel preference-list">
      <h2>{t(strings.settings.appearance)}</h2>
      <label className="setting-row">
        {t(strings.pages.settings.themeHeading)}
        <select
          data-testid={selectors.theme.select}
          value={choice}
          onChange={(event) => {
            const value = event.currentTarget.value;
            if (value === "light" || value === "dark" || value === "system") setTheme(value);
          }}
        >
          {(["light", "dark", "system"] as const).map((key) => (
            <option
              key={key}
              value={key}
              data-testid={selectors.settingsPage.themeOption({ choice: key })}
            >
              {t(strings.theme.choice[key])}
            </option>
          ))}
        </select>
      </label>
      <LocaleSelect />
      <Toggle
        label={t(strings.settings.highContrast)}
        checked={prefs.highContrast}
        change={(highContrast) => updatePreferences({ highContrast })}
      />
      <Toggle
        label={t(strings.settings.reduced)}
        checked={prefs.reduceMotion}
        change={(reduceMotion) => updatePreferences({ reduceMotion })}
      />
      <Toggle
        label={t(strings.settings.dense)}
        checked={prefs.compact}
        change={(compact) => updatePreferences({ compact })}
      />
      <small>{t(strings.inventory.local)}</small>
    </div>
  );
}

function Display() {
  const { t } = useTranslation();
  const prefs = usePreferences();
  return (
    <div className="panel preference-list">
      <h2>{t(strings.settings.display)}</h2>
      <label className="setting-row">
        {t(strings.settings.quality)}
        <select
          value={prefs.quality}
          onChange={(event) =>
            updatePreferences({ quality: event.target.value === "still" ? "still" : "auto" })
          }
        >
          {(["auto", "still"] as const).map((quality) => (
            <option key={quality} value={quality}>
              {t(strings.settings[quality])}
            </option>
          ))}
        </select>
      </label>
      <label className="setting-row">
        {t(strings.settings.interval)}
        <select
          value={prefs.interval}
          onChange={(event) => {
            const interval = Number(event.target.value);
            if (interval === 650 || interval === 1200 || interval === 2500)
              updatePreferences({ interval });
          }}
        >
          {[650, 1200, 2500].map((ms) => (
            <option key={ms} value={ms}>
              {t(strings.live.ackTime, { ms })}
            </option>
          ))}
        </select>
      </label>
      <small>{t(strings.settings.intervalHint)}</small>
      <CursorSetting className="setting-row" />
    </div>
  );
}

function Controllers() {
  const { t } = useTranslation();
  const prefs = usePreferences();
  return (
    <div className="panel preference-list">
      <h2>{t(strings.settings.controllers)}</h2>
      <label className="setting-row">
        {t(strings.settings.speed)}
        <select
          value={prefs.sensitivity}
          onChange={(event) => {
            const sensitivity = event.target.value;
            if (sensitivity === "slow" || sensitivity === "normal" || sensitivity === "fast")
              updatePreferences({ sensitivity });
          }}
        >
          {(["slow", "normal", "fast"] as const).map((speed) => (
            <option key={speed} value={speed}>
              {t(strings.settings[speed])}
            </option>
          ))}
        </select>
      </label>
      <Toggle
        label={t(strings.settings.reverse)}
        checked={prefs.invertScroll}
        change={(invertScroll) => updatePreferences({ invertScroll })}
      />
      <label className="setting-row">
        {t(strings.settings.deadzone)}
        <span className="row range">
          <input
            type="range"
            min="0"
            max="45"
            step="1"
            value={prefs.deadzone}
            aria-valuetext={String(prefs.deadzone) + "%"}
            onChange={(event) => updatePreferences({ deadzone: event.target.valueAsNumber })}
          />
          <span aria-hidden>{prefs.deadzone}%</span>
        </span>
      </label>
      <small>{t(strings.settings.deadzoneHint)}</small>
      <div className="setting-row">
        <span>{t(strings.settings.controllerHint)}</span>
        <Link className="button" to="/live">
          <Gamepad2 size={18} aria-hidden />
          {t(strings.layout.nav.live)}
        </Link>
      </div>
    </div>
  );
}

function Storage() {
  const { t } = useTranslation();
  const { devices, mappings } = usePreferences();
  const saved = usePreviewCount();
  const names = Object.keys(devices).length;
  const layouts = Object.values(mappings).filter((map) => Object.keys(map).length > 0).length;
  const [confirm, setConfirm] = useState(false);
  const [cleared, setCleared] = useState(false);
  return (
    <div className="panel preference-list">
      <h2>{t(strings.settings.storage)}</h2>
      <dl className="facts">
        <div>
          <dt>{t(strings.settings.names)}</dt>
          <dd>{names}</dd>
        </div>
        <div>
          <dt>{t(strings.settings.mappings)}</dt>
          <dd>{layouts}</dd>
        </div>
        <div>
          <dt>{t(strings.settings.saved)}</dt>
          <dd>{saved}</dd>
        </div>
      </dl>
      <p className="muted">{t(strings.settings.clearHint)}</p>
      {saved > 0 && <button onClick={clearPreviews}>{t(strings.settings.discard)}</button>}
      {cleared && <p role="status">{t(strings.settings.cleared)}</p>}
      {!!(names || layouts) &&
        (confirm ? (
          <div className="row wrap">
            <button
              className="danger"
              onClick={() => {
                clearPreviews();
                updatePreferences({ devices: {}, mappings: {} });
                setConfirm(false);
                setCleared(true);
              }}
            >
              {t(strings.common.clear)}
            </button>
            <button onClick={() => setConfirm(false)}>{t(strings.common.cancel)}</button>
          </div>
        ) : (
          <button className="danger" onClick={() => setConfirm(true)}>
            {t(strings.settings.clear)}
          </button>
        ))}
    </div>
  );
}

function Profiles() {
  const { t } = useTranslation();
  const result = useQuery({
    queryKey: ["profiles"],
    queryFn: listAuthProfiles,
    retry: false,
    gcTime: 0,
  });
  const profiles = result.data?.profiles ?? [];
  const details = useQueries({
    queries: profiles.map(({ id }) => ({
      queryKey: ["profile", id],
      queryFn: () => getAuthProfile(id),
      retry: false,
      gcTime: 0,
    })),
  });
  const providers = Object.fromEntries(
    details.flatMap((item) => (item.data ? [[item.data.profile.id, item.data.provider]] : [])),
  );
  return (
    <details className="panel">
      <summary>{t(strings.settings.profiles)}</summary>
      <p className="item muted">{t(strings.settings.authHint)}</p>
      <Failure error={result.error} retry={() => void result.refetch()} />
      <Failure error={details.find((item) => item.error)?.error} />
      {result.isLoading && <Loading />}
      {result.isSuccess && <AuthenticationProfilesCard profiles={profiles} providers={providers} />}
    </details>
  );
}

function Access() {
  const { t } = useTranslation();
  const { privateCovers } = usePreferences();
  return (
    <div className="stack">
      <div className="panel stack">
        <h2>{t(strings.settings.sharing)}</h2>
        <p>{t(strings.settings.release)}</p>
        <BrowserInstructions />
      </div>
      <div className="panel preference-list">
        <h2>{t(strings.settings.privacy)}</h2>
        <p>{t(strings.live.privacy)}</p>
        <Toggle
          label={t(strings.settings.private)}
          checked={privateCovers}
          change={(value) => updatePreferences({ privateCovers: value })}
        />
        <small>{t(strings.preview.private)}</small>
        <Link className="button" to="/settings?section=storage">
          <HardDrive size={17} aria-hidden />
          {t(strings.settings.storage)}
        </Link>
      </div>
      <Profiles />
      <div className="panel">
        <ActivityLog />
      </div>
    </div>
  );
}

function Connections() {
  const { t } = useTranslation();
  const [connect, setConnect] = useState(false);
  const prefs = usePreferences();
  const inventory = useSurfaces();
  const surfaces = inventory.data?.surfaces ?? [];
  return (
    <div className="panel stack">
      <h2>{t(strings.settings.connection)}</h2>
      <p className="muted">{t(strings.settings.connectionsHint)}</p>
      <Failure error={inventory.error} retry={() => void inventory.refetch()} />
      {inventory.isLoading && <Loading />}
      {inventory.isSuccess && !surfaces.length && <p>{t(strings.settings.noActive)}</p>}
      {surfaces.map((surface) => {
        const Icon = kinds[typeOf(surface)];
        return (
          <Link className="button menurow" key={surface.id} to={detailPath(surface.id)}>
            <Icon size={22} aria-hidden />
            <span className="grow">
              <strong>{nameOf(surface, prefs)}</strong>
              <small>{surfaceInfo(surface)}</small>
            </span>
            <small>{t(availability(surface))}</small>
          </Link>
        );
      })}
      <button className="primary" onClick={() => setConnect(true)}>
        <Plus size={17} aria-hidden />
        {t(strings.common.connect)}
      </button>
      {connect && <Connect initial="choose" close={() => setConnect(false)} />}
    </div>
  );
}

function Compute() {
  const { t } = useTranslation();
  const [connect, setConnect] = useState<"browser" | "emulator" | "browserbase">();
  const inventory = useSurfaces();
  const ready = inventory.data?.surfaces.filter((item) => item.availability === "ready") ?? [];
  const localBrowsers = ready.filter(
    (item) => item.kind === "browser" && item.provider !== "browserbase",
  ).length;
  const virtual = ready.filter((item) => item.kind === "emulator").length;
  return (
    <div className="stack">
      <div className="panel preference-list">
        <h2>{t(strings.common.host)}</h2>
        <p>{t(strings.settings.computeHint)}</p>
        <Failure error={inventory.error} retry={() => void inventory.refetch()} />
        {inventory.isLoading && <Loading />}
        {inventory.data && (
          <>
            <div className="setting-row">
              <span>
                {t(strings.settings.browserCapacity)}
                <small>
                  {inventory.data.browser_available === false
                    ? t(browserUnavailable(inventory.data))
                    : t(strings.settings.active, { count: localBrowsers })}
                </small>
              </span>
              <button
                onClick={() => setConnect("browser")}
                disabled={inventory.data.browser_available === false}
              >
                <Globe size={17} aria-hidden />
                {t(strings.common.connect)}
              </button>
            </div>
            <div className="setting-row">
              <span>
                {t(strings.settings.emulatorCapacity)}
                <small>{t(strings.settings.active, { count: virtual })}</small>
              </span>
              <button onClick={() => setConnect("emulator")}>
                <Layers size={17} aria-hidden />
                {t(strings.common.connect)}
              </button>
            </div>
            <Link className="button" to="/settings?section=connections">
              <Radio size={17} aria-hidden />
              {t(strings.settings.connection)}
            </Link>
          </>
        )}
      </div>
      {inventory.data && (
        <BrowserbaseSettings
          view={inventory.data.browserbase}
          connect={() => setConnect("browserbase")}
        />
      )}
      {connect && (
        <Connect
          initial={connect === "browserbase" ? "browser" : connect}
          initialProvider={connect === "browserbase" ? "browserbase" : "managed"}
          close={() => setConnect(undefined)}
        />
      )}
    </div>
  );
}

function Diagnostics() {
  const { t } = useTranslation();
  const { data, isLoading, isFetching, error, refetch } = useQuery({
    queryKey: ["strategies"],
    queryFn: listStrategies,
    enabled: false,
    retry: false,
  });
  return (
    <div className="stack">
      <HealthCard />
      <div className="panel">
        <div className="row wrap">
          <h3 className="grow">{t(strings.settings.applications)}</h3>
          <button disabled={isFetching} onClick={() => void refetch()}>
            {t(strings.connect.checkAdapters)}
          </button>
        </div>
        {isLoading && <Loading />}
        <Failure error={error} />
        {data && !data.strategies?.length && <p>{t(strings.settings.empty)}</p>}
        {data?.strategies?.map((item) => (
          <details key={item.id} className="item">
            <summary>
              {item.id} · {item.status}
            </summary>
            <p>{item.description}</p>
            <p>{item.reason}</p>
            {item.next_actions?.map((action) => (
              <p key={action}>{action}</p>
            ))}
            {Object.values(item.capabilities ?? {}).map((cap) => (
              <div className="item" key={cap.name}>
                <strong>{cap.name}</strong> · {cap.status}
                <p>{cap.reason}</p>
                <small>{cap.next_action}</small>
              </div>
            ))}
          </details>
        ))}
      </div>
    </div>
  );
}

const groups = [
  ["appearance", strings.settings.appearance, Paintbrush, Appearance],
  ["display", strings.settings.display, Monitor, Display],
  ["controllers", strings.settings.controllers, Gamepad2, Controllers],
  ["account", strings.account.title, CircleUserRound, Account],
  ["access", strings.settings.access, ShieldCheck, Access],
  ["connections", strings.settings.connection, Radio, Connections],
  ["compute", strings.common.compute, Cloud, Compute],
  ["storage", strings.settings.storage, HardDrive, Storage],
  ["health", strings.settings.health, Activity, Diagnostics],
] as const;

export default function SettingsPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const [id, , , Page] = groups.find(([key]) => key === params.get("section")) ?? groups[0];
  return (
    <section data-testid={selectors.pages.settings}>
      <div className="headline">
        <h1>{t(strings.pages.settings.title)}</h1>
        <p>{t(strings.settings.intro)}</p>
      </div>
      <div className="settings-layout">
        <aside>
          {groups.map(([key, title, Icon]) => (
            <Link
              key={key}
              className={"button " + (id === key ? "active" : "ghost")}
              to={{ search: "?section=" + key }}
              aria-current={id === key ? "page" : undefined}
            >
              <Icon size={18} aria-hidden />
              {t(title)}
            </Link>
          ))}
        </aside>
        <select
          aria-label={t(strings.pages.settings.title)}
          value={id}
          onChange={(event) => setParams({ section: event.target.value })}
        >
          {groups.map(([key, title]) => (
            <option value={key} key={key}>
              {t(title)}
            </option>
          ))}
        </select>
        <Page />
      </div>
    </section>
  );
}
