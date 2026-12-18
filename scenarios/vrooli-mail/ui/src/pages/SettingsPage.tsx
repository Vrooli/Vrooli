import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Select } from "@vrooli/react-component-library/Select/2";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";
import { AppNotificationSettings } from "@vrooli/react-component-library/AppNotificationSettings/1";
import { useEffect, useState } from "react";
import { accountsClient } from "../api/drafts";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { SUPPORTED_LOCALES, getCurrentLocale, getLocaleConfig, setLocale, useTranslation, type Locale } from "../i18n";
import { useTheme, type ThemeChoice } from "../theme/ThemeProvider";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";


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
  const [access, setAccess] = useState<{ revision: bigint; read: boolean; draft: boolean } | null>(null);
  const [accessError, setAccessError] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let active = true;
    accountsClient.getAccessSettings({}).then((value) => {
      if (active) setAccess({ revision: value.revision, read: value.allowOwnerAgentsRead, draft: value.allowOwnerAgentsDraft });
    }).catch(() => { if (active) setAccessError(true); });
    return () => { active = false; };
  }, []);

  async function saveAccess() {
    if (!access) return;
    setSaving(true);
    setAccessError(false);
    try {
      const value = await accountsClient.updateAccessSettings({ expectedRevision: access.revision, allowOwnerAgentsRead: access.read, allowOwnerAgentsDraft: access.draft });
      setAccess({ revision: value.revision, read: value.allowOwnerAgentsRead, draft: value.allowOwnerAgentsDraft });
    } catch { setAccessError(true); }
    finally { setSaving(false); }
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
              onValueChange={(value) => { const selected: unknown = value; if (typeof selected === "string" && THEME_CHOICES.includes(selected as ThemeChoice)) setTheme(selected as ThemeChoice); }}
              options={THEME_CHOICES.map((c) => ({ value: c, label: t(THEME_LABEL_KEY[c]) }))}
            />
          </SettingsList.Row>
          <SettingsList.Row label={t(strings.pages.settings.localeHeading)} hint={t(strings.pages.settings.localeHint)}>
            <Select
              aria-label={t(strings.locale.switcherLabel)}
              data-testid={selectors.settingsPage.localeSelect}
              value={currentLocale}
              onValueChange={(value) => { const selected: unknown = value; if (typeof selected === "string" && (SUPPORTED_LOCALES as readonly string[]).includes(selected)) void setLocale(selected as Locale); }}
              options={SUPPORTED_LOCALES.map((lng) => ({ value: lng, label: getLocaleConfig(lng).nativeLabel }))}
            />
          </SettingsList.Row>
        </SettingsList.Group>
        <SettingsList.Group label={t(strings.pages.settings.agentAccess)}>
          <SettingsList.Row label={t(strings.pages.settings.agentRead)} hint={t(strings.pages.settings.agentReadHint)}>
            <RclCheckbox aria-label={t(strings.pages.settings.agentRead)} checked={access?.read ?? false} disabled={!access || saving} onChange={(event) => setAccess((old) => old && { ...old, read: event.target.checked })} />
          </SettingsList.Row>
          <SettingsList.Row label={t(strings.pages.settings.agentDraft)} hint={t(strings.pages.settings.agentDraftHint)}>
            <RclCheckbox aria-label={t(strings.pages.settings.agentDraft)} checked={access?.draft ?? false} disabled={!access || saving} onChange={(event) => setAccess((old) => old && { ...old, draft: event.target.checked })} />
          </SettingsList.Row>
          <SettingsList.Row label={t(strings.pages.settings.agentSave)} hint={t(strings.pages.settings.agentScopeHint)}>
            <RclButton type="button" disabled={!access || saving} onClick={() => void saveAccess()}>{t(strings.pages.settings.agentSave)}</RclButton>
          </SettingsList.Row>
        </SettingsList.Group>
      </SettingsList>
      {accessError && <p role="alert">{t(strings.pages.settings.agentError)}</p>}
      {/* This scenario's notification settings. Renders nothing until
          .vrooli/notifications.json sets "appDelivery": true. */}
      <AppNotificationSettings />
    </section>
  );
}
