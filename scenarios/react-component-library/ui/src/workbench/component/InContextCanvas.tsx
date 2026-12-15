import type { RefObject } from "react";

import { useTranslation } from "../../i18n";
import type { CatalogAsset, WorkbenchStory } from "../data";
import { TemplateRenderer } from "../templates/TemplateRenderer";
import type { Template } from "../templates/spec";
import { DeviceFrame } from "./DeviceFrame";
import { FixtureFrame, type FixtureStatus } from "./FixtureFrame";
import type { FixturePaint } from "./fixtureBench";
import type { FixtureChecks, SubjectBox } from "./fixtureChecks";
import type { PlacementDecision } from "./placement";
import type { HarnessEnvironment } from "./previewEnvironment";
import { TargetOutlines } from "./TargetOutlines";
import { REFERENCE_WIDTHS, type DeviceKind, type ViewportPreset } from "./viewports";

interface PreviewTheme {
  id: string;
  tokens: Record<string, string>;
  resolved: "light" | "dark";
}

interface CanvasMark {
  x: number;
  y: number;
  w: number;
  h: number;
}

interface TypographyReading {
  fontFamily: string;
  fontSize: string;
  color: string;
}

interface InContextCanvasProps {
  asset: CatalogAsset;
  story?: WorkbenchStory;
  version: string;
  template: Template;
  consumer: string;
  renderSpec: Template["spec"];
  activeSlotId?: string;
  dockToBottom: boolean;
  decision: PlacementDecision;
  device: DeviceKind;
  viewport: ViewportPreset;
  scale: number;
  instruments: { guides: boolean };
  /** The axes the harness reads, so the specimen renders under the chosen environment. */
  environment: HarnessEnvironment;
  /** Human-only simulation (vision, blur) over the whole page; never measured. */
  filter: string;
  /** Undersized touch targets of the component, from the harness; empty draws nothing. */
  targets: readonly SubjectBox[];
  /** The subject's painted box inside the slot frame; targets are relative to its corner. */
  paint: FixturePaint | null;
  status: FixtureStatus;
  reloadKey: number;
  slotHeight: number;
  safeTop: number;
  safeBottom: number;
  pageType: TypographyReading | null;
  marks: CanvasMark[];
  theme: PreviewTheme;
  canvasRef: RefObject<HTMLDivElement>;
  pageRef: RefObject<HTMLDivElement>;
  slotWrapRef: RefObject<HTMLDivElement>;
  probeRef: RefObject<HTMLDivElement>;
  onStatus: (status: FixtureStatus) => void;
  onMeasure?: (paint: FixturePaint) => void;
  onChecks?: (checks: FixtureChecks | null) => void;
  onReload: () => void;
}

export function InContextCanvas({
  asset,
  story,
  version,
  template,
  consumer,
  renderSpec,
  activeSlotId,
  dockToBottom,
  decision,
  device,
  viewport,
  scale,
  instruments,
  environment,
  filter,
  status,
  reloadKey,
  slotHeight,
  safeTop,
  safeBottom,
  pageType,
  marks,
  targets,
  paint,
  theme,
  canvasRef,
  pageRef,
  slotWrapRef,
  probeRef,
  onStatus,
  onMeasure,
  onChecks,
  onReload,
}: InContextCanvasProps) {
  const { t } = useTranslation();
  const dockTop = paint && paint.height > 0 ? Math.max(0, paint.y - 16) : viewport.height;
  const dockReserve = dockToBottom ? viewport.height - dockTop : 0;

  return (
    <div className="ic-canvas" ref={canvasRef}>
      <DeviceFrame
        device={device}
        width={viewport.width}
        height={viewport.height}
        scale={scale}
        label={t("workbench.component.ctxFrameLabel", {
          defaultValue: "{{template}} at {{width}} pixels in a {{device}} frame",
          template: template.name,
          width: viewport.width,
          device,
        })}
        url={`app.vrooli.local/${template.id}`}
        guides={instruments.guides}
        statusBar={device !== "desktop"}
        colorScheme={theme.resolved}
      >
        <div
          className="ic-page"
          dir={environment.direction}
          ref={pageRef}
          style={{
            paddingTop: safeTop,
            paddingBottom: Math.max(safeBottom, dockReserve),
            background: template.palette.bg,
            filter: filter || undefined,
          }}
          data-testid="in-context-page"
          data-device-dock={dockToBottom ? "bottom" : undefined}
        >
          <div className="ic-page-inner">
            <TemplateRenderer
              template={template}
              spec={renderSpec}
              activeSlotId={dockToBottom ? undefined : activeSlotId}
              mode="preview"
              slot={
                dockToBottom ? undefined : story ? (
                  <div
                    className="ic-slot-body"
                    ref={slotWrapRef}
                    style={
                      pageType
                        ? {
                            fontFamily: pageType.fontFamily,
                            fontSize: pageType.fontSize,
                            color: pageType.color,
                          }
                        : undefined
                    }
                  >
                    <FixtureFrame
                      assetId={asset.id}
                      storyId={story.id}
                      version={version}
                      consumer={consumer || undefined}
                      reloadKey={reloadKey}
                      height={slotHeight}
                      theme={theme}
                      environment={environment}
                      title={t("workbench.component.contextTitle", {
                        defaultValue: "{{name}} in {{template}}",
                        name: story.name || story.id,
                        template: template.name,
                      })}
                      onStatus={onStatus}
                      onMeasure={onMeasure}
                      onChecks={onChecks}
                      onRetry={onReload}
                    />
                    <TargetOutlines
                      boxes={targets}
                      origin={{ x: paint?.x ?? 0, y: paint?.y ?? 0 }}
                    />
                  </div>
                ) : (
                  <div
                    className="ic-empty-slot"
                    ref={slotWrapRef}
                    style={
                      pageType
                        ? {
                            fontFamily: pageType.fontFamily,
                            fontSize: pageType.fontSize,
                            color: pageType.color,
                          }
                        : undefined
                    }
                  >
                    {t("workbench.component.ctxNoStory", {
                      defaultValue:
                        "No story selected. Pick a story in the toolbar above to render this component here.",
                    })}
                  </div>
                )
              }
            />

            {marks.length > 0 ? (
              <div className="ic-marks" aria-hidden>
                {marks.map((mark, index) => (
                  <span
                    key={`${index}-${Math.round(mark.x)}-${Math.round(mark.y)}`}
                    className="ic-mark"
                    style={{
                      left: `${Math.round(mark.x)}px`,
                      top: `${Math.round(mark.y)}px`,
                      width: `${Math.max(1, Math.round(mark.w))}px`,
                      height: `${Math.max(1, Math.round(mark.h))}px`,
                    }}
                  />
                ))}
              </div>
            ) : null}
          </div>
        </div>
        {dockToBottom && story ? (
          <div
            className="ic-device-dock"
            data-testid="in-context-device-dock"
            style={{ clipPath: `inset(${dockTop}px 0 0)` }}
          >
            <FixtureFrame
              assetId={asset.id}
              storyId={story.id}
              version={version}
              consumer={consumer || undefined}
              reloadKey={reloadKey}
              frameWidth={viewport.width}
              frameHeight={viewport.height}
              deviceBottomInset={safeBottom}
              theme={theme}
              environment={environment}
              title={story.name || story.id}
              onStatus={onStatus}
              onMeasure={onMeasure}
              onChecks={onChecks}
              onRetry={onReload}
            />
          </div>
        ) : null}
      </DeviceFrame>

      <p className="ic-caption">
        {dockToBottom
          ? t("workbench.component.ctxBottomDock", {
              defaultValue: "Viewport bottom · {{width}} × {{height}} · {{inset}}px bottom inset",
              width: viewport.width,
              height: viewport.height,
              inset: safeBottom,
            })
          : decision.chosen
            ? t("workbench.component.ctxCaption", {
                defaultValue:
                  "{{template}} · placed in {{slot}} · {{width}} × {{height}} at {{scale}}% scale",
                template: template.name,
                slot: decision.chosen.label,
                width: viewport.width,
                height: viewport.height,
                scale: Math.round(scale * 100),
              })
            : t("workbench.component.ctxCaptionEmpty", {
                defaultValue: "{{template}} · no slot declared",
                template: template.name,
              })}
      </p>

      {status === "error" ? (
        <p className="ic-caption is-error" role="status">
          <span>
            {t("workbench.component.ctxHarnessFailed", {
              defaultValue: "The specimen could not load. Try another story, or reload it.",
            })}
          </span>{" "}
          <button type="button" className="ic-link" onClick={onReload}>
            {t("workbench.component.reloadFixture", { defaultValue: "Reload specimen" })}
          </button>
        </p>
      ) : null}

      {/* Page-only probes at the three reference widths. They render the
          composition without the harness iframe, which cannot change the
          page's width because the frame is width-constrained. `inert` keeps
          their controls out of the tab order and the accessibility tree. */}
      <div className="ic-probe" ref={probeRef} {...{ inert: "" }}>
        {REFERENCE_WIDTHS.map((width) => (
          <div
            key={width}
            dir={environment.direction}
            className={`ic-probe-frame is-${width}`}
            data-ic-probe={width}
          >
            <TemplateRenderer template={template} spec={renderSpec} mode="preview" />
          </div>
        ))}
      </div>
    </div>
  );
}
