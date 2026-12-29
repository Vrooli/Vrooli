// Shared customer-facing site destinations. Checkout, receipts, plan changes
// and cancellation stay on Vrooli.com; Prompt Manager never renders payment
// forms or stores provider credentials.
const configured = (import.meta.env as { VITE_LANDING_PAGE_URL?: unknown }).VITE_LANDING_PAGE_URL
export const VROOLI_SITE_URL = typeof configured === 'string' && configured.length > 0
  ? configured.replace(/\/+$/, '')
  : 'https://vrooli.com'
export const VROOLI_ACCOUNT_URL = `${VROOLI_SITE_URL}/account`
export const VROOLI_PLANS_URL = `${VROOLI_SITE_URL}/pricing`
