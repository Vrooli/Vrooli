import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Select } from "@vrooli/react-component-library/Select/1";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { Link } from "react-router-dom";
import { useEffect, useRef, useState } from "react";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { SUPPORTED_LOCALES, getCurrentLocale, getLocaleConfig, setLocale, useTranslation, type Locale } from "../i18n";
import { useTheme, type ThemeChoice } from "../theme/themeContext";
import { fetchDiagnostics, type DiagnosticsReport } from "../api/diagnostics";
import { ensureWorkspace, listWorkspaces, selectWorkspace } from "../api/workspace";
import { MealPreferenceSettings } from "../features/preferences/MealPreferenceSettings";
import { ArtworkSettings } from "../features/media/ArtworkSettings";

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
  const healthCopy = strings.dataHealth;
  const currentLocale = getCurrentLocale();
  const { choice, setTheme } = useTheme();
  const [diagnostics, setDiagnostics] = useState<DiagnosticsReport>();
  const [diagnosticsError, setDiagnosticsError] = useState("");
  const [localeError, setLocaleError] = useState(false);
  const localeRequest = useRef(0);
  const [workspaces, setWorkspaces] = useState<{ id: string; name: string }[]>([]);
  const [workspaceId, setWorkspaceId] = useState("");

  useEffect(() => {
    let active = true;
    void ensureWorkspace().then((workspace) => {
      if (active) setWorkspaceId(workspace.id);
      void listWorkspaces().then((items) => {
        if (active) setWorkspaces(items);
      }).catch(() => { /* The current workspace stays available. */ });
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
      <PageHeader headingId="settings-heading" title={t(strings.pages.settings.title)} description={t(strings.pages.settings.description)} />
      <SettingsList variant="auto">
        <SettingsList.Group label={t(strings.pages.settings.preferences)}>
          <SettingsList.Row label={t(strings.pages.settings.themeHeading)} hint={t(strings.pages.settings.themeHint)}>
            <Select
              aria-label={t(strings.theme.switcherLabel)}
              data-testid={selectors.settingsPage.themeSelect}
              value={choice}
              onChange={(event) => {
                const value = event.target.value;
                if (isThemeChoice(value)) setTheme(value);
              }}
              options={THEME_CHOICES.map((c) => ({ value: c, label: t(THEME_LABEL_KEY[c]) }))}
            />
          </SettingsList.Row>
          <SettingsList.Row label={t(strings.pages.settings.localeHeading)} hint={t(strings.pages.settings.localeHint)}>
            <Select
              aria-label={t(strings.locale.switcherLabel)}
              data-testid={selectors.settingsPage.localeSelect}
              value={currentLocale}
              onChange={(event) => {
                const value = event.target.value;
                if (isLocale(value)) void changeLocale(value);
              }}
              options={SUPPORTED_LOCALES.map((lng) => ({ value: lng, label: getLocaleConfig(lng).nativeLabel }))}
            />
            {localeError && <p role="alert">{t(strings.pages.settings.localeLoadError)}</p>}
          </SettingsList.Row>
        </SettingsList.Group>
        {workspaces.length > 1 && <SettingsList.Group label={t(strings.pages.settings.workspaceHeading)}>
          <SettingsList.Row label={t(strings.pages.settings.activeWorkspace)} hint={t(strings.pages.settings.workspaceHint)}>
            <Select
              aria-label={t(strings.pages.settings.activeWorkspace)}
              value={workspaceId}
              options={workspaces.map((workspace) => ({ value: workspace.id, label: workspace.name }))}
              onChange={(event) => {
                selectWorkspace(event.target.value);
                const next = new URL(window.location.href);
                next.searchParams.delete("workspace");
                window.location.replace(next);
              }}
            />
          </SettingsList.Row>
        </SettingsList.Group>}
      </SettingsList>
      {workspaceId && <MealPreferenceSettings key={workspaceId} workspaceId={workspaceId} />}
      {workspaceId && <ArtworkSettings key={`artwork-${workspaceId}`} workspaceId={workspaceId} />}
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
      <Link className="min-h-11 rounded border border-app-border bg-app-surface px-4 py-3 text-sm font-medium text-app-primary" to="/transfer">{t(healthCopy.openTransfer)}</Link>
    </section>
  );
}
