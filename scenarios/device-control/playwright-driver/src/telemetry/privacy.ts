// Serializable policy for both element observations and DOM evidence. Run
// these checks in the target document so private subtrees stay in the page.
export const PRIVATE_REGION_SELECTOR = [
  'input',
  'textarea',
  'select',
  '[contenteditable]',
  '[role="textbox" i]',
  '[role="searchbox" i]',
  '[data-private]',
  '[data-sensitive]',
  '[data-redact="true" i]',
  '[data-capture="redact" i]',
].join(',');

const credentialKey =
  /(?:\bauthorization|\bcookie|\b(?:api|x-api)[-_]?key|\bsession[-_]?id|\bx-vrooli-test-lease-id|token|secret|password|passwd|passcode|\botp|\bcvv|\bcvc|(?:verification|one[-_ ]?time)[-_ ]?code)["']?\s*/;
const credentials = new RegExp('(?:\\bbearer\\s+|' + credentialKey.source + '[:=])', 'i');
const splitCredential = new RegExp(credentialKey.source + '$', 'i');
const email = /\b[A-Z0-9._%+-]{1,64}@[A-Z0-9.-]{1,254}\.[A-Z]{2,}\b/gi;
const phone = /\b\+?\d[\d ().-]{7,32}\d\b/g;

export const pageEvidence = {
  privateRegion: PRIVATE_REGION_SELECTOR,
  privateText: new RegExp(
    [credentials.source, email.source, phone.source, /https?:\/\/\S*[@?#]/.source].join('|'),
    'i'
  ),
  attributes: [
    'type',
    'role',
    'data-testid',
    'data-test-id',
    'data-cy',
    'data-experience-surface',
    'data-experience-state',
  ],
};

/** Shared page text scrubbing for accessibility observations and diagnostic evidence. */
export function redactText(raw: string): string {
  const assignment =
    /\b(password|passwd|passcode|secret|token|otp|one[-_ ]?time[-_ ]?code|verification[-_ ]?code|cvv|cvc|api[-_ ]?key|access[-_ ]?token|refresh[-_ ]?token)\b\s*([:=])\s*([^\s,;]+)/gi;
  return raw
    .replace(assignment, (_match, key: string, separator: string) => `${key}${separator}[REDACTED]`)
    .replace(email, '[REDACTED]')
    .replace(phone, '[REDACTED]');
}

// Console arguments and Playwright errors can contain an entire header or a structured secret.
// Suppress the whole message instead of keeping a potentially split value.
export function diagnosticText(raw: string | readonly string[]): string {
  let text = '';
  if (typeof raw === 'string') {
    text = raw.slice(0, 8192);
  } else {
    for (const [index, part] of raw.entries()) {
      if (text.length >= 8192) break;
      if (index) text += ' ';
      const value = part.slice(0, 8192 - text.length);
      if (index < raw.length - 1 && splitCredential.test(value)) return '[REDACTED]';
      text += value;
    }
  }
  if (credentials.test(text)) return '[REDACTED]';
  return redactText(text.replace(/\bhttps?:\/\/[^\s<>"']+/gi, evidenceURL));
}

// This is evidence, never a navigation target. Opaque URLs can contain an
// entire document. Preserve ordinary page routes without login credentials.
export function evidenceURL(raw: string): string {
  if (!raw) return '';
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    return '';
  }
  if (url.protocol === 'about:') return url.pathname === 'blank' ? 'about:blank' : 'about:';
  if (url.protocol !== 'http:' && url.protocol !== 'https:') return url.protocol;
  url.username = '';
  url.password = '';
  for (const key of new Set(url.searchParams.keys())) {
    if (
      /token|password|passwd|secret|api[-_]?key|authorization|session|lease[-_]id|^code$/i.test(key)
    ) {
      url.searchParams.set(key, '[REDACTED]');
    }
  }
  if (/[=?&]/.test(url.hash)) url.hash = '';
  return url.href.slice(0, 8192);
}
