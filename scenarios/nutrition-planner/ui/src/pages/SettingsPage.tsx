import { useQuery } from "@tanstack/react-query";
import { WeeklyDraftControls } from "../features/week/WeeklyDraftControls";
import { readSetupProfile } from "../features/onboarding/setupProfile";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { Bell, Camera, Database, Paintbrush, UserRound, CalendarClock } from "lucide-react";
import "./SettingsPage.css";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { useEffect, useRef, useState } from "react";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { SUPPORTED_LOCALES, getCurrentLocale, getLocaleConfig, setLocale, useTranslation, type Locale } from "../i18n";
import { useTheme, type ThemeChoice } from "../theme/themeContext";
import { fetchDiagnostics, type DiagnosticsReport } from "../api/diagnostics";
import { ensureWorkspace } from "../api/workspace";
import { MealPreferenceSettings } from "../features/preferences/MealPreferenceSettings";
import { ArtworkSettings } from "../features/media/ArtworkSettings";

import { NotificationSettings } from "../features/calendar/NotificationSettings";

const THEME_CHOICES: readonly ThemeChoice[] = ["light", "dark", "system"];
const isThemeChoice = (value: string): value is ThemeChoice => THEME_CHOICES.some((choice) => choice === value);
const isLocale = (value: string): value is Locale => SUPPORTED_LOCALES.some((locale) => locale === value);
// Literal references so the strings lint can see every catalog key in use.
const THEME_LABEL_KEY: Record<ThemeChoice, (typeof strings.theme.choice)[ThemeChoice]> = {
  light: strings.theme.choice.light,
  dark: strings.theme.choice.dark,
  system: strings.theme.choice.system,
};

/**
 * Settings owns every preference; nothing else in the shell duplicates one.
 * Appearance and language are the two every scenario has. Add the rest of
 * yours as rows in the same list, grouped by what they change.
 */
export function SettingsPage() {
  const { t } = useTranslation();
  const { hash, search } = useLocation();
  const navigate = useNavigate();
  const copy = strings.pages.settings;
  const panes = [
    ["you", copy.you, UserRound, strings.mealPreferences.settingsTitle],
    ["planning", copy.planning, CalendarClock, strings.weeklyDraft.schedule],
    ["notifications", copy.planner, Bell, strings.mealReminders.heading],
    ["photos", copy.photos, Camera, strings.artwork.title],
    ["appearance", copy.themeHeading, Paintbrush, copy.localeHeading],
    ["data", copy.data, Database, strings.dataHealth.heading],
  ] as const;
  const activePane = panes.find(([id]) => hash === "#" + id)?.[0] ?? "you";
  const healthCopy = strings.dataHealth;
  const currentLocale = getCurrentLocale();
  const { choice, setTheme } = useTheme();
  const [diagnostics, setDiagnostics] = useState<DiagnosticsReport>();
  const [diagnosticsError, setDiagnosticsError] = useState("");
  const [localeError, setLocaleError] = useState(false);
  const localeRequest = useRef(0);
  const [workspaceId, setWorkspaceId] = useState("");
  const profileQuery = useQuery({
    queryKey: ["profile", workspaceId],
    // Recheck presence on invalidation. Another open view can create or
    // remove the profile while Settings is mounted.
    queryFn: async () => {
      const workspace = await ensureWorkspace();
      if (workspace.id !== workspaceId) throw new Error("The selected workspace changed.");
      return await readSetupProfile(workspace) ?? null;
    },
    enabled: Boolean(workspaceId) && activePane === "you",
    retry: false,
  });
  const profile = profileQuery.isError ? undefined : profileQuery.data;
  const diets = strings.setupWizard.diets;
  const dietKey = profile && Object.entries(diets).find(([id]) => id === profile.preset)?.[1];
  const rules = profile ? [
    [copy.diet, dietKey ? [t(dietKey)] : [profile.preset]],
    [strings.kitchenPreferences.allergies, profile.allergies.length ? profile.allergies : [t(strings.kitchenPreferences.noAllergies)]],
    [strings.kitchenPreferences.excludedGroups, profile.excludedGroups.length ? profile.excludedGroups : [t(strings.kitchenPreferences.noGroups)]],
  ] as const : [];

  useEffect(() => {
    let active = true;
    void ensureWorkspace().then((workspace) => {
      if (active) setWorkspaceId(workspace.id);
      return fetchDiagnostics(workspace.id);
    }).then((report) => {
      if (active) setDiagnostics(report);
    }).catch((error: unknown) => {
      if (active) setDiagnosticsError(error instanceof Error ? error.message : "Unable to load data health.");
    });
    return () => { active = false; };
  }, []);

  async function changeLocale(lng: Locale) {
    const request = ++localeRequest.current;
    setLocaleError(false);
    try {
      await setLocale(lng);
    } catch {
      if (request === localeRequest.current) setLocaleError(true);
    }
  }

  return (
    <section data-testid={selectors.pages.settings} aria-labelledby="settings-heading" className="flex flex-col gap-space-md">
      <h1 className="d1" id="settings-heading">{t(copy.title)}</h1>
      <div className="settings-layout">
        <nav aria-labelledby="settings-heading">
          {panes.map(([id, label, Icon, hint]) => (
            <Link key={id} to={{ search, hash: "#" + id }} aria-current={activePane === id ? "page" : undefined}>
              <Icon size={20} aria-hidden /><span>{t(label)}<small aria-hidden="true">{t(hint)}</small></span>
            </Link>
          ))}
        </nav>
        <div className="settings-pane" key={activePane}>
          {activePane === "appearance" && <SettingsList variant="auto">
            <SettingsList.Group label={t(strings.pages.settings.preferences)}>
              <SettingsList.Row label={t(strings.pages.settings.themeHeading)} hint={t(strings.pages.settings.themeHint)}>
                <select className="rounded-lg border border-app-border bg-app-surface px-3 min-h-11"
                  aria-label={t(strings.theme.switcherLabel)}
                  data-testid={selectors.settingsPage.themeSelect}
                  value={choice}
                  onChange={(event) => {
                    const value = event.target.value;
                    if (isThemeChoice(value)) setTheme(value);
                  }}
                >
                  {THEME_CHOICES.map((c) => <option key={c} value={c}>{t(THEME_LABEL_KEY[c])}</option>)}
                </select>
              </SettingsList.Row>
              <SettingsList.Row label={t(strings.pages.settings.localeHeading)} hint={t(strings.pages.settings.localeHint)}>
                <select className="rounded-lg border border-app-border bg-app-surface px-3 min-h-11"
                  aria-label={t(strings.locale.switcherLabel)}
                  data-testid={selectors.settingsPage.localeSelect}
                  value={currentLocale}
                  onChange={(event) => {
                    const value = event.target.value;
                    if (isLocale(value)) void changeLocale(value);
                  }}
                >
                  {SUPPORTED_LOCALES.map((lng) => <option key={lng} value={lng}>{getLocaleConfig(lng).nativeLabel}</option>)}
                </select>
                {localeError && <p role="alert">{t(strings.pages.settings.localeLoadError)}</p>}
              </SettingsList.Row>
            </SettingsList.Group>
          </SettingsList>}
          {activePane === "you" && <>
            <h2 className="d2">{t(copy.you)}</h2>
            <section className="card pad settings-rules">
              <div className="row between wrap">
                <h3 className="d3">{t(copy.foodRules)}</h3>
                <Link className="btn line" to={{ pathname: "/setup", search }}>{t(strings.setupWizard.title)}</Link>
              </div>
              {rules.map(([label, entries]) => <div className="settings-rule" key={label}>
                <strong>{t(label)}</strong>
                <div className="row wrap">{entries.map(entry => <span className="chip" key={entry}>{entry}</span>)}</div>
              </div>)}
            </section>
          </>}
          {activePane === "planning" && workspaceId && <section className="card pad settings-schedule">
            <h2 className="d2">{t(copy.planning)}</h2>
            <WeeklyDraftControls workspaceId={workspaceId} expanded preventReview={false}
              onReview={() => void navigate("/week#drafts")} />
          </section>}
          {activePane === "you" && workspaceId && <MealPreferenceSettings key={workspaceId} workspaceId={workspaceId} />}
          {activePane === "photos" && workspaceId && <ArtworkSettings key={`artwork-${workspaceId}`} workspaceId={workspaceId} />}
          {activePane === "notifications" && workspaceId && <NotificationSettings key={`notifications-${workspaceId}`} workspaceId={workspaceId} />}
          {activePane === "data" && <>
          <section aria-labelledby="data-health-heading" className="rounded-lg border border-app-border bg-app-surface p-5 shadow-sm">
            <h2 id="data-health-heading" className="text-lg font-semibold text-app-foreground">{t(healthCopy.heading)}</h2>
            <p className="mt-1 text-sm text-app-muted-foreground">{t(healthCopy.description)}</p>
            {diagnosticsError && <p role="alert" className="mt-3 text-sm text-app-danger">{diagnosticsError}</p>}
            {!diagnostics && !diagnosticsError && <p role="status" className="mt-3 text-sm text-app-muted-foreground">{t(healthCopy.checking)}</p>}
            {diagnostics && <>
              <p className="mt-3 text-sm text-app-muted-foreground">{t(healthCopy.database, {
                state: t(diagnostics.databaseOk ? healthCopy.available : healthCopy.unavailable),
                version: diagnostics.schemaVersion,
              })}</p>
              {diagnostics.findings.length === 0 ? <p className="mt-3 text-sm text-app-success">{t(healthCopy.noFindings)}</p> : <ul className="mt-3 space-y-3" aria-label={t(healthCopy.findings)}>
                {diagnostics.findings.map((finding) => <li key={finding.code} className="rounded border border-app-warning bg-app-surface-muted p-3 text-sm"><p className="font-medium text-app-foreground">{finding.message} ({finding.count})</p><p className="mt-1 text-app-muted-foreground">{finding.action}</p></li>)}
              </ul>}
              <details className="mt-4"><summary className="cursor-pointer text-sm font-medium text-app-muted-foreground">{t(healthCopy.providers)}</summary><ul className="mt-2 space-y-1 text-sm text-app-muted-foreground">{diagnostics.providers.map((provider) => <li key={provider.name}><span className="font-medium">{provider.name}</span>: {provider.state} — {provider.reason}</li>)}</ul></details>
            </>}
          </section>
          <Link className="min-h-11 rounded border border-app-border bg-app-surface px-4 py-3 text-sm font-medium text-app-primary" to={{ pathname: "/transfer", search }}>{t(healthCopy.openTransfer)}</Link>
          </>}
        </div>
      </div>
    </section>
  );
}
