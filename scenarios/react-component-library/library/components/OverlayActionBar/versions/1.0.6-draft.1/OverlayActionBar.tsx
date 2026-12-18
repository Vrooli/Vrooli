/**
 * @libraryId react-component-library:OverlayActionBar
 * @displayName OverlayActionBar
 * @description A one-row overlay action bar with one primary action, short labels, and overflow for additional actions.
 * @version 1.0.6-draft.1
 * @tags ["overlay","actions","responsive","accessibility"]
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { Button } from "@vrooli/react-component-library/Button/2";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import {
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { activeUsageContractLimits } from "../../../../usage-contracts/generated-contract-limits";
import overlayActionBarContract from "./usage-contract.json" with { type: "json" };

type ActiveActionContract =
  (typeof activeUsageContractLimits)["react-component-library:OverlayActionBar"];
type OverlayActionTone =
  ActiveActionContract["optionalFieldEnums"]["tone"][number];

// `import.meta.env` exists only under Vite, so reading it is a render-time TypeError in the
// browsers this ships to; the advisory keys off Node's NODE_ENV when a bundler provides it.
const runtimeGlobal: typeof globalThis & {
  process?: { env?: { NODE_ENV?: string } };
} = globalThis;
// Browser globals can omit Node's process/env despite Node typings.
// eslint-disable-next-line @typescript-eslint/no-unnecessary-condition
const isDevelopment = runtimeGlobal.process?.env?.NODE_ENV !== "production";

export interface OverlayAction {
  id: string;
  label: string;
  onSelect: () => void;
  disabled?: boolean;
  pending?: boolean;
  pendingLabel?: string;
  primary?: boolean;
  testId?: string;
  tone?: OverlayActionTone;
  icon?: ReactNode;
}

export type OverlayPrimaryAction = OverlayAction & { primary: true };
export type OverlaySecondaryAction = OverlayAction & { primary?: false };

type ActionLimit = ActiveActionContract["maximumItems"];
type TupleOf<
  N extends number,
  Acc extends readonly unknown[] = [],
> = Acc["length"] extends N ? Acc : TupleOf<N, readonly [...Acc, unknown]>;
type Previous<N extends number> =
  TupleOf<N> extends readonly [...infer Rest, unknown] ? Rest["length"] : never;
type AtMost<
  T,
  N extends number,
  Acc extends readonly T[] = [],
> = Acc["length"] extends N ? Acc : Acc | AtMost<T, N, readonly [...Acc, T]>;

/**
 * The maximum length comes from the generated type view of this asset's
 * versioned usage-contract.json declaration.
 * Deliberate runtime misuse stories must cast through unknown so they exercise
 * the development warning instead of making the normal typed path unsafe.
 */
export type OverlayActionList = readonly [
  OverlayPrimaryAction,
  ...AtMost<OverlaySecondaryAction, Previous<ActionLimit>>,
];

/** Single source of truth used by the runtime check and static contract rule. */
export const OVERLAY_ACTION_BAR_CONTRACT = overlayActionBarContract;

export interface OverlayActionBarProps {
  actions: OverlayActionList;
  label?: string;
  maxVisible?: number;
  maxLabelLength?: number;
  className?: string;
  style?: CSSProperties;
}

const styles = `
[data-rcl-overlay-action-bar] { position:relative; display:flex; align-items:center; justify-content:flex-end; gap:var(--space-xs); flex-wrap:nowrap; min-inline-size:0; inline-size:100%; }
[data-rcl-overlay-action-bar] > [data-action-id] { min-inline-size:0; }
[data-rcl-overlay-action-bar] [data-action-content] { display:inline-flex; align-items:center; justify-content:center; gap:var(--space-2xs); min-inline-size:0; }
[data-rcl-overlay-action-bar] [data-action-icon] { display:inline-flex; flex:0 0 auto; }
[data-rcl-overlay-action-bar] > [data-primary="false"][data-tone="destructive"] { color:var(--color-danger); }
[data-rcl-overlay-action-bar] [data-overflow] { flex:0 0 auto; }
[data-rcl-overlay-action-bar] [data-overflow-menu] { position:absolute; inset-block-end:calc(100% + var(--space-2xs)); inset-inline-end:0; z-index:var(--layer-popover); display:grid; inline-size:min(100%, 16rem); box-sizing:border-box; gap:var(--space-3xs); padding:var(--space-2xs); border:1px solid var(--color-border); border-radius:var(--radius-control); background:var(--color-surface-raised); box-shadow:var(--elev-floating); }
[data-rcl-overlay-action-bar] [data-overflow-menu] button { min-block-size:var(--tap-target-min); max-inline-size:100%; padding:var(--space-xs); border:0; border-radius:var(--radius-control); background:transparent; color:var(--color-foreground); text-align:start; min-inline-size:0; overflow-wrap:anywhere; white-space:normal; font:var(--text-label); }
[data-rcl-overlay-action-bar] [data-overflow-menu] button:hover { background:var(--color-surface-muted); }
[data-rcl-overlay-action-bar] [data-overflow-count] { position:absolute; inline-size:1px; block-size:1px; padding:0; margin:-1px; overflow:hidden; clip:rect(0,0,0,0); clip-path:inset(50%); white-space:nowrap; border:0; }
[data-rcl-overlay-action-bar] [data-overflow-menu] button[data-tone="destructive"] { color:var(--color-danger); }
[data-rcl-overlay-action-bar] [role="menuitem"]:focus-visible { outline:var(--border-strong) solid var(--color-focus); outline-offset:calc(-1 * var(--border-strong)); }
@media (max-width:34rem) { [data-rcl-overlay-action-bar] { gap:var(--space-2xs); } }
`;

function shortened(label: string, max: number) {
  const chars = Array.from(label.trim());
  return chars.length > max
    ? `${chars.slice(0, Math.max(1, max - 1)).join("")}…`
    : label;
}

function warnContract(
  actions: readonly OverlayAction[],
  maxVisible: number,
  maxLabelLength: number,
) {
  if (!isDevelopment) return;
  const violations: string[] = [];
  const allowedTones =
    OVERLAY_ACTION_BAR_CONTRACT.items.optionalFieldEnums.tone;
  if (actions.length > OVERLAY_ACTION_BAR_CONTRACT.items.maximumCount)
    violations.push(
      `received ${actions.length} actions; maximum is ${OVERLAY_ACTION_BAR_CONTRACT.items.maximumCount} (typical ${OVERLAY_ACTION_BAR_CONTRACT.items.typicalCount})`,
    );
  if (maxVisible > OVERLAY_ACTION_BAR_CONTRACT.layout.overflowAfterVisibleCount)
    violations.push(
      `maxVisible ${maxVisible} exceeds overflow limit ${OVERLAY_ACTION_BAR_CONTRACT.layout.overflowAfterVisibleCount}`,
    );
  if (maxLabelLength > OVERLAY_ACTION_BAR_CONTRACT.items.maximumLabelCharacters)
    violations.push(
      `maxLabelLength ${maxLabelLength} exceeds ${OVERLAY_ACTION_BAR_CONTRACT.items.maximumLabelCharacters}`,
    );
  const ids = new Set<string>();
  for (const [index, action] of actions.entries()) {
    const fields = action as unknown as Record<string, unknown>;
    if (
      fields.tone !== undefined &&
      !allowedTones.includes(fields.tone as OverlayActionTone)
    ) {
      violations.push(
        `action ${index + 1} has unsupported tone ${typeof fields.tone === "string" ? fields.tone : "non-string value"}`,
      );
    }
    for (const field of OVERLAY_ACTION_BAR_CONTRACT.items.requiredFields) {
      const value = fields[field];
      const expectedType =
        OVERLAY_ACTION_BAR_CONTRACT.items.requiredFieldTypes[
          field as "id" | "label" | "onSelect"
        ];
      const valid =
        expectedType === "function"
          ? typeof value === "function"
          : expectedType === "string" &&
            typeof value === "string" &&
            value.trim().length > 0;
      if (!valid) {
        violations.push(`action ${index + 1} has no ${field}`);
      }
    }
    if (typeof action.id === "string" && action.id.trim()) {
      if (ids.has(action.id))
        violations.push(`duplicate action id ${action.id}`);
      ids.add(action.id);
    }
    const label = fields.label;
    if (
      typeof label === "string" &&
      Array.from(label).length >
        OVERLAY_ACTION_BAR_CONTRACT.items.maximumLabelCharacters
    )
      violations.push(
        `action ${action.id || index + 1} label exceeds ${OVERLAY_ACTION_BAR_CONTRACT.items.maximumLabelCharacters} characters`,
      );
  }
  if (
    actions.filter(
      (action) =>
        action[OVERLAY_ACTION_BAR_CONTRACT.items.primaryField as "primary"],
    ).length !== OVERLAY_ACTION_BAR_CONTRACT.items.primaryCount
  )
    violations.push(
      `exactly ${OVERLAY_ACTION_BAR_CONTRACT.items.primaryCount} action must be primary`,
    );
  if (violations.length) {
    const renderFrame = new Error().stack
      ?.split("\n")
      .slice(1)
      .find((frame) => !frame.includes("OverlayActionBar"))
      ?.trim();
    console.warn(
      `[RCL usage contract] react-component-library:OverlayActionBar@${OVERLAY_ACTION_BAR_CONTRACT.version}: ${violations.join("; ")}; call site: ${renderFrame ?? "unavailable (see page location)"}`,
      {
        component: "OverlayActionBar",
        version: OVERLAY_ACTION_BAR_CONTRACT.version,
        count: actions.length,
        maxVisible,
      },
    );
  }
}

export function OverlayActionBar({
  actions,
  label,
  maxVisible = OVERLAY_ACTION_BAR_CONTRACT.layout.overflowAfterVisibleCount,
  maxLabelLength = OVERLAY_ACTION_BAR_CONTRACT.items.typicalLabelCharacters,
  className,
  style,
}: OverlayActionBarProps) {
  // Public tuning props may make the component more conservative, but may not
  // weaken the contract and let extra buttons or overlong labels escape.
  const visibleLimit = Math.max(
    1,
    Math.min(
      maxVisible,
      OVERLAY_ACTION_BAR_CONTRACT.layout.overflowAfterVisibleCount,
    ),
  );
  const labelLimit = Math.max(
    1,
    Math.min(
      maxLabelLength,
      OVERLAY_ACTION_BAR_CONTRACT.items.maximumLabelCharacters,
    ),
  );
  warnContract(actions, maxVisible, maxLabelLength);
  const strings = useStrings();
  const [open, setOpen] = useState(false);
  const primary = (actions.find((action) => action.primary) ?? actions[0]) as
    | OverlayAction
    | undefined;
  const visible = primary
    ? [primary, ...actions.filter((action) => action.id !== primary.id)].slice(
        0,
        visibleLimit,
      )
    : [];
  const overflow = actions.filter(
    (action) => !visible.some((item) => item.id === action.id),
  );
  const overflowRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  const menuItems = () =>
    Array.from(
      menuRef.current?.querySelectorAll<HTMLButtonElement>(
        "button:not(:disabled)",
      ) ?? [],
    );

  useEffect(() => {
    if (open) {
      (menuItems()[0] ?? menuRef.current)?.focus();
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const closeWhenFocusLeavesOverflow = (event: FocusEvent) => {
      const boundary = overflowRef.current;
      if (
        boundary &&
        event.target instanceof Node &&
        !boundary.contains(event.target)
      ) {
        setOpen(false);
      }
    };
    document.addEventListener("focusin", closeWhenFocusLeavesOverflow);
    return () =>
      document.removeEventListener("focusin", closeWhenFocusLeavesOverflow);
  }, [open]);

  function closeMenu() {
    setOpen(false);
    triggerRef.current?.focus();
  }

  function handleMenuKey(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      closeMenu();
      return;
    }
    if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    const items = menuItems();
    if (!items.length) return;
    const current = items.findIndex((item) => item === event.target);
    const next =
      event.key === "Home"
        ? 0
        : event.key === "End"
          ? items.length - 1
          : event.key === "ArrowDown"
            ? (current + 1) % items.length
            : current > 0
              ? current - 1
              : items.length - 1;
    items[next]?.focus();
  }

  return (
    <>
      <StyleSheet
        libraryId="react-component-library:OverlayActionBar"
        version="1.0.6-draft.1"
        css={styles}
      />
      <div
        className={className}
        style={style}
        data-rcl-overlay-action-bar
        role="group"
        aria-label={label ?? strings("overlay-action-bar.label", "Actions")}
      >
        {overflow.length > 0 && (
          <div ref={overflowRef} data-overflow>
            <Button
              ref={triggerRef}
              size="lg"
              variant="secondary"
              type="button"
              data-overflow-trigger
              aria-expanded={open}
              aria-haspopup="menu"
              onClick={() => setOpen((value) => !value)}
            >
              {strings("overlay-action-bar.more", "More")}{" "}
              <span data-overflow-count>
                {overflow.length}{" "}
                {strings("overlay-action-bar.actions", "actions")}
              </span>
            </Button>
            {open && (
              <div
                ref={menuRef}
                data-overflow-menu
                role="menu"
                tabIndex={-1}
                onKeyDown={handleMenuKey}
              >
                {overflow.map((action, index) => (
                  <button
                    key={action.id || `overflow-action-${index}`}
                    type="button"
                    role="menuitem"
                    data-action-id={action.id}
                    data-tone={action.tone ?? "default"}
                    disabled={action.disabled || action.pending}
                    tabIndex={-1}
                    onClick={() => {
                      closeMenu();
                      action.onSelect();
                    }}
                  >
                    {action.label}
                  </button>
                ))}
              </div>
            )}
          </div>
        )}
        {visible
          .slice()
          .reverse()
          .map((action, index) => {
            const fields = action as unknown as Record<string, unknown>;
            const actionLabel =
              typeof fields.label === "string" ? fields.label : "";
            const isPrimary = action === primary;
            const variant = isPrimary
              ? action.tone === "destructive"
                ? "danger"
                : "primary"
              : "secondary";
            return (
              <Button
                key={action.id || `action-${index}`}
                type="button"
                size="lg"
                variant={variant}
                data-testid={action.testId}
                data-action-id={action.id}
                data-tone={action.tone ?? "default"}
                data-primary={isPrimary}
                aria-label={
                  action.pending
                    ? action.pendingLabel || undefined
                    : actionLabel
                }
                title={actionLabel}
                disabled={action.disabled}
                pending={action.pending}
                pendingLabel={action.pendingLabel}
                onClick={action.onSelect}
              >
                <span data-action-content>
                  {action.icon != null && (
                    <span data-action-icon aria-hidden="true">
                      {action.icon}
                    </span>
                  )}
                  <span>{shortened(actionLabel, labelLimit)}</span>
                </span>
              </Button>
            );
          })}
      </div>
    </>
  );
}
