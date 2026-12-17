import type { Page } from 'playwright-core';
import { FIELD_POLICY } from '../session/field-policy';

/** Keep URLs consistent with the Studio recording boundary in recordings.NavigationEvent. */
const privatePath =
  /^(?:api-key|auth|callback|challenge|confirmation|credential|invitation|invite|login-link|magic-link|oauth|password|recover|recovery|reset|reset-password|session|sso|token|verify)$/i;

export function recordingAddress(raw: string): string {
  if (raw === 'about:blank') return raw;
  try {
    const address = new URL(raw);
    if (!['http:', 'https:'].includes(address.protocol) || address.username || address.password)
      return '';
    for (const segment of decodeURIComponent(address.pathname).split('/')) {
      if (segment.length > 32 || privatePath.test(segment) || /[@;=?#\\]/.test(segment))
        return address.origin;
    }
    address.search = '';
    address.hash = '';
    return address.href;
  } catch {
    return '';
  }
}

/** A partial URL is useful as evidence but cannot faithfully reopen a page. */
export function canReopenAddress(raw: string, safe = recordingAddress(raw)): boolean {
  return !!safe && safe !== 'about:blank' && safe === new URL(raw).href;
}

const historyMaskSelector = [
  'input',
  'textarea',
  'select',
  '[contenteditable]',
  '[role="textbox"]',
  '[role="spinbutton"]',
  FIELD_POLICY.privateRegion,
  'iframe',
  'frame',
  'canvas',
  'video',
  'object',
  'embed',
].join(', ');

/** Never fall back to unmasked pixels if history capture fails. */
export function historyImageOptions(
  page: Page
): Pick<NonNullable<Parameters<Page['screenshot']>[0]>, 'mask' | 'maskColor' | 'timeout'> {
  return { mask: [page.locator(historyMaskSelector)], maskColor: '#242424', timeout: 750 };
}
