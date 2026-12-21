import type { TierLimit } from '../../../shared/api';
import { parseEditedValue } from '../../../shared/lib/tierUtils';

/**
 * Form state for creating a new limit
 */
export interface NewLimitFormState {
  tier_id: string;
  limit_key: string;
  display_dollars: string;
}

/**
 * Default values for new limit form
 */
export const DEFAULT_NEW_LIMIT: NewLimitFormState = {
  tier_id: 'solo',
  limit_key: '',
  display_dollars: '',
};

/**
 * Collect all unique limit keys across tiers
 */
export function collectLimitKeys(limits: Record<string, TierLimit[]>): Set<string> {
  const limitKeys = new Set<string>();
  Object.values(limits).forEach((tierLimits) => {
    tierLimits.forEach((limit) => {
      limitKeys.add(limit.limit_key);
    });
  });
  return limitKeys;
}

function costLimitValue(input: string): number | null {
  const value = parseEditedValue(input);
  if (value === null) return null;
  if ('isUnlimited' in value) return -1;
  const units = Math.round(value.displayDollars * 100_000_000);
  return Number.isSafeInteger(units) ? units : null;
}

/**
 * Validate new limit form data
 */
export function validateNewLimitForm(form: NewLimitFormState): string | null {
  if (!form.limit_key.trim()) {
    return 'Please enter a limit key';
  }
  if (costLimitValue(form.display_dollars) === null) return 'Enter a non-negative dollar amount or unlimited';
  return null;
}

/**
 * Build request payload for creating a new limit
 */
export function buildCreateLimitPayload(
  form: NewLimitFormState,
  selectedApp: string
): Partial<TierLimit> {
  const error = validateNewLimitForm(form);
  const value = costLimitValue(form.display_dollars);
  if (error || value === null || !selectedApp.trim()) throw new Error(error ?? 'Select an exact application');

  return {
    tier_id: form.tier_id,
    limit_type: 'cost_based',
    limit_key: form.limit_key.trim(),
    limit_value: value,
    cost_multiplier: 1000000,
    app_bundle_key: selectedApp,
    reset_period: 'monthly',
  };
}

/** Presentation follows the declared server meter kind; app scope alone never
 * establishes currency units. The server owns the legacy AI-cap mapping. */
export function getAppMeterKind(limit: TierLimit): 'cost_based' | 'count_based' | null {
  return limit.limit_type === 'cost_based' || limit.limit_type === 'count_based'
    ? limit.limit_type
    : null;
}
