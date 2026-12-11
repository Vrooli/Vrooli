/**
 * @libraryId react-component-library:Card
 * @displayName Card
 * @description A token-bound surface with semantic HTML hosts and composed header, body, footer, and media regions.
 * @version 1.4.2-draft.1
 * @tags []
 * @deps {"react":"^18","clsx":"^2.1.1","tailwind-merge":"^2.3.0"}
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import type { CSSProperties, HTMLAttributes, ReactNode } from "react";
import { useSurfaceContext } from "@vrooli/react-component-library/Contracts/1";

/**
 * How a card meets its ground.
 *
 * `default` keeps the original framed, hairline-bordered surface for dense
 * operational consoles. `surface` is the product-card treatment: no border,
 * a soft shadow and the panel radius. `inset` sits on a tinted ground with no
 * depth, for a region inside another surface. `pastel` is a deliberate tinted
 * card; pair it with `tone`.
 */
export type CardVariant = "default" | "surface" | "inset" | "pastel";

/** Tint for the `pastel` variant. Every tone is derived from a semantic token. */
export type CardTone = "blue" | "lavender" | "peach" | "mint";

/**
 * Padding for a card that holds raw children instead of the compound
 * `CardHeader`/`CardContent` parts. `none` (the default) leaves padding to the
 * parts, which is what existing compositions expect.
 */
export type CardPadding = "none" | "compact" | "comfortable" | "spacious";

/** Semantic hosts supported by the shared surface without changing its styling contract. */
export type CardElement = "div" | "section" | "article";

export const cardStyles = `
:where([data-rcl-card]) { min-inline-size: 0; border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-panel); background: var(--color-surface); color: var(--color-foreground); }
:where([data-rcl-card] .rcl-card__header) { display: flex; min-inline-size: 0; flex-direction: column; gap: var(--space-2xs); border-block-end: var(--border-hairline) solid var(--color-border); padding: var(--space-sm) var(--space-md); }
:where([data-rcl-card] .rcl-card__title) { color: var(--color-foreground); font-family: var(--font-sans); font-size: var(--text-heading-size); font-weight: 650; line-height: var(--text-heading-line); }
:where([data-rcl-card] .rcl-card__description) { color: var(--color-muted-foreground); font-family: var(--font-sans); font-size: var(--text-body-sm-size); line-height: var(--text-body-sm-line); }
:where([data-rcl-card] .rcl-card__content) { min-inline-size: 0; padding: var(--space-md); }

/* Surface: borderless, soft depth, the product-card treatment. */
:where([data-rcl-card][data-variant="surface"]) { border: 0; box-shadow: var(--elev-raised); }
:where([data-rcl-card][data-variant="surface"] .rcl-card__header) { border-block-end: 0; padding: var(--space-sm) var(--space-md) 0; }
:where([data-rcl-card][data-variant="surface"] .rcl-card__content) { padding: var(--space-xs) var(--space-md) var(--space-md); }

/* Inset: a tinted region inside another surface, never a card-in-card with depth. */
:where([data-rcl-card][data-variant="inset"]) { border: 0; background: var(--color-surface-muted); box-shadow: none; }
:where([data-rcl-card][data-variant="inset"] .rcl-card__header) { border-block-end: 0; padding: var(--space-sm) var(--space-md) 0; }
:where([data-rcl-card][data-variant="inset"] .rcl-card__content) { padding: var(--space-xs) var(--space-md) var(--space-md); }

/* Pastel: one deliberate tint, derived from a semantic role so it adapts. */
:where([data-rcl-card][data-variant="pastel"]) { border: 0; background: var(--rcl-card-tone-surface); color: var(--rcl-card-tone-ink); box-shadow: none; }
:where([data-rcl-card][data-variant="pastel"] .rcl-card__header) { border-block-end: 0; padding: var(--space-sm) var(--space-md) 0; }
:where([data-rcl-card][data-variant="pastel"] .rcl-card__content) { padding: var(--space-xs) var(--space-md) var(--space-md); }
:where([data-rcl-card][data-variant="pastel"] .rcl-card__title) { color: var(--rcl-card-tone-ink); }
:where([data-rcl-card][data-variant="pastel"] .rcl-card__description) { color: var(--rcl-card-tone-muted); }

:where([data-rcl-card][data-variant="pastel"][data-tone="blue"]) { --rcl-card-tone-surface: color-mix(in srgb, var(--color-info) 10%, var(--color-surface)); --rcl-card-tone-ink: color-mix(in srgb, var(--color-info) 58%, var(--color-foreground)); --rcl-card-tone-muted: color-mix(in srgb, var(--color-info) 42%, var(--color-foreground)); }
:where([data-rcl-card][data-variant="pastel"][data-tone="lavender"]) { --rcl-card-tone-surface: color-mix(in srgb, var(--color-accent) 12%, var(--color-surface)); --rcl-card-tone-ink: color-mix(in srgb, var(--color-accent) 62%, var(--color-foreground)); --rcl-card-tone-muted: color-mix(in srgb, var(--color-accent) 44%, var(--color-foreground)); }
:where([data-rcl-card][data-variant="pastel"][data-tone="peach"]) { --rcl-card-tone-surface: color-mix(in srgb, var(--color-warning) 13%, var(--color-surface)); --rcl-card-tone-ink: color-mix(in srgb, var(--color-warning) 58%, var(--color-foreground)); --rcl-card-tone-muted: color-mix(in srgb, var(--color-warning) 44%, var(--color-foreground)); }
:where([data-rcl-card][data-variant="pastel"][data-tone="mint"]) { --rcl-card-tone-surface: color-mix(in srgb, var(--color-success) 11%, var(--color-surface)); --rcl-card-tone-ink: color-mix(in srgb, var(--color-success) 58%, var(--color-foreground)); --rcl-card-tone-muted: color-mix(in srgb, var(--color-success) 44%, var(--color-foreground)); }

/* Raw-child padding, for a card that is not using the compound parts. */
:where([data-rcl-card][data-padding="compact"]) { padding: var(--space-xs); }
:where([data-rcl-card][data-padding="comfortable"]) { padding: var(--space-sm); }
:where([data-rcl-card][data-padding="spacious"]) { padding: var(--space-md); }
:where([data-rcl-card][data-padding]:not([data-padding="none"]) .rcl-card__header) { padding: 0 0 var(--space-2xs); border-block-end: 0; }
:where([data-rcl-card][data-padding]:not([data-padding="none"]) .rcl-card__content) { padding: 0; }

/* Interactive is a claim about the whole card, not a decoration: lift 1 px. */
:where([data-rcl-card][data-interactive="true"]) { transition: transform var(--dur-fast) var(--ease-standard), box-shadow var(--dur-fast) var(--ease-standard); }
:where([data-rcl-card][data-interactive="true"]:hover) { transform: translateY(-1px); box-shadow: var(--elev-floating); }
@media (prefers-reduced-motion: reduce) {
  :where([data-rcl-card][data-interactive="true"]) { transition: none; }
  :where([data-rcl-card][data-interactive="true"]:hover) { transform: none; }
}
`;

export const CARD_PARTS = ["header", "media", "body", "footer"] as const;

export interface CardProps extends HTMLAttributes<HTMLElement> {
  children: ReactNode;
  /** Choose the correct document element while keeping RCL surface behavior. */
  as?: CardElement;
  /** How the card meets its ground. Defaults to the original framed surface. */
  variant?: CardVariant;
  /** Tint for `variant="pastel"`. Ignored by other variants. */
  tone?: CardTone;
  /** Padding for raw children. The compound parts keep their own padding by default. */
  padding?: CardPadding;
  /** Lift 1 px and deepen the shadow on hover. Only for a card that is itself a control. */
  interactive?: boolean;
}

export interface CardHeaderProps extends HTMLAttributes<HTMLDivElement> {
  children: ReactNode;
}

export interface CardTitleProps extends HTMLAttributes<HTMLHeadingElement> {
  children: ReactNode;
  /**
   * Heading level. Defaults to `h3`, which follows a page whose title is `h1`
   * and whose sections are `h2`. A card that sits directly under the page
   * title passes `as="h2"` so the document outline does not skip a level.
   */
  as?: "h2" | "h3" | "h4";
}

export interface CardDescriptionProps extends HTMLAttributes<HTMLParagraphElement> {
  children: ReactNode;
}

export interface CardContentProps extends HTMLAttributes<HTMLDivElement> {
  children: ReactNode;
}

const cn = (...inputs: Array<string | undefined>) => inputs.filter(Boolean).join(" ");

export const Card = withClassName(function Card({
  children,
  className,
  as = "div",
  variant = "default",
  tone,
  padding = "none",
  interactive = false,
  ...props
}: CardProps) {
  const { elevation = "flat" } = useSurfaceContext();
  const testId = (props as CardProps & { "data-testid"?: string })["data-testid"];
  // The framed default keeps the surface context's elevation. The product
  // variants own their depth in CSS so a nearby SurfaceProvider cannot flatten
  // a card that is meant to sit above the canvas. A consumer style still wins.
  const surfaceStyle: CSSProperties = {
    ...(variant === "default" ? { boxShadow: `var(--elev-${elevation})` } : {}),
    ...props.style,
  };
  const Element = as;
  return (
    <Element
      className={cn("rcl-card", className)}
      data-rcl-card
      data-rcl-element={as}
      data-variant={variant}
      data-tone={variant === "pastel" ? (tone ?? "blue") : undefined}
      data-padding={padding}
      data-interactive={interactive ? "true" : undefined}
      data-rcl-surface-elevation={elevation}
      {...props}
      data-testid={testId ?? "primitives.card"}
      style={surfaceStyle}
    >
      <StyleSheet
        libraryId="react-component-library:Card"
        version="1.4.2-draft.1"
        css={cardStyles}
      />
      {children}
    </Element>
  );
});

export const CardHeader = withClassName(function CardHeader({
  children,
  className,
  ...props
}: CardHeaderProps) {
  return (
    <div className={cn("rcl-card__header", className)} {...props}>
      {children}
    </div>
  );
});

export const CardTitle = withClassName(function CardTitle({
  children,
  className,
  as: Heading = "h3",
  ...props
}: CardTitleProps) {
  return (
    <Heading className={cn("rcl-card__title", className)} {...props}>
      {children}
    </Heading>
  );
});

export const CardDescription = withClassName(function CardDescription({
  children,
  className,
  ...props
}: CardDescriptionProps) {
  return (
    <p className={cn("rcl-card__description", className)} {...props}>
      {children}
    </p>
  );
});

export const CardContent = withClassName(function CardContent({
  children,
  className,
  ...props
}: CardContentProps) {
  return (
    <div className={cn("rcl-card__content", className)} {...props}>
      {children}
    </div>
  );
});
