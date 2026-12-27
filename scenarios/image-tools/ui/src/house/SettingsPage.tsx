import { selectors } from "../consts/selectors";
import { useEffect, useState } from "react";
import { CircleDollarSign, Search, Link2, List, LockKeyhole, Plus, Shield, Smartphone } from "lucide-react";
import { Link, useLocation } from "react-router-dom";
import { Header, IconButton, Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { useTheme } from "../theme/themeContext";
import { useSettings } from "../features/settings/settingsContext";
import { getCurrentLocale, getLocaleConfig, setLocale, SUPPORTED_LOCALES } from "../i18n";
import { usePolicy, type AppProfile } from "./data";
import { Choice, InlineError, Switch } from "./fields";
import { LicenseSettings } from "./LicenseSettings";
import { LibrarySettings } from "./LibrarySettings";
import { useWords } from "../app/words";

export function SettingsPage() {
  const w = useWords();
  const { changeGuest, bringIn, phone, quickActions } = useWorkspace();
  const { data, update, error, refetch } = usePolicy();
  const [app, setApp] = useState<string>();
  const [adult, confirmAdult] = useState(false);
  const { hash, key } = useLocation();
  const ready = Boolean(data);
  useEffect(() => {
    if (!hash || hash === "#household") return;
    const target = document.getElementById(hash.slice(1));
    target?.scrollIntoView({ block: "start" });
    target?.focus({ preventScroll: true });
  }, [hash, key, ready]);
  return (
    <>
      <Header title={w("Settings")}>
        {phone && quickActions && <IconButton label={w("Quick actions")} onClick={quickActions}>
          <Search size={19} />
        </IconButton>}
      </Header>
      <div className="scroll">
        <div className="ht-settings" data-testid={selectors.surface.settings}>
          <Appearance />
          <LicenseSettings />
          <section id="privacy" tabIndex={-1}>
            <h2>{w("Who can open your library")}</h2>
            <button className="line" type="button" onClick={changeGuest}>
              <Shield size={19} />
              {w("Start Guest view")}
            </button>
            <p className="soft">
              {w("Guests can see Photos and albums. Keep Private pictures, names and settings out of sight.")}
            </p>
            <button className="line" type="button" onClick={bringIn}>
              <Smartphone size={18} />
              {w("Bring in photos from a phone")}
            </button>
          </section>
          {!data && !error && <p className="soft" role="status">{w("Checking permissions…")}</p>}
          <InlineError error={error} retry={() => void refetch()} />
          {data && (
            <>
              <section id="permissions" tabIndex={-1}>
                <h2>{w("What may be made")}</h2>
                <Choice
                  name="Adult pictures"
                  value={data.adult ? "on" : "off"}
                  disabled={update.isPending}
                  note={w(
                    data.adult ? "On. Other apps need your permission." : "Off. Only an adult can turn this on here.",
                  )}
                  options={[
                    ["off", "Off"],
                    ["on", "On"],
                  ]}
                  change={(v) => (v === "on" ? confirmAdult(true) : update.mutate({ adult: false }))}
                />
                <p className="soft ht-floor">
                  <LockKeyhole size={18} />
                  {w(
                    "The rules forbid sexual pictures of anyone who may be under 18, or of a real person who has not agreed.",
                  )}
                </p>
              </section>
              <section id="selling" tabIndex={-1}>
                <h2>{w("Selling")}</h2>
                <Choice
                  name="I sell what I make"
                  value={data.sell ? "yes" : "no"}
                  disabled={update.isPending}
                  note={w(
                    data.sell
                      ? "The rules check whether each model allows selling."
                      : "Each picture still says whether it may be sold.",
                  )}
                  options={[
                    ["no", "No"],
                    ["yes", "Yes"],
                  ]}
                  change={(v) => update.mutate({ sell: v === "yes" })}
                />
              </section>
              <section id="online" tabIndex={-1}>
                <h2>{w("Leaving your computers")}</h2>
                <Choice
                  name="Send a photo to an online service"
                  value={data.away}
                  disabled={update.isPending}
                  note={w("Only for a step you ask for. Private photos always ask.")}
                  options={[
                    ["no", "Never"],
                    ["ask", "Ask"],
                    ["yes", "Yes"],
                  ]}
                  change={(away) => update.mutate({ away })}
                />
                <Link className="line" to="/computer#spending">
                  <CircleDollarSign size={18} />
                  {w("Monthly spending limit")}
                </Link>
                <Link className="line" to="/rules">
                  <List size={18} />
                  {w("See every rule, and try one")}
                </Link>
              </section>
              <section id="apps" tabIndex={-1}>
                <h2>{w("Other apps")}</h2>
                <p className="soft">{w("Each app says what it is for, and the same rules answer it.")}</p>
                {Object.entries(data.apps).map(([name, p]) => (
                  <div className="ht-row" key={name}>
                    <Link2 size={20} />
                    <span>
                      {name}
                      <small>
                        {[
                          p.sell && w("Selling"),
                          p.public && w("Publishing"),
                          p.host && w("Hosting"),
                          p.adult && w("Adult pictures"),
                        ]
                          .filter(Boolean)
                          .join(" · ") || w("Personal use")}
                      </small>
                    </span>
                    <button className="line" type="button" onClick={() => setApp(name)}>
                      {w("What it may do")}
                    </button>
                  </div>
                ))}
                <button className="line" type="button" onClick={() => setApp("")}>
                  <Plus size={18} />
                  {w("Add an app")}
                </button>
              </section>
              {app !== undefined && <AppSettings name={app} apps={data.apps} close={() => setApp(undefined)} />}
              {adult && (
                <Sheet title={w("Adult pictures")} onClose={() => confirmAdult(false)}>
                  <div className="tz-form">
                    <p>
                      {w(
                        "Only turn this on if you are an adult and this is your computer. The rules about age and agreement still apply.",
                      )}
                    </p>
                    <InlineError error={update.error} />
                    <button
                      type="button"
                      className="solid"
                      disabled={update.isPending}
                      onClick={() => update.mutate({ adult: true }, { onSuccess: () => confirmAdult(false) })}
                    >
                      {w("I am an adult. Turn on")}
                    </button>
                  </div>
                </Sheet>
              )}
            </>
          )}
          <LibrarySettings />

        </div>
      </div>
    </>
  );
}

function AppSettings({ name, apps, close }: { name: string; apps: Record<string, AppProfile>; close: () => void }) {
  const w = useWords();
  const { update } = usePolicy();
  const [id, setId] = useState(name);
  const [profile, set] = useState<AppProfile>(
    apps[name] ?? { sell: false, host: false, public: false, adult: false },
  );
  const label = id.trim();
  const apply = (remove = false) => {
    const next = remove
      ? Object.fromEntries(Object.entries(apps).filter(([key]) => key !== label))
      : { ...apps, [label]: profile };
    update.mutate({ apps: next }, { onSuccess: close });
  };
  return (
    <Sheet title={name || w("Add an app")} onClose={close}>
      <form
        className="tz-form"
        onSubmit={(e) => {
          e.preventDefault();
          apply();
        }}
      >
        {!name && (
          <label>
            {w("App ID")}
            <input
              value={id}
              onChange={(e) => setId(e.target.value)}
              required
              maxLength={128}
              placeholder={w("brand-manager")}
            />
          </label>
        )}
        <p className="soft">{w("Choose what this app intends to do. The rules check each request.")}</p>
        <Switch name="Sell the result" value={profile.sell} change={(sell) => set({ ...profile, sell })} />
        <Switch name="Publish the result" value={profile.public} change={(v) => set({ ...profile, public: v })} />
        <Switch name="Offer this as a service" value={profile.host} change={(host) => set({ ...profile, host })} />
        <Switch name="Ask for adult pictures" value={profile.adult} change={(adult) => set({ ...profile, adult })} />
        {name && (
          <Link className="line" to={"/rules?app=" + encodeURIComponent(name)}>
            <List size={18} />
            {w("Try these rules")}
          </Link>
        )}
        <InlineError error={update.error} />
        <div className="ht-actions">
          <button
            className="solid"
            disabled={!label || update.isPending || (!name && Object.prototype.hasOwnProperty.call(apps, label))}
          >
            {w("Apply")}
          </button>
          {name && (
            <button type="button" className="plain tz-danger" disabled={update.isPending} onClick={() => apply(true)}>
              {w("Remove profile")}
            </button>
          )}
        </div>
      </form>
    </Sheet>
  );
}

function Appearance() {
  const w = useWords();
  const { expert, setExpert } = useWorkspace();
  const { choice, setTheme } = useTheme();
  const { settings: s, setSettings: save } = useSettings();
  return (
    <section id="appearance" tabIndex={-1}>
      <h2>{w("Appearance")}</h2>
      <Choice
        name="Theme"
        value={choice}
        change={setTheme}
        options={[
          ["system", "System"],
          ["light", "Day"],
          ["dark", "Night"],
        ]}
      />
      <Choice
        name="Language"
        value={getCurrentLocale()}
        change={(v) => void setLocale(v)}
        options={SUPPORTED_LOCALES.map((code) => [code, getLocaleConfig(code).nativeLabel])}
      />
      <Choice
        name="Text size"
        value={s.fontScale}
        change={(fontScale) => save({ fontScale })}
        options={[
          ["small", "Small"],
          ["default", "Default"],
          ["large", "Large"],
          ["xlarge", "Larger"],
        ]}
      />
      <Choice
        name="Reduce motion"
        value={s.reducedMotion}
        change={(reducedMotion) => save({ reducedMotion })}
        options={[
          ["system", "System"],
          ["always", "Always"],
          ["never", "Never"],
        ]}
      />
      <Choice
        name="Text direction"
        value={s.textDirection}
        change={(textDirection) => save({ textDirection })}
        options={[
          ["auto", "Auto"],
          ["ltr", "Left to right"],
          ["rtl", "Right to left"],
        ]}
      />
      <Choice
        name="Main hand"
        value={s.handedness}
        change={(handedness) => save({ handedness })}
        options={[
          ["left", "Left"],
          ["right", "Right"],
        ]}
      />
      <Switch name="Expert names" value={expert} change={setExpert} />
    </section>
  );
}
