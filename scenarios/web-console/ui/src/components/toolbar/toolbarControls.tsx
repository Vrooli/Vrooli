// DOC: docs/reference/configuration.md#mobile-toolbar-layout
/**
 * The one place a toolbar control is turned into pixels.
 *
 * Three surfaces render controls: the live toolbar, the settings preview, and
 * the More sheet. They all call `renderToolbarControl`, which is what keeps the
 * preview honest — there is no second implementation for it to drift from.
 * Size comes from the layout engine, never from a class name, so the same node
 * renders at 32px in a dense toolbar and at 44px inside the sheet.
 *
 * [REQ:P0-007b] Terminal Key/Chord Mapping
 */
import type { CSSProperties, ReactNode } from "react";
import {
  ArrowDown as ArrowDownIcon,
  ArrowLeft as ArrowLeftIcon,
  ArrowRight as ArrowRightIcon,
  ArrowUp as ArrowUpIcon,
  History,
  Library,
  MoreHorizontal,
  Paperclip,
  Sparkles,
  type LucideIcon,
} from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  ARROW_DOWN,
  ARROW_LEFT,
  ARROW_RIGHT,
  ARROW_UP,
  ENTER_KEY,
  ESC_KEY,
  TAB_KEY,
  type ToolbarKey,
} from "../../consts/toolbar-keys";
import type { ModifierState } from "../../consts/toolbar-keys";
import { capWidth, type ToolbarMetrics, type ToolbarSlot } from "../../lib/toolbarLayout";
import { cn } from "../../lib/classnames";
import { slugify } from "../../lib/slugify";
import VoiceMicButton, { type VoiceMicButtonProps } from "../VoiceMicButton";
import { ToolbarKeyCap, activeToolbarControlStyle } from "./ToolbarKeyCap";

/** Modifier ids, in the order they appear on the toolbar. */
export const MODIFIER_KEYS = ["ctrl", "alt", "shift"] as const;

/**
 * Key caps carry the key's own name and are not translated — "Ctrl" is what is
 * printed on the keyboard in every locale this console ships in.
 */
export function modifierLabel(modifier: (typeof MODIFIER_KEYS)[number]): string {
  return modifier.charAt(0).toUpperCase() + modifier.slice(1);
}
/** Named keys of the `special` control, in order. */
export const SPECIAL_KEYS: readonly ToolbarKey[] = [ESC_KEY, TAB_KEY, ENTER_KEY];

/** Everything a control needs to become an interactive button. */
export interface ToolbarControlContext {
  /** Send a toolbar key through the input gate, applying live modifiers. */
  onKey: (key: ToolbarKey, repeating?: boolean) => void;
  modifiers: ModifierState;
  toggleModifier: (modifier: (typeof MODIFIER_KEYS)[number]) => void;
  metaModifier?: { active: boolean; toggle: () => void };
  navigationKeys?: readonly ToolbarKey[];
  actions?: Record<string, ToolbarAction>;
  /** Desktop controls participate in the browser's keyboard focus order. */
  focusable?: boolean;
  onOpenAi?: () => void;
  aiSuggestActive?: boolean;
  onUploadImage?: (position: { x: number; y: number }) => void;
  /** Open the sender-owned snippet picker. */
  onOpenSnippets?: () => void;
  /** Open this device's sent-message history. */
  onOpenHistory?: () => void;
  /** Rendered in the `more` slot. Owns its own sheet. */
  moreTrigger?: (props: { className: string; style: CSSProperties; label: string }) => ReactNode;
  voice?: Omit<VoiceMicButtonProps, "size" | "className" | "buttonClassName">;
  /** Localised control names, keyed by control id. */
  labels: Record<string, string>;
  /**
   * Prefix for every control's test id. A control can legitimately appear on
   * two surfaces at once — in the overflow strip and inside the More sheet —
   * and identical test ids across both make `getByTestId` ambiguous.
   */
  testIdPrefix?: string;
  /**
   * Render inert copies for the settings preview: no handlers, no focus, no
   * assistive-tech presence. The visual is identical by construction.
   */
  inert?: boolean;
}

interface ToolbarAction {
  icon: LucideIcon;
  onClick: () => void;
  active?: boolean;
  expanded?: boolean;
  controls?: string;
  disabled?: boolean;
}

const CONTROL_BASE = "flex items-center justify-center p-0 touch-manipulation shrink-0";

function boxStyle(width: number, m: ToolbarMetrics): CSSProperties {
  return { width, height: m.unit, minWidth: width, minHeight: m.unit };
}

function voiceControlSize(m: ToolbarMetrics): VoiceMicButtonProps["size"] {
  if (m.unit <= 32) return "xs";
  if (m.unit <= 40) return "md";
  return "lg";
}

export function arrowLabel(key: ToolbarKey): string {
  switch (key.input) {
    case ARROW_UP.input:
      return "Arrow up";
    case ARROW_DOWN.input:
      return "Arrow down";
    case ARROW_LEFT.input:
      return "Arrow left";
    case ARROW_RIGHT.input:
      return "Arrow right";
    default:
      return key.label;
  }
}

export function arrowIcon(key: ToolbarKey): LucideIcon {
  switch (key.input) {
    case ARROW_DOWN.input:
      return ArrowDownIcon;
    case ARROW_LEFT.input:
      return ArrowLeftIcon;
    case ARROW_RIGHT.input:
      return ArrowRightIcon;
    case ARROW_UP.input:
    default:
      return ArrowUpIcon;
  }
}

/**
 * Arrow keys support hold-to-repeat because users
 * routinely need to scan through shell history, long command lines, and TUI
 * views. Browser editing keys opt in separately.
 *
 */
function ArrowButton({
  keyDef,
  onFire,
  m,
  inert,
  focusable,
  swipeable,
  testIdPrefix = "",
}: {
  keyDef: ToolbarKey;
  onFire: (key: ToolbarKey, repeating?: boolean) => void;
  m: ToolbarMetrics;
  inert?: boolean;
  focusable?: boolean;
  swipeable?: boolean;
  testIdPrefix?: string;
}) {
  const Icon = arrowIcon(keyDef);
  const label = arrowLabel(keyDef);
  return (
    <ToolbarKeyCap
      testId={`${testIdPrefix}toolbar-key-${slugify(label)}`}
      tabIndex={focusable ? undefined : -1}
      label={label}
      repeat
      swipeable={swipeable}
      inert={inert}
      onPress={(repeating) => repeating ? onFire(keyDef, true) : onFire(keyDef)}
      className={cn(CONTROL_BASE, "border font-medium transition")}
      style={{ ...boxStyle(m.unit, m), paddingInline: 0 }}
    >
      <Icon aria-hidden className="h-4 w-4" />
    </ToolbarKeyCap>
  );
}

function IconControl({
  testId,
  label,
  icon: Icon,
  onClick,
  active,
  width,
  m,
  inert,
  focusable,
  expanded,
  controls,
  disabled,
}: {
  testId: string;
  label: string;
  icon: LucideIcon;
  onClick?: (event: React.MouseEvent<HTMLButtonElement>) => void;
  active?: boolean;
  width: number;
  m: ToolbarMetrics;
  inert?: boolean;
  focusable?: boolean;
  expanded?: boolean;
  controls?: string;
  disabled?: boolean;
}) {
  return (
    <Button
      data-testid={testId}
      data-active={active ? "true" : undefined}
      aria-pressed={active}
      aria-expanded={expanded}
      aria-controls={controls}
      tabIndex={focusable ? undefined : -1}
      type="button"
      disabled={disabled}
      aria-label={label}
      title={label}
      variant="secondary"
      size="sm"
      density="compact"
      onPointerDown={inert ? undefined : (e) => { e.preventDefault(); }}
      onClick={inert ? undefined : onClick}
      shape="square"
      className={cn(CONTROL_BASE, "border font-medium transition")}
      style={{ ...boxStyle(width, m), paddingInline: 0, ...(active ? activeToolbarControlStyle : undefined) }}
    >
      <Icon aria-hidden className="h-4 w-4" />
    </Button>
  );
}

function KeyCap({
  testId,
  label,
  onClick,
  repeat,
  swipeable,
  active,
  width,
  m,
  inert,
  focusable,
}: {
  testId: string;
  label: string;
  onClick?: (repeating?: boolean) => void;
  repeat?: boolean;
  swipeable?: boolean;
  active?: boolean;
  width: number;
  m: ToolbarMetrics;
  inert?: boolean;
  focusable?: boolean;
}) {
  return (
    <ToolbarKeyCap
      testId={testId}
      tabIndex={focusable ? undefined : -1}
      active={active}
      inert={inert}
      label={label}
      repeat={repeat}
      swipeable={swipeable}
      onPress={onClick}
      className={cn(CONTROL_BASE, "border font-medium transition")}
      style={{
        ...boxStyle(width, m),
        fontSize: `${String(m.fontPx)}px`,
        paddingInline: m.capPaddingX - 1,
      }}
    />
  );
}

/** Lay a control's parts out on one line at the engine's gap. */
function Group({ gap, children }: { gap: number; children: ReactNode }) {
  return (
    <div className="flex items-stretch" style={{ gap }}>
      {children}
    </div>
  );
}

/**
 * Turn one laid-out slot into its button(s). Every surface calls this; none of
 * them may special-case a control id of their own.
 */
export function renderToolbarControl(
  slot: ToolbarSlot,
  ctx: ToolbarControlContext,
  m: ToolbarMetrics,
  swipeable = false,
): ReactNode {
  const { inert, focusable } = ctx;
  const label = ctx.labels[slot.id] ?? slot.id;
  const tid = (name: string) => `${ctx.testIdPrefix ?? ""}${name}`;
  const action = ctx.actions?.[slot.id];
  if (action) {
    return <IconControl {...action} label={label} testId={tid(`toolbar-${slot.id}`)} width={slot.width} m={m} inert={inert} focusable={focusable} />;
  }

  switch (slot.id) {
    case "more":
      return ctx.moreTrigger?.({
        className: cn(CONTROL_BASE, "rounded-md border border-wc-default bg-wc-surface-input text-wc-text-secondary transition active:bg-wc-accent-active"),
        style: boxStyle(slot.width, m),
        label,
      }) ?? (
        <IconControl
          testId={tid("toolbar-more")}
          label={label}
          icon={MoreHorizontal}
          width={slot.width}
          m={m}
          inert
        />
      );

    case "modifiers":
      return (
        <Group gap={m.gap}>
          {MODIFIER_KEYS.map((mod) => (
            <KeyCap
              key={mod}
              testId={tid(`toolbar-mod-${mod}`)}
              label={modifierLabel(mod)}
              onClick={() => { ctx.toggleModifier(mod); }}
              active={ctx.modifiers[mod]}
              width={capWidth(modifierLabel(mod), m)}
              m={m}
              inert={inert}
              focusable={focusable}
            />
          ))}
          {ctx.metaModifier && <KeyCap testId={tid("toolbar-mod-meta")} label="Win" active={ctx.metaModifier.active}
            onClick={ctx.metaModifier.toggle} width={capWidth("Win", m)} m={m} inert={inert} focusable={focusable} />}
        </Group>
      );

    case "special":
    case "navigation":
      return (
        <Group gap={m.gap}>
          {(slot.id === "special" ? SPECIAL_KEYS : ctx.navigationKeys ?? []).map((key) => (
            <KeyCap
              key={key.label}
              testId={tid(`toolbar-key-${slugify(key.label)}`)}
              label={key.label}
              repeat={key.input === "Backspace" || key.input === "Delete"}
              swipeable={swipeable}
              onClick={(repeating) => repeating ? ctx.onKey(key, true) : ctx.onKey(key)}
              width={capWidth(key.label, m)}
              m={m}
              inert={inert}
              focusable={focusable}
            />
          ))}
        </Group>
      );

    case "arrows":
      return (
        <Group gap={m.gap}>
          {[ARROW_LEFT, ARROW_DOWN, ARROW_UP, ARROW_RIGHT].map((key) => (
            <ArrowButton key={key.label} keyDef={key} onFire={ctx.onKey} m={m} inert={inert} focusable={focusable} swipeable={swipeable} testIdPrefix={ctx.testIdPrefix} />
          ))}
        </Group>
      );

    case "ai":
      return (
        <IconControl
          testId={tid("toolbar-ai")}
          label={label}
          icon={Sparkles}
          onClick={ctx.onOpenAi}
          active={ctx.aiSuggestActive}
          width={slot.width}
          m={m}
          inert={inert}
        />
      );

    case "image":
      return (
        <IconControl
          testId={tid("toolbar-upload-image")}
          label={label}
          icon={Paperclip}
          onClick={(e) => ctx.onUploadImage?.({ x: e.clientX, y: e.clientY })}
          width={slot.width}
          m={m}
          inert={inert}
        />
      );

    case "snippets":
      return (
        <IconControl
          testId={tid("toolbar-snippets")}
          label={label}
          icon={Library}
          onClick={ctx.onOpenSnippets}
          width={slot.width}
          m={m}
          inert={inert}
        />
      );

    case "history":
      return (
        <IconControl
          testId={tid("toolbar-history")}
          label={label}
          icon={History}
          onClick={ctx.onOpenHistory}
          width={slot.width}
          m={m}
          inert={inert}
        />
      );

    case "mic":
      if (!ctx.voice) return null;
      return (
        <div
          data-testid={tid("toolbar-mic-slot")}
          className={cn("flex min-w-0 items-stretch", slot.fill && "flex-1")}
          style={{ width: slot.width, height: m.unit }}
        >
          <VoiceMicButton
            {...ctx.voice}
            testId={tid("voice-mic-btn")}
            size={voiceControlSize(m)}
            className="h-full w-full"
            buttonClassName="flex h-full w-full items-center justify-center"
            style={{ inlineSize: "100%", blockSize: "100%" }}
          />
        </div>
      );

    default:
      return null;
  }
}

/** The two-row D-pad cluster. Rendered beside the row stack, not inside it. */
export function ToolbarDpad({
  ctx,
  m,
  width,
}: {
  ctx: ToolbarControlContext;
  m: ToolbarMetrics;
  width: number;
}) {
  return (
    <div
      data-testid={`${ctx.testIdPrefix ?? ""}toolbar-dpad`}
      className="flex flex-col items-center"
      style={{ gap: m.gap, width }}
    >
      <div className="flex justify-center">
        <ArrowButton keyDef={ARROW_UP} onFire={ctx.onKey} m={m} inert={ctx.inert} testIdPrefix={ctx.testIdPrefix} />
      </div>
      <div className="flex items-center" style={{ gap: m.gap }}>
        {[ARROW_LEFT, ARROW_DOWN, ARROW_RIGHT].map((key) => (
          <ArrowButton key={key.label} keyDef={key} onFire={ctx.onKey} m={m} inert={ctx.inert} testIdPrefix={ctx.testIdPrefix} />
        ))}
      </div>
    </div>
  );
}
