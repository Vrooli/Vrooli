import type { PlanOption } from '../api/types';
import { isRecord } from './utils';

// These query parameters carry navigation context only. Account access and
// the signed download still come from the verified account service.
export function householdApp(value: string | null) {
  return value && /^[a-zA-Z0-9_-]{1,128}$/.test(value) ? value : '';
}

export function accountFor(app: string) {
  return app ? '/account?household=' + encodeURIComponent(app) : '/account';
}

export function householdName(app: string) {
  return app.split(/[-_]+/).map(part => part.charAt(0).toUpperCase() + part.slice(1)).join(' ');
}

export function matchesHousehold(plan: PlanOption, app: string, feature: string) {
  const grants = plan.metadata?.app_entitlements;
  if (!isRecord(grants) || Object.keys(grants).length !== 1 || !app) return false;
  const grant = grants[app];
  return plan.kind === 'household_license' && plan.plan_tier === 'household' && plan.billing_interval === 'one_time' &&
    !plan.is_variable_amount && !plan.variable_amount && !plan.intro_enabled && !plan.monthly_included_credits && !plan.one_time_bonus_credits &&
    Number.isSafeInteger(plan.amount_cents) && plan.amount_cents > 0 && /^[a-z]{3}$/i.test(plan.currency) &&
    isRecord(grant) && (grant.limits === undefined || (isRecord(grant.limits) && Object.keys(grant.limits).length === 0)) &&
    Array.isArray(grant.features) && grant.features.length > 0 && (!feature || grant.features.includes(feature));
}
