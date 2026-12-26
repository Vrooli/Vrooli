/**
 * Semantic variant to Tailwind class mappings for feedback display.
 * This separates UI styling concerns from service layer logic.
 */

export type FeedbackVariant = 'warning' | 'danger' | 'info' | 'primary' | 'neutral' | 'success';

/**
 * Maps semantic variants to Tailwind CSS classes.
 */
export const VARIANT_STYLES: Record<FeedbackVariant, string> = {
  warning: 'text-app-warning bg-app-warning/10 border-app-warning/20',
  danger: 'text-app-danger bg-app-danger/10 border-app-danger/20',
  info: 'text-app-primary bg-app-primary/10 border-app-primary/20',
  primary: 'text-app-accent bg-app-accent/10 border-app-accent/20',
  neutral: 'text-app-muted-foreground bg-app-surface/10 border-app-border/20',
  success: 'text-app-success bg-app-success/10 border-app-success/20',
};

/**
 * Get Tailwind classes for a semantic variant.
 */
export function getVariantStyles(variant: FeedbackVariant): string {
  return VARIANT_STYLES[variant];
}

/**
 * Feedback type to semantic variant mapping.
 */
export const TYPE_VARIANTS: Record<string, FeedbackVariant> = {
  refund: 'warning',
  bug: 'danger',
  feature: 'info',
  general: 'primary',
};

/**
 * Feedback status to semantic variant mapping.
 */
export const STATUS_VARIANTS: Record<string, FeedbackVariant> = {
  pending: 'neutral',
  in_progress: 'info',
  resolved: 'success',
  rejected: 'danger',
};

/**
 * Get Tailwind classes for a feedback type.
 */
export function getTypeStyles(type: string): string {
  const variant = TYPE_VARIANTS[type] ?? 'primary';
  return VARIANT_STYLES[variant];
}

/**
 * Get Tailwind classes for a feedback status.
 */
export function getStatusStyles(status: string): string {
  const variant = STATUS_VARIANTS[status] ?? 'neutral';
  return VARIANT_STYLES[variant];
}
