import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { SUPPORTED_LOCALES, getCurrentLocale, getLocaleConfig, setLocale, useTranslation, type Locale } from "../i18n";
import { useTheme, type ThemeChoice } from "../theme/ThemeProvider";

const THEME_CHOICES: readonly ThemeChoice[] = ["light", "dark", "system"];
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
  const currentLocale = getCurrentLocale();
  const { choice, setTheme } = useTheme();

  return (
    <section data-testid={selectors.pages.settings} aria-labelledby="settings-heading" className="flex flex-col gap-space-md">
      <PageHeader headingId="settings-heading" title={t(strings.pages.settings.title)} description={t(strings.pages.settings.description)} />
      <SettingsList variant="auto">
        <SettingsList.Group label={t(strings.pages.settings.preferences)}>
          <SettingsList.Row label={t(strings.pages.settings.themeHeading)} hint={t(strings.pages.settings.themeHint)}>
            <select
              aria-label={t(strings.theme.switcherLabel)}
              data-testid={selectors.settingsPage.themeSelect}
              value={choice}
              onChange={(event) => setTheme(event.target.value as ThemeChoice)}
              className="min-h-touch w-full rounded-control border border-app-border bg-app-surface px-space-sm text-app-foreground focus-visible:outline focus-visible:outline-2 focus-visible:outline-app-focus"
            >
              {THEME_CHOICES.map((c) => <option key={c} value={c}>{t(THEME_LABEL_KEY[c])}</option>)}
            </select>
          </SettingsList.Row>
          <SettingsList.Row label={t(strings.pages.settings.localeHeading)} hint={t(strings.pages.settings.localeHint)}>
            <select
              aria-label={t(strings.locale.switcherLabel)}
              data-testid={selectors.settingsPage.localeSelect}
              value={currentLocale}
              onChange={(event) => void setLocale(event.target.value as Locale)}
              className="min-h-touch w-full rounded-control border border-app-border bg-app-surface px-space-sm text-app-foreground focus-visible:outline focus-visible:outline-2 focus-visible:outline-app-focus"
            >
              {SUPPORTED_LOCALES.map((lng) => <option key={lng} value={lng}>{getLocaleConfig(lng).nativeLabel}</option>)}
            </select>
          </SettingsList.Row>
        </SettingsList.Group>
      </SettingsList>
      {/* This scenario's notification settings. Renders nothing until
          .vrooli/notifications.json sets "appDelivery": true. */}
      <AppNotificationSettings />
    </section>
  );
}
