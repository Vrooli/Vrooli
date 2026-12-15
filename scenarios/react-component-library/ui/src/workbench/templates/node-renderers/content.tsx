import type { ReactNode } from "react";
import { Avatar } from "@vrooli/react-component-library/Avatar/1";
import { BoundedMeter } from "@vrooli/react-component-library/BoundedMeter/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card } from "@vrooli/react-component-library/Card/1";
import { Chip } from "@vrooli/react-component-library/Chip/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import type { SelectOption } from "@vrooli/react-component-library/Select/2";
import { Stat } from "@vrooli/react-component-library/Stat/1";
import { TemplateIcon } from "../icons";
import { PreviewToggleButton } from "./PreviewToggleButton";
import { PreviewSelect } from "./PreviewSelect";
import { PreviewCheckbox } from "./PreviewCheckbox";
import { PreviewRadioControl } from "./PreviewRadioControl";
import { PreviewTextarea } from "./PreviewTextarea";
import { isWorkspaceRouteHref } from "../../workspaces/workspaceRouteNavigation";
import { cx } from "../../cx";
import { workbenchColor } from "../../color-data";

import {
  controlContentStyle,
  importedButtonStyle,
  importedButtonUsesDenseTapTarget,
  importedControlStyle,
  toneClass,
  type NodeRenderState,
} from "./shared";
export function renderContentNode(state: NodeRenderState): ReactNode {
  const { node, context, children, attrs, sourceStyle, textAlign } = state;
  const props = node.props;
  switch (node.type) {
    case "text": {
      const className = cx(
        "tpl-text",
        `is-${String(props.variant ?? "body")}`,
        toneClass(props.tone),
        attrs.className,
      );
      const style = {
        textAlign,
        flexGrow: props.grow === true ? 1 : undefined,
        minWidth: 0,
        ...sourceStyle,
      };
      const content = (
        <>
          {typeof props.text === "string" ? props.text : null}
          {children}
        </>
      );
      if (
        typeof props.href === "string" &&
        /^#html-import-target-[a-zA-Z0-9_-]+$/.test(props.href) &&
        context.mode === "preview"
      ) {
        const href = `#${context.domIdPrefix}-${props.href.slice(1)}`;
        return (
          <a key={node.id} {...attrs} href={href} className={className} style={style}>
            {content}
          </a>
        );
      }
      if (
        typeof props.href === "string" &&
        isWorkspaceRouteHref(props.href) &&
        context.mode === "preview"
      ) {
        return (
          <a
            key={node.id}
            {...attrs}
            href={props.href}
            data-rcl-workspace-route="true"
            className={className}
            style={style}
          >
            {content}
          </a>
        );
      }
      return (
        <div key={node.id} {...attrs} className={className} style={style}>
          {content}
        </div>
      );
    }
    case "button":
      return (
        <span
          key={node.id}
          {...attrs}
          className={cx("tpl-control", attrs.className)}
          style={sourceStyle}
        >
          {context.mode === "preview" &&
          props.toggle === true &&
          typeof props.pressed === "boolean" ? (
            <PreviewToggleButton
              initialPressed={props.pressed}
              denseTapTarget={importedButtonUsesDenseTapTarget(sourceStyle)}
              style={importedButtonStyle(sourceStyle)}
            >
              {typeof props.text === "string" ? props.text : null}
              {children ? (
                <span className="tpl-control-content" style={controlContentStyle(sourceStyle)}>
                  {children}
                </span>
              ) : null}
            </PreviewToggleButton>
          ) : (
            <Button
              variant={
                props.variant === "primary"
                  ? "primary"
                  : props.variant === "secondary"
                    ? "secondary"
                    : "ghost"
              }
              size={props.size === "sm" ? "sm" : "md"}
              shape={props.shape === "pill" ? "pill" : "square"}
              density="compact"
              denseTapTarget={importedButtonUsesDenseTapTarget(sourceStyle)}
              aria-pressed={typeof props.pressed === "boolean" ? props.pressed : undefined}
              style={importedButtonStyle(sourceStyle)}
            >
              {typeof props.text === "string" ? props.text : null}
              {children ? (
                <span className="tpl-control-content" style={controlContentStyle(sourceStyle)}>
                  {children}
                </span>
              ) : null}
            </Button>
          )}
        </span>
      );
    case "input": {
      if (props.type === "radio") {
        if (
          typeof props.radioGroup !== "string" ||
          !/^html-import-radio-[0-9]+$/.test(props.radioGroup) ||
          typeof props.radioValue !== "string" ||
          !/^radio-option-[0-9-]+$/.test(props.radioValue)
        ) {
          return null;
        }
        return (
          <span
            key={node.id}
            {...attrs}
            className={cx("tpl-control", attrs.className)}
            style={sourceStyle}
          >
            <PreviewRadioControl
              group={props.radioGroup}
              value={props.radioValue}
              label={typeof props.ariaLabel === "string" ? props.ariaLabel : "Option"}
              required={props.required === true}
              disabled={props.disabled === true}
              interactive={context.mode === "preview"}
            />
          </span>
        );
      }
      if (props.type === "checkbox") {
        return (
          <span
            key={node.id}
            {...attrs}
            className={cx("tpl-control", attrs.className)}
            style={sourceStyle}
          >
            <PreviewCheckbox
              label={typeof props.ariaLabel === "string" ? props.ariaLabel : "Checkbox"}
              required={props.required === true}
              disabled={props.disabled === true}
              interactive={context.mode === "preview"}
            />
          </span>
        );
      }
      if (props.type === "select") {
        const options = parseSelectOptions(props.optionsJson);
        if (options.length === 0) return null;
        return (
          <span
            key={node.id}
            {...attrs}
            className={cx("tpl-control", attrs.className)}
            style={sourceStyle}
          >
            <PreviewSelect
              label={typeof props.ariaLabel === "string" ? props.ariaLabel : "Choose an option"}
              options={options}
              placeholder={typeof props.placeholder === "string" ? props.placeholder : undefined}
              required={props.required === true}
              disabled={props.disabled === true}
              interactive={context.mode === "preview"}
            />
          </span>
        );
      }
      if (props.type === "textarea") {
        return (
          <span
            key={node.id}
            {...attrs}
            className={cx("tpl-control", attrs.className)}
            style={sourceStyle}
          >
            <PreviewTextarea
              label={typeof props.ariaLabel === "string" ? props.ariaLabel : "Text area"}
              placeholder={typeof props.placeholder === "string" ? props.placeholder : undefined}
              rows={typeof props.rows === "number" ? props.rows : undefined}
              required={props.required === true}
              disabled={props.disabled === true}
              interactive={context.mode === "preview"}
            />
          </span>
        );
      }
      const type =
        typeof props.type === "string" &&
        ["email", "number", "search", "tel", "text", "url"].includes(props.type)
          ? props.type
          : "text";
      return (
        <span
          key={node.id}
          {...attrs}
          className={cx("tpl-control", attrs.className)}
          style={sourceStyle}
        >
          <Input
            aria-label={typeof props.ariaLabel === "string" ? props.ariaLabel : "Field"}
            type={type}
            placeholder={typeof props.placeholder === "string" ? props.placeholder : undefined}
            required={props.required === true}
            disabled={props.disabled === true}
            readOnly={context.mode !== "preview"}
            autoComplete="off"
            data-node-id={node.id}
            style={importedControlStyle(sourceStyle)}
          />
        </span>
      );
    }
    case "card":
      return (
        <Card
          key={node.id}
          {...attrs}
          className={cx("tpl-card", attrs.className)}
          style={{
            padding: typeof props.pad === "number" ? props.pad : typeof props.pad === "string" ? props.pad : undefined,
            borderRadius: typeof props.radius === "number" ? props.radius : "var(--t-radius)",
            background: props.bg === "surfaceAlt" ? "var(--t-surface-alt)" : "var(--t-surface)",
            boxShadow: props.elevated === true ? `0 18px 50px ${workbenchColor("rgba_0_0_0_14")}` : undefined,
            ...sourceStyle,
          }}
        >
          {children}
        </Card>
      );
    case "stat":
      return (
        <span key={node.id} {...attrs} className={cx("tpl-stat", attrs.className)}>
          <Stat
            label={typeof props.label === "string" ? props.label : undefined}
            value={typeof props.value === "string" ? props.value : undefined}
            trend={typeof props.detail === "string" ? props.detail : undefined}
            trendTone={
              props.tone === "red"
                ? "negative"
                : props.tone === "amber"
                  ? "neutral"
                  : props.tone === "green"
                    ? "positive"
                    : "neutral"
            }
            scale="card"
            provenance="sample"
          />
        </span>
      );
    case "metric": {
      const size = typeof props.size === "string" ? props.size : "md";
      return (
        <div
          key={node.id}
          {...attrs}
          className={cx("tpl-metric", `is-${size}`, toneClass(props.tone), attrs.className)}
          style={sourceStyle}
        >
          {typeof props.label === "string" ? (
            <span className="tpl-metric-label">{props.label}</span>
          ) : null}
          <span className="tpl-metric-value">
            {typeof props.prefix === "string" ? (
              <span className="tpl-metric-prefix">{props.prefix}</span>
            ) : null}
            <b>{typeof props.value === "string" ? props.value : ""}</b>
            {typeof props.frac === "string" ? (
              <span className="tpl-metric-frac">{props.frac}</span>
            ) : null}
            {typeof props.suffix === "string" ? (
              <span className="tpl-metric-suffix">{props.suffix}</span>
            ) : null}
          </span>
          {typeof props.detail === "string" ? (
            <span className="tpl-metric-detail">{props.detail}</span>
          ) : null}
        </div>
      );
    }
    case "icon": {
      const size = typeof props.size === "number" ? props.size : 16;
      return (
        <span
          key={node.id}
          {...attrs}
          className={cx(
            "tpl-icon",
            props.box === true && "is-boxed",
            toneClass(props.tone),
            attrs.className,
          )}
          style={{ width: size + 16, height: size + 16, ...sourceStyle }}
        >
          <TemplateIcon name={typeof props.name === "string" ? props.name : "spark"} size={size} />
        </span>
      );
    }
    case "avatar":
      return (
        <span
          key={node.id}
          {...attrs}
          className={cx("tpl-control", attrs.className)}
          style={sourceStyle}
        >
          <Avatar
            name={typeof props.name === "string" ? props.name : "Member"}
            size={props.size === "lg" ? "lg" : props.size === "xs" ? "xs" : "sm"}
            shape="circle"
          />
        </span>
      );
    case "chip":
      return (
        <span
          key={node.id}
          {...attrs}
          className={cx("tpl-control tpl-chip", attrs.className)}
          data-tone={typeof props.tone === "string" ? props.tone : undefined}
          style={sourceStyle}
        >
          <Chip>{typeof props.text === "string" ? props.text : null}</Chip>
        </span>
      );
    case "meter": {
      const value = typeof props.value === "number" ? props.value : 0;
      const clamped = Math.max(0, Math.min(100, value));
      if (props.compact === true) {
        // In a table row or a factor list the meter is a slim value, not a
        // labelled control. The native meter keeps the semantics without the
        // component's label/value chrome.
        return (
          <span
            key={node.id}
            {...attrs}
            className={cx("tpl-meter-inline", attrs.className)}
            role="meter"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(clamped)}
            aria-label={typeof props.label === "string" ? props.label : `${node.id} meter`}
            data-tone={typeof props.tone === "string" ? props.tone : undefined}
            style={sourceStyle}
          >
          <span className="tpl-meter-fill" style={{ width: `${clamped}%` }} />
          </span>
        );
      }
      return (
        <span
          key={node.id}
          {...attrs}
          className={cx("tpl-meter", attrs.className)}
          style={sourceStyle}
        >
          <BoundedMeter
            label={typeof props.label === "string" ? props.label : undefined}
            ariaLabel={`${typeof props.label === "string" ? props.label : "Composition"} meter · ${node.id}`}
            value={typeof props.value === "number" ? props.value : 0}
            max={100}
            tone={
              props.tone === "green"
                ? "success"
                : props.tone === "amber"
                  ? "warning"
                  : props.tone === "red"
                    ? "danger"
                    : "neutral"
            }
            valueText={`${typeof props.value === "number" ? props.value : 0}%`}
          />
        </span>
      );
    }
  }
  return null;
}

function parseSelectOptions(raw: unknown): SelectOption[] {
  if (typeof raw !== "string") return [];
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!isUnknownArray(parsed)) return [];
    return parsed.flatMap((candidate) => {
      if (!isRecord(candidate)) return [];
      const value = candidate.value;
      const label = candidate.label;
      const disabled = candidate.disabled;
      if (
        typeof value !== "string" ||
        !/^option-[0-9]+$/.test(value) ||
        typeof label !== "string" ||
        (disabled !== undefined && typeof disabled !== "boolean")
      ) {
        return [];
      }
      return [{ value, label, ...(disabled === true ? { disabled: true } : {}) }];
    });
  } catch {
    return [];
  }
}

function isUnknownArray(value: unknown): value is unknown[] {
  return Array.isArray(value);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
