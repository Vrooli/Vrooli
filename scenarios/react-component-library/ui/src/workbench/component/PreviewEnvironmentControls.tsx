import { useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { Settings2, Target } from "lucide-react";

import { useTranslation } from "../../i18n";
import { cx } from "../cx";
import { Segmented, Select } from "../primitives";
import { VisionFilterDefs } from "./VisionFilterDefs";
import {
  BLUR_MAX,
  BLUR_MIN,
  DEFAULT_ENVIRONMENT,
  DIRECTIONS,
  TEXT_SCALES,
  THEME_CHOICES,
  VISION_FILTERS,
  isDefaultEnvironment,
  shiftIntoView,
  type PreviewEnvironmentState,
  type VisionFilter,
} from "./previewEnvironment";
import "./previewEnvironment.css";

export interface PreviewEnvironmentControlsProps {
  environment: PreviewEnvironmentState;
  /** What "Auto" means on the tab showing these controls. */
  autoTheme: string;
  /**
   * Where text size does not reach on this tab, in words. Direction and text
   * size are axes of the component frame; a tab whose surroundings ignore one
   * says so rather than implying it.
   */
  textSizeScope?: string;
}

/**
 * The one environment toolbar both tabs mount. Theme, vision and Targets stay
 * in the row; blur, motion and direction sit in a menu so the row stays calm.
 * Vision and blur are human-only simulations: they never reach the harness.
 */
export function PreviewEnvironmentControls({
  environment,
  autoTheme,
  textSizeScope,
}: PreviewEnvironmentControlsProps) {
  const { t } = useTranslation();
  const { value, update } = environment;

  const themeLabels: Record<(typeof THEME_CHOICES)[number], string> = {
    auto: t("workbench.environment.themeAuto", { defaultValue: "Auto" }),
    light: t("workbench.environment.themeLight", { defaultValue: "Light" }),
    dark: t("workbench.environment.themeDark", { defaultValue: "Dark" }),
  };
  const visionLabels: Record<VisionFilter, string> = {
    none: t("workbench.environment.visionNone", { defaultValue: "Normal vision" }),
    grayscale: t("workbench.environment.visionGrayscale", { defaultValue: "Grayscale" }),
    protanopia: t("workbench.environment.visionProtanopia", { defaultValue: "Protanopia" }),
    deuteranopia: t("workbench.environment.visionDeuteranopia", { defaultValue: "Deuteranopia" }),
    tritanopia: t("workbench.environment.visionTritanopia", { defaultValue: "Tritanopia" }),
  };

  return (
    <div
      className="pe-bar"
      role="group"
      aria-label={t("workbench.environment.label", { defaultValue: "Preview environment" })}
      data-testid="preview-environment"
    >
      <Segmented
        label={t("workbench.environment.theme", { defaultValue: "Theme" })}
        value={value.theme}
        onChange={(theme) => update({ theme })}
        items={THEME_CHOICES.map((id) => ({ id, label: themeLabels[id] }))}
      />
      <Select
        aria-label={t("workbench.environment.vision", { defaultValue: "Vision simulation" })}
        className="pe-vision"
        value={value.vision}
        onChange={(event) =>
          update({ vision: VISION_FILTERS.find((id) => id === event.target.value) ?? "none" })
        }
      >
        {VISION_FILTERS.map((id) => (
          <option key={id} value={id}>
            {visionLabels[id]}
          </option>
        ))}
      </Select>
      <button
        type="button"
        className={cx("pe-tool", value.targets && "is-on")}
        aria-pressed={value.targets}
        onClick={() => update({ targets: !value.targets })}
      >
        <Target aria-hidden size={12} />
        {t("workbench.environment.targets", { defaultValue: "Targets" })}
      </button>
      <EnvironmentMenu
        environment={environment}
        autoTheme={autoTheme}
        textSizeScope={textSizeScope}
      />
      <VisionFilterDefs />
    </div>
  );
}

function EnvironmentMenu({
  environment,
  autoTheme,
  textSizeScope,
}: {
  environment: PreviewEnvironmentState;
  autoTheme: string;
  textSizeScope?: string;
}) {
  const { t } = useTranslation();
  const { value, update, reset } = environment;
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const panelId = useId();

  // The panel hangs from the trigger, which wraps to wherever the toolbar has
  // room; keep it inside the screen however narrow that is.
  useLayoutEffect(() => {
    const panel = panelRef.current;
    if (!open || !panel) return;
    const place = () => {
      panel.style.translate = "";
      const shift = shiftIntoView(panel.getBoundingClientRect(), window.innerWidth);
      if (shift !== 0) panel.style.translate = `${shift}px`;
    };
    place();
    window.addEventListener("resize", place);
    return () => window.removeEventListener("resize", place);
  }, [open]);

  // Focus moves into the panel when it opens; Escape returns it to the trigger.
  useEffect(() => {
    if (open) panelRef.current?.querySelector<HTMLElement>("input, button")?.focus();
  }, [open]);

  useEffect(() => {
    if (!open) return;
    // Pointer or focus landing anywhere else closes the menu; focus stays
    // wherever the person sent it.
    const onOutside = (event: Event) => {
      if (event.target instanceof Node && !rootRef.current?.contains(event.target)) setOpen(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      setOpen(false);
      triggerRef.current?.focus();
    };
    document.addEventListener("pointerdown", onOutside);
    document.addEventListener("focusin", onOutside);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onOutside);
      document.removeEventListener("focusin", onOutside);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const changed =
    value.blurPx !== DEFAULT_ENVIRONMENT.blurPx ||
    value.reduceMotion !== DEFAULT_ENVIRONMENT.reduceMotion ||
    value.direction !== DEFAULT_ENVIRONMENT.direction ||
    value.textScale !== DEFAULT_ENVIRONMENT.textScale;

  return (
    <div className="pe-menu" ref={rootRef}>
      <button
        type="button"
        ref={triggerRef}
        className={cx("pe-tool", changed && "is-on")}
        aria-expanded={open}
        aria-controls={open ? panelId : undefined}
        onClick={() => setOpen((current) => !current)}
      >
        <Settings2 aria-hidden size={12} />
        {t("workbench.environment.more", { defaultValue: "Environment" })}
      </button>
      {open ? (
        <div
          className="pe-panel"
          id={panelId}
          ref={panelRef}
          role="group"
          aria-label={t("workbench.environment.more", { defaultValue: "Environment" })}
        >
          <p className="pe-note">{autoTheme}</p>
          <label className="pe-field">
            <span>
              {t("workbench.environment.blur", { defaultValue: "Blur" })}
              <output>
                {t("workbench.environment.blurValue", {
                  defaultValue: "{{px}} px",
                  px: value.blurPx,
                })}
              </output>
            </span>
            <input
              type="range"
              aria-label={t("workbench.environment.blur", { defaultValue: "Blur" })}
              min={BLUR_MIN}
              max={BLUR_MAX}
              step={1}
              value={value.blurPx}
              onChange={(event) => update({ blurPx: Number(event.target.value) })}
            />
          </label>
          <div className="pe-field">
            <span>{t("workbench.environment.direction", { defaultValue: "Direction" })}</span>
            <Segmented
              label={t("workbench.environment.direction", { defaultValue: "Direction" })}
              value={value.direction}
              onChange={(direction) => update({ direction })}
              items={DIRECTIONS.map((id) => ({
                id,
                label:
                  id === "rtl"
                    ? t("workbench.environment.rtl", { defaultValue: "RTL" })
                    : t("workbench.environment.ltr", { defaultValue: "LTR" }),
              }))}
            />
          </div>
          <div className="pe-field">
            <span>{t("workbench.environment.textScale", { defaultValue: "Text size" })}</span>
            <Segmented
              label={t("workbench.environment.textScale", { defaultValue: "Text size" })}
              value={String(value.textScale)}
              onChange={(id) =>
                update({ textScale: TEXT_SCALES.find((scale) => String(scale) === id) ?? 1 })
              }
              items={TEXT_SCALES.map((scale) => ({
                id: String(scale),
                label: t("workbench.environment.textScaleValue", {
                  defaultValue: "{{percent}}%",
                  percent: Math.round(scale * 100),
                }),
              }))}
            />
            {textSizeScope ? <small className="pe-hint">{textSizeScope}</small> : null}
          </div>
          <button
            type="button"
            className={cx("pe-tool", value.reduceMotion && "is-on")}
            aria-pressed={value.reduceMotion}
            onClick={() => update({ reduceMotion: !value.reduceMotion })}
          >
            {t("workbench.environment.freezeAnimation", { defaultValue: "Freeze animation" })}
          </button>
          <button
            type="button"
            className="pe-reset"
            disabled={isDefaultEnvironment(value)}
            onClick={reset}
          >
            {t("workbench.environment.reset", { defaultValue: "Reset environment" })}
          </button>
        </div>
      ) : null}
    </div>
  );
}
