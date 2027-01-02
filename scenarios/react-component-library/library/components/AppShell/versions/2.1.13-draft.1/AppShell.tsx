/**
 * @libraryId react-component-library:AppShell
 * @displayName AppShell
 * @description The shared application frame for scenario navigation and content. Same-origin app routes use onNavigate; external destinations and document fragments keep native link behavior.
 * @version 2.1.13-draft.1
 * @tags []
 * @deps {"react":"^18","lucide-react":"^0.424.0","react-router-dom":"^6 || ^7"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:AppShell */
import { Menu } from "lucide-react";
import { Link } from "react-router-dom";
import {
  useEffect,
  useRef,
  useState,
  type MouseEvent,
  type ReactElement,
  type ReactNode,
  type Ref,
} from "react";

import {
  BottomNav,
  type BottomNavItem,
  type BottomNavLinkProps,
} from "@vrooli/react-component-library/BottomNav/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { type NotificationBadgeTone } from "@vrooli/react-component-library/NotificationBadge/1";
import {
  SidebarShell,
  type SidebarShellResizeConfig,
} from "@vrooli/react-component-library/SidebarShell/2";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import type { ContractItems } from "../../../../usage-contracts/generated-contract-limits";
import { useBreakpoint } from "@vrooli/react-component-library/useMediaQuery/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";

/**
 * 2.0.0 — the shell every generated scenario mounts, and does not own.
 *
 * 1.x drew its own navigation column with a hard-coded width, collapsed to a
 * wrapped row of links on a phone, and shipped a default navigation with fake
 * destinations. 2.0.0 composes the two navigation assets the library already
 * had right: `SidebarShell` owns the desktop column (persistent, resizable, or
 * a drawer), while `BottomNav` owns the persistent phone tabs. Mobile products
 * may add a compact menu disclosure from the same item list. Navigation is data,
 * and a router is adapted through `onNavigate` rather than assumed. Every geometry decision below is a
 * stylesheet rule on a token, and the breakpoint is the library's `md`.
 */

export interface AppShellNavBadge {
  value: number | string;
  tone?: NotificationBadgeTone;
  /** Accessible description of the badge, e.g. "3 waiting". */
  label?: string;
}

export interface AppShellNavItem {
  /** Stable identity; also seeds the derived test ids. */
  id: string;
  label: string;
  /** Used under the icon in the rail and on the phone tab bar; falls back to `label`. */
  shortLabel?: string;
  href: string;
  icon: ReactNode;
  /** Whether this destination matches the router's current route; computed by the consumer. At most one item should be current. */
  current?: boolean;
  disabled?: boolean;
  /** Exclude a destination from phone tabs when it remains reachable via utility. Defaults to true. */
  mobile?: boolean;
  badge?: AppShellNavBadge;
  /** Test id for the desktop link; the phone tab derives `${testId}-tab`. */
  testId?: string;
}

export interface AppShellLinkProps {
  href: string;
  className?: string;
  "aria-current"?: "page";
  "aria-disabled"?: boolean;
  "aria-label"?: string;
  "data-testid"?: string;
  "data-rcl-app-shell-link"?: "";
  "data-rcl-bottom-nav-item"?: boolean;
  "data-active"?: "true" | "false";
  "data-disabled"?: "true" | "false";
  role?: string;
  onClick?: (event: AppShellActivationEvent) => void;
  ref?: Ref<HTMLAnchorElement>;
  children: ReactNode;
}

export type AppShellDensity = "sidebar" | "rail";
export type AppShellMobileNav = "tabs" | "drawer" | "menu-tabs";
export type AppShellMainMode = "scroll" | "fill";

export type AppShellSidebarResize = Omit<
  SidebarShellResizeConfig,
  "containerRef"
>;
type AppShellActivationEvent = Pick<
  MouseEvent<HTMLAnchorElement>,
  | "currentTarget"
  | "defaultPrevented"
  | "button"
  | "metaKey"
  | "ctrlKey"
  | "shiftKey"
  | "altKey"
  | "preventDefault"
>;

export interface AppShellProps<
  Items extends readonly AppShellNavItem[] = readonly AppShellNavItem[],
> {
  /** Product name, shown at the head of the sidebar and the phone drawer. */
  brand: ReactNode;
  /** Compact mark shown beside the brand and alone in the rail. */
  brandMark?: ReactNode;
  brandHref?: string;
  items: Items & ContractItems<"react-component-library:AppShell@2.1.5", Items>;
  /** Override the shared anchor only when a caller needs different link semantics. */
  renderLink?: (item: AppShellNavItem, props: AppShellLinkProps) => ReactNode;
  /**
   * Handles plain primary activation of same-origin app routes from desktop
   * links, phone tabs, and the mobile menu. External destinations and
   * same-document fragments stay native. Modified, middle, disabled, download,
   * and already-prevented activations keep their native or blocked behavior.
   */
  onNavigate?: (item: AppShellNavItem) => void;
  /** `sidebar` shows icon and label in a resizable column; `rail` shows icon over a short label in a fixed narrow column. */
  density?: AppShellDensity;
  /** Below `md`: `tabs` shows the tab bar, `drawer` puts the column behind a menu button, and `menu-tabs` shows both a compact destination disclosure and the tab bar. */
  mobileNav?: AppShellMobileNav;
  /** Optional strip above the routed content. Absent by default; the shell spends no chrome it was not asked for. */
  header?: ReactNode;
  /** Session, settings, theme: the column foot on desktop and a shell-owned header on phone tabs. */
  utility?: ReactNode;
  /** `scroll` pads and scrolls the routed content; `fill` hands the page the full pane so it can pin its own chrome. */
  mainMode?: AppShellMainMode;
  children: ReactElement | string | number | boolean | null;
  navigationLabel?: string;
  mobileNavigationLabel?: string;
  skipLabel?: string;
  menuLabel?: string;
  closeLabel?: string;
  /** Persist the resized sidebar width under this key. */
  sidebarStorageKey?: string;
  /** Tune the shared sidebar's resize bounds without taking ownership of its behavior. */
  sidebarResize?: Partial<AppShellSidebarResize>;
  /** Root test id; every part derives from it. */
  testId?: string;
  className?: string;
  mainClassName?: string;
}

export type RouterAppShellProps<
  Items extends readonly AppShellNavItem[] = readonly AppShellNavItem[],
> = Omit<AppShellProps<Items>, "onNavigate" | "renderLink"> & {
  /** Resolve consumer-specific route rules before React Router applies its basename. */
  resolveTo?: (item: AppShellNavItem) => string;
  /** Observe plain internal activations for scenario side effects; routing stays with React Router. */
  onRouteActivation?: (item: AppShellNavItem) => void;
};

export const appShellStyles = `
[data-rcl-app-shell] { position: relative; display: flex; flex-direction: column; block-size: var(--rcl-app-shell-block-size, 100dvh); min-block-size: 0; min-inline-size: 0; background: var(--color-background); color: var(--color-foreground); }
/* A fixed, opaque edge gives WebKit a solid color extension instead of its
   iOS scroll-edge blur. The shell consumer still owns content safe-area spacing. */
[data-rcl-app-shell-top-edge] { position: fixed; inset-block-start: 0; inset-inline: 0; block-size: min(1px, var(--rcl-safe-top, env(safe-area-inset-top, 0px))); background: var(--color-background); pointer-events: none; z-index: var(--layer-sticky); }
[data-rcl-app-shell-skip] { position: absolute; inset-block-start: var(--space-2xs); inset-inline-start: var(--space-2xs); z-index: var(--layer-modal); padding: var(--space-2xs) var(--space-sm); border-radius: var(--radius-control); background: var(--color-primary); color: var(--color-primary-foreground); font: var(--text-label); text-decoration: none; transform: translateY(-200%); transition: transform var(--dur-quick) var(--ease-standard); }
[data-rcl-app-shell-skip]:focus-visible { transform: none; outline: var(--border-focus) solid var(--color-focus); outline-offset: 2px; }
/* A skip link is only visible while focused, but a touch screen with a keyboard still hits it with a thumb, so it carries the library's coarse-pointer tap-target floor like every other control. */
@media (pointer: coarse) { [data-rcl-app-shell-skip] { box-sizing: border-box; display: flex; align-items: center; min-block-size: var(--tap-target-min); } }
[data-rcl-app-shell-body] { position: relative; display: flex; flex: 1; min-block-size: 0; min-inline-size: 0; }
[data-rcl-app-shell-sidebar] { display: contents; }
[data-rcl-app-shell-column] { display: flex; flex-direction: column; block-size: 100%; min-block-size: 0; min-inline-size: 0; }
[data-rcl-app-shell][data-density="rail"] [data-rcl-sidebar-shell][data-mode="persistent"] { inline-size: calc(var(--space-xl) + var(--space-lg)); }
[data-rcl-app-shell] .rcl-app-shell__brand { display: flex; align-items: center; gap: var(--space-xs); min-block-size: var(--control-height); padding: var(--space-xs) var(--space-sm); color: var(--color-foreground); text-decoration: none; font: var(--text-heading-sm); }
[data-rcl-app-shell] .rcl-app-shell__brand:hover { color: var(--color-foreground); }
[data-rcl-app-shell-brand-mark] { display: grid; flex: none; place-items: center; inline-size: var(--control-size-xs); block-size: var(--control-size-xs); border-radius: var(--radius-control); background: var(--color-foreground); color: var(--color-background); }
[data-rcl-app-shell-brand-mark] svg { inline-size: var(--icon-size-md); block-size: var(--icon-size-md); }
[data-rcl-app-shell-brand-label] { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-app-shell][data-density="rail"] .rcl-app-shell__brand { justify-content: center; padding-inline: var(--space-2xs); }
[data-rcl-app-shell][data-density="rail"] [data-rcl-app-shell-brand-label] { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip: rect(0 0 0 0); clip-path: inset(50%); white-space: nowrap; }
[data-rcl-app-shell-list] { display: grid; gap: var(--space-3xs); margin: 0; padding: var(--space-2xs); list-style: none; min-inline-size: 0; }
[data-rcl-app-shell-list] > li { min-inline-size: 0; }
[data-rcl-app-shell-link] { position: relative; display: flex; min-inline-size: 0; max-inline-size: 100%; align-items: center; gap: var(--space-xs); min-block-size: var(--tap-target-min); padding: var(--space-2xs) var(--space-xs); border-radius: var(--radius-control); color: var(--color-muted-foreground); font: var(--text-label); text-decoration: none; transition: background-color var(--dur-quick) var(--ease-standard), color var(--dur-quick) var(--ease-standard); }
[data-rcl-app-shell-link]:hover { background: var(--color-surface-muted); color: var(--color-foreground); }
[data-rcl-app-shell-link][aria-current="page"] { background: color-mix(in srgb, var(--color-primary) 10%, var(--color-surface)); color: var(--color-foreground); font-weight: 600; box-shadow: inset var(--space-3xs) 0 var(--color-primary); }
[data-rcl-app-shell-link][aria-disabled="true"] { opacity: var(--opacity-disabled); pointer-events: none; }
[data-rcl-app-shell-link]:focus-visible { outline: var(--border-focus) solid var(--color-focus); outline-offset: 2px; }
[data-rcl-app-shell-link-icon] { display: grid; flex: none; place-items: center; inline-size: var(--icon-size-md); block-size: var(--icon-size-md); }
[data-rcl-app-shell-link-icon] svg { inline-size: 100%; block-size: 100%; }
[data-rcl-app-shell-link-label] { min-inline-size: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-app-shell][data-density="rail"] [data-rcl-app-shell-link] { flex-direction: column; justify-content: center; gap: var(--space-3xs); padding: var(--space-2xs) var(--space-3xs); font: var(--text-caption); text-align: center; }
[data-rcl-app-shell][data-density="rail"] [data-rcl-app-shell-link][aria-current="page"] { box-shadow: none; }
[data-rcl-app-shell][data-density="rail"] [data-rcl-app-shell-link-label] { flex: none; max-inline-size: 100%; }
[data-rcl-app-shell][data-density="rail"] [data-rcl-app-shell-link-badge] { position: absolute; inset-block-start: var(--space-3xs); inset-inline-start: calc(50% + var(--space-3xs)); min-inline-size: var(--space-sm); block-size: var(--space-sm); padding-inline: var(--space-4xs); box-shadow: 0 0 0 var(--border-medium) var(--color-surface); }
[data-rcl-app-shell-link-badge] { display: inline-grid; flex: none; margin-inline-start: auto; place-items: center; min-inline-size: var(--space-md); block-size: var(--space-md); padding-inline: var(--space-3xs); border-radius: var(--radius-pill); font: var(--text-caption); font-variant-numeric: tabular-nums; color: var(--color-primary-foreground); background: var(--color-warning); }
[data-rcl-app-shell-link-badge][data-tone="neutral"] { background: var(--color-surface-muted); color: var(--color-foreground); }
[data-rcl-app-shell-link-badge][data-tone="info"] { background: var(--color-info); }
[data-rcl-app-shell-link-badge][data-tone="success"] { background: var(--color-success); }
[data-rcl-app-shell-link-badge][data-tone="danger"] { background: var(--color-danger); }
[data-rcl-app-shell-utility] { margin-block-start: auto; border-block-start: var(--border-hairline) solid var(--color-border); padding: var(--space-2xs); }
[data-rcl-app-shell][data-density="rail"] [data-rcl-app-shell-utility] { text-align: center; overflow-wrap: break-word; }
[data-rcl-app-shell-content] { display: flex; flex: 1; flex-direction: column; min-block-size: 0; min-inline-size: 0; }
[data-rcl-app-shell-header] { display: flex; flex: none; align-items: center; gap: var(--space-xs); min-block-size: var(--control-height-lg); padding-inline: var(--space-sm); border-block-end: var(--border-hairline) solid var(--color-border); background: var(--color-surface); }
[data-rcl-app-shell-header][data-mobile-only="true"] { display: none; }
[data-rcl-app-shell-header-brand] { display: none; min-inline-size: 0; flex: 1; }
[data-rcl-app-shell-menu] { display: none; }
[data-rcl-app-shell-menu-region] { position: relative; flex: none; }
[data-rcl-app-shell-menu-panel] { position: absolute; inset-block-start: calc(100% + var(--space-2xs)); inset-inline-start: 0; z-index: var(--layer-modal); min-inline-size: min(14rem, calc(100vw - 2 * var(--space-sm))); max-block-size: calc(100dvh - var(--control-height-lg) - var(--space-md)); overflow: auto; padding: var(--space-3xs); border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-panel); background: var(--color-surface); box-shadow: var(--elev-modal); }
[data-rcl-app-shell-menu-panel] [data-rcl-app-shell-list] { padding: 0; }
[data-rcl-app-shell-main] { flex: 1; min-block-size: 0; min-inline-size: 0; overflow: auto; padding: clamp(var(--space-sm), 3vw, var(--space-lg)); padding-block-end: calc(clamp(var(--space-sm), 3vw, var(--space-lg)) + var(--rcl-safe-bottom, env(safe-area-inset-bottom, 0px))); }
[data-rcl-app-shell][data-main-mode="fill"] [data-rcl-app-shell-main] { display: flex; flex-direction: column; overflow: hidden; padding: 0; }
[data-rcl-app-shell-tabs] { display: none; flex: none; }
@media (max-width: 47.999rem) {
  [data-rcl-app-shell][data-mobile-nav="tabs"] [data-rcl-app-shell-sidebar],
  [data-rcl-app-shell][data-mobile-nav="menu-tabs"] [data-rcl-app-shell-sidebar] { display: none; }
  [data-rcl-app-shell][data-mobile-nav="tabs"] [data-rcl-app-shell-tabs],
  [data-rcl-app-shell][data-mobile-nav="menu-tabs"] [data-rcl-app-shell-tabs] { display: block; }
  [data-rcl-app-shell][data-mobile-nav="tabs"] [data-rcl-app-shell-main],
  [data-rcl-app-shell][data-mobile-nav="menu-tabs"] [data-rcl-app-shell-main] { padding-block-end: clamp(var(--space-sm), 3vw, var(--space-lg)); }
  [data-rcl-app-shell-header][data-mobile-only="true"] { display: flex; }
  [data-rcl-app-shell][data-mobile-nav="drawer"] [data-rcl-app-shell-menu],
  [data-rcl-app-shell][data-mobile-nav="menu-tabs"] [data-rcl-app-shell-menu] { display: inline-grid; }
  [data-rcl-app-shell][data-mobile-nav="drawer"] [data-rcl-app-shell-header-brand] { display: flex; }
}
@media (prefers-reduced-motion: reduce) { [data-rcl-app-shell-skip], [data-rcl-app-shell-link] { transition: none; } }
@media (forced-colors: active) { [data-rcl-app-shell-link][aria-current="page"] { outline: var(--border-medium) solid CanvasText; box-shadow: none; } [data-rcl-app-shell-brand-mark] { border: var(--border-hairline) solid CanvasText; } }
`;

function defaultRenderLink(_item: AppShellNavItem, props: AppShellLinkProps) {
  const { children, href, ...rest } = props;
  const disabled = props["aria-disabled"] === true;
  return (
    <a
      data-rcl-selector="navigation.app-shell"
      {...rest}
      href={disabled ? undefined : href}
      role={disabled ? "link" : undefined}
    >
      {children}
    </a>
  );
}

function isPlainActivation(event: AppShellActivationEvent): boolean {
  return (
    !event.defaultPrevented &&
    event.button === 0 &&
    !event.metaKey &&
    !event.ctrlKey &&
    !event.shiftKey &&
    !event.altKey
  );
}

function isInternalRouteLink(anchor: HTMLAnchorElement): boolean {
  const href = anchor.getAttribute("href");
  if (href === null || href.trim() === "" || href.trim().startsWith("#"))
    return false;

  try {
    const destination = new URL(href, anchor.ownerDocument.baseURI);
    const current = new URL(anchor.ownerDocument.location.href);
    if (
      (destination.protocol !== "http:" && destination.protocol !== "https:") ||
      destination.origin !== current.origin
    ) {
      return false;
    }

    // A same-document fragment is browser navigation, not an application route.
    return !(
      destination.pathname === current.pathname &&
      destination.search === current.search &&
      destination.hash !== ""
    );
  } catch {
    return false;
  }
}

export const AppShell = withClassName(function AppShell<
  const Items extends readonly AppShellNavItem[],
>({
  brand,
  brandMark,
  brandHref = "/",
  items,
  renderLink = defaultRenderLink,
  onNavigate,
  density = "sidebar",
  mobileNav = "tabs",
  header,
  utility,
  mainMode = "scroll",
  children,
  navigationLabel,
  mobileNavigationLabel,
  skipLabel,
  menuLabel,
  closeLabel,
  sidebarStorageKey,
  sidebarResize,
  testId = "app-shell",
  className,
  mainClassName,
}: AppShellProps<Items>) {
  const libraryStrings = useStrings();
  const resolvedNavigationLabel =
    navigationLabel ??
    libraryStrings(
      "navigation.app-shell.primary-navigation",
      "Primary navigation",
    );
  const resolvedMobileLabel =
    mobileNavigationLabel ??
    libraryStrings(
      "navigation.app-shell.mobile-navigation",
      "Mobile navigation",
    );
  const resolvedSkipLabel =
    skipLabel ??
    libraryStrings("navigation.app-shell.skip-to-content", "Skip to content");
  const resolvedMenuLabel =
    menuLabel ??
    libraryStrings("navigation.app-shell.open-navigation", "Open navigation");
  const resolvedCloseLabel =
    closeLabel ??
    libraryStrings("navigation.app-shell.close-navigation", "Close navigation");

  const bodyRef = useRef<HTMLDivElement>(null);
  const mainRef = useRef<HTMLElement>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const menuRegionRef = useRef<HTMLDivElement>(null);
  const menuButtonRef = useRef<HTMLButtonElement>(null);
  const onNavigateRef = useRef(onNavigate);
  onNavigateRef.current = onNavigate;
  const desktop = useBreakpoint("md");
  const drawer = mobileNav === "drawer";
  const menuTabs = mobileNav === "menu-tabs";
  const currentItemId = items.find((item) => item.current)?.id;
  const previousCurrentItemId = useRef(currentItemId);
  const mainId = `${testId}-main`;

  const skipToMain = (event: MouseEvent<HTMLAnchorElement>) => {
    if (!isPlainActivation(event)) return;
    const main = mainRef.current;
    if (!main) return;
    // Skip is same-document focus, never application routing. A document base
    // may resolve the fragment to another route; keep router adapters untouched.
    event.preventDefault();
    main.focus({ preventScroll: true });
    main.scrollIntoView({ block: "start" });
  };

  useEffect(() => {
    if (desktop) setMobileMenuOpen(false);
  }, [desktop]);

  useEffect(() => {
    if (previousCurrentItemId.current !== currentItemId) {
      previousCurrentItemId.current = currentItemId;
      setMobileMenuOpen(false);
    }
  }, [currentItemId]);

  useEffect(() => {
    if (!mobileMenuOpen) return;
    const onPointerDown = (event: PointerEvent) => {
      if (!menuRegionRef.current?.contains(event.target as Node))
        setMobileMenuOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      setMobileMenuOpen(false);
      menuButtonRef.current?.focus();
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [mobileMenuOpen]);

  const select = (item: AppShellNavItem) => {
    setDrawerOpen(false);
    setMobileMenuOpen(false);
    onNavigate?.(item);
  };

  const activateLink = (
    item: AppShellNavItem,
    event: AppShellActivationEvent,
  ) => {
    if (item.disabled) {
      event.preventDefault();
      return;
    }
    if (!isPlainActivation(event)) return;

    const target = event.currentTarget.target.toLowerCase();
    if (
      event.currentTarget.hasAttribute("download") ||
      (target && target !== "_self")
    )
      return;

    const navigate = onNavigateRef.current;
    if (navigate) {
      if (!isInternalRouteLink(event.currentTarget)) {
        if (drawer) setDrawerOpen(false);
        if (menuTabs) setMobileMenuOpen(false);
        return;
      }
      event.preventDefault();
      setDrawerOpen(false);
      setMobileMenuOpen(false);
      navigate(item);
      return;
    }

    if (drawer) setDrawerOpen(false);
    if (menuTabs) setMobileMenuOpen(false);
  };

  const list = (
    <ul data-rcl-app-shell-list="">
      {items.map((item) => {
        const label =
          density === "rail" ? (item.shortLabel ?? item.label) : item.label;
        const badge = item.badge ? (
          <span
            data-rcl-app-shell-link-badge=""
            data-tone={item.badge.tone ?? "warning"}
            aria-label={item.badge.label}
            role={item.badge.label ? "img" : undefined}
          >
            {item.badge.value}
          </span>
        ) : null;
        const content = (
          <>
            <span data-rcl-app-shell-link-icon="" aria-hidden="true">
              {item.icon}
            </span>
            <span data-rcl-app-shell-link-label="">{label}</span>
            {badge}
          </>
        );
        const props: AppShellLinkProps = {
          href: item.href,
          "data-rcl-app-shell-link": "",
          "data-testid": item.testId,
          "aria-current": item.current ? "page" : undefined,
          "aria-disabled": item.disabled ? true : undefined,
          onClick: (event) => activateLink(item, event),
          children: content,
        };
        return (
          <li key={item.id} title={density === "rail" ? item.label : undefined}>
            {renderLink(item, props)}
          </li>
        );
      })}
    </ul>
  );

  const brandItem: AppShellNavItem = {
    id: "brand",
    label: "",
    href: brandHref,
    icon: null,
  };
  const renderBrand = (suffix: string) =>
    renderLink(brandItem, {
      href: brandHref,
      "data-testid": `${testId}-${suffix}`,
      className: "rcl-app-shell__brand",
      onClick: (event) => activateLink(brandItem, event),
      children: (
        <>
          {brandMark ? (
            <span data-rcl-app-shell-brand-mark="">{brandMark}</span>
          ) : null}
          <span data-rcl-app-shell-brand-label="">{brand}</span>
        </>
      ),
    });
  const brandNode = renderBrand("brand");

  const column = (
    <div data-rcl-app-shell-column="">
      {brandNode}
      <nav
        aria-label={resolvedNavigationLabel}
        data-testid={`${testId}-navigation`}
      >
        {list}
      </nav>
      {utility && (desktop || drawer) ? (
        <div data-rcl-app-shell-utility="">{utility}</div>
      ) : null}
    </div>
  );

  const tabItems: BottomNavItem[] = items
    .filter((item) => item.mobile !== false)
    .map((item) => ({
      id: item.id,
      label: item.shortLabel ?? item.label,
      icon: item.icon,
      href: item.href,
      active: item.current,
      disabled: item.disabled,
      testId: item.testId ? `${item.testId}-tab` : undefined,
      badge: item.badge
        ? {
            value: item.badge.value,
            tone: item.badge.tone,
            label: item.badge.label,
          }
        : undefined,
    }));

  const mobileUtility = !desktop && !drawer ? utility : undefined;
  const showHeader =
    header !== undefined || drawer || menuTabs || Boolean(mobileUtility);

  return (
    <div
      data-rcl-app-shell=""
      data-density={density}
      data-mobile-nav={mobileNav}
      data-main-mode={mainMode}
      data-testid={testId}
      className={className}
    >
      <StyleSheet
        libraryId="react-component-library:AppShell"
        version="2.1.13-draft.1"
        css={appShellStyles}
      />
      <div data-rcl-app-shell-top-edge="" aria-hidden="true" />
      <a
        data-rcl-app-shell-skip=""
        data-rcl-selector="navigation.app-shell"
        href={`#${mainId}`}
        onClick={skipToMain}
        data-testid={`${testId}-skip`}
      >
        {resolvedSkipLabel}
      </a>
      <div data-rcl-app-shell-body="" ref={bodyRef}>
        <div data-rcl-app-shell-sidebar="">
          <SidebarShell
            mode={drawer ? "responsive" : "persistent"}
            mobileOpen={drawer && !desktop ? drawerOpen : false}
            onMobileClose={() => setDrawerOpen(false)}
            onMobileOpen={drawer ? () => setDrawerOpen(true) : undefined}
            mobileLabel={resolvedMobileLabel}
            desktopLabel={resolvedNavigationLabel}
            closeLabel={resolvedCloseLabel}
            mobileHeader={
              <span data-rcl-app-shell-brand-label="">{brand}</span>
            }
            mobileWidth="min(20rem, calc(100% - 3.5rem))"
            testId={`${testId}-sidebar`}
            {...(density === "sidebar"
              ? {
                  resizable: {
                    containerRef: bodyRef,
                    min: 200,
                    max: 360,
                    defaultSize: 256,
                    adjacentMin: 480,
                    panelName: resolvedNavigationLabel,
                    storageKey: sidebarStorageKey,
                    ...sidebarResize,
                  },
                }
              : {})}
          >
            {column}
          </SidebarShell>
        </div>
        <div data-rcl-app-shell-content="">
          {showHeader ? (
            <header
              data-rcl-app-shell-header=""
              data-mobile-only={header === undefined ? "true" : "false"}
              data-testid={`${testId}-header`}
            >
              {drawer ? (
                <IconButton
                  aria-label={resolvedMenuLabel}
                  data-rcl-app-shell-menu=""
                  data-testid={`${testId}-menu`}
                  onClick={() => setDrawerOpen(true)}
                >
                  <Menu aria-hidden="true" />
                </IconButton>
              ) : menuTabs ? (
                <div data-rcl-app-shell-menu-region="" ref={menuRegionRef}>
                  <IconButton
                    ref={menuButtonRef}
                    aria-label={
                      mobileMenuOpen ? resolvedCloseLabel : resolvedMenuLabel
                    }
                    aria-expanded={mobileMenuOpen}
                    aria-controls={
                      mobileMenuOpen ? `${testId}-menu-panel` : undefined
                    }
                    data-rcl-app-shell-menu=""
                    data-testid={`${testId}-menu`}
                    onClick={() => setMobileMenuOpen((open) => !open)}
                  >
                    <Menu aria-hidden="true" />
                  </IconButton>
                  {mobileMenuOpen ? (
                    <nav
                      id={`${testId}-menu-panel`}
                      aria-label={resolvedNavigationLabel}
                      data-rcl-app-shell-menu-panel=""
                      data-testid={`${testId}-menu-panel`}
                    >
                      {list}
                    </nav>
                  ) : null}
                </div>
              ) : null}
              {drawer ? (
                <div data-rcl-app-shell-header-brand="">
                  {renderBrand("header-brand")}
                </div>
              ) : null}
              {header}
              {mobileUtility}
            </header>
          ) : null}
          <main
            ref={mainRef}
            id={mainId}
            data-rcl-app-shell-main=""
            data-testid={mainId}
            tabIndex={-1}
            className={mainClassName}
          >
            {children}
          </main>
        </div>
      </div>
      <div data-rcl-app-shell-tabs="">
        <BottomNav
          items={tabItems}
          label={resolvedMobileLabel}
          testId={`${testId}-tabs`}
          presentation="flow"
          safeArea="inset"
          renderLink={(tab, linkProps: BottomNavLinkProps) => {
            const item = items.find((entry) => entry.id === tab.id);
            if (!item) return null;
            return renderLink(item, {
              href: item.href,
              className: linkProps.className,
              "aria-current": linkProps["aria-current"],
              "aria-disabled": linkProps["aria-disabled"] === "true",
              "aria-label": linkProps["aria-label"],
              "data-testid": linkProps["data-testid"],
              "data-rcl-app-shell-link": "",
              "data-rcl-bottom-nav-item": linkProps["data-rcl-bottom-nav-item"],
              "data-active": linkProps["data-active"],
              "data-disabled": linkProps["data-disabled"],
              role: linkProps.role,
              onClick: linkProps.onClick,
              ref: linkProps.ref,
              children: linkProps.children ?? null,
            });
          }}
          onItemSelect={
            onNavigate
              ? (tab) => {
                  const item = items.find((entry) => entry.id === tab.id);
                  if (item) select(item);
                }
              : undefined
          }
        />
      </div>
    </div>
  );
});

/**
 * AppShell adapter for React Router. Router Link owns href generation and
 * modified-click behavior; current matching remains with the consumer.
 */
export function RouterAppShell<const Items extends readonly AppShellNavItem[]>({
  resolveTo = (item) => item.href,
  onRouteActivation,
  ...props
}: RouterAppShellProps<Items>) {
  const renderRouterLink = (
    item: AppShellNavItem,
    linkProps: AppShellLinkProps,
  ) => {
    const { children, onClick, ...anchorProps } = linkProps;
    delete anchorProps.href;
    const destination = resolveTo(item);
    const handleClick = (event: AppShellActivationEvent) => {
      onClick?.(event);
      if (
        !onRouteActivation ||
        item.disabled ||
        event.defaultPrevented ||
        !isPlainActivation(event) ||
        isNativeHref(destination)
      ) {
        return;
      }
      const target = event.currentTarget.target.toLowerCase();
      if (
        event.currentTarget.hasAttribute("download") ||
        (target && target !== "_self")
      ) {
        return;
      }
      onRouteActivation(item);
    };
    const routedProps = { ...anchorProps, onClick: handleClick };

    if (linkProps["aria-disabled"]) {
      return (
        <a {...routedProps} role="link">
          {children}
        </a>
      );
    }
    if (isNativeHref(destination)) {
      return (
        <a {...routedProps} href={destination}>
          {children}
        </a>
      );
    }
    return (
      <Link {...routedProps} to={destination}>
        {children}
      </Link>
    );
  };

  return <AppShell {...props} renderLink={renderRouterLink} />;
}

function isNativeHref(href: string): boolean {
  return (
    href.startsWith("#") ||
    href.startsWith("//") ||
    /^[a-z][a-z\d+.-]*:/i.test(href)
  );
}
