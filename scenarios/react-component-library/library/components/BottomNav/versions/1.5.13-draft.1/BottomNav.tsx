/**
 * @libraryId react-component-library:BottomNav
 * @displayName BottomNavigation
 * @description The compact-viewport navigation surface with safe-area handling, animated active state, badges, route semantics, and an explicit overflow policy for more destinations than fit.
 * @version 1.5.13-draft.1
 * @tags []
 * @deps {"react":"^18"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import {
  NotificationBadge,
  type NotificationBadgeTone,
} from "@vrooli/react-component-library/NotificationBadge/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import type { ContractItems } from "../../../../usage-contracts/generated-contract-limits";
import {
  Fragment,
  useLayoutEffect,
  useRef,
  useState,
  type AnchorHTMLAttributes,
  type MouseEvent,
  type ReactNode,
  type RefAttributes,
} from "react";
import usageContract from "./usage-contract.json";

export const bottomNavStyles = `
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant] { position: fixed; overflow-x: clip; inset-inline: 0; inset-block-end: 0; z-index: var(--layer-sticky); box-sizing: border-box; border-block-start: var(--border-hairline) solid var(--color-border); background: var(--color-surface-raised); backdrop-filter: none; box-shadow: var(--elev-raised); padding-block-start: var(--space-3xs); padding-left: var(--rcl-safe-left, env(safe-area-inset-left, 0px)); padding-right: var(--rcl-safe-right, env(safe-area-inset-right, 0px)); }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant][data-rcl-bottom-nav-presentation="flow"] { position: relative; inset: auto; z-index: auto; flex: 0 0 auto; }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant][data-rcl-bottom-nav-safe-area="inset"] { padding-block-end: var(--rcl-safe-bottom, env(safe-area-inset-bottom, 0px)); }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant][data-rcl-bottom-nav-safe-area="floor"] { padding-block-end: max(var(--space-lg), var(--rcl-safe-bottom, env(safe-area-inset-bottom, 0px))); }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant][data-rcl-bottom-nav-safe-area="none"] { padding-block-end: 0; }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-track] { position: relative; display: grid; grid-template-columns: repeat(auto-fit, minmax(0, 1fr)); min-inline-size: 0; }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-item] { position: relative; display: flex; min-inline-size: 0; min-block-size: var(--tap-target-min); flex-direction: column; align-items: center; justify-content: center; gap: var(--space-3xs); border: 0; border-radius: var(--radius-control); background: transparent; color: var(--color-muted-foreground); padding: var(--space-3xs) var(--space-3xs) var(--space-2xs); font: var(--text-caption); text-decoration: none; cursor: pointer; user-select: none; -webkit-user-select: none; -webkit-touch-callout: none; transition: background-color var(--dur-quick) var(--ease-standard), color var(--dur-quick) var(--ease-standard), transform var(--dur-quick) var(--ease-standard); }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-item][data-active="true"] { color: var(--color-primary); font-weight: 700; }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-item]:hover:not([data-disabled="true"]):not([data-active="true"]) { background: var(--color-surface-muted); color: var(--color-foreground); }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-item]:focus-visible { outline: var(--border-strong) solid var(--color-focus); outline-offset: calc(-1 * var(--border-strong)); }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-item][data-disabled="true"], [data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-item]:disabled { cursor: not-allowed; opacity: .58; }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-active-indicator] { position: absolute; inset-block-end: 0; left: 0; z-index: 1; block-size: var(--border-strong); border-radius: var(--radius-pill); background: var(--color-primary); pointer-events: none; transition: transform var(--dur-moderate) var(--ease-standard), inline-size var(--dur-moderate) var(--ease-standard); }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant][data-rcl-bottom-nav-indicator="static"] [data-rcl-bottom-nav-active-indicator] { transition: none; }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-icon] { display: grid; inline-size: var(--icon-size-md); block-size: var(--icon-size-md); flex: 0 0 auto; place-items: center; }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-icon] svg { inline-size: 100%; block-size: 100%; }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-icon] [data-icon-tone="default"] { color: inherit; }
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-label] { max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant="floating"] { --bottom-nav-safe-gap: var(--rcl-safe-bottom, env(safe-area-inset-bottom, 0px)); --bottom-nav-left: max(var(--space-xs), var(--rcl-safe-left, env(safe-area-inset-left, 0px))); --bottom-nav-right: max(var(--space-xs), var(--rcl-safe-right, env(safe-area-inset-right, 0px))); left: var(--bottom-nav-left); right: var(--bottom-nav-right); inset-block-end: calc(var(--space-xs) + var(--bottom-nav-safe-gap)); inline-size: min(26rem, calc(100% - var(--bottom-nav-left) - var(--bottom-nav-right))); margin-inline: auto; border: var(--border-thin) solid var(--color-border); border-radius: var(--radius-pill); padding: var(--space-3xs) var(--space-2xs); box-shadow: var(--elev-floating); }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant="floating"][data-rcl-bottom-nav-safe-area="floor"] { --bottom-nav-safe-gap: max(var(--space-lg), var(--rcl-safe-bottom, env(safe-area-inset-bottom, 0px))); }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant="floating"][data-rcl-bottom-nav-safe-area="none"] { --bottom-nav-safe-gap: 0px; }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant="floating"][data-rcl-bottom-nav-safe-area] { padding-block-end: var(--space-3xs); }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant="floating"][data-rcl-bottom-nav-presentation="flow"] { inset: auto; margin-left: max(var(--bottom-nav-left), calc((100% - 26rem) / 2)); margin-right: max(var(--bottom-nav-right), calc((100% - 26rem) / 2)); margin-block-end: calc(var(--space-xs) + var(--bottom-nav-safe-gap)); align-self: center; }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant="floating"] [data-rcl-bottom-nav-item] { border-radius: var(--radius-pill); }
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant="floating"] [data-rcl-bottom-nav-badge] {
  inline-size: calc(var(--icon-size-md) + var(--space-sm));
  justify-content: center;
  border-radius: var(--radius-pill);
}
[data-rcl-bottom-nav][data-rcl-bottom-nav-variant="floating"] [data-rcl-bottom-nav-item][data-active="true"] [data-rcl-bottom-nav-badge] {
  background: var(--color-surface-muted);
}
[data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-badge] [data-rcl-notification-badge-indicator] {
  inset-block-start: calc(-1 * var(--space-3xs));
  inset-inline-start: calc(50% + var(--space-3xs));
  inset-inline-end: auto;
}
[data-rcl-bottom-nav][data-rcl-bottom-nav-label-visibility="hidden"][data-rcl-bottom-nav-variant="bar"] {
  padding-block-start: var(--space-2xs);
}
[data-rcl-bottom-nav-label-visibility="hidden"] [data-rcl-bottom-nav-item] {
  box-sizing: border-box;
  padding-block: var(--space-2xs);
}
[data-rcl-bottom-nav-label-visibility="hidden"] [data-rcl-bottom-nav-icon] {
  inline-size: var(--icon-size-lg);
  block-size: var(--icon-size-lg);
}
[data-rcl-bottom-nav][data-rcl-bottom-nav-label-visibility="hidden"][data-rcl-bottom-nav-variant="floating"] [data-rcl-bottom-nav-badge] {
  inline-size: var(--tap-target-min);
  block-size: calc(var(--icon-size-lg) + var(--space-2xs));
}
@media (prefers-reduced-motion: reduce) { [data-rcl-bottom-nav-variant] [data-rcl-bottom-nav-active-indicator] { transition: none; } }
`;
export interface BottomNavBadge {
  value?: number | string;
  max?: number;
  dot?: boolean;
  tone?: NotificationBadgeTone;
  label?: string;
}
export interface BottomNavItem {
  id: string;
  label: string;
  icon: ReactNode;
  href?: string;
  active?: boolean;
  disabled?: boolean;
  ariaLabel?: string;
  testId?: string;
  badge?: BottomNavBadge;
}
export interface BottomNavProps<
  Items extends readonly BottomNavItem[] = readonly BottomNavItem[],
> {
  items: Items &
    ContractItems<"react-component-library:BottomNav@1.5.7", Items>;
  label: string;
  testId?: string;
  /** Handles plain primary activation. Modified and non-primary anchor activations keep browser defaults. */
  onItemSelect?: (
    item: BottomNavItem,
    event: MouseEvent<HTMLAnchorElement | HTMLButtonElement>,
  ) => void;
  /** Renders destination anchors through a shared router or link adapter. */
  renderLink?: (item: BottomNavItem, props: BottomNavLinkProps) => ReactNode;
  className?: string;
  itemClassName?: string;
  activeItemClassName?: string;
  inactiveItemClassName?: string;
  presentation?: "fixed" | "flow";
  /** Full-width bar by default. Floating leaves a gap around the pill. */
  variant?: "bar" | "floating";
  /** Hide visual labels when the destinations have recognizable icons. */
  labelVisibility?: "always" | "hidden";
  safeArea?: "inset" | "floor" | "none";
  activeIndicator?: "slide" | "static" | "none";
}

export type BottomNavLinkProps = AnchorHTMLAttributes<HTMLAnchorElement> &
  RefAttributes<HTMLAnchorElement> & {
    "data-rcl-bottom-nav-item": boolean;
    "data-active": "true" | "false";
    "data-disabled": "true" | "false";
    "data-testid": string;
  };

const joinClasses = (...classes: Array<string | undefined | false>) =>
  classes.filter(Boolean).join(" ");

export const BottomNav = withClassName(function BottomNav<
  const Items extends readonly BottomNavItem[],
>({
  items,
  label,
  testId = "bottom-nav",
  onItemSelect,
  renderLink,
  className,
  itemClassName: itemClassNameOverride,
  activeItemClassName,
  inactiveItemClassName,
  presentation = "fixed",
  variant = "bar",
  labelVisibility = "always",
  safeArea = variant === "floating" ? "inset" : "floor",
  activeIndicator = variant === "floating" ? "none" : "slide",
}: BottomNavProps<Items>) {
  const trackRef = useRef<HTMLDivElement>(null);
  const itemRefs = useRef<Record<string, HTMLElement | null>>({});
  const [indicator, setIndicator] = useState<{
    left: number;
    width: number;
  } | null>(null);

  useLayoutEffect(() => {
    const sync = () => {
      const track = trackRef.current;
      const active = items.find((item) => item.active);
      const element = active ? itemRefs.current[active.id] : null;
      if (!track || !element || activeIndicator === "none") {
        setIndicator(null);
        return;
      }
      const trackRect = track.getBoundingClientRect();
      const itemRect = element.getBoundingClientRect();
      const width = Math.min(itemRect.width / 2, 36);
      setIndicator({
        left: itemRect.left - trackRect.left + (itemRect.width - width) / 2,
        width,
      });
    };
    sync();
    window.addEventListener("resize", sync);
    const observer =
      typeof ResizeObserver === "undefined" ? null : new ResizeObserver(sync);
    if (observer && trackRef.current) observer.observe(trackRef.current);
    return () => {
      window.removeEventListener("resize", sync);
      observer?.disconnect();
    };
  }, [activeIndicator, items]);

  const { minimumCount, maximumCount } = usageContract.items;
  const countStatus =
    items.length < minimumCount
      ? "too-few"
      : items.length > maximumCount
        ? "too-many"
        : "valid";

  return (
    <>
      <StyleSheet
        libraryId="react-component-library:BottomNav"
        version="1.5.13-draft.1"
        css={bottomNavStyles}
      />
      <nav
        data-testid={testId}
        data-rcl-bottom-nav
        data-rcl-bottom-nav-variant={variant}
        data-rcl-bottom-nav-label-visibility={labelVisibility}
        data-rcl-bottom-nav-count-status={countStatus}
        data-rcl-bottom-nav-presentation={presentation}
        data-rcl-bottom-nav-safe-area={safeArea}
        data-rcl-bottom-nav-indicator={activeIndicator}
        aria-label={label}
        className={className}
      >
        <div ref={trackRef} data-rcl-bottom-nav-track>
          {items.map((item) => {
            const itemClassName = joinClasses(
              itemClassNameOverride,
              item.active ? activeItemClassName : inactiveItemClassName,
            );
            const handleClick = (
              event: MouseEvent<HTMLAnchorElement | HTMLButtonElement>,
            ) => {
              if (item.disabled) {
                event.preventDefault();
                return;
              }
              if (event.defaultPrevented) return;
              const isAnchor = event.currentTarget.tagName === "A";
              const modifiedAnchorActivation =
                isAnchor &&
                (event.button !== 0 ||
                  event.metaKey ||
                  event.ctrlKey ||
                  event.shiftKey ||
                  event.altKey);
              if (modifiedAnchorActivation) return;
              if (onItemSelect) event.preventDefault();
              onItemSelect?.(item, event);
            };
            const announcement = item.badge?.label;
            const destinationName = item.ariaLabel ?? item.label;
            const accessibleName = announcement
              ? `${destinationName}, ${announcement}`
              : (item.ariaLabel ??
                (labelVisibility === "hidden" ? item.label : undefined));
            const commonProps = {
              "data-rcl-bottom-nav-item": true,
              "data-active": item.active ? "true" : "false",
              "data-disabled": item.disabled ? "true" : "false",
              "aria-label": accessibleName,
              "aria-current": item.active ? ("page" as const) : undefined,
              className: itemClassName,
              onClick: handleClick,
              ref: (element: HTMLElement | null) => {
                itemRefs.current[item.id] = element;
              },
            };
            const content = (
              <>
                <NotificationBadge
                  {...item.badge}
                  badgeLabel={item.badge?.label}
                  data-rcl-bottom-nav-badge
                >
                  <span data-rcl-bottom-nav-icon aria-hidden="true">
                    {item.icon}
                  </span>
                </NotificationBadge>
                {labelVisibility === "always" && (
                  <span data-rcl-bottom-nav-label>{item.label}</span>
                )}
              </>
            );
            if (item.href) {
              const linkProps: BottomNavLinkProps = {
                href: item.disabled ? undefined : item.href,
                "aria-disabled": item.disabled ? "true" : undefined,
                // An anchor without an href has no link role of its own; naming it keeps the disabled destination a link to assistive tech.
                role: item.disabled ? "link" : undefined,
                "data-testid": item.testId ?? "navigation.bottom-navigation",
                ...commonProps,
                children: content,
              };
              return (
                <Fragment key={item.id}>
                  {renderLink ? (
                    renderLink(item, linkProps)
                  ) : (
                    <a {...linkProps}>{content}</a>
                  )}
                </Fragment>
              );
            }
            return (
              <button
                key={item.id}
                type="button"
                disabled={item.disabled}
                data-testid={item.testId ?? "navigation.bottom-navigation"}
                {...commonProps}
              >
                {content}
              </button>
            );
          })}
          {activeIndicator !== "none" && indicator ? (
            <span
              aria-hidden="true"
              data-rcl-bottom-nav-active-indicator
              style={{
                inlineSize: `${indicator.width}px`,
                transform: `translateX(${indicator.left}px)`,
              }}
            />
          ) : null}
        </div>
      </nav>
    </>
  );
});
