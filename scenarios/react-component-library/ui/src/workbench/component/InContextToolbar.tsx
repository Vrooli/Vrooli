import { Ruler, ScanLine } from "lucide-react";

import { useTranslation } from "../../i18n";
import type { Template } from "../templates/spec";
import { Chip, Segmented, Select } from "../primitives";
import type { FixtureStatus } from "./FixtureFrame";
import { PreviewEnvironmentControls } from "./PreviewEnvironmentControls";
import type { PreviewEnvironmentState } from "./previewEnvironment";
import type { Device, InstrumentId, Instruments } from "./InContextStage";
import { VIEWPORTS, type ViewportPreset } from "./viewports";

export function InContextToolbar({
  device,
  onDeviceChange,
  viewport,
  onViewportChange,
  instruments,
  onInstrumentToggle,
  template,
  templates,
  onTemplateChange,
  status,
  onReload,
  environment,
  consumer,
  onConsumerApply,
  onConsumerChange,
}: {
  device: Device;
  onDeviceChange: (device: Device) => void;
  viewport: ViewportPreset;
  onViewportChange: (viewport: ViewportPreset) => void;
  instruments: Instruments;
  onInstrumentToggle: (id: InstrumentId) => void;
  template: Template;
  templates: Array<{ id: string; name: string; summary: string }>;
  onTemplateChange: (id: string) => void;
  status: FixtureStatus;
  onReload: () => void;
  environment: PreviewEnvironmentState;
  consumer: string;
  onConsumerApply: () => void;
  onConsumerChange: (consumer: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="ic-bar">
      <Segmented
        label={t("workbench.component.device", { defaultValue: "Frame" })}
        value={device}
        onChange={onDeviceChange}
        items={[
          { id: "desktop", label: t("workbench.component.desktop", { defaultValue: "Desktop" }) },
          { id: "tablet", label: t("workbench.component.tablet", { defaultValue: "Tablet" }) },
          { id: "phone", label: t("workbench.component.phone", { defaultValue: "Phone" }) },
        ]}
      />
      <Select
        aria-label={t("workbench.component.viewport", { defaultValue: "Viewport width" })}
        className="ic-viewport-select"
        value={viewport.id}
        onChange={(event) => {
          const next = VIEWPORTS.find((entry) => entry.id === event.target.value);
          if (next) onViewportChange(next);
        }}
      >
        {VIEWPORTS.map((entry) => (
          <option key={entry.id} value={entry.id}>
            {t("workbench.component.viewportValue", {
              defaultValue: "{{width}} px",
              width: entry.label,
            })}
          </option>
        ))}
      </Select>
      <form
        className="ic-consumer-control"
        onSubmit={(event) => {
          event.preventDefault();
          onConsumerApply();
        }}
      >
        <label htmlFor="ic-consumer-scenario">
          {t("workbench.component.consumerContext", { defaultValue: "Component consumer" })}
        </label>
        <input
          id="ic-consumer-scenario"
          aria-label={t("workbench.component.consumerScenario", { defaultValue: "Consumer scenario ID" })}
          className="ic-consumer-input"
          value={consumer}
          onChange={(event) => onConsumerChange(event.target.value)}
          placeholder="scenario-id"
          autoComplete="off"
          spellCheck={false}
        />
        <button type="submit" className="ic-consumer-apply">
          {t("workbench.component.consumerApply", { defaultValue: "Apply" })}
        </button>
      </form>
      <div
        className="ic-tools"
        role="group"
        aria-label={t("workbench.component.instruments", { defaultValue: "Instruments" })}
      >
        <ToolButton
          id="guides"
          active={instruments.guides}
          icon={<Ruler aria-hidden size={12} />}
          label={t("workbench.component.instrumentGuides", { defaultValue: "Guides" })}
          onClick={onInstrumentToggle}
        />
        <ToolButton
          id="overflow"
          active={instruments.overflow}
          icon={<ScanLine aria-hidden size={12} />}
          label={t("workbench.component.instrumentOverflow", { defaultValue: "Overflow" })}
          onClick={onInstrumentToggle}
        />
      </div>
      <PreviewEnvironmentControls
        environment={environment}
        autoTheme={t("workbench.environment.autoContext", {
          defaultValue: "Auto keeps the page template's own palette.",
        })}
        textSizeScope={t("workbench.environment.textSizeComponentOnly", {
          defaultValue:
            "Scales the component only. The page template sets its type in fixed sizes.",
        })}
      />
      <div className="ic-bar-spacer" />
      <Select
        aria-label={t("workbench.component.template", { defaultValue: "Page template" })}
        className="ic-template-select"
        value={template.id}
        onChange={(event) => onTemplateChange(event.target.value)}
      >
        {templates.map((entry) => (
          <option key={entry.id} value={entry.id}>
            {entry.name} — {entry.summary}
          </option>
        ))}
      </Select>
      <Chip tone={status === "error" ? "red" : status === "loading" ? "amber" : "green"}>
        {status === "loading"
          ? t("workbench.component.harnessConnecting", { defaultValue: "Connecting…" })
          : t("workbench.component.liveHarness", { defaultValue: "Live harness" })}
      </Chip>
      <Chip tone="amber">
        {t("workbench.component.simulatedFrameChrome", { defaultValue: "Simulated frame chrome" })}
      </Chip>
      <button
        type="button"
        className="ic-reload"
        aria-label={t("workbench.component.reloadFixture", { defaultValue: "Reload specimen" })}
        onClick={onReload}
      >
        ↻
      </button>
    </div>
  );
}

function ToolButton({
  id,
  active,
  icon,
  label,
  onClick,
}: {
  id: InstrumentId;
  active: boolean;
  icon: React.ReactNode;
  label: string;
  onClick: (id: InstrumentId) => void;
}) {
  return (
    <button
      type="button"
      className={`ic-tool${active ? " is-on" : ""}`}
      aria-pressed={active}
      onClick={() => onClick(id)}
    >
      {icon}
      {label}
    </button>
  );
}
