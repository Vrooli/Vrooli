import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import AppearancePreview from "./AppearancePreview";
import FontSizeStepper from "./FontSizeStepper";
import HeaderColorPicker from "./HeaderColorPicker";
import ThemePicker from "./ThemePicker";
import { SettingsList } from "@vrooli/react-component-library/SettingsList/1";

interface TerminalAppearanceEditorProps {
  headerColor: string;
  themeId: string;
  fontSize: number;
  onChangeHeaderColor: (color: string) => void;
  onChangeTheme: (themeId: string) => void;
  onChangeFontSize: (size: number) => void;
  testIdPrefix: string;
  sessionName?: string;
  afterFields?: ReactNode;
}

/** The single editor for terminal appearance, used for both pane overrides and new-pane defaults. */
export default function TerminalAppearanceEditor({
  headerColor,
  themeId,
  fontSize,
  onChangeHeaderColor,
  onChangeTheme,
  onChangeFontSize,
  testIdPrefix,
  sessionName,
  afterFields,
}: TerminalAppearanceEditorProps) {
  const { t } = useTranslation();

  return (
    <>
      <section>
        <h3 className="mb-2 text-xs font-semibold uppercase tracking-wider text-wc-text-muted">
          {t(strings.appearance.previewHeading)}
        </h3>
        <AppearancePreview
          headerColor={headerColor}
          themeId={themeId}
          fontSize={fontSize}
          sessionName={sessionName}
          testIdPrefix={testIdPrefix}
        />
      </section>

      <SettingsList.Group>
        <HeaderColorPicker
          currentColor={headerColor}
          onSelectColor={onChangeHeaderColor}
          testIdPrefix={testIdPrefix}
        />
        <ThemePicker
          currentThemeId={themeId}
          onSelectTheme={onChangeTheme}
          testIdPrefix={testIdPrefix}
        />
        <FontSizeStepper
          currentSize={fontSize}
          onChangeSize={onChangeFontSize}
          testIdPrefix={testIdPrefix}
        />
        {afterFields}
      </SettingsList.Group>
    </>
  );
}
