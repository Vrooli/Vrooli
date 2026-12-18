import { ChevronLeft } from "lucide-react";
import { Link } from "react-router-dom";

import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Select } from "@vrooli/react-component-library/Select/1";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { SUPPORTED_LOCALES, getCurrentLocale, getLocaleConfig, setLocale, useTranslation, type Locale } from "../i18n";
import { ConceptList } from "../features/concepts/ConceptList";
import { HealthCard } from "../features/health/HealthCard";
import { anySceneWatermarked, writeMotionPreference } from "../features/motion/policy";
import { useMotionPreference } from "../features/motion/useMotionPreference";
import { StudioFrame } from "../layout/StudioFrame";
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
  const motion = useMotionPreference();

  return (
    <StudioFrame section={null} listLabel={t(strings.concepts.listLabel)} hasDetail list={<ConceptList mode="concepts" />}>
    <section data-testid={selectors.pages.settings} aria-labelledby="settings-heading" className="studio-page">
      <Link className="studio-back" to="/concepts"><ChevronLeft aria-hidden="true" />{t(strings.studio.sections.concepts)}</Link>
      <PageHeader headingId="settings-heading" title={t(strings.pages.settings.title)} description={t(strings.pages.settings.description)} />
      <SettingsList variant="auto">
        <SettingsList.Group label={t(strings.pages.settings.preferences)}>
          <SettingsList.Row label={t(strings.pages.settings.themeHeading)} hint={t(strings.pages.settings.themeHint)}>
            <Select
              aria-label={t(strings.theme.switcherLabel)}
              data-testid={selectors.settingsPage.themeSelect}
              value={choice}
              onChange={(event) => setTheme(event.target.value as ThemeChoice)}
              options={THEME_CHOICES.map((c) => ({ value: c, label: t(THEME_LABEL_KEY[c]) }))}
            />
          </SettingsList.Row>
          <SettingsList.Row label={t(strings.pages.settings.localeHeading)} hint={t(strings.pages.settings.localeHint)}>
            <Select
              aria-label={t(strings.locale.switcherLabel)}
              data-testid={selectors.settingsPage.localeSelect}
              value={currentLocale}
              onChange={(event) => void setLocale(event.target.value as Locale)}
              options={SUPPORTED_LOCALES.map((lng) => ({ value: lng, label: getLocaleConfig(lng).nativeLabel }))}
            />
          </SettingsList.Row>
          <SettingsList.Row
            label={t(strings.studio.motionHeading)}
            hint={t(anySceneWatermarked() ? strings.studio.motionSplashHint : strings.studio.motionHint)}
          >
            <Select
              aria-label={t(strings.studio.motionHeading)}
              data-testid={selectors.settingsPage.motionSelect}
              value={motion}
              onChange={(event) => { writeMotionPreference(event.target.value === "standard" ? "standard" : "rive"); }}
              options={[
                { value: "rive", label: t(strings.studio.motionRive) },
                { value: "standard", label: t(strings.studio.motionStandard) },
              ]}
            />
          </SettingsList.Row>
        </SettingsList.Group>
      </SettingsList>
      {/* This scenario's notification settings. Renders nothing until
          .vrooli/notifications.json sets "appDelivery": true. */}
      <AppNotificationSettings />
      <section className="studio-section" aria-labelledby="settings-tools">
        <div className="studio-section-head"><h3 id="settings-tools">{t(strings.studio.toolsHeading)}</h3></div>
        <p className="studio-muted">{t(strings.studio.revisionsSubtitle)}</p>
        <p><Link className="studio-text-link" to="/revisions">{t(strings.studio.revisionsTitle)}</Link></p>
        <HealthCard />
      </section>
    </section>
    </StudioFrame>
  );
}
